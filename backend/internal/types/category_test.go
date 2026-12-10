package types

import (
	"encoding/hex"
	"testing"
)

func TestBankCategoryAcceptsAssignableAndDetailedValues(t *testing.T) {
	cases := map[string]string{
		"INCOME":                                              CategoryIncome,
		"income_salary":                                       CategoryIncome,
		"food_and_drink_groceries":                            CategoryFoodAndDrinkGroceries,
		"FOOD_AND_DRINK_DINING_OUT":                           CategoryFoodAndDrinkDiningOut,
		"RENT_AND_UTILITIES_HOUSING_BILLS":                    CategoryRentAndUtilitiesHousingBills,
		"LOAN_PAYMENTS_CREDIT_CARD":                           CategoryLoanPayments,
		"transfer_out_payments_to_people":                     CategoryTransferOutPaymentsToPeople,
		"GOVERNMENT_AND_NON_PROFIT_TAXES_AND_GOVERNMENT_FEES": CategoryGovernmentAndNonProfitTaxesAndGovernmentFees,
		"HOME_IMPROVEMENT_REPAIRS":                            CategoryHomeImprovement,
		"TRAVEL":                                              CategoryTravel,
	}
	for value, want := range cases {
		if got, ok := BankCategory(value); !ok || got != want {
			t.Fatalf("BankCategory(%q) = %q, %v; want %q", value, got, ok, want)
		}
	}
}

func TestBankCategoryLeavesGroupOnlyValuesForTheClassifier(t *testing.T) {
	// A bare group with leaves, or a detailed value resolving only to such a
	// group, is not assignable: the classifier decides instead.
	for _, value := range []string{
		"FOOD_AND_DRINK", "food_and_drink", "FOOD_AND_DRINK_RESTAURANT",
		"RENT_AND_UTILITIES", "RENT_AND_UTILITIES_UTILITIES",
		"transportation",
		"transfer_in", "TRANSFER_OUT", "GENERAL_MERCHANDISE",
		"MEDICAL", "GOVERNMENT_AND_NON_PROFIT_FEES", "  transportation  ",
	} {
		if got, ok := BankCategory(value); ok {
			t.Fatalf("BankCategory(%q) = %q, want fallthrough", value, got)
		}
	}
}

func TestBankCategoryMapsCommonProviderAliasesToLeaves(t *testing.T) {
	cases := map[string]string{
		"groceries":  CategoryFoodAndDrinkGroceries,
		"grocery":    CategoryFoodAndDrinkGroceries,
		"dining":     CategoryFoodAndDrinkDiningOut,
		"restaurant": CategoryFoodAndDrinkDiningOut,
		"shopping":   CategoryGeneralMerchandiseGeneralShopping,
		"healthcare": CategoryMedicalCare,
		"fees":       CategoryBankFeesCharges,
		"rent":       CategoryRentAndUtilitiesHousingBills,
		"salary":     CategoryIncome,
		"loan":       CategoryLoanPayments,
	}
	for value, want := range cases {
		if got, ok := BankCategory(value); !ok || got != want {
			t.Fatalf("BankCategory(%q) = %q, %v; want %q", value, got, ok, want)
		}
	}
	// Aliases that named only a group with no unambiguous leaf are dropped.
	for _, value := range []string{"food", "transport", "utilities", "bills", "subscription", "health"} {
		if got, ok := BankCategory(value); ok {
			t.Fatalf("BankCategory(%q) = %q, want dropped alias", value, got)
		}
	}
}

func TestBankCategoryLeavesUnknownValuesForTheClassifier(t *testing.T) {
	for _, value := range []string{"", "mystery", "TRANSFER", "PETS", "GAMBLING"} {
		if got, ok := BankCategory(value); ok {
			t.Fatalf("BankCategory(%q) = %q, want unknown", value, got)
		}
	}
}

func TestCategoryKeySetsAreConsistent(t *testing.T) {
	if len(CategoryKeys) != 16 {
		t.Fatalf("groups=%d, want 16", len(CategoryKeys))
	}
	if len(CategoryLeaves) != 35 {
		t.Fatalf("leaves=%d, want 35", len(CategoryLeaves))
	}
	if len(CategoryAssignableKeys) != 39 {
		t.Fatalf("assignable=%d, want 39 (35 leaves + 4 leafless groups)", len(CategoryAssignableKeys))
	}
	if len(AllCategoryKeys) != 51 {
		t.Fatalf("all keys=%d, want 51 (16 groups + 35 leaves)", len(AllCategoryKeys))
	}
	seen := map[string]bool{}
	for _, key := range AllCategoryKeys {
		if seen[key] {
			t.Fatalf("duplicate key %q", key)
		}
		seen[key] = true
	}
	for leaf, group := range CategoryLeaves {
		if !ValidCategory(leaf) || !AssignableCategory(leaf) {
			t.Fatalf("leaf %q not valid+assignable", leaf)
		}
		if CategoryGroup(leaf) != group {
			t.Fatalf("CategoryGroup(%q)=%q, want %q", leaf, CategoryGroup(leaf), group)
		}
		found := false
		for _, key := range CategoryKeys {
			if key == group {
				found = true
			}
		}
		if !found {
			t.Fatalf("leaf %q group %q is not a group key", leaf, group)
		}
	}
	for _, group := range CategoryKeys {
		if !ValidCategory(group) {
			t.Fatalf("group %q not valid", group)
		}
		if CategoryGroup(group) != group {
			t.Fatalf("CategoryGroup(%q)=%q, want itself", group, CategoryGroup(group))
		}
	}
	for _, leafless := range []string{CategoryIncome, CategoryLoanPayments, CategoryHomeImprovement, CategoryTravel} {
		if !AssignableCategory(leafless) {
			t.Fatalf("leafless group %q must be assignable", leafless)
		}
	}
	for _, group := range []string{
		CategoryTransferIn, CategoryTransferOut, CategoryBankFees, CategoryEntertainment,
		CategoryFoodAndDrink, CategoryGeneralMerchandise, CategoryMedical, CategoryPersonalCare,
		CategoryGeneralServices, CategoryGovernmentAndNonProfit, CategoryTransportation,
		CategoryRentAndUtilities,
	} {
		if AssignableCategory(group) {
			t.Fatalf("group %q with leaves must not be assignable", group)
		}
	}
	if got := CategoryGroup("NOT_A_KEY"); got != "NOT_A_KEY" {
		t.Fatalf("unknown group=%q, want itself", got)
	}
}

func TestCategoryEvidenceHashFingerprintsExactEvidence(t *testing.T) {
	base := CategoryEvidenceHash("MERCHANT", "out", `{"amount":"-12.00","memo":"A"}`)
	if len(base) != 64 {
		t.Fatalf("hash length=%d", len(base))
	}
	if _, err := hex.DecodeString(base); err != nil {
		t.Fatalf("hash is not hex: %v", err)
	}
	if got := CategoryEvidenceHash("MERCHANT", "out", `{"amount":"-12.00","memo":"A"}`); got != base {
		t.Fatal("same evidence produced a different hash")
	}
	for _, got := range []string{
		CategoryEvidenceHash("OTHER MERCHANT", "out", `{"amount":"-12.00","memo":"A"}`),
		CategoryEvidenceHash("MERCHANT", "in", `{"amount":"-12.00","memo":"A"}`),
		CategoryEvidenceHash("MERCHANT", "out", `{"memo":"A","amount":"-12.00"}`),
		CategoryEvidenceHash("MERCHANT", "out", ""),
	} {
		if got == base {
			t.Fatal("changed evidence kept the same hash")
		}
	}
	if CategoryEvidenceHash("a", "bc", "") == CategoryEvidenceHash("ab", "c", "") {
		t.Fatal("hash omitted field boundaries")
	}
}

func TestValidAndAssignableCategorySets(t *testing.T) {
	for _, key := range append(append([]string(nil), AllCategoryKeys...), " INCOME ") {
		if !ValidCategory(key) {
			t.Fatalf("ValidCategory(%q) = false", key)
		}
	}
	for _, key := range CategoryAssignableKeys {
		if !AssignableCategory(key) {
			t.Fatalf("AssignableCategory(%q) = false", key)
		}
	}
	for _, value := range []string{"food", "FOOD_AND_DRINK_GROCERY", "mystery", ""} {
		if ValidCategory(value) {
			t.Fatalf("ValidCategory(%q) = true", value)
		}
		if AssignableCategory(value) {
			t.Fatalf("AssignableCategory(%q) = true", value)
		}
	}
}
