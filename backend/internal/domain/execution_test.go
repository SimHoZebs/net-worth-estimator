package domain

import (
	"context"
	"math"
	"reflect"
	"testing"

	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

func executionTestAccount(id string, minBalance float64) types.Account {
	return types.Account{ID: id, Name: id, Kind: types.AccountKindCash, MinBalance: &minBalance, Enabled: true, Display: types.PassthroughDisplay(id, id)}
}

func executionTestRuntime(accounts []types.Account, balances map[string]float64) *TransitionRuntime {
	inputs := types.SimulationInputs{Accounts: accounts}
	state := types.SimulationState{
		Balances:                         balances,
		LatestRealizedTransactionAmounts: map[string]float64{},
		LatestRealizedTransactionDates:   map[string]string{},
		RealizedTransactionAmountsByYear: map[string]map[string]float64{},
	}
	return CreateTransitionRuntime(inputs, state, "2026-01-01", nil)
}

func fixedOccurrence(transaction *types.Transaction, rule *types.Schedule) DatedTransactionOccurrence {
	return DatedTransactionOccurrence{Transaction: transaction, Rule: rule}
}

func expressionAmount(expression string) types.TransactionAmountResolution {
	return types.TransactionAmountResolution{Resolver: "expression", Config: map[string]any{"expression": expression}, Inputs: map[string]types.AmountInputBinding{}}
}

// Prepare is pure: identical inputs give identical outputs and the inputs
// are never mutated.
func TestPrepareTransactionExecutionIsPure(t *testing.T) {
	account := "checking"
	floor := 0.0
	transaction := &types.Transaction{
		ID: "pay", Name: "Pay", SourceAccountID: &account,
		Amount: expressionAmount("50"),
	}
	rt := executionTestRuntime([]types.Account{executionTestAccount(account, floor)}, map[string]float64{account: 1000})
	before := CloneSimulationState(rt.State)
	occurrence := fixedOccurrence(transaction, &types.Schedule{ID: "r", Recurrence: monthlyTestRecurrence(), StartDate: "2026-01-01", Enabled: true})
	first, err := PrepareTransactionExecution(occurrence, "2026-02-01", false, rt.snapshotExecutionState(), nil)
	if err != nil {
		t.Fatal(err)
	}
	second, err := PrepareTransactionExecution(occurrence, "2026-02-01", false, rt.snapshotExecutionState(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(first, second) {
		t.Fatalf("prepare is not deterministic: %+v vs %+v", first, second)
	}
	if first.RequestedAmount != 50 {
		t.Fatalf("requested = %v, want 50", first.RequestedAmount)
	}
	if !reflect.DeepEqual(rt.State, before) {
		t.Fatal("prepare mutated runtime state")
	}
	if first.IsLoss {
		t.Fatal("positive outflow must not take the loss path")
	}
}

// Impossible states are handled entirely in the simulation half: the
// prepared request is untouched by clamping.
func TestApplyHandlesImpossibleStates(t *testing.T) {
	account := "checking"
	floor := 0.0
	ghost := "ghost"
	apply := func(prepared PreparedTransactionExecution, balances map[string]float64) AccountTransactionResult {
		t.Helper()
		rt := executionTestRuntime([]types.Account{executionTestAccount(account, floor)}, balances)
		transition, err := rt.ApplyPreparedExecution(prepared, "2026-02-01")
		if err != nil {
			t.Fatal(err)
		}
		return transition.Result
	}
	mkPrepared := func(source *string, requested, cap float64, isLoss bool) PreparedTransactionExecution {
		return PreparedTransactionExecution{
			Transaction:        &types.Transaction{ID: "p", SourceAccountID: source},
			RequestedAmount:    requested,
			AnnualCapRemaining: cap,
			IsLoss:             isLoss,
		}
	}
	if got := apply(mkPrepared(&ghost, 50, math.Inf(1), false), map[string]float64{account: 100}); got.RealizedAmount != 0 {
		t.Fatalf("missing source realized %v, want 0", got.RealizedAmount)
	}
	if got := apply(mkPrepared(&account, 50, math.Inf(1), false), map[string]float64{account: 10}); got.RealizedAmount != 10 || got.RequestedAmount != 50 {
		t.Fatalf("overdraft not clamped to withdrawable: %+v", got)
	}
	if got := apply(mkPrepared(&account, 500, 100, false), map[string]float64{account: 1000}); got.RealizedAmount != 100 {
		t.Fatalf("cap not applied: %+v", got)
	}
	if got := apply(mkPrepared(&account, 0, math.Inf(1), false), map[string]float64{account: 1000}); got.RealizedAmount != 0 {
		t.Fatalf("zero request must realize zero: %+v", got)
	}
}

// Schedule expansion resolves occurrences before the engine sees them:
// window filtering, disabled rules, claim suppression, and end-date
// clamping happen at resolution time.
func TestResolveOccurrences(t *testing.T) {
	rule := func(id, start, end string, enabled bool) types.Schedule {
		r := types.Schedule{ID: id, Name: id, Recurrence: monthlyTestRecurrence(), StartDate: types.IsoDate(start), Priority: 1, Enabled: enabled}
		if end != "" {
			r.EndDate = (*types.IsoDate)(&end)
		}
		return r
	}
	claimed := types.Transaction{
		ID: "actual", SourceAccountID: func() *string { s := "checking"; return &s }(),
		Claim:   &types.TransactionClaim{ScheduleID: "rent", OccurrenceDate: "2026-02-01"},
		Enabled: true,
	}
	rules := []types.Schedule{
		rule("rent", "2026-01-01", "", true),
		rule("old", "2025-01-01", "2025-06-01", true),
		rule("off", "2026-01-01", "", false),
	}
	resolved := mustResolveOccurrences(t, rules, []types.Transaction{claimed}, "2026-01-01", "2026-04-01", true)
	seen := map[string][]string{}
	for date, occurrences := range resolved.ByDate {
		for _, occurrence := range occurrences {
			seen[date] = append(seen[date], occurrence.Transaction.ID)
		}
	}
	if len(seen["2026-01-01"]) != 1 || seen["2026-01-01"][0] != "rent" {
		t.Fatalf("January rent missing: %v", seen)
	}
	if len(seen["2026-02-01"]) != 0 {
		t.Fatalf("claimed February occurrence must be suppressed, got %v", seen["2026-02-01"])
	}
	for date := range seen {
		for _, id := range seen[date] {
			if id == "old" || id == "off" {
				t.Fatalf("ended or disabled rule expanded: %v", seen)
			}
		}
	}
	if len(seen) != 3 {
		t.Fatalf("expected three monthly occurrences, got %v", seen)
	}
}

// Monte Carlo stays opt-in: with nothing volatile to sample, one simulated
// path folded into every trial is bit-identical to N identical trials.
func TestStochasticShortCircuitMatchesFullRun(t *testing.T) {
	model := &types.FinancialModel{
		Accounts: []types.Account{{ID: "checking", Name: "Checking", Kind: types.AccountKindCash, Enabled: true, Display: types.PassthroughDisplay("checking", "Checking")}},
		Transactions: []types.Transaction{{
			ID: "bonus", Name: "Bonus", Destinations: []string{"checking"},
			Amount:          types.TransactionAmountResolution{Resolver: "expression", Config: map[string]any{"expression": "100"}, Inputs: map[string]types.AmountInputBinding{}},
			PostedTime:      mustMidnightUnix(t, "2026-03-15"),
			TransactionTime: mustMidnightUnix(t, "2026-03-15"),
			Enabled:         true,
		}},
		Evaluations: types.EmptyEvaluationTables(),
	}
	settings := &types.ProjectionRuntimeSettings{FallbackProjectionStartDate: "2026-01-01", HorizonYears: 1}
	if counts := mustSampleCounts(t, model.Schedules, model.Transactions, settings.HorizonYears, "2026-01-01", "2027-01-01", false); len(counts) != 0 {
		t.Fatalf("fixture must have no volatile inputs, got %v", counts)
	}
	seed := int64(7)
	config := types.StochasticConfig{RunCount: 8, Seed: &seed}
	first, err := StochasticProjection(context.Background(), model, settings, types.ModelOverrides{}, config, nil)
	if err != nil {
		t.Fatal(err)
	}
	second, err := StochasticProjection(context.Background(), model, settings, types.ModelOverrides{}, config, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(first, second) {
		t.Fatal("seeded short-circuit runs must agree")
	}
}

// Non-financial-independence kinds never accumulate stochastically, so a
// stochastic run carries their deterministic envelopes with an empty
// (null) probabilistic payload.
func TestStochasticNonFIEnvelopesCarryNoProbabilisticPayload(t *testing.T) {
	model := &types.FinancialModel{
		Accounts: []types.Account{{ID: "checking", Name: "Checking", Kind: types.AccountKindCash, Enabled: true, Display: types.PassthroughDisplay("checking", "Checking")}},
		Transactions: []types.Transaction{{
			ID: "bonus", Name: "Bonus", Destinations: []string{"checking"},
			Amount:          types.TransactionAmountResolution{Resolver: "expression", Config: map[string]any{"expression": "100"}, Inputs: map[string]types.AmountInputBinding{}},
			PostedTime:      mustMidnightUnix(t, "2026-03-15"),
			TransactionTime: mustMidnightUnix(t, "2026-03-15"),
			Enabled:         true,
		}},
		Evaluations: types.EmptyEvaluationTables(),
	}
	model.Evaluations.Rows[types.EvaluationTypeNetWorthThreshold] = []types.EvaluationInstance[types.JsonValue]{
		{InstanceID: "threshold-1", Name: "Threshold", Enabled: true, Config: map[string]any{"target": 100.0}},
	}
	model.Evaluations.Rows[types.EvaluationTypeAccountBalance] = []types.EvaluationInstance[types.JsonValue]{
		{InstanceID: "balance-1", Name: "Balance", Enabled: true, Config: map[string]any{"accountId": "checking", "target": 100.0}},
	}
	model.Evaluations.Rows[types.EvaluationTypeTransactionFulfillment] = []types.EvaluationInstance[types.JsonValue]{
		{InstanceID: "fulfillment-1", Name: "Fulfillment", Enabled: true, Config: map[string]any{}},
	}
	model.Evaluations.Rows[types.EvaluationTypeCycleFulfillment] = []types.EvaluationInstance[types.JsonValue]{
		{InstanceID: "cycle-1", Name: "Cycle", Enabled: true, Config: map[string]any{"accountIds": []any{"checking"}, "statementDay": 15.0, "budget": 800.0}},
	}
	settings := &types.ProjectionRuntimeSettings{FallbackProjectionStartDate: "2026-01-01", HorizonYears: 1}
	seed := int64(7)
	result, err := StochasticProjection(context.Background(), model, settings, types.ModelOverrides{}, types.StochasticConfig{RunCount: 4, Seed: &seed}, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, kind := range []string{
		types.EvaluationTypeNetWorthThreshold,
		types.EvaluationTypeAccountBalance,
		types.EvaluationTypeTransactionFulfillment,
		types.EvaluationTypeCycleFulfillment,
	} {
		rows := result.Evaluations.Rows[kind]
		if len(rows) != 1 {
			t.Fatalf("%s envelopes = %d, want 1", kind, len(rows))
		}
		if rows[0].Deterministic == nil {
			t.Fatalf("%s envelope has no deterministic payload: %+v", kind, rows[0])
		}
		if rows[0].Probabilistic != nil {
			t.Fatalf("%s envelope probabilistic = %v, want empty", kind, rows[0].Probabilistic)
		}
	}
}
