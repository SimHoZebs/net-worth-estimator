package sharing

import (
	"testing"

	"github.com/simhozebs/net-worth-estimator/backend/internal/money"
	"github.com/simhozebs/net-worth-estimator/backend/internal/store"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

// TestSumFeedTotalsCentsExact pins the shared money rule on feed totals:
// sub-cent literals sum exactly, then round once to cents.
func TestSumFeedTotalsCentsExact(t *testing.T) {
	literal := func(id, expression string) store.GroupFeedItem {
		return store.GroupFeedItem{Transaction: types.Transaction{
			ID: id,
			Amount: types.TransactionAmountResolution{
				Resolver: "expression",
				Config:   map[string]any{"expression": expression},
			},
		}}
	}
	totals := sumFeedTotals([]store.GroupFeedItem{
		literal("a", "10.005"),
		literal("b", "20.005"),
		literal("c", "salary+1"),
	})
	if totals.Count != 3 || totals.VaryingCount != 1 {
		t.Fatalf("totals = %+v, want count 3 varying 1", totals)
	}
	if totals.TotalAmount != 30.01 {
		t.Fatalf("total = %v, want 30.01 (10.005 + 20.005 at cents)", totals.TotalAmount)
	}
	if _, ok := money.Cents(totals.TotalAmount); !ok || money.Round(totals.TotalAmount) != totals.TotalAmount {
		t.Fatalf("total %v is not cent-exact", totals.TotalAmount)
	}
}
