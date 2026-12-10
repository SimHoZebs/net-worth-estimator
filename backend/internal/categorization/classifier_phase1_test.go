package categorization

import (
	"context"
	"fmt"
	"testing"

	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

// TestKeywordClassifierPhase1ProductionDescriptors runs the keyword
// classifier over production-style descriptors (gap report section 4 and
// section 3 merchants) and asserts the intended leaf, group hint, or miss
// for each. Synthetic names are used for people transfers. An empty want
// means a terminal evaluated miss.
func TestKeywordClassifierPhase1ProductionDescriptors(t *testing.T) {
	cases := []struct {
		name string
		dir  string
		want string
	}{
		{"WHOLE FOODS MARKET", "out", types.CategoryFoodAndDrinkGroceries},
		{"WHOLEFDS MKT 10245", "out", types.CategoryFoodAndDrinkGroceries},
		{"TRADER JOES #123", "out", types.CategoryFoodAndDrinkGroceries},
		{"SAFEWAY #0424", "out", types.CategoryFoodAndDrinkGroceries},
		{"H MART", "out", types.CategoryFoodAndDrinkGroceries},
		{"PUBLIX #1234", "out", types.CategoryFoodAndDrinkGroceries},
		{"QFC #5881", "out", types.CategoryFoodAndDrinkGroceries},
		{"COSTCO WHSE", "out", types.CategoryFoodAndDrinkGroceries},
		{"COSTCO BY INSTACART", "out", types.CategoryFoodAndDrinkGroceries},
		{"STARBUCKS 800-782-7282", "out", types.CategoryFoodAndDrinkCoffee},
		{"SQ *TOASTED BAGELS & COFF", "out", types.CategoryFoodAndDrinkCoffee},
		{"TST* 5 SPOT CAFE", "out", types.CategoryFoodAndDrinkCoffee},
		{"TST*CAFE HAGEN", "out", types.CategoryFoodAndDrinkCoffee},
		{"TST*HOT CAKES", "out", types.CategoryFoodAndDrinkCoffee},
		{"SQ *ORANGE GOOSE COFFEE", "out", types.CategoryFoodAndDrinkCoffee},
		{"SQ *MIERO COFFEE BAR", "out", types.CategoryFoodAndDrinkCoffee},
		{"SQ *CAFFE DI RIVERWALK", "out", types.CategoryFoodAndDrinkCoffee},
		{"TOUS LES JOURS S-TERRY", "out", types.CategoryFoodAndDrinkCoffee},
		{"DD *DOORDASH MCDONALDS", "out", types.CategoryFoodAndDrinkDelivery},
		{"UBER EATS", "out", types.CategoryFoodAndDrinkDelivery},
		{"MCDONALD'S", "out", types.CategoryFoodAndDrinkDiningOut},
		{"KFC 1234", "out", types.CategoryFoodAndDrinkDiningOut},
		{"DAVE'S HOT CHICKEN", "out", types.CategoryFoodAndDrinkDiningOut},
		{"SQ *SHAKE SHACK", "out", types.CategoryFoodAndDrinkDiningOut},
		{"SHAKE SHACK - 1213A", "out", types.CategoryFoodAndDrinkDiningOut},
		{"CHIPOTLE MEXICAN GRILL", "out", types.CategoryFoodAndDrinkDiningOut},
		{"TST*DIN TAI FUNG", "out", types.CategoryFoodAndDrinkDiningOut},
		{"TST* EXPLORUS - OLYMPIC N", "out", types.CategoryTravel},
		{"SQ *IMPECKABLE CHICKEN", "out", types.CategoryFoodAndDrinkDiningOut},
		{"PAGLIACCI PIZZA", "out", types.CategoryFoodAndDrinkDiningOut},
		{"YARD HOUSE 1234", "out", types.CategoryFoodAndDrinkDiningOut},
		{"OLIVE GARDEN 1234", "out", types.CategoryFoodAndDrinkDiningOut},
		{"SQ *TACOS CHUKIS", "out", types.CategoryFoodAndDrinkDiningOut},
		{"TRULE YOURS CAFE", "out", types.CategoryFoodAndDrinkDiningOut},
		{"REINVENT-CAFE", "out", types.CategoryFoodAndDrinkDiningOut},
		{"AUNTIE ANNE'S", "out", types.CategoryFoodAndDrinkDiningOut},
		{"GLACIER PUB", "out", types.CategoryFoodAndDrinkDiningOut},
		{"CHEESECAKE BELLEVUE", "out", types.CategoryFoodAndDrinkDiningOut},
		{"OUTBACK 4618", "out", types.CategoryFoodAndDrinkDiningOut},
		{"P.F.CHANG'S 9205 POS", "out", types.CategoryFoodAndDrinkDiningOut},
		{"Tanoor Lebanese Grill", "out", types.CategoryFoodAndDrinkDiningOut},
		{"SEN NOODLE BAR", "out", types.CategoryFoodAndDrinkDiningOut},
		{"RACHA THAI CUISINE", "out", types.CategoryFoodAndDrinkDiningOut},
		{"STACK BURGER 1234", "out", types.CategoryFoodAndDrinkDiningOut},
		// Mixed food-and-fuel and convenience descriptors stay group hints.
		{"LOWER ELWHA FOOD & FUEL", "out", types.CategoryFoodAndDrink},
		{"PLAID PANTRY 1234", "out", types.CategoryFoodAndDrink},
		{"LIME*PASS 3DTM", "out", types.CategoryTransportationBikesAndScooters},
		{"VANMOOF - RYBIT", "out", types.CategoryTransportationBikesAndScooters},
		{"LYFT *STANDARD", "out", types.CategoryTransportationTaxisAndRideShares},
		{"UBER *TRIP", "out", types.CategoryTransportationTaxisAndRideShares},
		{"SHELL OIL 1234", "out", types.CategoryTransportationGas},
		{"AKSHA PETROLEUM", "out", types.CategoryTransportationGas},
		{"MURPHY EXPRESS 8759", "out", types.CategoryTransportationGas},
		{"SAFEWAY FUEL3613", "out", types.CategoryTransportationGas},
		{"MARTA TAP AND GO", "out", types.CategoryTransportationPublicTransit},
		{"VALLEY METRO MOBILE FA", "out", types.CategoryTransportationPublicTransit},
		{"METROPOLIS PARKING", "out", types.CategoryTransportationParkingAndTolls},
		{"WSDOT-GOODTOGO ONLINE", "out", types.CategoryTransportationParkingAndTolls},
		{"GLAZER'S CAMERA", "out", types.CategoryGeneralMerchandiseElectronics},
		{"BEST BUY 1234", "out", types.CategoryGeneralMerchandiseElectronics},
		{"AMAZON MKTPL*AB12C", "out", types.CategoryGeneralMerchandiseGeneralShopping},
		{"AMAZON.COM*AB12C", "out", types.CategoryGeneralMerchandiseGeneralShopping},
		{"TARGET 0001234", "out", types.CategoryGeneralMerchandiseGeneralShopping},
		{"WM SUPERCENTER #1234", "out", types.CategoryGeneralMerchandiseGeneralShopping},
		{"UNIQLO Issaquah", "out", types.CategoryGeneralMerchandiseClothingAndAccessories},
		{"TJMAXX #0737", "out", types.CategoryGeneralMerchandiseClothingAndAccessories},
		{"American Eagle Outfitters", "out", types.CategoryGeneralMerchandiseClothingAndAccessories},
		{"Elliott Bay Book Company", "out", types.CategoryGeneralMerchandiseGeneralShopping},
		{"ACADEMY.COM", "out", types.CategoryGeneralMerchandise},
		{"Amazon web services", "out", types.CategoryGeneralServicesSoftwareAndSubscriptions},
		{"PROG DIRECT INS PREM", "out", types.CategoryGeneralServicesInsurance},
		{"OPENAI *CHATGPT SUBSCR", "out", types.CategoryGeneralServicesSoftwareAndSubscriptions},
		{"OPENCODE", "out", types.CategoryGeneralServicesSoftwareAndSubscriptions},
		{"ANTHROPIC* CLAUDE SUB", "out", types.CategoryGeneralServicesSoftwareAndSubscriptions},
		{"VPN* BXB7BSSEBT", "out", types.CategoryGeneralServicesSoftwareAndSubscriptions},
		{"ROVER.COM* PET SVCS.", "out", types.CategoryGeneralServicesPets},
		{"SQ *URBAN ANIMAL WASHINGT", "out", types.CategoryGeneralServicesPets},
		{"USPS PO 1234", "out", types.CategoryGeneralServicesOtherServices},
		{"BROOKTREE FILM LAB", "out", types.CategoryGeneralServicesOtherServices},
		{"SP BELLOWS FILM LAB", "out", types.CategoryGeneralServicesOtherServices},
		{"Prime Video Channels", "out", types.CategoryEntertainmentStreaming},
		{"The Roku Channel", "out", types.CategoryEntertainmentStreaming},
		{"TM *TICKETMASTER", "out", types.CategoryEntertainmentMoviesAndEvents},
		{"SQ *SHOWBOX SODO", "out", types.CategoryEntertainmentMoviesAndEvents},
		{"HOLLYWOOD BOWL", "out", types.CategoryEntertainmentMoviesAndEvents},
		{"CLIMATE PLEDGE ARENA", "out", types.CategoryEntertainmentMoviesAndEvents},
		{"CHASE FIELD", "out", types.CategoryEntertainmentMoviesAndEvents},
		{"STEAMGAMES.COM", "out", types.CategoryEntertainmentGamesAndHobbies},
		{"AMC Theatres", "out", types.CategoryEntertainmentMoviesAndEvents},
		{"REGAL CINEMAS", "out", types.CategoryEntertainmentMoviesAndEvents},
		{"REG MERIDIAN 16 1931", "out", types.CategoryEntertainmentMoviesAndEvents},
		{"BILT PAYMENT BILTRENT", "out", types.CategoryRentAndUtilitiesHousingBills},
		{"BILT RENT", "out", types.CategoryRentAndUtilitiesHousingBills},
		{"SEATTLEUTILTIES WEB_PAY", "out", types.CategoryRentAndUtilitiesHousingBills},
		{"WALGREENS #1234", "out", types.CategoryMedicalPharmacy},
		{"CVS/PHARMACY #1234", "out", types.CategoryMedicalPharmacy},
		{"ULTA.COM", "out", types.CategoryPersonalCareHairAndBeauty},
		{"SALLY BEAUTY 10245", "out", types.CategoryPersonalCareHairAndBeauty},
		{"ANNUAL MEMBERSHIP FEE", "out", types.CategoryBankFeesCharges},
		{"LATE FEE", "out", types.CategoryBankFeesCharges},
		// Bank fees are money-out only: the same descriptors on an inflow
		// never leaf as fees.
		{"ANNUAL MEMBERSHIP FEE", "in", ""},
		{"LATE FEE", "in", ""},
		{"Interest: $42.00", "in", ""},
		{"ORC*REGIONAL 4", "out", types.CategoryTransportationPublicTransit},
		{"WA DOL LIC & REG", "out", types.CategoryGovernmentAndNonProfitTaxesAndGovernmentFees},
		{"NIC*-MYDMVPORTAL", "out", types.CategoryGovernmentAndNonProfitTaxesAndGovernmentFees},
		{"Southwest Airlines 1234", "out", types.CategoryTravel},
		{"AIRBNB *1234", "out", types.CategoryTravel},
		{"FareHarbor Sol Duc Hot Spring", "out", types.CategoryTravel},
		{"RECREATION.GOV", "out", types.CategoryTravel},
		{"EXPEDIA 1234", "out", types.CategoryTravel},
		{"CL *Chase Travel", "out", types.CategoryTravel},
		{"Zelle payment to Alex Example", "out", types.CategoryTransferOutPaymentsToPeople},
		{"Zelle payment from Jamie Example", "in", types.CategoryTransferInFromPeople},
		{"VENMO PAYMENT TO SAM EXAMPLE", "out", types.CategoryTransferOutPaymentsToPeople},
		{"VENMO PAYMENT FROM SAM EXAMPLE", "in", types.CategoryTransferInFromPeople},
		{"Payment to Chase card ending in 4945", "out", types.CategoryTransferOutAccountTransfer},
		{"Payment Thank You-Mobile", "in", types.CategoryTransferInAccountTransfer},
		{"Sofi Achpayment PPD", "out", types.CategoryTransferOutAccountTransfer},
		{"Interest: $146.92 Late fee: $0.00", "in", types.CategoryTransferInAccountTransfer},
		{"BANK OF AMERICA ACCTVERIFY PPD ID: 123", "in", types.CategoryTransferInAccountTransfer},
		{"BANK OF AMERICA ACCTVERIFY PPD ID: 123", "out", types.CategoryTransferOutAccountTransfer},
		{"SALLIE MAE BANK AUTOPAY", "out", types.CategoryLoanPayments},
		{"AMAZON PAYROLL DD", "in", types.CategoryIncome},
		{"contribution", "in", ""},
	}
	classifier := KeywordClassifier{}
	for i, tc := range cases {
		id := fmt.Sprintf("phase1-%d", i)
		results, err := classifier.Classify(context.Background(), []Input{{TransactionID: id, Name: tc.name, Direction: tc.dir}})
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		got := results[id]
		if tc.want == "" {
			if got.Outcome != OutcomeEvaluated || got.Category != "" {
				t.Fatalf("%s (%s): got %+v, want terminal evaluated miss", tc.name, tc.dir, got)
			}
			continue
		}
		if got.Outcome != OutcomeAssigned || got.Category != tc.want {
			t.Fatalf("%s (%s): got %+v, want %q assigned", tc.name, tc.dir, got, tc.want)
		}
	}
}
