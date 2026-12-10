package main

import "testing"

// TestExpectedCategoryForLeaves pins the locked HF/MoneyData label mapping:
// labels that separate a leaf map to it, mixed labels separate leaves only
// by unambiguous descriptor patterns, and everything else stays at its
// group. Mirrors datasets.resolve_expected_category in ml/eval.
func TestExpectedCategoryForLeaves(t *testing.T) {
	cases := []struct {
		label       string
		inflow      bool
		description string
		want        string
	}{
		{"Groceries", false, "PUBLIX #1234", "FOOD_AND_DRINK_GROCERIES"},
		{"Restaurants", false, "LUIGI'S PIZZA", "FOOD_AND_DRINK_DINING_OUT"},
		{"Restaurants", false, "DOORDASH*PHO 99", "FOOD_AND_DRINK_DELIVERY"},
		{"Insurance", false, "TRAVELERS PREMIUM", "GENERAL_SERVICES_INSURANCE"},
		{"Rent", false, "GREYSTAR RENT PMT", "RENT_AND_UTILITIES_HOUSING_BILLS"},
		{"Utilities", false, "PG&E", "RENT_AND_UTILITIES_HOUSING_BILLS"},
		{"Utilities", false, "VERIZON WIRELESS", "RENT_AND_UTILITIES_PHONE"},
		{"Shopping", false, "WAL-MART #0006", "GENERAL_MERCHANDISE_GENERAL_SHOPPING"},
		{"Shopping", false, "BEST BUY 1234", "GENERAL_MERCHANDISE_ELECTRONICS"},
		{"Shopping", false, "AMERICAN EAGLE OUTFITTERS", "GENERAL_MERCHANDISE_CLOTHING_AND_ACCESSORIES"},
		{"Shopping", false, "PETCO 1234", "GENERAL_SERVICES_PETS"},
		{"Shopping", false, "ROVER.COM PET SVCS", "GENERAL_SERVICES_PETS"},
		{"Transportation", false, "SPEEDWAY 5864", "TRANSPORTATION_GAS"},
		{"Transportation", false, "LYFT *TRIP", "TRANSPORTATION_TAXIS_AND_RIDE_SHARES"},
		{"Transportation", false, "CALTRAIN", "TRANSPORTATION_PUBLIC_TRANSIT"},
		{"Transportation", false, "SP PLUS PARKING", "TRANSPORTATION_PARKING_AND_TOLLS"},
		{"Transportation", false, "JIFFY LUBE 137", "TRANSPORTATION_CAR_UPKEEP"},
		{"Transportation", false, "PREAUTHORIZED WITHDRAWAL", "TRANSPORTATION"},
		{"Entertainment", false, "FUBOTV", "ENTERTAINMENT_STREAMING"},
		{"Entertainment", false, "VALVE PURCHASE", "ENTERTAINMENT_GAMES_AND_HOBBIES"},
		{"Entertainment", false, "MINI GOLF", "ENTERTAINMENT"},
		{"Subscription", false, "APPLE TV+", "ENTERTAINMENT_STREAMING"},
		{"Subscription", false, "MONDAY.COM Subscription", "GENERAL_SERVICES_SOFTWARE_AND_SUBSCRIPTIONS"},
		{"Healthcare", false, "CVS", "MEDICAL_PHARMACY"},
		{"Healthcare", false, "CLEVELAND CLINIC MEDICAL", "MEDICAL_CARE"},
		{"Personal Care", false, "CRUNCH FITNESS", "PERSONAL_CARE_GYMS_AND_FITNESS"},
		{"Personal Care", false, "ULTA SALON.COM", "PERSONAL_CARE_HAIR_AND_BEAUTY"},
		{"Personal Care", false, "SEPHORA INC", "PERSONAL_CARE"},
		{"Fees", false, "INTEREST CHARGE", "BANK_FEES_INTEREST_CHARGED"},
		{"Fees", false, "ATM OPERATOR FEE", "BANK_FEES_CHARGES"},
		{"Transfer", false, "Zelle payment to DAVID LI", "TRANSFER_OUT_PAYMENTS_TO_PEOPLE"},
		{"Transfer", true, "Zelle payment from KAREN LEWIS", "TRANSFER_IN_FROM_PEOPLE"},
		{"Transfer", false, "MONTHLY INSTALLMENTS", "TRANSFER_OUT"},
		{"Transfer", true, "PAYPAL INST XFER", "TRANSFER_IN"},
		{"Education", false, "KHAN ACADEMY", "GENERAL_SERVICES"},
		{"Income", true, "PAYROLL", "INCOME"},
		{"Travel", false, "HILTON", "TRAVEL"},
		{"Mortgage", false, "MORTGAGE PAYMENT", "LOAN_PAYMENTS"},
	}
	for _, tc := range cases {
		if got := expectedCategoryFor(tc.label, tc.inflow, tc.description); got != tc.want {
			t.Fatalf("%s/%q inflow=%v: got %q want %q", tc.label, tc.description, tc.inflow, got, tc.want)
		}
	}
}

// TestSplitMitulLeaves pins the locked mitul mapping leaves.
func TestSplitMitulLeaves(t *testing.T) {
	cases := []struct {
		label       string
		description string
		want        string
	}{
		{"Food & Dining", "Taco Bell #1267", "FOOD_AND_DRINK_DINING_OUT"},
		{"Food & Dining", "Whole Foods Market", "FOOD_AND_DRINK_GROCERIES"},
		{"Food & Dining", "Starbucks", "FOOD_AND_DRINK_COFFEE"},
		{"Food & Dining", "Uber Eats", "FOOD_AND_DRINK_DELIVERY"},
		{"Food & Dining", "Local Bistro Name", "FOOD_AND_DRINK_DINING_OUT"},
		{"Transportation", "BP #3575", "TRANSPORTATION_GAS"},
		{"Transportation", "BART #4799", "TRANSPORTATION_PUBLIC_TRANSIT"},
		{"Transportation", "Greyhound", "TRANSPORTATION"},
		{"Shopping & Retail", "IKEA", "HOME_IMPROVEMENT"},
		{"Shopping & Retail", "Best Buy", "GENERAL_MERCHANDISE_ELECTRONICS"},
		{"Shopping & Retail", "Petco", "GENERAL_SERVICES_PETS"},
		{"Shopping & Retail", "Rover Dog Walking", "GENERAL_SERVICES_PETS"},
		{"Shopping & Retail", "Dollar General", "GENERAL_MERCHANDISE"},
		{"Entertainment & Recreation", "Planet Fitness", "PERSONAL_CARE_GYMS_AND_FITNESS"},
		{"Entertainment & Recreation", "Netflix", "ENTERTAINMENT_STREAMING"},
		{"Entertainment & Recreation", "Golf Course", "ENTERTAINMENT"},
		{"Healthcare & Medical", "Kroger Pharmacy", "MEDICAL_PHARMACY"},
		{"Healthcare & Medical", "Clinic", "MEDICAL_CARE"},
		{"Utilities & Services", "Verizon", "RENT_AND_UTILITIES_PHONE"},
		{"Utilities & Services", "Electric Company", "RENT_AND_UTILITIES"},
		{"Financial Services", "Insurance Branch", "GENERAL_SERVICES_INSURANCE"},
		{"Financial Services", "Tax Preparation", "GENERAL_SERVICES_OTHER_SERVICES"},
		{"Financial Services", "Home Mortgage Loan", "LOAN_PAYMENTS"},
		{"Government & Legal", "IRS Payment", "GOVERNMENT_AND_NON_PROFIT_TAXES_AND_GOVERNMENT_FEES"},
		{"Government & Legal", "Permit Office", "GOVERNMENT_AND_NON_PROFIT"},
		{"Charity & Donations", "Red Cross", "GOVERNMENT_AND_NON_PROFIT_DONATIONS"},
		{"Income", "Payroll", "INCOME"},
	}
	for _, tc := range cases {
		_, _, got, keep := splitMitul(tc.label, tc.description)
		if !keep || got != tc.want {
			t.Fatalf("%s/%q: got %q keep=%v want %q", tc.label, tc.description, got, keep, tc.want)
		}
	}
}
