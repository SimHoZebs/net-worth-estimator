package model

import (
	"reflect"
	"strings"
	"testing"

	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

// The contract enums must stay identical to the canonical server sets: only
// assignable keys can be saved, while reads also expose provisional groups.
func TestCategoryContractEnumMatchesCategoryKeys(t *testing.T) {
	bodyField, ok := reflect.TypeOf(transactionCategoryBody{}).FieldByName("Category")
	if !ok {
		t.Fatal("transactionCategoryBody.Category field missing")
	}
	if got, want := bodyField.Tag.Get("enum"), strings.Join(types.CategoryAssignableKeys, ","); got != want {
		t.Errorf("transactionCategoryBody.Category enum = %q, want CategoryAssignableKeys %q", got, want)
	}

	bodyType := reflect.TypeOf(transactionCategoryOutput{}).Field(0).Type
	categoryField, ok := bodyType.FieldByName("Category")
	if !ok {
		t.Fatal("transactionCategoryOutput.Body.Category field missing")
	}
	if got, want := categoryField.Tag.Get("enum"), strings.Join(types.AllCategoryKeys, ","); got != want {
		t.Errorf("transactionCategoryOutput.Body.Category enum = %q, want AllCategoryKeys %q", got, want)
	}
}
