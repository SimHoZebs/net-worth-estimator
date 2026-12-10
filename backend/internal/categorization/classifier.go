// Package categorization derives a transaction category when the bank does
// not supply one the server supports. It is deliberately separate from
// evidence analysis: categories are editable sidecar metadata on transactions,
// while analysis findings never change the saved financial model.
package categorization

import (
	"context"
	"strings"

	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

// Input is one uncategorized bank transaction offered to a classifier.
type Input struct {
	TransactionID string
	Name          string
	Direction     string
	Facts         *types.TransactionFacts
}

// Classified is one classifier decision. Outcome is always assigned, evaluated,
// or deferred. Producer names the exact classifier version that supplied an
// assignment; ProblemCode is a sanitized stable code for deferred outcomes.
type Classified struct {
	Category    string
	Producer    string
	Outcome     string
	ProblemCode string
}

// Classifier outcome names alias the shared store vocabulary.
const (
	OutcomeAssigned  = types.TransactionCategoryOutcomeAssigned
	OutcomeEvaluated = types.TransactionCategoryOutcomeEvaluated
	OutcomeDeferred  = types.TransactionCategoryOutcomeDeferred
)

// Classifier maps uncategorized transactions onto the supported category keys.
// Every input receives an explicit outcome. Missing transaction IDs stay
// uncategorized. Implementations must be safe for concurrent calls and must
// honor context cancellation.
type Classifier interface {
	Version() string
	Classify(ctx context.Context, inputs []Input) (map[string]Classified, error)
}

// KeywordClassifier is the deterministic mock implementation. It recognizes a
// small set of common merchant and description words. It is not a production
// classifier: unmatched rows stay uncategorized for a future provider.
type KeywordClassifier struct{}

// Version identifies the classifier composition in stored assignments.
func (KeywordClassifier) Version() string { return "keyword-v2" }

// Classify returns one explicit outcome per transaction. Keyword misses are
// terminal evaluated outcomes so unchanged evidence is not classified again.
func (c KeywordClassifier) Classify(ctx context.Context, inputs []Input) (map[string]Classified, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	results := map[string]Classified{}
	for _, input := range inputs {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		result := Classified{Outcome: OutcomeEvaluated}
		if category, ok := classifyKeyword(input); ok {
			result = Classified{Category: category, Producer: c.Version(), Outcome: OutcomeAssigned}
		}
		results[input.TransactionID] = result
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return results, nil
}

func classifyKeyword(input Input) (string, bool) {
	text := descriptorText(input)
	inflow := input.Direction == "in"

	switch {
	case inflow && containsAny(text, "PAYROLL", "DIRECT DEP", "DIRECT DEPOSIT", "SALARY", "PAYCHECK", "DIVIDEND"):
		return types.CategoryIncome, true
	// Amazon deposit and payroll inflows are income, not merchandise spend.
	// The bare AMAZON merchandise case below must not capture them.
	case amazonDepositInflow(text, inflow):
		return types.CategoryIncome, true
	case containsAny(text, "KLARNA", "AFTERPAY", "AFFIRM", "LOAN PAYMENT", "AUTO LOAN", "STUDENT LOAN", "SALLIE MAE", "LOAN AUTOPAY"):
		return types.CategoryLoanPayments, true
	// Card payments move money between own accounts. The interest/late-fee
	// inflow is the matching SoFi sweep leg, so both legs are transfers.
	case !inflow && strings.Contains(text, "PAYMENT TO") && containsNeedle(text, " CARD "):
		return types.CategoryTransferOut, true
	case !inflow && strings.Contains(text, "SOFI ACHPAYMENT"):
		return types.CategoryTransferOut, true
	case inflow && strings.Contains(text, "INTEREST:") && strings.Contains(text, "LATE FEE:"):
		return types.CategoryTransferIn, true
	case containsAny(text, "OVERDRAFT", "BANK FEE", "SERVICE FEE", "INTEREST CHARGE", "ATM FEE", "ANNUAL FEE"):
		return types.CategoryBankFees, true
	case containsAny(text, "TRANSFER", "XFER", "ZELLE", "WIRE TRANSFER"):
		if inflow {
			return types.CategoryTransferIn, true
		}
		return types.CategoryTransferOut, true
	case containsAny(text, "AIRLINE", "AIRLINES", "HOTEL", "AIRBNB", "EXPEDIA", "MARRIOTT", "HILTON", "DELTA AIR", "UNITED AIR"):
		return types.CategoryTravel, true
	case containsAny(text, "RENT", "APARTMENT", "ELECTRIC", "WATER BILL", "INTERNET", "COMCAST", "VERIZON", "AT&T", "UTILITY", "UTILITIES"):
		return types.CategoryRentAndUtilities, true
	// A fuel descriptor is transportation even though the grocer shares the
	// brand, so it precedes the food case.
	case strings.Contains(text, "SAFEWAY FUEL"):
		return types.CategoryTransportation, true
	case containsAny(text, "GROCERY", "GROCERIES", "SUPERMARKET", "WHOLE FOODS", "TRADER JOE", "SAFEWAY", "KROGER", "ALDI", "RESTAURANT", "CAFE", "COFFEE", "STARBUCKS", "MCDONALD", "DOORDASH", "GRUBHUB", "UBER EATS", "COSTCO"):
		return types.CategoryFoodAndDrink, true
	case containsAny(text, "UBER", "LYFT", "SHELL", "CHEVRON", "EXXON", "GAS STATION", "PARKING", "TOLL", "TRANSIT", " METRO "):
		return types.CategoryTransportation, true
	case containsAny(text, "NETFLIX", "SPOTIFY", "HULU", "DISNEY+", "CINEMA", "THEATER", "THEATRE", "STEAM GAMES", "PLAYSTATION", "XBOX"):
		return types.CategoryEntertainment, true
	case containsAny(text, "PHARMACY", "CVS", "WALGREENS", "CLINIC", "HOSPITAL", "DENTAL", "MEDICAL", "DOCTOR"):
		return types.CategoryMedical, true
	case containsAny(text, "GYM", "SALON", "BARBER", " SPA ", "FITNESS"):
		return types.CategoryPersonalCare, true
	case containsAny(text, "HOME DEPOT", "LOWES", "IKEA", "HARDWARE", "FURNITURE"):
		return types.CategoryHomeImprovement, true
	case containsAny(text, " IRS ", " TAXES ", " TAX PAYMENT ", " TAX PAYMENTS ", "DMV", "CHARITY", "DONATION", "NONPROFIT"):
		return types.CategoryGovernmentAndNonProfit, true
	// Amazon Web Services is a service, so it precedes the bare AMAZON
	// merchandise case.
	case containsAny(text, "AMAZON WEB SERVICES", " AWS "):
		return types.CategoryGeneralServices, true
	case containsAny(text, "AMAZON", "WALMART", "TARGET", "EBAY", "ETSY", "BEST BUY", "CLOTHING", "BOOKSTORE"):
		return types.CategoryGeneralMerchandise, true
	case containsAny(text, "INSURANCE", "ACCOUNTING", "TAX PREP", "LAWYER", "SUBSCRIPTION", "SOFTWARE"):
		return types.CategoryGeneralServices, true
	}
	return "", false
}

// descriptorText joins the classifier evidence fields into one upper-case
// descriptor. The keyword classifier and the ML signal observer share it so
// both match against exactly the same evidence.
func descriptorText(input Input) string {
	text := strings.ToUpper(input.Name)
	if input.Facts != nil {
		text += " " + strings.ToUpper(input.Facts.Description)
		text += " " + strings.ToUpper(input.Facts.Payee)
		text += " " + strings.ToUpper(input.Facts.Memo)
		text += " " + strings.ToUpper(input.Facts.Metadata["merchant_name"])
		text += " " + strings.ToUpper(input.Facts.Metadata["payment_product"])
	}
	return text
}

func containsAny(text string, needles ...string) bool {
	for _, needle := range needles {
		if containsNeedle(text, needle) {
			return true
		}
	}
	return false
}

// amazonDepositInflow reports the Amazon deposit carve-out shared by the
// keyword classifier and the descriptor signals: an inflow whose descriptor
// names Amazon together with deposit or payments wording is income, never
// merchandise spend.
func amazonDepositInflow(text string, inflow bool) bool {
	return inflow && strings.Contains(text, "AMAZON") && containsAny(text, "DEPOSIT", "PAYMENTS")
}

// containsNeedle matches one needle against a descriptor. A needle padded
// with spaces is a boundary needle: it matches whole alphanumeric tokens (or
// a contiguous token phrase), following the " INS " precedent, so " SPA "
// does not fire inside SPAXX, " IRS " not inside FIRST, " TAX " not inside
// TAXI, and " METRO " not inside METROPOLIS. Any other needle is a plain
// substring. One-sided padded needles such as " LIME", "DOL ", and " BOOK"
// are tightened the same way by design: they previously matched as
// substrings, so LIME2 and BOOKS fired their signals, and they now require
// the whole token.
func containsNeedle(text, needle string) bool {
	if strings.HasPrefix(needle, " ") || strings.HasSuffix(needle, " ") {
		return containsWordPhrase(text, strings.TrimSpace(needle))
	}
	return strings.Contains(text, needle)
}

func containsWordPhrase(text, phrase string) bool {
	words := descriptorWords(phrase)
	if len(words) == 0 {
		return false
	}
	tokens := descriptorWords(text)
	for start := 0; start+len(words) <= len(tokens); start++ {
		matched := true
		for offset, word := range words {
			if tokens[start+offset] != word {
				matched = false
				break
			}
		}
		if matched {
			return true
		}
	}
	return false
}

func descriptorWords(text string) []string {
	return strings.FieldsFunc(text, func(r rune) bool {
		return !(r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z' || r >= '0' && r <= '9')
	})
}
