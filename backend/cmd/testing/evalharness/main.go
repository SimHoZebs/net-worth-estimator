// Command evalharness expands labeled bank-descriptor rows into deterministic
// synthetic occurrence series and runs them through the existing payment
// detection backend, emitting findings JSON for the Python eval stage.
//
// The descriptors and labels come from a public labeled dataset; occurrence
// timing and amounts are synthesized deterministically (fixed seed, fixed base
// date, no wall-clock dependence) so runs are reproducible. See
// ml/eval/README.md for the full real-vs-synthesized accounting.
package main

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"flag"
	"fmt"
	"hash/fnv"
	"math"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/simhozebs/net-worth-estimator/backend/internal/analysis"
	"github.com/simhozebs/net-worth-estimator/backend/internal/categorization"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

// baseAmounts are plausible per-category monthly amounts in USD. They exist
// only to give the recurrence detector realistic magnitudes; the jitter below
// keeps every occurrence within the detector's amount tolerance so cadence,
// not amount noise, drives the outcome.
var baseAmounts = map[string]float64{
	"Income": 3200, "Rent": 1800, "Mortgage": 2100, "Utilities": 160,
	"Insurance": 190, "Transfer": 500, "Groceries": 85, "Restaurants": 45,
	"Shopping": 120, "Transportation": 60, "Entertainment": 40,
	"Subscription": 16, "Healthcare": 130, "Travel": 450, "Education": 200,
	"Personal Care": 55, "Fees": 12,
}

// expectedKinds maps dataset labels onto detector kind IDs. Labels without a
// classifier (Mortgage and every non-payment category) map to "", meaning the
// correct outcome is no finding at all.
var expectedKinds = map[string]string{
	"Income": "income", "Rent": "rent", "Utilities": "utility", "Insurance": "auto-insurance",
}

// expectedCategories maps dataset labels onto category keys (locked).
// Labels that already separate a leaf map to the leaf; mixed labels stay at
// their group unless expectedCategoryFor separates a leaf by an unambiguous
// descriptor pattern (mirroring datasets.EXPECTED_CATEGORY and the Python
// pattern tables). Transfer resolves by direction at emission time, with a
// people-transfer pattern resolving to leaves. Labels without an entry map
// to "", meaning no expectation.
var expectedCategories = map[string]string{
	"Income":         "INCOME",
	"Rent":           "RENT_AND_UTILITIES_HOUSING_BILLS",
	"Utilities":      "RENT_AND_UTILITIES_HOUSING_BILLS",
	"Insurance":      "GENERAL_SERVICES_INSURANCE",
	"Mortgage":       "LOAN_PAYMENTS",
	"Groceries":      "FOOD_AND_DRINK_GROCERIES",
	"Restaurants":    "FOOD_AND_DRINK_DINING_OUT",
	"Shopping":       "GENERAL_MERCHANDISE_GENERAL_SHOPPING",
	"Transportation": "TRANSPORTATION",
	"Entertainment":  "ENTERTAINMENT",
	"Subscription":   "ENTERTAINMENT",
	"Healthcare":     "MEDICAL_CARE",
	"Travel":         "TRAVEL",
	"Education":      "GENERAL_SERVICES",
	"Personal Care":  "PERSONAL_CARE",
	"Fees":           "BANK_FEES_CHARGES",
}

// Descriptor patterns separating leaves inside mixed public labels. Each
// pattern mirrors the Python table in ml/eval/datasets.py exactly; the
// Python scorer re-derives every expectation and raises on drift.
var (
	deliveryRe       = regexp.MustCompile(`(?i)UBER EATS|DOORDASH|GRUBHUB|POSTMATES`)
	groceriesRe      = regexp.MustCompile(`(?i)WHOLE FOODS|WHOLEFDS|TRADER JOE|\bSAFEWAY\b|KROGER|ALDI|H MART|PUBLIX|\bQFC\b|COSTCO|SUPERMARKET|GROCERY|GROCERIES`)
	coffeeRe         = regexp.MustCompile(`(?i)\b(COFFEE|STARBUCKS)\b|CAFE|CAFFE|ESPRESSO|MATCHA`)
	diningRe         = regexp.MustCompile(`(?i)RESTAURANT|MCDONALD|KFC|BURGER|TACO|PIZZA|CHICKEN|DOMINO|CHIPOTLE|SUBWAY|STEAKHOUSE|BISTRO|\bDELI\b|NOODLE|SUSHI|RAMEN`)
	parkingRe        = regexp.MustCompile(`(?i)\b(PARKING|TOLL)\b|GOODTOGO|GOOD TO GO|SP PLUS`)
	bikesRe          = regexp.MustCompile(`(?i)\b(LIME|VANMOOF|BIKE|BIKES|SCOOTER|BICYCLE)\b`)
	gasRe            = regexp.MustCompile(`(?i)\b(SHELL|CHEVRON|EXXON|MOBIL|SPEEDWAY|ARCO|VALERO|MURPHY|PETROLEUM|FUEL)\b|PHILLIPS 66|\bBP\b|GAS STATION|SAFEWAY FUEL`)
	rideshareRe      = regexp.MustCompile(`(?i)\b(LYFT|UBER|TAXI)\b`)
	carUpkeepRe      = regexp.MustCompile(`(?i)CAR WASH|AUTO REPAIR|OIL CHANGE|JIFFY LUBE|ADVANCE AUTO`)
	transitRe        = regexp.MustCompile(`(?i)\b(TRANSIT|CALTRAIN|BART|MARTA|DART|MTA|METRO|FERRY)\b|ORC\*`)
	streamingRe      = regexp.MustCompile(`(?i)\b(NETFLIX|SPOTIFY|HULU|DISNEY|ROKU|FUBOTV|PEACOCK)\b|PRIME VIDEO|APPLE TV`)
	gamesRe          = regexp.MustCompile(`(?i)STEAM|PLAYSTATION|XBOX|NINTENDO|VALVE`)
	moviesRe         = regexp.MustCompile(`(?i)\b(CINEMA|THEATER|THEATRE|AMC|REGAL|TICKETMASTER|CINEMARK|SHOWBOX)\b`)
	phoneRe          = regexp.MustCompile(`(?i)VERIZON|AT&T|T-MOBILE|TMOBILE`)
	pharmacyRe       = regexp.MustCompile(`(?i)\b(PHARMACY|CVS|WALGREENS)\b|RITE AID`)
	electronicsRe    = regexp.MustCompile(`(?i)BEST BUY|ELECTRONICS|\bCAMERA\b`)
	clothingRe       = regexp.MustCompile(`(?i)CLOTHING|UNIQLO|TJMAXX|TJ MAXX|AMERICAN EAGLE|APPAREL`)
	petsRe           = regexp.MustCompile(`(?i)\b(ROVER|PETCO|PETSMART|PETPEOPLE)\b|PET SUPPLIES|URBAN ANIMAL`)
	gymRe            = regexp.MustCompile(`(?i)\b(GYM|FITNESS|EQUINOX|CROSSFIT)\b`)
	hairRe           = regexp.MustCompile(`(?i)\b(SALON|BARBER|SPA)\b|ULTA|SALLY BEAUTY`)
	interestChargeRe = regexp.MustCompile(`(?i)INTEREST CHARGE`)
	peopleTransferRe = regexp.MustCompile(`(?i)\b(ZELLE|VENMO)\b`)
)

// transportLeaf resolves the leaf separated by descriptor pattern inside a
// Transportation label, or the group when no pattern matches.
func transportLeaf(description string) string {
	switch {
	case parkingRe.MatchString(description):
		return "TRANSPORTATION_PARKING_AND_TOLLS"
	case bikesRe.MatchString(description):
		return "TRANSPORTATION_BIKES_AND_SCOOTERS"
	case gasRe.MatchString(description):
		return "TRANSPORTATION_GAS"
	case rideshareRe.MatchString(description) && !strings.Contains(strings.ToUpper(description), "UBER EATS"):
		return "TRANSPORTATION_TAXIS_AND_RIDE_SHARES"
	case carUpkeepRe.MatchString(description):
		return "TRANSPORTATION_CAR_UPKEEP"
	case transitRe.MatchString(description):
		return "TRANSPORTATION_PUBLIC_TRANSIT"
	default:
		return "TRANSPORTATION"
	}
}

// mitulBaseAmounts are plausible per-label monthly magnitudes for the mitul
// transaction-categorization arm, in the same style as baseAmounts:
// realistic magnitudes only, with the jitter below keeping every occurrence
// inside the detector's amount tolerance.
var mitulBaseAmounts = map[string]float64{
	"Food & Dining": 65, "Transportation": 60, "Shopping & Retail": 120,
	"Entertainment & Recreation": 40, "Healthcare & Medical": 130,
	"Utilities & Services": 160, "Financial Services": 350,
	"Income": 3200, "Government & Legal": 200, "Charity & Donations": 75,
}

var (
	mitulHomeImprovementRe = regexp.MustCompile(`(?i)\b(IKEA|HOME DEPOT|LOWES)\b`)
	mitulPersonalCareRe    = regexp.MustCompile(`(?i)\b(GYM|FITNESS|PLANET FITNESS)\b`)
	mitulLoanRe            = regexp.MustCompile(`(?i)\b(LOAN|MORTGAGE)\b`)
	mitulInsuranceRe       = regexp.MustCompile(`(?i)\b(INSURANCE|TAX)\b`)
	mitulWithdrawalRe      = regexp.MustCompile(`(?i)WITHDRAWAL`)
	mitulInsuranceWordRe   = regexp.MustCompile(`(?i)\b(INSURANCE|INS)\b`)
	mitulTaxPrepRe         = regexp.MustCompile(`(?i)TAX PREP`)
	mitulGovTaxRe          = regexp.MustCompile(`(?i)\b(IRS|DMV)\b`)
)

// isMitulLabel reports whether a dataset label belongs to the mitul
// transaction-categorization arm. "Income" and "Transportation" collide with
// HF labels but map identically, so routing them here is benign; the caller
// only takes the mitul path for rows without a [debit]/[credit] marker.
func isMitulLabel(label string) bool {
	switch label {
	case "Food & Dining", "Transportation", "Shopping & Retail",
		"Entertainment & Recreation", "Healthcare & Medical",
		"Utilities & Services", "Financial Services", "Income",
		"Government & Legal", "Charity & Donations":
		return true
	default:
		return false
	}
}

// splitMitul resolves a mitul-arm row onto its locked category. Mitul
// descriptions carry no direction marker, so Income rows are inflow and all
// others outflow. keep=false means DROP the row: bare bank/investment names
// under Financial Services carry no mappable key.
func splitMitul(label, raw string) (description string, inflow bool, expected string, keep bool) {
	description = strings.TrimSpace(raw)
	inflow = label == "Income"
	switch label {
	case "Food & Dining":
		switch {
		case deliveryRe.MatchString(description):
			return description, inflow, "FOOD_AND_DRINK_DELIVERY", true
		case groceriesRe.MatchString(description):
			return description, inflow, "FOOD_AND_DRINK_GROCERIES", true
		case coffeeRe.MatchString(description):
			return description, inflow, "FOOD_AND_DRINK_COFFEE", true
		case diningRe.MatchString(description):
			return description, inflow, "FOOD_AND_DRINK_DINING_OUT", true
		default:
			return description, inflow, "FOOD_AND_DRINK", true
		}
	case "Transportation":
		return description, inflow, transportLeaf(description), true
	case "Shopping & Retail":
		switch {
		case mitulHomeImprovementRe.MatchString(description):
			return description, inflow, "HOME_IMPROVEMENT", true
		case electronicsRe.MatchString(description):
			return description, inflow, "GENERAL_MERCHANDISE_ELECTRONICS", true
		case clothingRe.MatchString(description):
			return description, inflow, "GENERAL_MERCHANDISE_CLOTHING_AND_ACCESSORIES", true
		case petsRe.MatchString(description):
			return description, inflow, "GENERAL_SERVICES_PETS", true
		default:
			return description, inflow, "GENERAL_MERCHANDISE", true
		}
	case "Entertainment & Recreation":
		switch {
		case mitulPersonalCareRe.MatchString(description):
			return description, inflow, "PERSONAL_CARE_GYMS_AND_FITNESS", true
		case streamingRe.MatchString(description):
			return description, inflow, "ENTERTAINMENT_STREAMING", true
		case gamesRe.MatchString(description):
			return description, inflow, "ENTERTAINMENT_GAMES_AND_HOBBIES", true
		case moviesRe.MatchString(description):
			return description, inflow, "ENTERTAINMENT_MOVIES_AND_EVENTS", true
		default:
			return description, inflow, "ENTERTAINMENT", true
		}
	case "Healthcare & Medical":
		if pharmacyRe.MatchString(description) {
			return description, inflow, "MEDICAL_PHARMACY", true
		}
		return description, inflow, "MEDICAL_CARE", true
	case "Utilities & Services":
		if phoneRe.MatchString(description) {
			return description, inflow, "RENT_AND_UTILITIES_PHONE", true
		}
		return description, inflow, "RENT_AND_UTILITIES", true
	case "Financial Services":
		switch {
		case mitulLoanRe.MatchString(description):
			return description, inflow, "LOAN_PAYMENTS", true
		case mitulInsuranceWordRe.MatchString(description):
			return description, inflow, "GENERAL_SERVICES_INSURANCE", true
		case mitulTaxPrepRe.MatchString(description):
			return description, inflow, "GENERAL_SERVICES_OTHER_SERVICES", true
		case mitulInsuranceRe.MatchString(description):
			return description, inflow, "GENERAL_SERVICES", true
		case mitulWithdrawalRe.MatchString(description):
			return description, inflow, "TRANSFER_OUT", true
		default:
			return description, inflow, "", false
		}
	case "Income":
		return description, inflow, "INCOME", true
	case "Government & Legal":
		if mitulGovTaxRe.MatchString(description) {
			return description, inflow, "GOVERNMENT_AND_NON_PROFIT_TAXES_AND_GOVERNMENT_FEES", true
		}
		return description, inflow, "GOVERNMENT_AND_NON_PROFIT", true
	case "Charity & Donations":
		return description, inflow, "GOVERNMENT_AND_NON_PROFIT_DONATIONS", true
	default:
		return description, inflow, "", true
	}
}

type fixtureAlias struct {
	Match  string `json:"match"`
	Signal string `json:"signal"`
}

type fixtureRow struct {
	Description string `json:"description"`
	Category    string `json:"category"`
	Currency    string `json:"currency,omitempty"`
}

type fixture struct {
	Meta    map[string]any `json:"meta"`
	Aliases []fixtureAlias `json:"aliases"`
	Rows    []fixtureRow   `json:"rows"`
}

type evalTransaction struct {
	ID               string   `json:"id"`
	Description      string   `json:"description"`
	Category         string   `json:"category"`
	ExpectedKind     string   `json:"expectedKind"`
	ExpectedCategory string   `json:"expectedCategory"`
	Direction        string   `json:"direction"`
	Amount           string   `json:"amount"`
	Dates            []string `json:"dates"`
}

// categoryRequestEntry is one categorization judgment request for the single
// representative occurrence of a descriptor row, with the locked
// label-to-category expectation for scoring and training.
type categoryRequestEntry struct {
	Request          types.AnalysisJudgmentInput `json:"request"`
	ExpectedCategory string                      `json:"expectedCategory"`
	TransactionID    string                      `json:"transactionId"`
}

type evalOutput struct {
	Meta         map[string]any    `json:"meta"`
	Aliases      []fixtureAlias    `json:"aliases"`
	Transactions []evalTransaction `json:"transactions"`
	Findings     map[string]any    `json:"findings"`
}

// expectedCategoryFor resolves a dataset label to its locked category key.
// Transfer is direction-dependent, with a people-transfer pattern resolving
// to leaves; mixed labels separate leaves by descriptor pattern. Unknown
// labels carry no expectation. Mirrors datasets.resolve_expected_category.
func expectedCategoryFor(label string, inflow bool, description string) string {
	switch label {
	case "Transfer":
		if peopleTransferRe.MatchString(description) {
			if inflow {
				return "TRANSFER_IN_FROM_PEOPLE"
			}
			return "TRANSFER_OUT_PAYMENTS_TO_PEOPLE"
		}
		if inflow {
			return "TRANSFER_IN"
		}
		return "TRANSFER_OUT"
	case "Restaurants":
		if deliveryRe.MatchString(description) {
			return "FOOD_AND_DRINK_DELIVERY"
		}
	case "Utilities":
		if phoneRe.MatchString(description) {
			return "RENT_AND_UTILITIES_PHONE"
		}
	case "Shopping":
		switch {
		case electronicsRe.MatchString(description):
			return "GENERAL_MERCHANDISE_ELECTRONICS"
		case clothingRe.MatchString(description):
			return "GENERAL_MERCHANDISE_CLOTHING_AND_ACCESSORIES"
		case petsRe.MatchString(description):
			return "GENERAL_SERVICES_PETS"
		default:
			return "GENERAL_MERCHANDISE_GENERAL_SHOPPING"
		}
	case "Transportation":
		return transportLeaf(description)
	case "Entertainment":
		switch {
		case streamingRe.MatchString(description):
			return "ENTERTAINMENT_STREAMING"
		case gamesRe.MatchString(description):
			return "ENTERTAINMENT_GAMES_AND_HOBBIES"
		case moviesRe.MatchString(description):
			return "ENTERTAINMENT_MOVIES_AND_EVENTS"
		default:
			return "ENTERTAINMENT"
		}
	case "Subscription":
		if streamingRe.MatchString(description) {
			return "ENTERTAINMENT_STREAMING"
		}
		return "GENERAL_SERVICES_SOFTWARE_AND_SUBSCRIPTIONS"
	case "Healthcare":
		if pharmacyRe.MatchString(description) {
			return "MEDICAL_PHARMACY"
		}
		return "MEDICAL_CARE"
	case "Personal Care":
		switch {
		case gymRe.MatchString(description):
			return "PERSONAL_CARE_GYMS_AND_FITNESS"
		case hairRe.MatchString(description):
			return "PERSONAL_CARE_HAIR_AND_BEAUTY"
		default:
			return "PERSONAL_CARE"
		}
	case "Fees":
		if interestChargeRe.MatchString(description) {
			return "BANK_FEES_INTEREST_CHARGED"
		}
		return "BANK_FEES_CHARGES"
	}
	return expectedCategories[label]
}

// categoryEntriesFor builds the categorization judgment requests for one
// representative occurrence of a descriptor row: the bare description as the
// name, direction from the dataset sign, and the representative amount. The
// locked label-to-category expectation is computed by the caller (HF and
// mitul arms resolve it differently).
func categoryEntriesFor(index int, description string, inflow bool, amount, currency, expected string) []categoryRequestEntry {
	direction := "out"
	if inflow {
		direction = "in"
	}
	transactionID := fmt.Sprintf("eval-%06d", index)
	requests := categorization.CategoryJudgmentRequests(categorization.Input{
		TransactionID: transactionID + "-cat",
		Name:          description,
		Direction:     direction,
		Facts:         &types.TransactionFacts{Description: description, Amount: amount, Currency: currency},
	})
	entries := make([]categoryRequestEntry, 0, len(requests))
	for _, request := range requests {
		entries = append(entries, categoryRequestEntry{
			Request:          request,
			ExpectedCategory: expected,
			TransactionID:    transactionID,
		})
	}
	return entries
}

// hashMix folds the fixed seed, descriptor, and occurrence index into one
// deterministic 64-bit value. Amount/date synthesis draws only from this.
func hashMix(seed int, description string, index int) uint64 {
	h := fnv.New64a()
	var scratch [8]byte
	binary.LittleEndian.PutUint64(scratch[:], uint64(seed))
	h.Write(scratch[:])
	h.Write([]byte(description))
	binary.LittleEndian.PutUint64(scratch[:], uint64(index))
	h.Write(scratch[:])
	return h.Sum64()
}

// splitSign interprets the dataset's [debit]/[credit] marker as the
// cardholder-side direction and returns the bare bank descriptor. The marker
// is a dataset artifact, never a bank-statement token, so it must not enter
// the normalized text the detector groups on.
func splitSign(raw string) (description string, inflow bool) {
	if strings.HasPrefix(raw, "[credit]") {
		return strings.TrimSpace(strings.TrimPrefix(raw, "[credit]")), true
	}
	return strings.TrimSpace(strings.TrimPrefix(raw, "[debit]")), false
}

func main() {
	fixturePath := flag.String("fixture", "", "input fixture JSON (rows + aliases)")
	outPath := flag.String("out", "", "output findings JSON")
	months := flag.Int("months", 6, "synthetic monthly occurrences per descriptor")
	seed := flag.Int("seed", 7, "fixed synthesis seed")
	baseDate := flag.String("base-date", "2023-01-15", "first occurrence date (YYYY-MM-DD)")
	flag.Parse()
	if *fixturePath == "" || *outPath == "" || *months < 1 {
		fmt.Fprintln(os.Stderr, "evalharness: -fixture and -out are required; -months must be >= 1")
		os.Exit(2)
	}
	if err := run(*fixturePath, *outPath, *months, *seed, *baseDate); err != nil {
		fmt.Fprintln(os.Stderr, "evalharness:", err)
		os.Exit(1)
	}
}

func run(fixturePath, outPath string, months, seed int, baseDate string) error {
	raw, err := os.ReadFile(fixturePath)
	if err != nil {
		return err
	}
	var fix fixture
	if err := json.Unmarshal(raw, &fix); err != nil {
		return fmt.Errorf("decode fixture: %w", err)
	}
	base, err := time.Parse("2006-01-02", baseDate)
	if err != nil {
		return fmt.Errorf("parse base date: %w", err)
	}
	base = base.UTC()

	snapshot := types.AnalysisSnapshot{Revision: 1, UserID: "eval-owner"}
	emitted := make([]evalTransaction, 0, len(fix.Rows))
	categoryEntries := make([]categoryRequestEntry, 0, len(fix.Rows))
	for i, row := range fix.Rows {
		// Mitul-arm rows carry no [debit]/[credit] marker; resolve them
		// onto the locked mitul mapping (Income inflow, all others
		// outflow, currency as-is) and skip DROP rows entirely.
		currency := row.Currency
		if currency == "" {
			currency = "USD"
		}
		raw := row.Description
		hasMarker := strings.HasPrefix(raw, "[credit]") || strings.HasPrefix(raw, "[debit]")
		var description string
		var inflow bool
		var expectedCategory string
		var baseAmount float64
		if !hasMarker && isMitulLabel(row.Category) {
			var keep bool
			description, inflow, expectedCategory, keep = splitMitul(row.Category, raw)
			if !keep {
				continue
			}
			if description == "" {
				continue
			}
			var ok bool
			baseAmount, ok = mitulBaseAmounts[row.Category]
			if !ok {
				baseAmount = 100
			}
		} else {
			description, inflow = splitSign(raw)
			if description == "" {
				continue
			}
			expectedCategory = expectedCategoryFor(row.Category, inflow, description)
			var ok bool
			baseAmount, ok = baseAmounts[row.Category]
			if !ok {
				baseAmount = 100
			}
		}
		direction := "outflow"
		sign := -1.0
		if inflow {
			direction = "inflow"
			sign = 1.0
		}
		amount := strconv.FormatFloat(sign*baseAmount, 'f', 2, 64)
		// The categorization builder carries direction in its own field;
		// the learner evidence layer requires a non-negative amount.
		catAmount := strconv.FormatFloat(math.Abs(sign*baseAmount), 'f', 2, 64)
		dates := make([]string, 0, months)
		for k := 0; k < months; k++ {
			mix := hashMix(seed, row.Description, k)
			// Amounts jitter +-5%, inside the detector's 15% amount
			// tolerance, so recurrence stands or falls on timing.
			jitter := float64(mix%1000)/1000.0 - 0.5
			amount := sign * baseAmount * (1 + jitter*0.10)
			// Exact 30-day spacing with a deterministic +-1 day wobble:
			// the monthly cadence median is 30.44 days with 15%
			// tolerance, so this always qualifies when grouping holds.
			wobble := int(mix>>16%3) - 1
			day := base.AddDate(0, 0, k*30+wobble)
			stamp := time.Date(day.Year(), day.Month(), day.Day(), 12, 0, 0, 0, time.UTC).Unix()
			id := fmt.Sprintf("eval-%06d-%02d", i, k)
			snapshot.Transactions = append(snapshot.Transactions, types.AnalysisTransaction{
				TransactionID: id, AccountID: "eval-acct-001", SourceProvider: "evalharness",
				Facts: types.TransactionFacts{
					Description: description,
					Amount:      strconv.FormatFloat(amount, 'f', 2, 64),
					Currency:    currency,
					PostedTime:  stamp,
					Metadata:    map[string]string{"category": row.Category},
				},
			})
			dates = append(dates, day.Format("2006-01-02"))
		}
		emitted = append(emitted, evalTransaction{
			ID: fmt.Sprintf("eval-%06d", i), Description: description, Category: row.Category,
			ExpectedKind: expectedKinds[row.Category], ExpectedCategory: expectedCategory,
			Direction: direction,
			Amount:    amount,
			Dates:     dates,
		})
		categoryEntries = append(categoryEntries, categoryEntriesFor(i, description, inflow, catAmount, currency, expectedCategory)...)
	}

	ctx := context.Background()
	baseline, err := analysis.PaymentPatterns{}.Analyze(ctx, snapshot)
	if err != nil {
		return fmt.Errorf("baseline analyze: %w", err)
	}
	providerMap := make(map[string]string, len(fix.Aliases))
	for _, a := range fix.Aliases {
		key := strings.ToLower(strings.TrimSpace(a.Match))
		if key != "" && a.Signal != "" {
			providerMap[key] = a.Signal
		}
	}
	augmented, err := analysis.PaymentPatterns{}.WithProviders(
		analysis.MapProviderResolver{Aliases: providerMap, Rev: "eval-v1"},
	).Analyze(ctx, snapshot)
	if err != nil {
		return fmt.Errorf("provider analyze: %w", err)
	}

	out := evalOutput{
		Meta: map[string]any{
			"tool": "evalharness", "months": months, "seed": seed,
			"baseDate": baseDate, "rows": len(fix.Rows),
			"transactions": len(snapshot.Transactions), "aliasCount": len(providerMap),
		},
		Aliases:      fix.Aliases,
		Transactions: emitted,
		Findings: map[string]any{
			"baseline": baseline, "providers": augmented,
			"categoryRequests": categoryEntries,
		},
	}
	encoded, err := json.MarshalIndent(out, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(outPath, encoded, 0o644)
}
