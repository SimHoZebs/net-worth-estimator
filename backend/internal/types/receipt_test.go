package types

import "testing"

func TestValidateReceiptDetailsItemCategories(t *testing.T) {
	cases := []struct {
		name       string
		category   string
		wantErr    bool
		wantStored string
	}{
		{"empty", "", false, ""},
		{"whitespace-only is empty", "  ", false, ""},
		{"assignable leaf", CategoryFoodAndDrinkGroceries, false, CategoryFoodAndDrinkGroceries},
		{"assignable leafless group", CategoryTravel, false, CategoryTravel},
		{"padded assignable key is trimmed", " " + CategoryFoodAndDrinkGroceries + " ", false, CategoryFoodAndDrinkGroceries},
		{"broad group is not assignable", CategoryFoodAndDrink, true, CategoryFoodAndDrink},
		{"free text is not assignable", "Groceries", true, "Groceries"},
		{"lowercase key is not verbatim", "food_and_drink_groceries", true, "food_and_drink_groceries"},
		{"unknown key", "FOOD_AND_DRINK_SNACKS", true, "FOOD_AND_DRINK_SNACKS"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			details := ReceiptDetails{Items: []ReceiptItem{{Description: "Apples", Category: tc.category}}}
			err := ValidateReceiptDetails(details)
			if tc.wantErr && err == nil {
				t.Fatalf("category %q accepted, want rejection", tc.category)
			}
			if !tc.wantErr && err != nil {
				t.Fatalf("category %q rejected: %v", tc.category, err)
			}
			if got := details.Items[0].Category; got != tc.wantStored {
				t.Fatalf("stored category = %q, want %q", got, tc.wantStored)
			}
		})
	}
}
