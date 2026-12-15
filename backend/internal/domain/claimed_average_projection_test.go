package domain

import (
	"math"
	"testing"

	"github.com/simhozebs/net-worth-estimator/backend/internal/money"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

// A claimed-average schedule projects future occurrences at the robust
// average of claimed actuals before the occurrence date, not the fallback.
func TestClaimedAverageProjectionUsesClaimedActuals(t *testing.T) {
	account := "checking"
	schedule := types.Schedule{
		ID: "sub", Name: "Subscription", SourceAccountID: &account,
		Amount:     claimedAverageAmount(500), // fallback far from claimed actuals
		Recurrence: monthlyTestRecurrence(), StartDate: "2026-01-01", Enabled: true,
	}
	claimedAmount := func(v string) types.TransactionAmountResolution {
		return types.TransactionAmountResolution{Resolver: "expression", Config: map[string]any{"expression": v}, Inputs: map[string]types.AmountInputBinding{}}
	}
	claimedTx := func(id, day, occurrence, amount string) types.Transaction {
		stamp := MustParseIsoDate(day).Unix() + 12*3600
		return types.Transaction{
			ID: id, Name: "Subscription", SourceAccountID: &account,
			Amount: claimedAmount(amount), PostedTime: stamp, TransactionTime: stamp, Enabled: true,
			Claim: &types.TransactionClaim{ScheduleID: schedule.ID, OccurrenceDate: types.IsoDate(occurrence)},
		}
	}
	model := types.SimulationInputs{
		Accounts: []types.Account{cashAccount(account)},
		Transactions: []types.Transaction{
			claimedTx("t1", "2026-01-02", "2026-01-01", "108"),
			claimedTx("t2", "2026-02-02", "2026-02-01", "112"),
			claimedTx("t3", "2026-03-02", "2026-03-01", "114"),
		},
		Schedules: []types.Schedule{schedule},
	}
	runtime := CreateTransitionRuntime(model, SimulationState{Balances: map[string]float64{account: 100000}}, "2026-01-01", nil)
	instance := types.Transaction{ID: schedule.ID, Name: schedule.Name, SourceAccountID: &account, Amount: schedule.Amount, Enabled: true}
	occurrence := DatedTransactionOccurrence{Transaction: &instance, Rule: &schedule}

	// Future occurrence after all claims: average of 108/112/114 = 111.333..., not fallback 500.
	_, prepared, err := runtime.ExecuteTransactionWithPrepared(occurrence, "2026-05-01", false)
	if err != nil {
		t.Fatalf("execute future occurrence: %v", err)
	}
	want := (108.0 + 112.0 + 114.0) / 3
	if math.Abs(prepared.RequestedAmount-want) > 1e-9 {
		t.Fatalf("requested = %v, want average %v (not fallback)", prepared.RequestedAmount, want)
	}

	// Claims after D do not affect occurrence D: on 2026-02-15 only claims
	// before 2026-02-15 count (108 + 112), claim on 2026-03-01 is invisible.
	runtime2 := CreateTransitionRuntime(model, SimulationState{Balances: map[string]float64{account: 100000}}, "2026-01-01", nil)
	_, prepared2, err := runtime2.ExecuteTransactionWithPrepared(occurrence, "2026-02-15", false)
	if err != nil {
		t.Fatalf("execute mid occurrence: %v", err)
	}
	wantMid := (108.0 + 112.0) / 2
	if math.Abs(prepared2.RequestedAmount-wantMid) > 1e-9 {
		t.Fatalf("requested on 2026-02-15 = %v, want %v (claims after D ignored)", prepared2.RequestedAmount, wantMid)
	}
}

// Full projection: claimed-average schedule occurrences are priced at the average.
func TestClaimedAverageFullProjection(t *testing.T) {
	account := "checking"
	schedule := types.Schedule{
		ID: "sub", Name: "Subscription", SourceAccountID: &account,
		Amount:     claimedAverageAmount(500),
		Recurrence: monthlyTestRecurrence(), StartDate: "2026-01-01", Enabled: true,
	}
	claimedAmount := func(v string) types.TransactionAmountResolution {
		return types.TransactionAmountResolution{Resolver: "expression", Config: map[string]any{"expression": v}, Inputs: map[string]types.AmountInputBinding{}}
	}
	claimedTx := func(id, day, occurrence, amount string) types.Transaction {
		stamp := MustParseIsoDate(day).Unix() + 12*3600
		return types.Transaction{
			ID: id, Name: "Subscription", SourceAccountID: &account,
			Amount: claimedAmount(amount), PostedTime: stamp, TransactionTime: stamp, Enabled: true,
			Claim: &types.TransactionClaim{ScheduleID: schedule.ID, OccurrenceDate: types.IsoDate(occurrence)},
		}
	}
	model := &types.FinancialModel{
		Accounts: []types.Account{cashAccount(account)},
		Transactions: []types.Transaction{
			claimedTx("t1", "2026-01-02", "2026-01-01", "108"),
			claimedTx("t2", "2026-02-02", "2026-02-01", "112"),
			claimedTx("t3", "2026-03-02", "2026-03-01", "114"),
		},
		Schedules:    []types.Schedule{schedule},
		Evaluations:  types.EmptyEvaluationTables(),
		Checkpoints:  []types.Checkpoint{},
		PaymentTerms: []types.PaymentTerms{},
	}
	settings := &types.ProjectionRuntimeSettings{
		FallbackProjectionStartDate: "2026-04-01", HorizonYears: 1,
	}
	_, result, err := ProjectCore(model, settings, types.EmptyModelOverrides(), nil, nil, true)
	if err != nil {
		t.Fatalf("project: %v", err)
	}
	want := (108.0 + 112.0 + 114.0) / 3
	found := 0
	for _, event := range result.TransactionEvents {
		if event.Origin.TransactionID != schedule.ID {
			continue
		}
		if string(event.Date) < "2026-04-01" {
			continue // history occurrences before projection start
		}
		found++
		// Public events round to cents; the amount is the average, not the fallback.
		if event.RequestedAmount != money.Round(want) {
			t.Fatalf("event %s requested = %v, want rounded average %v (not fallback 500)", event.Date, event.RequestedAmount, money.Round(want))
		}
	}
	if found == 0 {
		t.Fatalf("no projected schedule occurrences found; events=%+v", result.TransactionEvents)
	}
}
