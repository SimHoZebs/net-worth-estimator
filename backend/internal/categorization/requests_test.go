package categorization

import (
	"strings"
	"testing"

	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

func kindsOf(requests []types.AnalysisJudgmentInput) map[string]bool {
	kinds := map[string]bool{}
	for _, request := range requests {
		kinds[request.Kind] = true
	}
	return kinds
}

func TestCategoryJudgmentRequestsAreDeterministic(t *testing.T) {
	input := Input{
		TransactionID: "txn-one",
		Name:          "WHOLE FOODS MARKET",
		Direction:     "out",
		Facts:         &types.TransactionFacts{Description: "GROCERY", Amount: "-42.00", Currency: "USD"},
	}
	first := CategoryJudgmentRequests(input)
	second := CategoryJudgmentRequests(input)
	if len(first) == 0 {
		t.Fatal("expected at least one request")
	}
	if len(first) != len(second) {
		t.Fatalf("lengths differ: %d vs %d", len(first), len(second))
	}
	for index := range first {
		if first[index].ID != second[index].ID {
			t.Fatalf("request %d IDs differ: %s vs %s", index, first[index].ID, second[index].ID)
		}
	}
}

func TestCategoryJudgmentRequestsEmitLeafKindsWithGroupFallback(t *testing.T) {
	// A transaction emits only the leaf kinds its leaf signals support,
	// always plus the leaf's group kind as fallback. Every emitted kind
	// names a supported key (group or leaf).
	valid := map[string]bool{}
	for _, key := range types.AllCategoryKeys {
		valid["category:"+key] = true
	}
	cases := []struct {
		input   Input
		present []string
		absent  []string
	}{
		{
			Input{TransactionID: "g1", Name: "SHELL OIL NETFLIX WHOLE FOODS AMAZON PAYROLL", Direction: "out"},
			[]string{"category:TRANSPORTATION_GAS", "category:ENTERTAINMENT_STREAMING", "category:FOOD_AND_DRINK_GROCERIES", "category:GENERAL_MERCHANDISE", "category:TRANSPORTATION", "category:ENTERTAINMENT", "category:FOOD_AND_DRINK"},
			[]string{"category:GENERAL_MERCHANDISE_GENERAL_SHOPPING", "category:FOOD_AND_DRINK_DINING_OUT", "category:INCOME"},
		},
		{
			Input{TransactionID: "g2", Name: "ZELLE TRANSFER WALGREENS BILT RENT", Direction: "in"},
			[]string{"category:TRANSFER_IN_FROM_PEOPLE", "category:TRANSFER_IN_ACCOUNT_TRANSFER", "category:TRANSFER_IN", "category:MEDICAL_PHARMACY", "category:MEDICAL", "category:RENT_AND_UTILITIES_HOUSING_BILLS", "category:RENT_AND_UTILITIES"},
			[]string{"category:TRANSFER_OUT_PAYMENTS_TO_PEOPLE", "category:TRANSFER_OUT", "category:MEDICAL_CARE"},
		},
	}
	for _, tc := range cases {
		kinds := kindsOf(CategoryJudgmentRequests(tc.input))
		for kind := range kinds {
			if !valid[kind] {
				t.Fatalf("request kind %q is not a supported key", kind)
			}
		}
		// Group fallback: every emitted leaf's group is emitted too.
		for kind := range kinds {
			key := strings.TrimPrefix(kind, "category:")
			if group := types.CategoryGroup(key); group != key && !kinds["category:"+group] {
				t.Fatalf("leaf %s emitted without its group fallback: %+v", kind, kinds)
			}
		}
		for _, present := range tc.present {
			if !kinds[present] {
				t.Fatalf("%s emitted %+v, want %s", tc.input.Name, kinds, present)
			}
		}
		for _, absent := range tc.absent {
			if kinds[absent] {
				t.Fatalf("%s emitted %s, must not: %+v", tc.input.Name, absent, kinds)
			}
		}
	}
	// Leafless assignable groups stay single kinds: a payroll inflow emits
	// INCOME and no leaf kind exists under it.
	kinds := kindsOf(CategoryJudgmentRequests(Input{TransactionID: "g3", Name: "ACME PAYROLL", Direction: "in"}))
	if !kinds["category:INCOME"] {
		t.Fatalf("payroll inflow emitted %+v, want INCOME", kinds)
	}
	for kind := range kinds {
		if _, leaf := types.CategoryLeaves[strings.TrimPrefix(kind, "category:")]; leaf && types.CategoryGroup(strings.TrimPrefix(kind, "category:")) == types.CategoryIncome {
			t.Fatalf("leafless INCOME emitted a leaf kind %s", kind)
		}
	}
}

func TestCategoryJudgmentRequestsGateOnDirection(t *testing.T) {
	inflow := CategoryJudgmentRequests(Input{TransactionID: "in", Name: "ONLINE TRANSFER", Direction: "in"})
	kinds := kindsOf(inflow)
	if kinds["category:TRANSFER_OUT"] {
		t.Fatalf("inflow emitted TRANSFER_OUT: %+v", kinds)
	}
	if !kinds["category:TRANSFER_IN"] {
		t.Fatalf("inflow missed TRANSFER_IN: %+v", kinds)
	}
	outflow := CategoryJudgmentRequests(Input{TransactionID: "out", Name: "ACME PAYROLL", Direction: "out"})
	kinds = kindsOf(outflow)
	if kinds["category:INCOME"] || kinds["category:TRANSFER_IN"] {
		t.Fatalf("outflow emitted inflow kinds: %+v", kinds)
	}
}

func TestCategoryJudgmentRequestsPrefilterBound(t *testing.T) {
	requests := CategoryJudgmentRequests(Input{TransactionID: "plain", Name: "XYZ", Direction: "out"})
	if len(requests) != 0 {
		t.Fatalf("signal-free transaction emitted %d requests", len(requests))
	}
}

func TestCategoryJudgmentRequestsCarryEvidence(t *testing.T) {
	requests := CategoryJudgmentRequests(Input{
		TransactionID: "txn-evidence",
		Name:          "SHELL OIL",
		Direction:     "out",
		Facts:         &types.TransactionFacts{Amount: "not-a-number", Currency: "USD"},
	})
	if len(requests) != 2 || requests[0].Kind != "category:TRANSPORTATION" || requests[1].Kind != "category:TRANSPORTATION_GAS" {
		t.Fatalf("requests=%+v", requests)
	}
	request := requests[0]
	if request.Pattern.OccurrenceCount != 1 || request.Pattern.Direction != "outflow" {
		t.Fatalf("pattern=%+v", request.Pattern)
	}
	if request.Pattern.TypicalAmount != "0" {
		t.Fatalf("unparsable amount kept: %q", request.Pattern.TypicalAmount)
	}
	if request.Question.SuggestWithoutSignal || len(request.Question.RequiredSignals) != 0 {
		t.Fatalf("question=%+v", request.Question)
	}
	if len(request.Samples) != 1 {
		t.Fatalf("samples=%+v", request.Samples)
	}
	long := strings.Repeat("x", 300)
	requests = CategoryJudgmentRequests(Input{TransactionID: "txn-long", Name: "SHELL " + long, Direction: "out"})
	if merchant := requests[0].Pattern.Merchant; len([]rune(merchant)) != 256 {
		t.Fatalf("merchant length=%d", len([]rune(merchant)))
	}
}

// TestCategoryJudgmentRequestsBankFeesAreOutflowOnly covers the fee
// descriptors the learner now hears: both emit category:BANK_FEES on an
// outflow, and neither may emit it on an inflow, because BANK_FEES is
// money-out only in CategoryQuestion.
func TestCategoryJudgmentRequestsBankFeesAreOutflowOnly(t *testing.T) {
	for _, name := range []string{"ANNUAL MEMBERSHIP FEE", "LATE FEE"} {
		outflow := CategoryJudgmentRequests(Input{TransactionID: "fee-out", Name: name, Direction: "out", Facts: &types.TransactionFacts{Description: name, Amount: "-10.00", Currency: "USD"}})
		if !kindsOf(outflow)["category:BANK_FEES"] {
			t.Fatalf("outflow %q emitted %+v, want category:BANK_FEES", name, kindsOf(outflow))
		}
		inflow := CategoryJudgmentRequests(Input{TransactionID: "fee-in", Name: name, Direction: "in", Facts: &types.TransactionFacts{Description: name, Amount: "10.00", Currency: "USD"}})
		if kindsOf(inflow)["category:BANK_FEES"] {
			t.Fatalf("inflow %q emitted category:BANK_FEES, must not", name)
		}
	}
}

func TestCategoryJudgmentRequestsAbsNormalizeSignedAmounts(t *testing.T) {
	requests := CategoryJudgmentRequests(Input{
		TransactionID: "txn-signed",
		Name:          "SHELL OIL",
		Direction:     "out",
		Facts:         &types.TransactionFacts{Description: "GAS", Amount: "-42.00", Currency: "USD"},
	})
	if len(requests) != 2 || requests[0].Kind != "category:TRANSPORTATION" || requests[1].Kind != "category:TRANSPORTATION_GAS" {
		t.Fatalf("requests=%+v", requests)
	}
	// Bank amounts are signed; the learner evidence layer requires a
	// non-negative magnitude, so the builder emits the absolute value.
	for _, request := range requests {
		if request.Pattern.TypicalAmount != "42.00" {
			t.Fatalf("signed amount kept: %q", request.Pattern.TypicalAmount)
		}
	}
}

// TestCategoryJudgmentRequestsPhase0Signals covers the same substring traps
// and Phase 0 carve-outs in the ML descriptor signals: a trap word inside a
// longer word emits no signal for the trapped kind, and the carve-outs emit
// only the intended kind.
func TestCategoryJudgmentRequestsPhase0Signals(t *testing.T) {
	cases := []struct {
		name    string
		input   Input
		present string
		absent  []string
	}{
		{name: "SPAXX dividend", input: Input{TransactionID: "sig-spaxx-in", Name: "DIVIDEND RECEIVED FIDELITY GOVERNMENT MONEY MARKET (SPAXX)", Direction: "in"}, present: "category:INCOME", absent: []string{"category:PERSONAL_CARE"}},
		{name: "SPAXX reinvestment", input: Input{TransactionID: "sig-spaxx-out", Name: "REINVESTMENT FIDELITY GOVERNMENT MONEY MARKET (SPAXX)", Direction: "out"}, absent: []string{"category:PERSONAL_CARE"}},
		{name: "FIRST WATCH", input: Input{TransactionID: "sig-first", Name: "FIRST WATCH 0166 PAT", Direction: "out"}, absent: []string{"category:GOVERNMENT_AND_NON_PROFIT"}},
		{name: "estimated taxes", input: Input{TransactionID: "sig-taxes", Name: "ESTIMATED TAXES", Direction: "out"}, present: "category:GOVERNMENT_AND_NON_PROFIT"},
		{name: "taxi cab", input: Input{TransactionID: "sig-taxi", Name: "YELLOW TAXI CAB", Direction: "out"}, absent: []string{"category:GOVERNMENT_AND_NON_PROFIT"}},
		{name: "Metropolis Parking", input: Input{TransactionID: "sig-parking", Name: "METROPOLIS PARKING", Direction: "out"}, present: "category:TRANSPORTATION"},
		{name: "Metropolis alone", input: Input{TransactionID: "sig-metropolis", Name: "METROPOLIS", Direction: "out"}, absent: []string{"category:TRANSPORTATION"}},
		{name: "Valley Metro", input: Input{TransactionID: "sig-metro", Name: "VALLEY METRO MOBILE", Direction: "out"}, present: "category:TRANSPORTATION"},
		{name: "Amazon web services", input: Input{TransactionID: "sig-aws", Name: "Amazon web services", Direction: "out"}, present: "category:GENERAL_SERVICES", absent: []string{"category:GENERAL_MERCHANDISE"}},
		{name: "Amazon deposit inflow", input: Input{TransactionID: "sig-amzn-dep", Name: "Amazon Developme PAYMENTS", Direction: "in", Facts: &types.TransactionFacts{Description: "Amazon Developme PAYMENTS", Payee: "Amazon Deposit", Amount: "1.00", Currency: "USD"}}, present: "category:INCOME", absent: []string{"category:GENERAL_MERCHANDISE"}},
		{name: "Amazon payments inflow", input: Input{TransactionID: "sig-amzn-pays", Name: "Amazon Developme PAYMENTS", Direction: "in"}, present: "category:INCOME", absent: []string{"category:GENERAL_MERCHANDISE"}},
		{name: "bare AWS token", input: Input{TransactionID: "sig-aws-token", Name: "AMAZON AWS CHARGE", Direction: "out"}, present: "category:GENERAL_SERVICES", absent: []string{"category:GENERAL_MERCHANDISE"}},
		{name: "Amazon shopping outflow", input: Input{TransactionID: "sig-amzn-shop", Name: "AMAZON MKTPL", Direction: "out"}, present: "category:GENERAL_MERCHANDISE"},
		{name: "Safeway Fuel", input: Input{TransactionID: "sig-sw-fuel", Name: "SAFEWAY FUEL3613", Direction: "out"}, present: "category:TRANSPORTATION", absent: []string{"category:FOOD_AND_DRINK"}},
		{name: "Safeway store", input: Input{TransactionID: "sig-sw-store", Name: "SAFEWAY STORE", Direction: "out"}, present: "category:FOOD_AND_DRINK", absent: []string{"category:TRANSPORTATION"}},
		{name: "Costco by Instacart", input: Input{TransactionID: "sig-costco", Name: "COSTCO BY INSTACART", Direction: "out"}, present: "category:FOOD_AND_DRINK", absent: []string{"category:GENERAL_MERCHANDISE"}},
		{name: "payment to card", input: Input{TransactionID: "sig-cardpay", Name: "Payment to Chase card ending in 1234", Direction: "out"}, present: "category:TRANSFER_OUT"},
		{name: "Sallie Mae autopay", input: Input{TransactionID: "sig-sallie", Name: "SALLIE MAE BANK AUTOPAY", Direction: "out"}, present: "category:LOAN_PAYMENTS"},
		{name: "non-loan autopay", input: Input{TransactionID: "sig-phone-ap", Name: "PHONE AUTOPAY", Direction: "out"}, absent: []string{"category:LOAN_PAYMENTS"}},
		{name: "SoFi ACH payment", input: Input{TransactionID: "sig-sofi", Name: "Sofi Achpayment PPD", Direction: "out"}, present: "category:TRANSFER_OUT"},
		{name: "contribution inflow", input: Input{TransactionID: "sig-contrib", Name: "contribution", Direction: "in"}, absent: []string{"category:INCOME", "category:TRANSFER_IN"}},
	}
	for _, tc := range cases {
		input := tc.input
		if input.Facts == nil {
			input.Facts = &types.TransactionFacts{Description: input.Name, Amount: "-1.00", Currency: "USD"}
			if input.Direction == "in" {
				input.Facts.Amount = "1.00"
			}
		}
		kinds := kindsOf(CategoryJudgmentRequests(input))
		if tc.present != "" && !kinds[tc.present] {
			t.Fatalf("%s emitted %+v, want %s", tc.name, kinds, tc.present)
		}
		for _, absent := range tc.absent {
			if kinds[absent] {
				t.Fatalf("%s emitted %s, must not: %+v", tc.name, absent, kinds)
			}
		}
	}
}

// TestCategoryJudgmentRequestsLeafSignalsGateLeaves: each descriptor emits
// the leaf kinds its leaf signal supports and not sibling leaves of the
// same group, plus direction gates on bank-fee and transfer leaves.
func TestCategoryJudgmentRequestsLeafSignalsGateLeaves(t *testing.T) {
	cases := []struct {
		name    string
		dir     string
		present string
		absent  string
	}{
		{"WHOLE FOODS MARKET", "out", "category:FOOD_AND_DRINK_GROCERIES", "category:FOOD_AND_DRINK_DINING_OUT"},
		{"CHICKEN PLACE", "out", "category:FOOD_AND_DRINK_DINING_OUT", "category:FOOD_AND_DRINK_GROCERIES"},
		{"STARBUCKS 1234", "out", "category:FOOD_AND_DRINK_COFFEE", "category:FOOD_AND_DRINK_DINING_OUT"},
		{"UBER EATS", "out", "category:FOOD_AND_DRINK_DELIVERY", "category:TRANSPORTATION_TAXIS_AND_RIDE_SHARES"},
		{"SHELL OIL", "out", "category:TRANSPORTATION_GAS", "category:TRANSPORTATION_TAXIS_AND_RIDE_SHARES"},
		{"LYFT *STANDARD", "out", "category:TRANSPORTATION_TAXIS_AND_RIDE_SHARES", "category:TRANSPORTATION_GAS"},
		{"ORC*REGIONAL 4", "out", "category:TRANSPORTATION_PUBLIC_TRANSIT", "category:TRANSPORTATION_GAS"},
		{"METROPOLIS PARKING", "out", "category:TRANSPORTATION_PARKING_AND_TOLLS", "category:TRANSPORTATION_PUBLIC_TRANSIT"},
		{"VALLEY METRO MOBILE", "out", "category:TRANSPORTATION_PUBLIC_TRANSIT", "category:TRANSPORTATION_PARKING_AND_TOLLS"},
		{"LIME*PASS", "out", "category:TRANSPORTATION_BIKES_AND_SCOOTERS", "category:TRANSPORTATION_GAS"},
		{"NETFLIX", "out", "category:ENTERTAINMENT_STREAMING", "category:ENTERTAINMENT_MOVIES_AND_EVENTS"},
		{"AMC THEATRES", "out", "category:ENTERTAINMENT_MOVIES_AND_EVENTS", "category:ENTERTAINMENT_STREAMING"},
		{"STEAMGAMES.COM", "out", "category:ENTERTAINMENT_GAMES_AND_HOBBIES", "category:ENTERTAINMENT_STREAMING"},
		{"WALGREENS #1234", "out", "category:MEDICAL_PHARMACY", "category:MEDICAL_CARE"},
		{"RIVER DENTAL CLINIC", "out", "category:MEDICAL_CARE", "category:MEDICAL_PHARMACY"},
		{"VERIZON WIRELESS", "out", "category:RENT_AND_UTILITIES_PHONE", "category:RENT_AND_UTILITIES_HOUSING_BILLS"},
		{"COMCAST CABLE", "out", "category:RENT_AND_UTILITIES_HOUSING_BILLS", "category:RENT_AND_UTILITIES_PHONE"},
		{"SAFEWAY FUEL3613", "out", "category:TRANSPORTATION_GAS", "category:FOOD_AND_DRINK_GROCERIES"},
		{"PROG DIRECT INS PREM", "out", "category:GENERAL_SERVICES_INSURANCE", "category:GENERAL_SERVICES_SOFTWARE_AND_SUBSCRIPTIONS"},
		{"OPENAI *CHATGPT SUBSCR", "out", "category:GENERAL_SERVICES_SOFTWARE_AND_SUBSCRIPTIONS", "category:GENERAL_SERVICES_INSURANCE"},
		{"AMAZON WEB SERVICES", "out", "category:GENERAL_SERVICES_SOFTWARE_AND_SUBSCRIPTIONS", "category:GENERAL_MERCHANDISE_GENERAL_SHOPPING"},
		{"BEST BUY 1234", "out", "category:GENERAL_MERCHANDISE_ELECTRONICS", "category:GENERAL_MERCHANDISE_GENERAL_SHOPPING"},
		{"INTEREST CHARGE", "out", "category:BANK_FEES_INTEREST_CHARGED", "category:BANK_FEES_CHARGES"},
		{"OVERDRAFT FEE", "out", "category:BANK_FEES_CHARGES", "category:BANK_FEES_INTEREST_CHARGED"},
		{"ZELLE PAYMENT TO ALEX", "out", "category:TRANSFER_OUT_PAYMENTS_TO_PEOPLE", "category:TRANSFER_IN_FROM_PEOPLE"},
		{"ZELLE PAYMENT FROM JAMIE", "in", "category:TRANSFER_IN_FROM_PEOPLE", "category:TRANSFER_OUT_PAYMENTS_TO_PEOPLE"},
	}
	for _, tc := range cases {
		kinds := kindsOf(CategoryJudgmentRequests(Input{TransactionID: "leaf-" + tc.name, Name: tc.name, Direction: tc.dir}))
		if !kinds[tc.present] {
			t.Fatalf("%s (%s) emitted %+v, want %s", tc.name, tc.dir, kinds, tc.present)
		}
		if kinds[tc.absent] {
			t.Fatalf("%s (%s) emitted %s, must not: %+v", tc.name, tc.dir, tc.absent, kinds)
		}
	}
	// Bank-fee leaves are outflow-only, like their group.
	for _, name := range []string{"INTEREST CHARGE", "OVERDRAFT FEE"} {
		kinds := kindsOf(CategoryJudgmentRequests(Input{TransactionID: "fee-in-" + name, Name: name, Direction: "in"}))
		if kinds["category:BANK_FEES_INTEREST_CHARGED"] || kinds["category:BANK_FEES_CHARGES"] {
			t.Fatalf("inflow %q emitted a bank-fee leaf: %+v", name, kinds)
		}
	}
}

// TestCategoryJudgmentRequestsEveryLeafEmittable: driven from
// types.AllCategoryKeys, every leaf has a descriptor case here and its
// signals emit its kind, so no leaf is silently unemittable (a leaf whose
// signal list matches nothing would never be judged).
func TestCategoryJudgmentRequestsEveryLeafEmittable(t *testing.T) {
	cases := map[string]struct {
		name string
		dir  string
	}{
		types.CategoryFoodAndDrinkGroceries:                        {"WHOLE FOODS MARKET", "out"},
		types.CategoryFoodAndDrinkDiningOut:                        {"MCDONALD 1234", "out"},
		types.CategoryFoodAndDrinkCoffee:                           {"STARBUCKS 1234", "out"},
		types.CategoryFoodAndDrinkDelivery:                         {"DOORDASH", "out"},
		types.CategoryTransportationPublicTransit:                  {"ORC*REGIONAL 4", "out"},
		types.CategoryTransportationGas:                            {"SHELL OIL", "out"},
		types.CategoryTransportationParkingAndTolls:                {"CITY PARKING GARAGE", "out"},
		types.CategoryTransportationTaxisAndRideShares:             {"LYFT *STANDARD", "out"},
		types.CategoryTransportationBikesAndScooters:               {"LIME*PASS", "out"},
		types.CategoryTransportationCarUpkeep:                      {"CAR WASH EXPRESS", "out"},
		types.CategoryRentAndUtilitiesHousingBills:                 {"COMCAST CABLE", "out"},
		types.CategoryRentAndUtilitiesPhone:                        {"VERIZON WIRELESS", "out"},
		types.CategoryGeneralMerchandiseClothingAndAccessories:     {"UNIQLO STORE", "out"},
		types.CategoryGeneralMerchandiseElectronics:                {"BEST BUY 1234", "out"},
		types.CategoryGeneralMerchandiseGifts:                      {"GIFT SHOP", "out"},
		types.CategoryGeneralMerchandiseGeneralShopping:            {"TARGET 0001234", "out"},
		types.CategoryGeneralServicesInsurance:                     {"PROG DIRECT INS PREM", "out"},
		types.CategoryGeneralServicesSoftwareAndSubscriptions:      {"OPENAI *CHATGPT SUBSCR", "out"},
		types.CategoryGeneralServicesPets:                          {"PETCO STORE", "out"},
		types.CategoryGeneralServicesOtherServices:                 {"USPS PO 1234", "out"},
		types.CategoryEntertainmentStreaming:                       {"NETFLIX", "out"},
		types.CategoryEntertainmentMoviesAndEvents:                 {"AMC THEATRES", "out"},
		types.CategoryEntertainmentGamesAndHobbies:                 {"PLAYSTATION STORE", "out"},
		types.CategoryMedicalPharmacy:                              {"WALGREENS #1234", "out"},
		types.CategoryMedicalCare:                                  {"RIVER DENTAL CLINIC", "out"},
		types.CategoryPersonalCareGymsAndFitness:                   {"PLANET FITNESS", "out"},
		types.CategoryPersonalCareHairAndBeauty:                    {"ULTA BEAUTY", "out"},
		types.CategoryBankFeesInterestCharged:                      {"INTEREST CHARGE", "out"},
		types.CategoryBankFeesCharges:                              {"OVERDRAFT FEE", "out"},
		types.CategoryGovernmentAndNonProfitTaxesAndGovernmentFees: {"IRS PAYMENT", "out"},
		types.CategoryGovernmentAndNonProfitDonations:              {"CHARITY DONATION", "out"},
		types.CategoryTransferOutAccountTransfer:                   {"TRANSFER TO SAVINGS", "out"},
		types.CategoryTransferOutPaymentsToPeople:                  {"ZELLE PAYMENT TO ALEX", "out"},
		types.CategoryTransferInAccountTransfer:                    {"THANK YOU PAYMENT", "in"},
		types.CategoryTransferInFromPeople:                         {"VENMO PAYMENT FROM SAM", "in"},
	}
	for _, key := range types.AllCategoryKeys {
		if _, leaf := types.CategoryLeaves[key]; !leaf {
			continue
		}
		tc, ok := cases[key]
		if !ok {
			t.Fatalf("leaf %s has no emittability case", key)
		}
		kinds := kindsOf(CategoryJudgmentRequests(Input{TransactionID: "emit-" + key, Name: tc.name, Direction: tc.dir}))
		if !kinds["category:"+key] {
			t.Fatalf("leaf %s (%q, %s) emitted %+v, want its own kind", key, tc.name, tc.dir, kinds)
		}
	}
}

func TestCategoryJudgmentRequestsReviewedVocabulary(t *testing.T) {
	cases := []struct {
		name      string
		direction string
		amount    string
		want      string
		absent    string
	}{
		{"QFC #5881", "out", "-33.00", "category:FOOD_AND_DRINK", ""},
		{"LIME*PASS 3DTM", "out", "-9.95", "category:TRANSPORTATION", ""},
		{"ORC*REGIONAL 4", "out", "-10.00", "category:TRANSPORTATION", ""},
		{"OPENAI *CHATGPT SUBSCR", "out", "-20.00", "category:GENERAL_SERVICES", ""},
		{"Payment Thank You-Mobile", "in", "150.00", "category:TRANSFER_IN", ""},
		{"BANK OF AMERICA ACCTVERIFY PPD ID: 9088871070", "in", "0.12", "category:TRANSFER_IN", ""},
		{"WA DOL LIC & REG 11241", "out", "-45.00", "category:GOVERNMENT_AND_NON_PROFIT", ""},
		{"TM *TICKETMASTER", "out", "-60.00", "category:ENTERTAINMENT", ""},
		{"PROG DIRECT INS PREM", "out", "-100.00", "category:GENERAL_SERVICES", ""},
		{"HOMETOWN BOOK STORE", "out", "-10.00", "category:GENERAL_MERCHANDISE", ""},
		// BOOKS and LIME2 show the whole-token tightening of the one-sided
		// padded needles: the BOOK and LIME tokens inside longer tokens no
		// longer emit their signals.
		{"HOMETOWN BOOKS", "out", "-10.00", "", "category:GENERAL_MERCHANDISE"},
		{"LIME2 RIDE", "out", "-5.00", "", "category:TRANSPORTATION"},
	}
	for _, tc := range cases {
		requests := CategoryJudgmentRequests(Input{
			TransactionID: "vocab-" + tc.name,
			Name:          tc.name,
			Direction:     tc.direction,
			Facts:         &types.TransactionFacts{Description: tc.name, Amount: tc.amount, Currency: "USD"},
		})
		kinds := kindsOf(requests)
		if tc.want != "" && !kinds[tc.want] {
			t.Fatalf("%s emitted %+v, want %s", tc.name, kinds, tc.want)
		}
		if tc.absent != "" && kinds[tc.absent] {
			t.Fatalf("%s emitted %s, must not: %+v", tc.name, tc.absent, kinds)
		}
	}
}
