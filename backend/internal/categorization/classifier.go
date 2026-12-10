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

// KeywordClassifier is the deterministic implementation. It recognizes common
// merchant and description words in a fixed order and assigns a leaf where a
// rule applies, or the group as an inferred hint where no leaf rule applies
// but a group rule does. Unmatched rows stay uncategorized for the learner.
type KeywordClassifier struct{}

// Version identifies the classifier composition in stored assignments.
func (KeywordClassifier) Version() string { return "keyword-v5" }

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

	// Income inflows first: payroll, dividends, and Amazon deposit/payments
	// inflows are income, never merchandise spend. The Amazon carve-outs must
	// precede every bare AMAZON case below.
	if inflow && containsAny(text, "PAYROLL", "DIRECT DEP", "DIRECT DEPOSIT", "SALARY", "PAYCHECK", "DIVIDEND") {
		return types.CategoryIncome, true
	}
	if amazonDepositInflow(text, inflow) {
		return types.CategoryIncome, true
	}
	if containsAny(text, "KLARNA", "AFTERPAY", "AFFIRM", "LOAN PAYMENT", "AUTO LOAN", "STUDENT LOAN", "SALLIE MAE", "LOAN AUTOPAY") {
		return types.CategoryLoanPayments, true
	}
	// Payments to and from people are spending/move leaves of their own, so
	// they precede the generic transfer and card-payment cases.
	if !inflow && containsAny(text, "ZELLE PAYMENT TO", "ZELLE TRANSFER TO", "VENMO PAYMENT TO", "VENMO TRANSFER TO", "ZELLE", "VENMO") {
		return types.CategoryTransferOutPaymentsToPeople, true
	}
	if inflow && containsAny(text, "ZELLE PAYMENT FROM", "ZELLE TRANSFER FROM", "VENMO PAYMENT FROM", "VENMO TRANSFER FROM", "ZELLE", "VENMO") {
		return types.CategoryTransferInFromPeople, true
	}
	// Own-account movement: card payments, thank-you payment credits, the
	// SoFi pair, account verification micro-deposits, reinvestments, and
	// generic transfers. The interest/late-fee inflow is the matching SoFi
	// sweep leg, so both legs are account transfers.
	if !inflow && strings.Contains(text, "PAYMENT TO") && containsNeedle(text, " CARD ") {
		return types.CategoryTransferOutAccountTransfer, true
	}
	if inflow && strings.Contains(text, "THANK YOU") {
		return types.CategoryTransferInAccountTransfer, true
	}
	if strings.Contains(text, "SOFI ACHPAYMENT") {
		if inflow {
			return types.CategoryTransferInAccountTransfer, true
		}
		return types.CategoryTransferOutAccountTransfer, true
	}
	if inflow && strings.Contains(text, "INTEREST:") && strings.Contains(text, "LATE FEE:") {
		return types.CategoryTransferInAccountTransfer, true
	}
	if strings.Contains(text, "ACCTVERIFY") {
		if inflow {
			return types.CategoryTransferInAccountTransfer, true
		}
		return types.CategoryTransferOutAccountTransfer, true
	}
	if strings.Contains(text, "REINVESTMENT") {
		if inflow {
			return types.CategoryTransferInAccountTransfer, true
		}
		return types.CategoryTransferOutAccountTransfer, true
	}
	if containsAny(text, "TRANSFER", "XFER") {
		if inflow {
			return types.CategoryTransferInAccountTransfer, true
		}
		return types.CategoryTransferOutAccountTransfer, true
	}
	// Bank fees are money out only; interest inflows are never fees. The
	// INTEREST: statement pattern is the SoFi pair handled above.
	if !inflow && !strings.Contains(text, "INTEREST:") {
		if containsAny(text, "OVERDRAFT") {
			return types.CategoryBankFeesCharges, true
		}
		if containsAny(text, "INTEREST CHARGE") {
			return types.CategoryBankFeesInterestCharged, true
		}
		if containsAny(text, "LATE FEE") {
			return types.CategoryBankFeesCharges, true
		}
		if containsAny(text, "BANK FEE", "SERVICE FEE", "ATM FEE", "ANNUAL FEE", "ANNUAL MEMBERSHIP FEE") {
			return types.CategoryBankFeesCharges, true
		}
	}
	// Delivery first: Uber Eats must not fall to rideshare, and a delivery
	// descriptor naming the restaurant must not fall to dining out.
	if containsAny(text, "UBER EATS", "DOORDASH", "GRUBHUB") {
		return types.CategoryFoodAndDrinkDelivery, true
	}
	// Fuel before groceries: Safeway Fuel shares its brand with the grocer.
	if containsAny(text, "SAFEWAY FUEL", "SHELL", "CHEVRON", "EXXON", "MURPHY", "PETROLEUM", "GAS STATION") {
		return types.CategoryTransportationGas, true
	}
	// Mixed stores resolve to their predominant use: QFC and Costco are
	// groceries.
	if containsAny(text, "WHOLE FOODS", "WHOLEFDS", "TRADER JOE", "SAFEWAY", "H MART", "PUBLIX", "QFC", "COSTCO", "KROGER", "ALDI", "SUPERMARKET", "GROCERY", "GROCERIES") {
		return types.CategoryFoodAndDrinkGroceries, true
	}
	// Coffee before dining: Toast POS (TST*) vendors naming a cafe or coffee
	// shop are coffee, and named coffee vendors beat the TST* dining default.
	if containsAny(text, "STARBUCKS", "COFFEE", "TOASTED", "HOT CAKES", "CAFFE", "TOUS LES JOURS") {
		return types.CategoryFoodAndDrinkCoffee, true
	}
	if strings.Contains(text, "TST*") && containsAny(text, "CAFE", "COFFEE") {
		return types.CategoryFoodAndDrinkCoffee, true
	}
	// ExplorUs rides Toast POS but books tours, so it leaves before the
	// TST* dining default below.
	if containsAny(text, "EXPLORUS") {
		return types.CategoryTravel, true
	}
	// Dining out: named chains and restaurants, whitelisted SQ * food
	// vendors only (never a blanket SQ * or TST* rule beyond the default
	// below), plus generic restaurant wording.
	if containsAny(text, "FIRST WATCH", "MCDONALD", "KFC", "SHAKE SHACK", "CHIPOTLE", "SUBWAY", "DOMINO", "HOT CHICKEN", "OLIVE GARDEN", "OUTBACK", "CHEESECAKE", "YARD HOUSE", "PAGLIACCI", "DIN TAI FUNG", "IMPECKABLE", "TACOS CHUKIS", "CAFE SEOUL", "TRULE", "REINVENT", "AUNTIE ANNE", "GLACIER PUB", "SHAKY KNEES", "ARAMARK", "TASTY INDIAN", "CHESTNUT", "SUGAR BAKERY", "CROISSANT", "LVIV", "TANOOR", "K-TOWN", "KOREAN BBQ", "CHIHO", "SEN NOODLE", "RACHA THAI", "THAI CUISINE", "LEBANESE GRILL", "NOODLE BAR", "P.F.CHANG", "STACK BURGER", "BURGER KING", "PIZZA", "STEAKHOUSE", "RESTAURANT", "BISTRO", " PHO ") {
		return types.CategoryFoodAndDrinkDiningOut, true
	}
	if strings.Contains(text, "TST*") {
		return types.CategoryFoodAndDrinkDiningOut, true
	}
	if containsAny(text, "LIQUOR", "TOTAL WINE", "WINE SHOP", "BEER & WINE", "BEER AND WINE") {
		return types.CategoryFoodAndDrinkGroceries, true
	}
	// Parking before public transit, so Metropolis Parking cannot leaf as
	// transit through its METRO substring.
	if strings.Contains(text, "PARKING") {
		return types.CategoryTransportationParkingAndTolls, true
	}
	if containsNeedle(text, " LIME") || containsAny(text, "VANMOOF") {
		return types.CategoryTransportationBikesAndScooters, true
	}
	if containsAny(text, "LYFT", "UBER") || containsNeedle(text, " TAXI ") {
		return types.CategoryTransportationTaxisAndRideShares, true
	}
	if containsAny(text, "TOLL", "GOODTOGO", "GOOD TO GO") {
		return types.CategoryTransportationParkingAndTolls, true
	}
	// ORC* is the ORCA transit card vendor prefix (e.g. ORC*REGIONAL 4).
	if containsAny(text, "TRANSIT", "MARTA", "ORC*") || containsNeedle(text, " METRO ") {
		return types.CategoryTransportationPublicTransit, true
	}
	if containsAny(text, "CAR WASH", "AUTO REPAIR", "OIL CHANGE") {
		return types.CategoryTransportationCarUpkeep, true
	}
	// Travel precede rent: an apartment-hotel descriptor is
	// lodging, not rent.
	if containsAny(text, "AIRLINE", "SOUTHWEST", "DELTA AIR", "UNITED AIR") {
		return types.CategoryTravel, true
	}
	if containsAny(text, "HOTEL", "AIRBNB", "MARRIOTT", "HILTON") {
		return types.CategoryTravel, true
	}
	if containsAny(text, "FAREHARBOR", "RECREATION.GOV") {
		return types.CategoryTravel, true
	}
	if containsAny(text, "EXPEDIA") {
		return types.CategoryTravel, true
	}
	// Rent and utilities: Bilt is rent even when the descriptor runs the
	// words together (BILTRENT), and specific utilities leaf as housing
	// bills before the generic utility wording below.
	if containsAny(text, "BILT", "APARTMENT") || containsNeedle(text, " RENT ") {
		return types.CategoryRentAndUtilitiesHousingBills, true
	}
	if containsAny(text, "ELECTRIC") {
		return types.CategoryRentAndUtilitiesHousingBills, true
	}
	if containsAny(text, "INTERNET", "COMCAST", "XFINITY", "CABLE") {
		return types.CategoryRentAndUtilitiesHousingBills, true
	}
	if containsAny(text, "VERIZON", "AT&T", "T-MOBILE", "TELEPHONE") {
		return types.CategoryRentAndUtilitiesPhone, true
	}
	if containsAny(text, "WATER BILL") || containsNeedle(text, " WATER ") {
		return types.CategoryRentAndUtilitiesHousingBills, true
	}
	if containsAny(text, "UTILITIES", "UTILITY", "SEATTLEUTILTIES") {
		return types.CategoryRentAndUtilitiesHousingBills, true
	}
	if containsAny(text, "NETFLIX", "SPOTIFY", "HULU", "DISNEY+", "DISNEY PLUS", "PRIME VIDEO", "ROKU") {
		return types.CategoryEntertainmentStreaming, true
	}
	if containsAny(text, "TICKETMASTER", "SHOWBOX", "HOLLYWOOD BOWL", "CLIMATE PLEDGE", "CHASE FIELD", "ARENA") {
		return types.CategoryEntertainmentMoviesAndEvents, true
	}
	if containsAny(text, "AMC", "REGAL", "CINEMA", "THEATER", "THEATRE", "REG MERIDIAN") {
		return types.CategoryEntertainmentMoviesAndEvents, true
	}
	if containsAny(text, "STEAMGAMES", "PLAYSTATION", "XBOX") || containsNeedle(text, " STEAM ") {
		return types.CategoryEntertainmentGamesAndHobbies, true
	}
	if containsAny(text, "HOBBY") {
		return types.CategoryEntertainmentGamesAndHobbies, true
	}
	if containsAny(text, "PHARMACY", "WALGREENS", "CVS") {
		return types.CategoryMedicalPharmacy, true
	}
	if containsAny(text, "DENTAL", "VISION", "UNIONDENT", "OPTOMETR") {
		return types.CategoryMedicalCare, true
	}
	if containsAny(text, "CLINIC", "HOSPITAL", "DOCTOR", "MEDICAL") {
		return types.CategoryMedicalCare, true
	}
	if containsAny(text, "GYM", "FITNESS") {
		return types.CategoryPersonalCareGymsAndFitness, true
	}
	if containsAny(text, "SALON", "BARBER", "ULTA", "SALLY BEAUTY") || containsNeedle(text, " SPA ") {
		return types.CategoryPersonalCareHairAndBeauty, true
	}
	if containsAny(text, "HOME DEPOT", "LOWES", "IKEA", "HARDWARE", "FURNITURE") {
		return types.CategoryHomeImprovement, true
	}
	// Tax preparation is a professional service, never a tax payment.
	if containsAny(text, "TAX PREP") {
		return types.CategoryGeneralServicesOtherServices, true
	}
	if containsAny(text, " IRS ", " TAXES ", " TAX PAYMENT ", " TAX PAYMENTS ") {
		return types.CategoryGovernmentAndNonProfitTaxesAndGovernmentFees, true
	}
	if containsAny(text, "CHARITY", "DONATION", "NONPROFIT", "NON-PROFIT") {
		return types.CategoryGovernmentAndNonProfitDonations, true
	}
	if containsAny(text, "DMV") || containsNeedle(text, " DOL ") {
		return types.CategoryGovernmentAndNonProfitTaxesAndGovernmentFees, true
	}
	if containsAny(text, "INSURANCE", "PROG DIRECT") || containsNeedle(text, " INS ") {
		return types.CategoryGeneralServicesInsurance, true
	}
	// Amazon Web Services is software before the bare AMAZON cases below.
	if containsAny(text, "AMAZON WEB SERVICES", "OPENAI", "OPENCODE", "ANTHROPIC", "SOFTWARE", "SUBSCR") || containsNeedle(text, " AWS ") || containsNeedle(text, " VPN ") {
		return types.CategoryGeneralServicesSoftwareAndSubscriptions, true
	}
	if containsAny(text, "ROVER", "URBAN ANIMAL") {
		return types.CategoryGeneralServicesPets, true
	}
	if containsAny(text, "USPS", "FEDEX") || containsNeedle(text, " UPS ") {
		return types.CategoryGeneralServicesOtherServices, true
	}
	if containsAny(text, "BROOKTREE", "BELLOWS", "FILM LAB", "ACCOUNTING", "LAWYER") {
		return types.CategoryGeneralServicesOtherServices, true
	}
	if containsAny(text, "BEST BUY", "GLAZER") {
		return types.CategoryGeneralMerchandiseElectronics, true
	}
	if containsAny(text, "CLOTHING", "UNIQLO", "TJMAXX", "TJ MAXX", "AMERICAN EAGLE") {
		return types.CategoryGeneralMerchandiseClothingAndAccessories, true
	}
	if containsAny(text, "BOOKSTORE", "ELLIOTT BAY", "BOOK COMPANY") {
		return types.CategoryGeneralMerchandiseGeneralShopping, true
	}
	if containsAny(text, "PETCO", "PETSMART", "PET SUPPLIES") {
		return types.CategoryGeneralServicesPets, true
	}
	if containsAny(text, "GIFT SHOP", "FLORIST") {
		return types.CategoryGeneralMerchandiseGifts, true
	}
	if containsAny(text, "HOUSEHOLD SUPPLIES") {
		return types.CategoryGeneralMerchandiseGeneralShopping, true
	}
	// Mixed retail resolves to general shopping, after the AWS and deposit
	// carve-outs above.
	if containsAny(text, "AMAZON MKTPL", "AMAZON.COM", "TARGET", "WALMART", "WM SUPERCENTER", "EBAY", "ETSY", "POP MART") {
		return types.CategoryGeneralMerchandiseGeneralShopping, true
	}
	// Group hints: a group rule applies but no leaf rule does, so the
	// inferred assignment stays a provisional group hint.
	if containsAny(text, "AMAZON", "ACADEMY", "GOODWILL") {
		return types.CategoryGeneralMerchandise, true
	}
	if strings.Contains(text, "TRAVEL") {
		return types.CategoryTravel, true
	}
	if containsAny(text, "FOOD", "CAFE", "PLAID PANTRY") {
		return types.CategoryFoodAndDrink, true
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
