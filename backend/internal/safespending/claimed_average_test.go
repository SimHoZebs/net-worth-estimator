package safespending

import (
	"testing"

	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

// A claimed-average bill is priced at the robust average of its claimed
// actuals through the shared amount resolution path.
func TestClaimedAverageBillPricedAtAverage(t *testing.T) {
	model := baseModel()
	rent := bill("rent", "2026-08-20", 250)
	rent.Name = "Rent"
	rent.Amount = types.TransactionAmountResolution{
		Resolver: "expression",
		Config:   map[string]any{"expression": "amount"},
		Inputs: map[string]types.AmountInputBinding{
			"amount": {Source: types.AmountInputSourceProvider, Provider: "claimed-average", Arguments: map[string]any{"fallback": 250.0}},
		},
	}
	model.Schedules = []types.Schedule{
		rent,
		{ID: "salary", Name: "salary", Destinations: []string{"checking"}, Amount: fixed(4000), Recurrence: types.Recurrence{Unit: types.RecurrenceMonth, Interval: 1, MonthlyMode: types.RecurrenceMonthlyByDate}, StartDate: "2026-11-30", Enabled: true},
	}
	model.Checkpoints[0].ObservedAt = stamp("2026-11-14T12:00:00Z")
	model.Checkpoints[0].Balance = 100000
	model.Checkpoints[0].AvailableBalance = ptr(100000.0)
	// Claimed actuals on earlier occurrences: 108 / 112 / 114 -> average 111.333...
	for _, claim := range []struct {
		id, day, occurrence string
		amount              float64
	}{
		{"rent-1", "2026-08-21T12:00:00Z", "2026-08-20", 108},
		{"rent-2", "2026-09-21T12:00:00Z", "2026-09-20", 112},
		{"rent-3", "2026-10-21T12:00:00Z", "2026-10-20", 114},
	} {
		tx := payment(claim.id, claim.amount, claim.day)
		tx.Name = "Rent"
		tx.Claim = &types.TransactionClaim{ScheduleID: "rent", OccurrenceDate: types.IsoDate(claim.occurrence)}
		model.Transactions = append(model.Transactions, tx)
	}
	settings := &types.SafeSpendingSettings{
		CashAccountIDs:    []string{"checking"},
		BillScheduleIDs:   []string{"rent"},
		IncomeScheduleIDs: []string{"salary"},
	}
	summary := BuildAtCut(model, settings, nil, stamp("2026-11-14T12:00:00Z"))
	// Find the upcoming rent bill on 2026-11-20.
	var billAmount *float64
	for i := range summary.Bills {
		if summary.Bills[i].Date == "2026-11-20" {
			billAmount = summary.Bills[i].Amount
		}
	}
	if billAmount == nil {
		t.Fatalf("no rent bill on 2026-11-20; bills=%+v horizon... cash=%+v", summary.Bills, summary.Cash)
	}
	want := (108.0 + 112.0 + 114.0) / 3
	if *billAmount < want-0.01 || *billAmount > want+0.01 {
		t.Fatalf("bill amount = %v, want average %v (not fallback 250)", *billAmount, want)
	}
}
