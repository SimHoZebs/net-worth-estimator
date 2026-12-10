package categorization

import (
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

// CategoryQuestion describes the domain hypothesis for one category key. The
// signal IDs name descriptor evidence observed on the transaction itself, plus
// the bank-category hint when the provider sent a raw category. No kind
// suggests without a signal: an uncategorized transaction stays valid.
//
// A group kind lists its group signal plus every leaf signal of its leaves
// as support, so the group is emitted as fallback for any leaf the signals
// support. A leaf kind lists only its own leaf signal, so it is emitted
// only when its signals support it. Leafless assignable groups (INCOME,
// LOAN_PAYMENTS, HOME_IMPROVEMENT, TRAVEL) stay single kinds. Direction
// gates mirror the keyword direction rules: BANK_FEES and its leaves are
// outflow-only, TRANSFER_IN kinds inflow-only, TRANSFER_OUT kinds
// outflow-only, and INCOME inflow-only.
func CategoryQuestion(key string) (support, candidate, exclude []string, inflowOnly, outflowOnly bool) {
	switch key {
	case types.CategoryIncome:
		return []string{"payroll-descriptor"}, []string{"bank-category-hint"}, []string{"transfer-descriptor"}, true, false
	case types.CategoryTransferIn:
		return []string{"transfer-descriptor", "account-transfer-descriptor", "people-transfer-descriptor"}, nil, nil, true, false
	case types.CategoryTransferOut:
		return []string{"transfer-descriptor", "account-transfer-descriptor", "people-transfer-descriptor"}, nil, nil, false, true
	case types.CategoryLoanPayments:
		return []string{"loan-descriptor"}, nil, nil, false, false
	case types.CategoryBankFees:
		return []string{"fee-descriptor", "interest-charged-descriptor", "charges-descriptor"}, nil, nil, false, true
	case types.CategoryEntertainment:
		return []string{"entertainment-descriptor", "streaming-descriptor", "movies-descriptor", "games-descriptor"}, nil, nil, false, false
	case types.CategoryFoodAndDrink:
		return []string{"food-descriptor", "groceries-descriptor", "dining-descriptor", "coffee-descriptor", "delivery-descriptor"}, nil, nil, false, false
	case types.CategoryGeneralMerchandise:
		return []string{"merchandise-descriptor", "general-shopping-descriptor", "clothing-descriptor", "electronics-descriptor", "gifts-descriptor"}, nil, nil, false, false
	case types.CategoryHomeImprovement:
		return []string{"home-improvement-descriptor"}, nil, nil, false, false
	case types.CategoryMedical:
		return []string{"medical-descriptor", "pharmacy-descriptor", "care-descriptor"}, nil, nil, false, false
	case types.CategoryPersonalCare:
		return []string{"personal-care-descriptor", "gyms-descriptor", "hair-descriptor"}, nil, nil, false, false
	case types.CategoryGeneralServices:
		return []string{"services-descriptor", "insurance-descriptor", "software-descriptor", "pets-descriptor", "other-services-descriptor"}, []string{"bank-category-hint"}, nil, false, false
	case types.CategoryGovernmentAndNonProfit:
		return []string{"government-descriptor", "taxes-descriptor", "donations-descriptor"}, nil, nil, false, false
	case types.CategoryTransportation:
		return []string{"transport-descriptor", "gas-descriptor", "rideshare-descriptor", "transit-descriptor", "parking-descriptor", "bikes-descriptor", "car-upkeep-descriptor"}, nil, nil, false, false
	case types.CategoryTravel:
		return []string{"travel-descriptor"}, nil, nil, false, false
	case types.CategoryRentAndUtilities:
		return []string{"rent-descriptor", "utility-descriptor", "housing-descriptor", "phone-descriptor"}, []string{"bank-category-hint"}, nil, false, false

	// Leaves: support is the leaf's own descriptor signal only.
	case types.CategoryFoodAndDrinkGroceries:
		return []string{"groceries-descriptor"}, nil, nil, false, false
	case types.CategoryFoodAndDrinkDiningOut:
		return []string{"dining-descriptor"}, nil, nil, false, false
	case types.CategoryFoodAndDrinkCoffee:
		return []string{"coffee-descriptor"}, nil, nil, false, false
	case types.CategoryFoodAndDrinkDelivery:
		return []string{"delivery-descriptor"}, nil, nil, false, false
	case types.CategoryTransportationPublicTransit:
		return []string{"transit-descriptor"}, nil, nil, false, false
	case types.CategoryTransportationGas:
		return []string{"gas-descriptor"}, nil, nil, false, false
	case types.CategoryTransportationParkingAndTolls:
		return []string{"parking-descriptor"}, nil, nil, false, false
	case types.CategoryTransportationTaxisAndRideShares:
		return []string{"rideshare-descriptor"}, nil, nil, false, false
	case types.CategoryTransportationBikesAndScooters:
		return []string{"bikes-descriptor"}, nil, nil, false, false
	case types.CategoryTransportationCarUpkeep:
		return []string{"car-upkeep-descriptor"}, nil, nil, false, false
	case types.CategoryRentAndUtilitiesHousingBills:
		return []string{"housing-descriptor"}, nil, nil, false, false
	case types.CategoryRentAndUtilitiesPhone:
		return []string{"phone-descriptor"}, nil, nil, false, false
	case types.CategoryGeneralMerchandiseClothingAndAccessories:
		return []string{"clothing-descriptor"}, nil, nil, false, false
	case types.CategoryGeneralMerchandiseElectronics:
		return []string{"electronics-descriptor"}, nil, nil, false, false
	case types.CategoryGeneralMerchandiseGifts:
		return []string{"gifts-descriptor"}, nil, nil, false, false
	case types.CategoryGeneralMerchandiseGeneralShopping:
		return []string{"general-shopping-descriptor"}, nil, nil, false, false
	case types.CategoryGeneralServicesInsurance:
		return []string{"insurance-descriptor"}, nil, nil, false, false
	case types.CategoryGeneralServicesSoftwareAndSubscriptions:
		return []string{"software-descriptor"}, nil, nil, false, false
	case types.CategoryGeneralServicesPets:
		return []string{"pets-descriptor"}, nil, nil, false, false
	case types.CategoryGeneralServicesOtherServices:
		return []string{"other-services-descriptor"}, nil, nil, false, false
	case types.CategoryEntertainmentStreaming:
		return []string{"streaming-descriptor"}, nil, nil, false, false
	case types.CategoryEntertainmentMoviesAndEvents:
		return []string{"movies-descriptor"}, nil, nil, false, false
	case types.CategoryEntertainmentGamesAndHobbies:
		return []string{"games-descriptor"}, nil, nil, false, false
	case types.CategoryMedicalPharmacy:
		return []string{"pharmacy-descriptor"}, nil, nil, false, false
	case types.CategoryMedicalCare:
		return []string{"care-descriptor"}, nil, nil, false, false
	case types.CategoryPersonalCareGymsAndFitness:
		return []string{"gyms-descriptor"}, nil, nil, false, false
	case types.CategoryPersonalCareHairAndBeauty:
		return []string{"hair-descriptor"}, nil, nil, false, false
	case types.CategoryBankFeesInterestCharged:
		return []string{"interest-charged-descriptor"}, nil, nil, false, true
	case types.CategoryBankFeesCharges:
		return []string{"charges-descriptor"}, nil, nil, false, true
	case types.CategoryGovernmentAndNonProfitTaxesAndGovernmentFees:
		return []string{"taxes-descriptor"}, nil, nil, false, false
	case types.CategoryGovernmentAndNonProfitDonations:
		return []string{"donations-descriptor"}, nil, nil, false, false
	case types.CategoryTransferOutAccountTransfer:
		return []string{"account-transfer-descriptor"}, nil, nil, false, true
	case types.CategoryTransferOutPaymentsToPeople:
		return []string{"people-transfer-descriptor"}, nil, nil, false, true
	case types.CategoryTransferInAccountTransfer:
		return []string{"account-transfer-descriptor"}, nil, nil, true, false
	case types.CategoryTransferInFromPeople:
		return []string{"people-transfer-descriptor"}, nil, nil, true, false
	default:
		return nil, nil, nil, false, false
	}
}
