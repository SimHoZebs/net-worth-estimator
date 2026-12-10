package types

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"strings"
)

// Transaction categories mirror the Plaid personal finance primary taxonomy.
// The 16 primary keys are groups: display sections and the learner's internal
// hierarchy. Specific leaves prefixed by their group are the assignable
// categories, together with the leafless groups INCOME, LOAN_PAYMENTS,
// HOME_IMPROVEMENT, and TRAVEL. The set lives in code: there is no category
// taxonomy table. Bank values are hints, and only assignable keys are stored for user
// and bank assignments; an inferred assignment may additionally hold a group
// key as a provisional hint.
const (
	CategoryIncome                 = "INCOME"
	CategoryTransferIn             = "TRANSFER_IN"
	CategoryTransferOut            = "TRANSFER_OUT"
	CategoryLoanPayments           = "LOAN_PAYMENTS"
	CategoryBankFees               = "BANK_FEES"
	CategoryEntertainment          = "ENTERTAINMENT"
	CategoryFoodAndDrink           = "FOOD_AND_DRINK"
	CategoryGeneralMerchandise     = "GENERAL_MERCHANDISE"
	CategoryHomeImprovement        = "HOME_IMPROVEMENT"
	CategoryMedical                = "MEDICAL"
	CategoryPersonalCare           = "PERSONAL_CARE"
	CategoryGeneralServices        = "GENERAL_SERVICES"
	CategoryGovernmentAndNonProfit = "GOVERNMENT_AND_NON_PROFIT"
	CategoryTransportation         = "TRANSPORTATION"
	CategoryTravel                 = "TRAVEL"
	CategoryRentAndUtilities       = "RENT_AND_UTILITIES"
)

// Leaf category keys, prefixed by their group.
const (
	CategoryFoodAndDrinkGroceries                        = "FOOD_AND_DRINK_GROCERIES"
	CategoryFoodAndDrinkDiningOut                        = "FOOD_AND_DRINK_DINING_OUT"
	CategoryFoodAndDrinkCoffee                           = "FOOD_AND_DRINK_COFFEE"
	CategoryFoodAndDrinkDelivery                         = "FOOD_AND_DRINK_DELIVERY"
	CategoryTransportationPublicTransit                  = "TRANSPORTATION_PUBLIC_TRANSIT"
	CategoryTransportationGas                            = "TRANSPORTATION_GAS"
	CategoryTransportationParkingAndTolls                = "TRANSPORTATION_PARKING_AND_TOLLS"
	CategoryTransportationTaxisAndRideShares             = "TRANSPORTATION_TAXIS_AND_RIDE_SHARES"
	CategoryTransportationBikesAndScooters               = "TRANSPORTATION_BIKES_AND_SCOOTERS"
	CategoryTransportationCarUpkeep                      = "TRANSPORTATION_CAR_UPKEEP"
	CategoryRentAndUtilitiesHousingBills                 = "RENT_AND_UTILITIES_HOUSING_BILLS"
	CategoryRentAndUtilitiesPhone                        = "RENT_AND_UTILITIES_PHONE"
	CategoryGeneralMerchandiseClothingAndAccessories     = "GENERAL_MERCHANDISE_CLOTHING_AND_ACCESSORIES"
	CategoryGeneralMerchandiseElectronics                = "GENERAL_MERCHANDISE_ELECTRONICS"
	CategoryGeneralMerchandiseGifts                      = "GENERAL_MERCHANDISE_GIFTS"
	CategoryGeneralMerchandiseGeneralShopping            = "GENERAL_MERCHANDISE_GENERAL_SHOPPING"
	CategoryGeneralServicesInsurance                     = "GENERAL_SERVICES_INSURANCE"
	CategoryGeneralServicesSoftwareAndSubscriptions      = "GENERAL_SERVICES_SOFTWARE_AND_SUBSCRIPTIONS"
	CategoryGeneralServicesPets                          = "GENERAL_SERVICES_PETS"
	CategoryGeneralServicesOtherServices                 = "GENERAL_SERVICES_OTHER_SERVICES"
	CategoryEntertainmentStreaming                       = "ENTERTAINMENT_STREAMING"
	CategoryEntertainmentMoviesAndEvents                 = "ENTERTAINMENT_MOVIES_AND_EVENTS"
	CategoryEntertainmentGamesAndHobbies                 = "ENTERTAINMENT_GAMES_AND_HOBBIES"
	CategoryMedicalPharmacy                              = "MEDICAL_PHARMACY"
	CategoryMedicalCare                                  = "MEDICAL_CARE"
	CategoryPersonalCareGymsAndFitness                   = "PERSONAL_CARE_GYMS_AND_FITNESS"
	CategoryPersonalCareHairAndBeauty                    = "PERSONAL_CARE_HAIR_AND_BEAUTY"
	CategoryBankFeesInterestCharged                      = "BANK_FEES_INTEREST_CHARGED"
	CategoryBankFeesCharges                              = "BANK_FEES_CHARGES"
	CategoryGovernmentAndNonProfitTaxesAndGovernmentFees = "GOVERNMENT_AND_NON_PROFIT_TAXES_AND_GOVERNMENT_FEES"
	CategoryGovernmentAndNonProfitDonations              = "GOVERNMENT_AND_NON_PROFIT_DONATIONS"
	CategoryTransferOutAccountTransfer                   = "TRANSFER_OUT_ACCOUNT_TRANSFER"
	CategoryTransferOutPaymentsToPeople                  = "TRANSFER_OUT_PAYMENTS_TO_PEOPLE"
	CategoryTransferInAccountTransfer                    = "TRANSFER_IN_ACCOUNT_TRANSFER"
	CategoryTransferInFromPeople                         = "TRANSFER_IN_FROM_PEOPLE"
)

// CategorySource names where the current assignment came from. User always
// wins; a bank value replaces an inferred one but never a user assignment.
const (
	CategorySourceBank     = "bank"
	CategorySourceInferred = "inferred"
	CategorySourceUser     = "user"
)

// CategoryKeys is the 16 groups in display and tie-break order.
var CategoryKeys = []string{
	CategoryIncome,
	CategoryTransferIn,
	CategoryTransferOut,
	CategoryLoanPayments,
	CategoryBankFees,
	CategoryEntertainment,
	CategoryFoodAndDrink,
	CategoryGeneralMerchandise,
	CategoryHomeImprovement,
	CategoryMedical,
	CategoryPersonalCare,
	CategoryGeneralServices,
	CategoryGovernmentAndNonProfit,
	CategoryTransportation,
	CategoryTravel,
	CategoryRentAndUtilities,
}

// CategoryLeaves maps each leaf key to its group.
var CategoryLeaves = map[string]string{
	CategoryFoodAndDrinkGroceries:                        CategoryFoodAndDrink,
	CategoryFoodAndDrinkDiningOut:                        CategoryFoodAndDrink,
	CategoryFoodAndDrinkCoffee:                           CategoryFoodAndDrink,
	CategoryFoodAndDrinkDelivery:                         CategoryFoodAndDrink,
	CategoryTransportationPublicTransit:                  CategoryTransportation,
	CategoryTransportationGas:                            CategoryTransportation,
	CategoryTransportationParkingAndTolls:                CategoryTransportation,
	CategoryTransportationTaxisAndRideShares:             CategoryTransportation,
	CategoryTransportationBikesAndScooters:               CategoryTransportation,
	CategoryTransportationCarUpkeep:                      CategoryTransportation,
	CategoryRentAndUtilitiesHousingBills:                 CategoryRentAndUtilities,
	CategoryRentAndUtilitiesPhone:                        CategoryRentAndUtilities,
	CategoryGeneralMerchandiseClothingAndAccessories:     CategoryGeneralMerchandise,
	CategoryGeneralMerchandiseElectronics:                CategoryGeneralMerchandise,
	CategoryGeneralMerchandiseGifts:                      CategoryGeneralMerchandise,
	CategoryGeneralMerchandiseGeneralShopping:            CategoryGeneralMerchandise,
	CategoryGeneralServicesInsurance:                     CategoryGeneralServices,
	CategoryGeneralServicesSoftwareAndSubscriptions:      CategoryGeneralServices,
	CategoryGeneralServicesPets:                          CategoryGeneralServices,
	CategoryGeneralServicesOtherServices:                 CategoryGeneralServices,
	CategoryEntertainmentStreaming:                       CategoryEntertainment,
	CategoryEntertainmentMoviesAndEvents:                 CategoryEntertainment,
	CategoryEntertainmentGamesAndHobbies:                 CategoryEntertainment,
	CategoryMedicalPharmacy:                              CategoryMedical,
	CategoryMedicalCare:                                  CategoryMedical,
	CategoryPersonalCareGymsAndFitness:                   CategoryPersonalCare,
	CategoryPersonalCareHairAndBeauty:                    CategoryPersonalCare,
	CategoryBankFeesInterestCharged:                      CategoryBankFees,
	CategoryBankFeesCharges:                              CategoryBankFees,
	CategoryGovernmentAndNonProfitTaxesAndGovernmentFees: CategoryGovernmentAndNonProfit,
	CategoryGovernmentAndNonProfitDonations:              CategoryGovernmentAndNonProfit,
	CategoryTransferOutAccountTransfer:                   CategoryTransferOut,
	CategoryTransferOutPaymentsToPeople:                  CategoryTransferOut,
	CategoryTransferInAccountTransfer:                    CategoryTransferIn,
	CategoryTransferInFromPeople:                         CategoryTransferIn,
}

// CategoryAssignableKeys is every key a user or bank assignment may hold: the
// leaves plus the leafless groups INCOME, LOAN_PAYMENTS, HOME_IMPROVEMENT, and
// TRAVEL, in group display order.
var CategoryAssignableKeys = []string{
	CategoryIncome,
	CategoryTransferInAccountTransfer,
	CategoryTransferInFromPeople,
	CategoryTransferOutAccountTransfer,
	CategoryTransferOutPaymentsToPeople,
	CategoryLoanPayments,
	CategoryBankFeesInterestCharged,
	CategoryBankFeesCharges,
	CategoryEntertainmentStreaming,
	CategoryEntertainmentMoviesAndEvents,
	CategoryEntertainmentGamesAndHobbies,
	CategoryFoodAndDrinkGroceries,
	CategoryFoodAndDrinkDiningOut,
	CategoryFoodAndDrinkCoffee,
	CategoryFoodAndDrinkDelivery,
	CategoryGeneralMerchandiseClothingAndAccessories,
	CategoryGeneralMerchandiseElectronics,
	CategoryGeneralMerchandiseGifts,
	CategoryGeneralMerchandiseGeneralShopping,
	CategoryHomeImprovement,
	CategoryMedicalPharmacy,
	CategoryMedicalCare,
	CategoryPersonalCareGymsAndFitness,
	CategoryPersonalCareHairAndBeauty,
	CategoryGeneralServicesInsurance,
	CategoryGeneralServicesSoftwareAndSubscriptions,
	CategoryGeneralServicesPets,
	CategoryGeneralServicesOtherServices,
	CategoryGovernmentAndNonProfitTaxesAndGovernmentFees,
	CategoryGovernmentAndNonProfitDonations,
	CategoryTransportationPublicTransit,
	CategoryTransportationGas,
	CategoryTransportationParkingAndTolls,
	CategoryTransportationTaxisAndRideShares,
	CategoryTransportationBikesAndScooters,
	CategoryTransportationCarUpkeep,
	CategoryTravel,
	CategoryRentAndUtilitiesHousingBills,
	CategoryRentAndUtilitiesPhone,
}

// AllCategoryKeys is every supported key: the 16 groups, then the leaves.
var AllCategoryKeys = func() []string {
	keys := append([]string(nil), CategoryKeys...)
	for _, key := range CategoryAssignableKeys {
		if _, leaf := CategoryLeaves[key]; leaf {
			keys = append(keys, key)
		}
	}
	return keys
}()

var categoryKeySet = func() map[string]bool {
	keys := make(map[string]bool, len(AllCategoryKeys))
	for _, key := range AllCategoryKeys {
		keys[key] = true
	}
	return keys
}()

var assignableCategorySet = func() map[string]bool {
	keys := make(map[string]bool, len(CategoryAssignableKeys))
	for _, key := range CategoryAssignableKeys {
		keys[key] = true
	}
	return keys
}()

// bankCategoryAliases maps common provider spellings onto assignable keys.
// These are hints, not a second taxonomy: an unknown value falls through to
// the classifier instead of being stored verbatim. Aliases that named only a
// group with no unambiguous leaf (FOOD, TRANSPORT, UTILITIES, BILLS,
// SUBSCRIPTION) are dropped rather than resolved to a cross-group guess.
var bankCategoryAliases = map[string]string{
	"GROCERY":    CategoryFoodAndDrinkGroceries,
	"GROCERIES":  CategoryFoodAndDrinkGroceries,
	"DINING":     CategoryFoodAndDrinkDiningOut,
	"RESTAURANT": CategoryFoodAndDrinkDiningOut,
	"SHOPPING":   CategoryGeneralMerchandiseGeneralShopping,
	"HEALTHCARE": CategoryMedicalCare,
	"FEE":        CategoryBankFeesCharges,
	"FEES":       CategoryBankFeesCharges,
	"LOAN":       CategoryLoanPayments,
	"RENT":       CategoryRentAndUtilitiesHousingBills,
	"SALARY":     CategoryIncome,
	"PAYROLL":    CategoryIncome,
	"DIVIDEND":   CategoryIncome,
	"DIVIDENDS":  CategoryIncome,
	"INTEREST":   CategoryIncome,
}

// ValidCategory reports whether value names any supported category key: a
// group or a leaf. Inferred assignments may hold either.
func ValidCategory(value string) bool {
	return categoryKeySet[strings.TrimSpace(value)]
}

// AssignableCategory reports whether value may be stored for a user or bank
// assignment: a leaf, or a leafless group (INCOME, LOAN_PAYMENTS,
// HOME_IMPROVEMENT, TRAVEL). A group with leaves is not assignable.
func AssignableCategory(value string) bool {
	return assignableCategorySet[strings.TrimSpace(value)]
}

// CategoryGroup returns the group for a leaf, or the key itself for a group
// or any other value.
func CategoryGroup(key string) string {
	key = strings.TrimSpace(key)
	if group, leaf := CategoryLeaves[key]; leaf {
		return group
	}
	return key
}

// CategoryDirectionAllowed reports whether a category may appear on a
// transaction in the given direction ("in" or "out"). BANK_FEES and
// BANK_FEES_* are money-out only; every other category is unrestricted.
func CategoryDirectionAllowed(category, direction string) bool {
	if direction != "in" {
		return true
	}
	category = strings.TrimSpace(category)
	if category == CategoryBankFees || strings.HasPrefix(category, CategoryBankFees+"_") {
		return false
	}
	return true
}

// BankCategory maps one provider category onto the assignable set. It trims
// and canonicalizes case, accepts an exact assignable key, then a detailed
// value whose leaf (or leafless group) prefix is assignable, then common
// aliases. A value that resolves only to a group with leaves is not
// assignable and falls through to the classifier, as do unknown values.
func BankCategory(value string) (string, bool) {
	normalized := normalizeCategoryToken(value)
	if normalized == "" {
		return "", false
	}
	if assignableCategorySet[normalized] {
		return normalized, true
	}
	// Detailed values keep a supported key as a prefix segment. The key
	// itself may contain underscores, so match full keys rather than
	// splitting on the first underscore. A leaf prefix resolves to the leaf;
	// a group prefix resolves only when the group itself is assignable.
	for _, key := range CategoryAssignableKeys {
		if strings.HasPrefix(normalized, key+"_") {
			return key, true
		}
	}
	if categoryKeySet[normalized] {
		// A bare group with leaves, or a detailed value under one: not
		// assignable, so the classifier decides instead.
		return "", false
	}
	for _, key := range CategoryKeys {
		if strings.HasPrefix(normalized, key+"_") {
			return "", false
		}
	}
	if alias, ok := bankCategoryAliases[normalized]; ok {
		return alias, true
	}
	return "", false
}

func normalizeCategoryToken(value string) string {
	value = strings.TrimSpace(strings.ToUpper(value))
	value = strings.ReplaceAll(value, "-", "_")
	value = strings.ReplaceAll(value, " ", "_")
	return value
}

// TransactionCategory is the current category assignment for one transaction. Source
// names the producer kind; Producer names the exact bank or classifier that
// supplied it.
type TransactionCategory struct {
	TransactionID string `json:"transactionId"`
	Category      string `json:"category"`
	Source        string `json:"source"`
	Producer      string `json:"producer,omitempty"`
}

// TransactionCategoryCandidate is one uncategorized bank transaction offered to the
// classifier. Facts stay raw evidence and never leave the server scope.
type TransactionCategoryCandidate struct {
	TransactionID string
	Name          string
	Direction     string
	Facts         *TransactionFacts
	PostedTime    int64
	Attempts      int
	EvidenceHash  string
}

// Transaction category evaluation outcomes are explicit for every candidate.
const (
	TransactionCategoryOutcomeAssigned  = "assigned"
	TransactionCategoryOutcomeEvaluated = "evaluated"
	TransactionCategoryOutcomeDeferred  = "deferred"
)

// TransactionCategoryProblemProvider is the sanitized code retained for a
// transient classifier provider failure. Provider errors and evidence never
// enter the evaluation row.
const TransactionCategoryProblemProvider = "provider_error"

// TransactionCategoryCursor is one durable keyset position per user.
type TransactionCategoryCursor struct {
	PostedTime    int64
	TransactionID string
}

// TransactionCategoryEvaluation is one classifier outcome ready for atomic
// publication. The store revalidates EvidenceHash against current bank evidence
// before writing either the evaluation or an inferred category.
type TransactionCategoryEvaluation struct {
	TransactionID string
	EvidenceHash  string
	Outcome       string
	Category      string
	Producer      string
	ProblemCode   string
}

// TransactionCategoryBatch publishes one examined scan batch and its cursor in
// the same transaction. ClassifierVersion records the composition for every
// outcome without making version changes requeue terminal evaluations.
type TransactionCategoryBatch struct {
	ClassifierVersion string
	Evaluations       []TransactionCategoryEvaluation
	Cursor            TransactionCategoryCursor
}

// CategoryEvidenceHash fingerprints the exact classifier evidence. Length
// framing keeps field boundaries unambiguous, and factsJSON is hashed verbatim
// so any source-facts change invalidates the evaluation.
func CategoryEvidenceHash(name, direction, factsJSON string) string {
	hash := sha256.New()
	_, _ = hash.Write([]byte("nwe-category-evidence-v1\x00"))
	for _, part := range []string{name, direction, factsJSON} {
		var size [8]byte
		binary.BigEndian.PutUint64(size[:], uint64(len(part)))
		_, _ = hash.Write(size[:])
		_, _ = hash.Write([]byte(part))
	}
	return hex.EncodeToString(hash.Sum(nil))
}

// CategoryFeedbackAction names the user intent behind one journal row.
const (
	// CategoryFeedbackAssign records a user assignment to the named category.
	CategoryFeedbackAssign = "assign"
	// CategoryFeedbackClear records a user clear; Category names the removed key.
	CategoryFeedbackClear = "clear"
)

// CategoryFeedback is one immutable row of the append-only category journal.
// Every user assign and clear appends exactly one row in the same
// transaction as the sidecar write. Action is assign or clear; Category is
// the assigned key for assigns and the removed key for clears (nil when a
// clear removed nothing). Name, Direction, and Facts snapshot the bank row
// at review time so training rebuilds the exact serving request later.
// CreatedAt is unix seconds. ID is the zero-padded sequence: fixed width
// so lexicographic order matches sequence order.
type CategoryFeedback struct {
	Seq           int64             `json:"seq"`
	ID            string            `json:"id"`
	TransactionID string            `json:"transactionId"`
	Action        string            `json:"action"`
	Category      *string           `json:"category,omitempty"`
	Name          string            `json:"name"`
	Direction     string            `json:"direction"`
	Facts         *TransactionFacts `json:"facts,omitempty"`
	CreatedAt     int64             `json:"createdAt"`
}
