package domain

import (
	"reflect"
	"testing"

	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

func TestEqualTimeTransactionExecutionDoesNotDependOnIdentity(t *testing.T) {
	account := "checking"
	floor := 0.0
	amount := types.TransactionAmountResolution{Resolver: "expression", Config: map[string]any{"expression": "10"}, Inputs: map[string]types.AmountInputBinding{}}
	model := &types.FinancialModel{
		Accounts:    []types.Account{{ID: account, Name: "Checking", Kind: types.AccountKindCash, MinBalance: &floor, Enabled: true}},
		Checkpoints: []types.Checkpoint{{AccountID: account, Balance: 0, ObservedAt: 1767311999}, {AccountID: account, ObservedAt: 1767398399, Balance: 10}},
		Transactions: []types.Transaction{
			{ID: "z-inflow", Name: "Inflow", Destinations: []string{account}, Amount: amount, PostedTime: mustMidnightUnix(t, "2026-01-02"), TransactionTime: mustMidnightUnix(t, "2026-01-02"), ExecutionOrder: 2, Enabled: true},
			{ID: "a-outflow", Name: "Outflow", SourceAccountID: &account, Amount: amount, PostedTime: mustMidnightUnix(t, "2026-01-02"), TransactionTime: mustMidnightUnix(t, "2026-01-02"), ExecutionOrder: 1, Enabled: true},
		},
		Evaluations: types.EmptyEvaluationTables(),
	}
	appliedBefore, err := applyChronologicalHistoryUnified(model, "2026-01-03", mustDayCloseUnix(t, "2026-01-03"))
	if err != nil {
		t.Fatal(err)
	}
	before := appliedBefore.snapshots
	model.Transactions[0].ID = "01900000-0000-7000-8000-000000000001"
	model.Transactions[1].ID = "01900000-0000-7000-8000-000000000002"
	appliedAfter, err := applyChronologicalHistoryUnified(model, "2026-01-03", mustDayCloseUnix(t, "2026-01-03"))
	if err != nil {
		t.Fatal(err)
	}
	after := appliedAfter.snapshots
	if !reflect.DeepEqual(before, after) {
		t.Fatal("identity replacement changed historical balances")
	}
	// The final checkpoint resets the account to its authoritative total.
	if got := after[len(after)-1].Balances[account]; got != 10 {
		t.Fatalf("final checkpoint reset = %v, want 10", got)
	}
	// Projection execution shares history's ordering, even if display position differs.
	resolved := mustResolveOccurrences(t, nil, model.Transactions, "2026-01-02", "2026-01-02", true)
	occurrences := resolved.ByDate["2026-01-02"]
	sortOccurrences(occurrences)
	if occurrences[0].Transaction.ExecutionOrder != 1 {
		t.Fatal("projection order differs from history order")
	}
}
