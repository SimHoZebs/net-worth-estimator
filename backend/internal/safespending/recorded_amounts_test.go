package safespending

import (
	"testing"

	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

func TestBuildWithRecordedAmountsSharesTheSummaryPass(t *testing.T) {
	model, settings := paydayFixture(t)
	model.Transactions = append(model.Transactions, payment("recorded-purchase", 42, "2026-11-10T10:00:00Z"))
	claimedPurchase := payment("claimed-purchase", 7, "2026-11-10T11:00:00Z")
	claimedPurchase.Claim = &types.TransactionClaim{ScheduleID: "rent", OccurrenceDate: "2026-11-20"}
	model.Transactions = append(model.Transactions, claimedPurchase)

	summary, amounts := BuildWithRecordedAmounts(model, settings, nil, stamp(paydayCut))
	if summary.CashAsOf != "2026-11-15" {
		t.Fatalf("cut = %q, want 2026-11-15", summary.CashAsOf)
	}
	assertMoney(t, summary.Cash.Available, 900)
	if got, ok := amounts["recorded-purchase"]; !ok || got != 42 {
		t.Fatalf("recorded-purchase amount = %v,%v, want 42,true", got, ok)
	}
	if got, ok := amounts["claimed-purchase"]; !ok || got != 7 {
		t.Fatalf("claimed-purchase amount = %v,%v, want 7,true", got, ok)
	}
	// The evidence pass also records claimed amounts under the schedule
	// ID, but the returned map is keyed by transaction ID only.
	if _, ok := amounts["rent"]; ok {
		t.Fatalf("amounts unexpectedly keyed by schedule ID: %v", amounts)
	}
	if amounts["recorded-purchase"] != 42 || len(amounts) != 2 {
		t.Fatalf("amounts = %v", amounts)
	}
}
