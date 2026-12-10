package model

import (
	"reflect"
	"strings"
	"testing"

	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

// The categorize contract enum literals must stay identical to the canonical
// server category set, so a new CategoryKeys entry without a contract update
// (and therefore without a frontend label) fails here instead of silently
// rendering as a raw key.
func TestCategoryContractEnumMatchesCategoryKeys(t *testing.T) {
	want := strings.Join(types.CategoryKeys, ",")

	bodyField, ok := reflect.TypeOf(transactionCategoryBody{}).FieldByName("Category")
	if !ok {
		t.Fatal("transactionCategoryBody.Category field missing")
	}
	if got := bodyField.Tag.Get("enum"); got != want {
		t.Errorf("transactionCategoryBody.Category enum = %q, want CategoryKeys %q", got, want)
	}

	bodyType := reflect.TypeOf(transactionCategoryOutput{}).Field(0).Type
	categoryField, ok := bodyType.FieldByName("Category")
	if !ok {
		t.Fatal("transactionCategoryOutput.Body.Category field missing")
	}
	if got := categoryField.Tag.Get("enum"); got != want {
		t.Errorf("transactionCategoryOutput.Body.Category enum = %q, want CategoryKeys %q", got, want)
	}
}
