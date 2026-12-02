package domain

import (
	"testing"

	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

// Preparation replays recorded history exactly once per call: one
// chronological pass produces the recorded balance baseline, historical
// rows, and modeled transaction ledgers together.
func TestHistoryPreparationRunsOneReplay(t *testing.T) {
	end := "2026-12-31"
	account := "checking"
	model := &types.FinancialModel{
		Accounts: []types.Account{cashAccount(account)},
		Checkpoints: []types.Checkpoint{{
			AccountID: account, Balance: 1000, Source: "user", ObservedAt: unixAt(10, 9),
		}},
		Transactions: []types.Transaction{
			{ID: "spend", Name: "Spend", SourceAccountID: &account, Amount: expenseAmount("25"), TransactionTime: unixAt(10, 8), PostedTime: unixAt(10, 8), Enabled: true},
		},
		Schedules: []types.Schedule{{
			ID: "bill", Name: "Bill", SourceAccountID: &account, Amount: expenseAmount("100"),
			Recurrence: monthlyTestRecurrence(), StartDate: "2026-03-11", EndDate: &end, Enabled: true,
		}},
		Evaluations: types.EmptyEvaluationTables(),
	}
	settings := &types.ProjectionRuntimeSettings{FallbackProjectionStartDate: "2026-03-12", HorizonYears: 1, Evaluations: types.EmptyEvaluationTables()}

	historyReplayPasses.Store(0)
	if _, err := PrepareSimulationRequest(model, settings, types.ModelOverrides{}, nil); err != nil {
		t.Fatal(err)
	}
	if got := historyReplayPasses.Load(); got != 1 {
		t.Fatalf("PrepareSimulationRequest replay passes = %d, want 1", got)
	}

	historyReplayPasses.Store(0)
	if _, err := ResolveCurrentPosition(model, "2026-03-12", types.ModelOverrides{}); err != nil {
		t.Fatal(err)
	}
	if got := historyReplayPasses.Load(); got != 1 {
		t.Fatalf("ResolveCurrentPosition replay passes = %d, want 1", got)
	}

	historyReplayPasses.Store(0)
	if _, _, err := HistoricalProjectionRows(model, settings, types.ModelOverrides{}); err != nil {
		t.Fatal(err)
	}
	if got := historyReplayPasses.Load(); got != 1 {
		t.Fatalf("HistoricalProjectionRows replay passes = %d, want 1", got)
	}

	historyReplayPasses.Store(0)
	if _, err := NoopCheckpointKeys(model, "2026-03-12"); err != nil {
		t.Fatal(err)
	}
	if got := historyReplayPasses.Load(); got != 1 {
		t.Fatalf("NoopCheckpointKeys replay passes = %d, want 1", got)
	}
}
