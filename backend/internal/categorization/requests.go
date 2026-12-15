package categorization

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"math"
	"sort"
	"strconv"
	"strings"

	"github.com/simhozebs/net-worth-estimator/backend/internal/money"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

// nonNilStrings encodes a signal list as [] rather than null: the wire
// contract marks these arrays non-nullable, and most category questions
// declare no candidate or exclude list.
func nonNilStrings(values []string) []string {
	if values == nil {
		return []string{}
	}
	return values
}

// categoryDescriptorSignals extends the keyword classifier's vocabulary for
// ML hypotheses only. Each entry emits its signal ID when any needle appears,
// unless a `without` needle also appears: those carve-outs keep a brand
// needle from capturing its own exception (SAFEWAY FUEL is transportation,
// not food; Amazon Web Services, including a bare AWS token, and Amazon
// deposit inflows are not merchandise).
//
// Leaf signals subdivide the group signals: a leaf kind is emitted only
// when its leaf signal fires, and the group kind is emitted as fallback
// whenever the group signal or any of its leaf signals fires (see
// CategoryQuestion). Leaf needles reuse the keyword classifier's leaf-rule
// vocabulary plus the generic words already in the group lists, so a
// keyword miss (for example a generic chicken restaurant) can still emit
// a dining leaf for the learner to judge. Leafless assignable groups
// (INCOME, LOAN_PAYMENTS, HOME_IMPROVEMENT, TRAVEL) stay single kinds.
//
// Generic food, fuel, and service words are intentionally broad: a bank
// descriptor containing FOOD almost always names a food merchant, and fuel
// wording marks a fuel stop. Spaced needles (" INS ", "DOL ") match whole
// tokens, so they avoid substrings of unrelated words (INSTACART, DOLLAR);
// the same boundary form keeps SPA out of SPAXX, IRS out of FIRST, TAX out
// of TAXI, and METRO out of METROPOLIS. THANK YOU is card-payment
// confirmation language; ACCTVERIFY marks micro-deposit verification. TST*
// is Toast restaurant point of sale. Vendor names below extend coverage
// from reviewed bank rows, the same way the housing-platform list documents
// researched evidence: QFC and Costco are grocery-heavy (Costco is food
// only, never merchandise), Lime and VanMoof are micromobility, FareHarbor
// and Recreation.gov book outdoor travel, Rover is pet services. Training
// resolves conflicts when a row observes several signals.
var categoryDescriptorSignals = []struct {
	id      string
	needles []string
	without []string
}{
	{"payroll-descriptor", []string{"PAYROLL", "DIRECT DEP", "SALARY", "PAYCHECK", "DIVIDEND", "AMAZON DEPOSIT"}, nil},
	{"loan-descriptor", []string{"KLARNA", "AFTERPAY", "AFFIRM", "LOAN", "SALLIE MAE"}, nil},
	{"fee-descriptor", []string{"OVERDRAFT", "BANK FEE", "SERVICE FEE", "INTEREST CHARGE", "ATM FEE", "ANNUAL FEE", "ANNUAL MEMBERSHIP FEE", "LATE FEE"}, nil},
	{"transfer-descriptor", []string{"TRANSFER", "XFER", "ZELLE", "WIRE", "ACCTVERIFY", "THANK YOU", "PAYMENT TO", "SOFI ACHPAYMENT"}, nil},
	{"travel-descriptor", []string{"AIRLINE", "HOTEL", "AIRBNB", "EXPEDIA", "MARRIOTT", "HILTON", "DELTA", "FAREHARBOR", "RECREATION.GOV"}, nil},
	{"rent-descriptor", []string{"RENT", "APARTMENT", "LEASE"}, nil},
	{"utility-descriptor", []string{"ELECTRIC", "WATER", "INTERNET", "COMCAST", "VERIZON", "AT&T", "UTILITY", "UTILITIES"}, nil},
	{"food-descriptor", []string{"GROCERY", "GROCERIES", "SUPERMARKET", "WHOLE FOODS", "TRADER JOE", "SAFEWAY", "KROGER", "ALDI", "RESTAURANT", "CAFE", "COFFEE", "STARBUCKS", "MCDONALD", "DOORDASH", "GRUBHUB", "UBER EATS", "QFC", "COSTCO", "FOOD", "TST*", "CHICKEN", "BURGER", "TACO", "BAGEL", "BAKERY", "GOURMONDO", "PAGLIACCI", "AUNTIE ANNE", "DIN TAI FUNG", "KFC", "TASTY INDIAN", "CHESTNUT", "ARAMARK", "CROISSANT", "PLAID PANTRY", "SUGAR", "TOASTED", "TYGER", "HOT CHICKEN", "OLIVE GARDEN", "GLACIER PUB", "YARD HOUSE"}, []string{"SAFEWAY FUEL"}},
	{"transport-descriptor", []string{"UBER", "LYFT", "SHELL", "CHEVRON", "EXXON", "GAS STATION", "PARKING", "TOLL", "TRANSIT", " METRO ", " LIME", "VANMOOF", "PETROLEUM", "MARTA", "ORC*", "FUEL"}, nil},
	{"entertainment-descriptor", []string{"NETFLIX", "SPOTIFY", "HULU", "DISNEY", "CINEMA", "THEATER", "THEATRE", "STEAM", "PLAYSTATION", "XBOX", "TICKETMASTER", "PRIME VIDEO", "SHOWBOX", "ROKU", "REGAL"}, nil},
	{"medical-descriptor", []string{"PHARMACY", "CVS", "WALGREENS", "CLINIC", "HOSPITAL", "DENTAL", "MEDICAL", "DOCTOR"}, nil},
	{"personal-care-descriptor", []string{"GYM", "SALON", "BARBER", " SPA ", "FITNESS"}, nil},
	{"home-improvement-descriptor", []string{"HOME DEPOT", "LOWES", "IKEA", "HARDWARE", "FURNITURE"}, nil},
	{"government-descriptor", []string{" IRS ", " TAX ", " TAXES ", "DMV", "CHARITY", "DONATION", "NONPROFIT", "DOL "}, nil},
	{"merchandise-descriptor", []string{"AMAZON", "WALMART", "TARGET", "EBAY", "ETSY", "BEST BUY", "CLOTHING", "BOOKSTORE", " BOOK", "CAMERA"}, []string{"AMAZON WEB SERVICES", "AMAZON DEPOSIT", " AWS "}},
	{"services-descriptor", []string{"INSURANCE", "ACCOUNTING", "TAX PREP", "LAWYER", "SUBSCRIPTION", "SOFTWARE", "OPENAI", "OPENCODE", "SUBSCR", "ROVER", "USPS", " INS ", "AMAZON WEB SERVICES", " AWS "}, nil},
	// Leaf signals, grouped by their parent group in CategoryKeys order.
	{"groceries-descriptor", []string{"GROCERY", "GROCERIES", "SUPERMARKET", "WHOLE FOODS", "WHOLEFDS", "TRADER JOE", "SAFEWAY", "KROGER", "ALDI", "H MART", "PUBLIX", "QFC", "COSTCO", "LIQUOR", "TOTAL WINE", "WINE SHOP", "BEER & WINE", "BEER AND WINE", " MARKET"}, []string{"SAFEWAY FUEL"}},
	{"dining-descriptor", []string{"RESTAURANT", "MCDONALD", "KFC", "SHAKE SHACK", "CHIPOTLE", "SUBWAY", "DOMINO", "HOT CHICKEN", "OLIVE GARDEN", "OUTBACK", "CHEESECAKE", "YARD HOUSE", "PAGLIACCI", "DIN TAI FUNG", "BURGER KING", "BURGER", "TACO", "PIZZA", "STEAKHOUSE", "BISTRO", "CHICKEN", "BAGEL", "BAKERY", "NOODLE", "SUSHI", "RAMEN", "DELI", "GRILL", "KITCHEN", "EATERY", "DINER", " PHO ", "TST*"}, nil},
	{"coffee-descriptor", []string{"COFFEE", "STARBUCKS", "CAFE", "CAFFE", "ESPRESSO", "MATCHA", "TOASTED", "HOT CAKES", "TOUS LES JOURS"}, nil},
	{"delivery-descriptor", []string{"UBER EATS", "DOORDASH", "GRUBHUB", "POSTMATES", " DELIVERY"}, nil},
	{"housing-descriptor", []string{"RENT", "APARTMENT", "LEASE", "BILT", "ELECTRIC", "WATER", "INTERNET", "COMCAST", "XFINITY", "CABLE", "UTILITY", "UTILITIES", "BROADBAND", "STARLINK", "PG&E"}, nil},
	{"phone-descriptor", []string{"VERIZON", "AT&T", "T-MOBILE", "TELEPHONE", "PHONE", "TMOBILE"}, nil},
	{"general-shopping-descriptor", []string{"AMAZON MKTPL", "AMAZON.COM", "TARGET", "WALMART", "WM SUPERCENTER", "EBAY", "ETSY", "POP MART", "BOOKSTORE", " BOOK", "HOUSEHOLD SUPPLIES", "DOLLAR", "MACY", "NORDSTROM"}, []string{"AMAZON WEB SERVICES", "AMAZON DEPOSIT", " AWS "}},
	{"clothing-descriptor", []string{"CLOTHING", "UNIQLO", "TJMAXX", "TJ MAXX", "AMERICAN EAGLE", "APPAREL", " OLD NAVY", "FOOTWEAR"}, nil},
	{"electronics-descriptor", []string{"BEST BUY", "GLAZER", "CAMERA", "ELECTRONICS"}, nil},
	{"gifts-descriptor", []string{"GIFT SHOP", "FLORIST"}, nil},
	{"insurance-descriptor", []string{"INSURANCE", " INS ", "PROG DIRECT", "TRAVELERS", "PRUDENTIAL", "GEICO", "PROGRESSIVE", "ALLSTATE"}, nil},
	{"software-descriptor", []string{"SOFTWARE", "SUBSCRIPTION", "SUBSCR", "OPENAI", "OPENCODE", "ANTHROPIC", "AMAZON WEB SERVICES", " AWS ", " VPN "}, nil},
	{"pets-descriptor", []string{"ROVER", "URBAN ANIMAL", "PETCO", "PETSMART", "PET SUPPLIES", " PET ", "VETERINARY", " VET ", "PETPEOPLE"}, nil},
	{"other-services-descriptor", []string{"ACCOUNTING", "TAX PREP", "LAWYER", "USPS", "FEDEX", " UPS ", "SHIPPING", "FILM LAB", "BROOKTREE", "BELLOWS"}, nil},
	{"streaming-descriptor", []string{"NETFLIX", "SPOTIFY", "HULU", "DISNEY", "PRIME VIDEO", "ROKU", "FUBOTV", "PEACOCK", " APPLE TV"}, nil},
	{"movies-descriptor", []string{"CINEMA", "THEATER", "THEATRE", "TICKETMASTER", "REGAL", "AMC", "SHOWBOX", "CINEMARK", "ARENA"}, nil},
	{"games-descriptor", []string{"STEAMGAMES", " STEAM ", "PLAYSTATION", "XBOX", "NINTENDO", "VALVE", "HOBBY"}, nil},
	{"pharmacy-descriptor", []string{"PHARMACY", "WALGREENS", "CVS", "RITE AID"}, nil},
	{"care-descriptor", []string{"CLINIC", "HOSPITAL", "DENTAL", "MEDICAL", "DOCTOR", "VISION", "OPTOMETR", "URGENT CARE"}, nil},
	{"gyms-descriptor", []string{"GYM", "FITNESS", "EQUINOX", "CROSSFIT"}, nil},
	{"hair-descriptor", []string{"SALON", "BARBER", " SPA ", "ULTA", "SALLY BEAUTY"}, nil},
	{"interest-charged-descriptor", []string{"INTEREST CHARGE", "INTEREST CHARGED"}, nil},
	{"charges-descriptor", []string{"OVERDRAFT", "BANK FEE", "SERVICE FEE", "ATM FEE", "ANNUAL FEE", "ANNUAL MEMBERSHIP FEE", "LATE FEE", "TRANSACTION FEE", "OPERATOR FEE"}, nil},
	{"taxes-descriptor", []string{" IRS ", " TAX ", " TAXES ", "DMV", " DOL ", "TAX PAYMENT", "TAX PAYMENTS"}, []string{"TAX PREP"}},
	{"donations-descriptor", []string{"CHARITY", "DONATION", "NONPROFIT", "NON-PROFIT"}, nil},
	{"account-transfer-descriptor", []string{"TRANSFER", "XFER", "WIRE", "ACCTVERIFY", "THANK YOU", "PAYMENT TO", "SOFI ACHPAYMENT", "REINVESTMENT"}, nil},
	{"people-transfer-descriptor", []string{"ZELLE", "VENMO"}, nil},
	{"gas-descriptor", []string{"SHELL", "CHEVRON", "EXXON", "MURPHY", "PETROLEUM", "GAS STATION", "SAFEWAY FUEL", "FUEL", "ARCO", "VALERO", "SPEEDWAY", "MOBIL", "PHILLIPS 66", " BP "}, nil},
	{"rideshare-descriptor", []string{"LYFT", "UBER", " TAXI "}, []string{"UBER EATS"}},
	{"transit-descriptor", []string{"TRANSIT", "MARTA", "ORC*", " METRO ", "CALTRAIN", " BART ", " DART ", " MTA ", "FERRY", " BUS "}, nil},
	{"parking-descriptor", []string{"PARKING", "TOLL", "GOODTOGO", "GOOD TO GO", "SP PLUS"}, nil},
	{"bikes-descriptor", []string{" LIME", "VANMOOF", "BIKE", "SCOOTER", "BICYCLE"}, nil},
	{"car-upkeep-descriptor", []string{"CAR WASH", "AUTO REPAIR", "OIL CHANGE", "JIFFY", "ADVANCE AUTO", "AUTO PARTS", "TIRE", "AUTO BODY"}, nil},
}

// observeCategorySignals returns the sorted signal IDs observed on one
// transaction. The bank-category hint fires when the provider sent any raw
// category value, even one outside the supported set.
func observeCategorySignals(input Input) []string {
	text := descriptorText(input)
	var metadata map[string]string
	if input.Facts != nil {
		metadata = input.Facts.Metadata
	}
	seen := map[string]bool{}
	// The Amazon deposit carve-out mirrors the keyword rule exactly: an
	// inflow naming Amazon with deposit or payments wording emits the
	// payroll signal and suppresses the merchandise signal, even when the
	// deposit wording only appears in the payments descriptor.
	depositInflow := amazonDepositInflow(text, input.Direction == "in")
	for _, rule := range categoryDescriptorSignals {
		if depositInflow && (rule.id == "merchandise-descriptor" || rule.id == "general-shopping-descriptor") {
			continue
		}
		if containsAny(text, rule.without...) {
			continue
		}
		for _, needle := range rule.needles {
			if containsNeedle(text, needle) {
				seen[rule.id] = true
				break
			}
		}
	}
	if depositInflow {
		seen["payroll-descriptor"] = true
	}
	if strings.TrimSpace(metadata["category"]) != "" {
		seen["bank-category-hint"] = true
	}
	signals := make([]string, 0, len(seen))
	for signal := range seen {
		signals = append(signals, signal)
	}
	sort.Strings(signals)
	return signals
}

// categoryRequestKeys is every kind the builder may emit: the 16 groups in
// CategoryKeys order, then the leaves in assignable order. Leafless groups
// are already groups, so they stay single kinds. Requests keep this order;
// selection (MLClassifier) applies its own preference order over the
// supported kinds.
var categoryRequestKeys = func() []string {
	keys := append([]string(nil), types.CategoryKeys...)
	for _, key := range types.CategoryAssignableKeys {
		if _, leaf := types.CategoryLeaves[key]; leaf {
			keys = append(keys, key)
		}
	}
	return keys
}()

// CategoryJudgmentRequests builds one judgment request per direction-eligible
// category kind for a single transaction: a leaf kind only when its leaf
// signal fires, its group kind as fallback whenever the group signal or any
// of its leaf signals fires, and a leafless assignable group as its single
// kind. Kinds without at least one observed support or candidate signal are
// skipped, so a transaction with no evidence emits nothing and stays
// uncategorized.
func CategoryJudgmentRequests(input Input) []types.AnalysisJudgmentInput {
	observed := observeCategorySignals(input)
	present := map[string]bool{}
	for _, signal := range observed {
		present[signal] = true
	}
	inflow := input.Direction == "in"
	direction := "outflow"
	if inflow {
		direction = "inflow"
	}
	var currency, amount string
	var samples []types.TransactionFacts
	if input.Facts != nil {
		currency = input.Facts.Currency
		amount = input.Facts.Amount
		samples = []types.TransactionFacts{*input.Facts}
	} else {
		samples = []types.TransactionFacts{{}}
	}
	typical := "0"
	if trimmed := strings.TrimSpace(amount); trimmed != "" {
		// Bank amounts are signed; the learner evidence layer requires a
		// non-negative magnitude, so normalize exactly like the eval path.
		if value, err := strconv.ParseFloat(trimmed, 64); err == nil && !math.IsNaN(value) && !math.IsInf(value, 0) {
			typical = strconv.FormatFloat(money.Round(math.Abs(value)), 'f', 2, 64)
		}
	}
	patternID := sha256.Sum256([]byte("category\x00" + input.TransactionID))
	merchant := string([]rune(input.Name))
	if len([]rune(merchant)) > 256 {
		merchant = string([]rune(merchant)[:256])
	}
	requests := []types.AnalysisJudgmentInput{}
	for _, key := range categoryRequestKeys {
		support, candidate, exclude, inflowOnly, outflowOnly := CategoryQuestion(key)
		if inflowOnly && !inflow {
			continue
		}
		if outflowOnly && inflow {
			continue
		}
		matched := false
		for _, signal := range support {
			if present[signal] {
				matched = true
				break
			}
		}
		if !matched {
			for _, signal := range candidate {
				if present[signal] {
					matched = true
					break
				}
			}
		}
		if !matched {
			continue
		}
		request := types.AnalysisJudgmentInput{
			Kind: "category:" + key, PatternID: hex.EncodeToString(patternID[:]), Samples: samples,
			Question: types.JudgmentQuestion{Label: key,
				SupportSignals: nonNilStrings(support), CandidateSignals: nonNilStrings(candidate), ExcludeSignals: nonNilStrings(exclude)},
			Pattern: types.JudgmentPattern{
				Merchant: merchant, Currency: currency, TypicalAmount: typical,
				OccurrenceCount: 1, Direction: direction, Signals: nonNilStrings(observed),
			},
		}
		data, _ := json.Marshal(request) // The struct holds only finite values.
		hash := sha256.Sum256(data)
		request.ID = hex.EncodeToString(hash[:])
		requests = append(requests, request)
	}
	return requests
}
