package safespending

import (
	"testing"

	"github.com/simhozebs/net-worth-estimator/backend/internal/domain"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

func claimedAverageFactModel() *types.FinancialModel {
	return &types.FinancialModel{
		Accounts: []types.Account{{ID: "checking", Kind: "cash", Enabled: true}},
		Schedules: []types.Schedule{{
			ID: "sub", Name: "sub", SourceAccountID: ptr("checking"),
			Amount: types.TransactionAmountResolution{
				Resolver: "expression",
				Config:   map[string]any{"expression": "amount"},
				Inputs: map[string]types.AmountInputBinding{
					"amount": {Source: types.AmountInputSourceProvider, Provider: domain.ClaimedAverageProvider, Arguments: map[string]any{"fallback": 250.0}},
				},
			},
			Recurrence: types.Recurrence{Unit: types.RecurrenceMonth, Interval: 1, MonthlyMode: types.RecurrenceMonthlyByDate},
			StartDate:  "2026-08-20", Enabled: true,
		}},
	}
}

func recordedClaimedAverageFact(id, at string) types.Transaction {
	tx := payment(id, 0, at)
	tx.Amount = types.TransactionAmountResolution{
		Resolver: "expression",
		Config:   map[string]any{"expression": "amount"},
		Inputs: map[string]types.AmountInputBinding{
			"amount": {Source: types.AmountInputSourceProvider, Provider: domain.ClaimedAverageProvider, Arguments: map[string]any{"fallback": 250.0}},
		},
	}
	return tx
}

// A recorded claimed-average fact is not rejected for lack of external
// evidence; it has no owning rule, so claimed-average resolves to its
// fallback through the shared path (same as a manual transaction).
func TestResolveFactClaimedAverageNotRejectedResolvesToFallback(t *testing.T) {
	a := newAmounts(claimedAverageFactModel(), map[string]float64{}, map[string]types.Checkpoint{})
	fact := recordedClaimedAverageFact("fact", "2026-11-01T12:00:00Z")
	value, err := a.resolveFact(fact)
	if err != nil {
		t.Fatalf("resolveFact rejected claimed-average fact: %v", err)
	}
	if value != 250 {
		t.Fatalf("value = %v, want fallback 250 for recorded fact", value)
	}
}
