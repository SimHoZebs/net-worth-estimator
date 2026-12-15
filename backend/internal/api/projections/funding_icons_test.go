package projections

import (
	"testing"

	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

// The served icon kind follows the stored category at serve time: a
// categorized grocery expense renders groceries, and changing its stored
// category changes the kind without any rebuild.
func TestApplyFundingIconKindsUsesStoredCategory(t *testing.T) {
	result := &types.ProjectionResult{}
	result.TransactionEvents = []types.TransactionEventWire{
		{
			FundingGap: &types.FundingGapEvidence{
				Entries: []types.FundingGapLedgerEntry{
					{TransactionID: "groceries", Flow: "expense", IconKind: "other"},
					{TransactionID: "paycheck", Flow: "income", IconKind: "income"},
					{TransactionID: "mystery", Flow: "expense", IconKind: "other"},
				},
			},
		},
	}
	applyFundingIconKinds(result, map[string]types.TransactionCategory{
		"groceries": {TransactionID: "groceries", Category: "FOOD_AND_DRINK_GROCERIES"},
	})
	entries := result.TransactionEvents[0].FundingGap.Entries
	want := []string{"groceries", "income", "other"}
	for entryIndex, entry := range entries {
		if entry.IconKind != want[entryIndex] {
			t.Fatalf("entries[%d].IconKind = %q, want %q (%+v)", entryIndex, entry.IconKind, want[entryIndex], entries)
		}
	}

	applyFundingIconKinds(result, map[string]types.TransactionCategory{
		"groceries": {TransactionID: "groceries", Category: "RENT_AND_UTILITIES_HOUSING_BILLS"},
	})
	if got := result.TransactionEvents[0].FundingGap.Entries[0].IconKind; got != "housing" {
		t.Fatalf("after category change IconKind = %q, want housing", got)
	}
}
