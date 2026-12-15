package domain

import (
	"math"
	"testing"

	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

func cycleEvent(date, transactionID, accountID string, delta float64, sequence int) types.TransactionEvent {
	return types.TransactionEvent{
		Date:            types.IsoDate(date),
		Sequence:        sequence,
		Origin:          types.TransactionOrigin{TransactionID: transactionID},
		RequestedAmount: math.Abs(delta),
		RealizedAmount:  math.Abs(delta),
		AccountDeltas:   []types.TransactionAccountDelta{{AccountID: accountID, Delta: delta}},
	}
}

func cyclePath(start string, transactions []types.Transaction, events []types.TransactionEvent, buckets map[string]map[string]float64) *types.ProjectionPath {
	path := &types.ProjectionPath{
		TransactionEvents:   events,
		EffectiveModel:      types.FinancialModel{Transactions: transactions},
		ProjectionStartDate: types.IsoDate(start),
		ProjectionEndDate:   types.IsoDate("2027-09-20"),
	}
	path.ProjectionStartTransactionState.RealizedTransactionAmountsByYear = buckets
	return path
}

func TestParseCycleFulfillmentConfigDiagnostics(t *testing.T) {
	const accountsErr = "Cycle fulfillment must list at least one account."
	const dayErr = "Cycle fulfillment statementDay must be an integer between 1 and 28."
	const budgetErr = "Cycle fulfillment budget must be a finite number at or above zero."
	cases := []struct {
		name    string
		config  any
		wantErr string
	}{
		{"valid", map[string]any{"accountIds": []any{"prime_card", "ultimate_card"}, "statementDay": 15.0, "budget": 800.0}, ""},
		{"zero budget allowed", map[string]any{"accountIds": []any{"prime_card"}, "statementDay": 1.0, "budget": 0.0}, ""},
		{"missing accounts", map[string]any{"statementDay": 15.0, "budget": 800.0}, accountsErr},
		{"empty accounts", map[string]any{"accountIds": []any{}, "statementDay": 15.0, "budget": 800.0}, accountsErr},
		{"null accounts", map[string]any{"accountIds": nil, "statementDay": 15.0, "budget": 800.0}, accountsErr},
		{"blank account", map[string]any{"accountIds": []any{""}, "statementDay": 15.0, "budget": 800.0}, accountsErr},
		{"missing statement day", map[string]any{"accountIds": []any{"prime_card"}, "budget": 800.0}, dayErr},
		{"statement day zero", map[string]any{"accountIds": []any{"prime_card"}, "statementDay": 0.0, "budget": 800.0}, dayErr},
		{"statement day 29", map[string]any{"accountIds": []any{"prime_card"}, "statementDay": 29.0, "budget": 800.0}, dayErr},
		{"statement day fractional", map[string]any{"accountIds": []any{"prime_card"}, "statementDay": 15.5, "budget": 800.0}, dayErr},
		{"statement day string", map[string]any{"accountIds": []any{"prime_card"}, "statementDay": "15", "budget": 800.0}, dayErr},
		{"missing budget", map[string]any{"accountIds": []any{"prime_card"}, "statementDay": 15.0}, budgetErr},
		{"negative budget", map[string]any{"accountIds": []any{"prime_card"}, "statementDay": 15.0, "budget": -1.0}, budgetErr},
		{"non-numeric budget", map[string]any{"accountIds": []any{"prime_card"}, "statementDay": 15.0, "budget": "800"}, budgetErr},
		{"nan budget", map[string]any{"accountIds": []any{"prime_card"}, "statementDay": 15.0, "budget": math.NaN()}, budgetErr},
		{"not an object", "prime_card", "Cycle fulfillment configuration must be an object."},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			_, err := ParseCycleFulfillmentConfig(testCase.config)
			if testCase.wantErr == "" {
				if err != nil {
					t.Fatalf("expected no error, got %v", err)
				}
				return
			}
			if err == nil || err.Error() != testCase.wantErr {
				t.Fatalf("error = %v, want %q", err, testCase.wantErr)
			}
		})
	}
}

func TestParseCycleFulfillmentConfig(t *testing.T) {
	parsed, err := ParseCycleFulfillmentConfig(map[string]any{"accountIds": []any{"prime_card", "prime_card", "ultimate_card"}, "statementDay": 15.0, "budget": 800.0})
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if len(parsed.AccountIDs) != 2 || parsed.AccountIDs[0] != "prime_card" || parsed.AccountIDs[1] != "ultimate_card" || parsed.StatementDay != 15 || parsed.Budget != 800 {
		t.Fatalf("parsed = %+v", parsed)
	}
}

// A cycle evaluation pointing at an account the model does not contain is
// a runtime warning, not a validation error.
func TestDanglingCycleFulfillmentEvaluationWarnsAtRuntime(t *testing.T) {
	model := &types.FinancialModel{
		SourcePath: "test",
		Accounts: []types.Account{
			{ID: "checking", Name: "Checking", Kind: types.AccountKindCash, Enabled: true},
			{ID: "excluded-card", Name: "Excluded Card", Kind: types.AccountKindDebt, Enabled: false},
		},
		Checkpoints:  []types.Checkpoint{},
		Transactions: []types.Transaction{},
		Evaluations: types.EvaluationTables{Rows: map[string][]types.EvaluationInstance[types.JsonValue]{
			types.EvaluationTypeCycleFulfillment: {{
				InstanceID: "ghost-cycle",
				Name:       "Ghost",
				Enabled:    true,
				Config:     map[string]any{"accountIds": []any{"does-not-exist"}, "statementDay": 15.0, "budget": 100.0},
			}},
		}},
	}
	for _, issue := range ValidateFinancialModel(model) {
		if issue.Code == "evaluation.cycleFulfillment.accountId.invalid" {
			t.Fatalf("dangling reference must not be a validation error, got %+v", issue)
		}
	}
	definition, ok := evaluationRegistryInstance.Get(types.EvaluationTypeCycleFulfillment)
	if !ok || definition.DiagnoseConfig == nil {
		t.Fatal("cycle definition must diagnose missing accounts")
	}
	ctx := &ReaderContext{Timeline: &types.EvaluationTimeline{EffectiveModel: *model}}
	diagnostics := definition.DiagnoseConfig(ctx, types.CycleFulfillmentConfig{AccountIDs: []string{"does-not-exist"}, StatementDay: 15, Budget: 100})
	found := false
	for _, diagnostic := range diagnostics {
		if diagnostic.Code == "cycle-fulfillment.account.missing" && diagnostic.Severity == "warning" {
			found = true
			if diagnostic.Message != "A selected account no longer exists." {
				t.Fatalf("missing-account message = %q, want no raw account id", diagnostic.Message)
			}
			if len(diagnostic.RelatedAccountIDs) != 1 || diagnostic.RelatedAccountIDs[0] != "does-not-exist" {
				t.Fatalf("missing-account related ids = %v, want [does-not-exist]", diagnostic.RelatedAccountIDs)
			}
		}
	}
	if !found {
		t.Fatalf("expected a missing-account runtime warning, got %+v", diagnostics)
	}

	disabledDiagnostics := definition.DiagnoseConfig(ctx, types.CycleFulfillmentConfig{AccountIDs: []string{"excluded-card"}, StatementDay: 15, Budget: 100})
	found = false
	for _, diagnostic := range disabledDiagnostics {
		if diagnostic.Code == "cycle-fulfillment.account.disabled" && diagnostic.Severity == "warning" {
			found = true
			if diagnostic.Message != "A selected account is excluded, so its cycle spend is not tracked." {
				t.Fatalf("disabled-account message = %q, want no raw account id", diagnostic.Message)
			}
			if len(diagnostic.RelatedAccountIDs) != 1 || diagnostic.RelatedAccountIDs[0] != "excluded-card" {
				t.Fatalf("disabled-account related ids = %v, want [excluded-card]", diagnostic.RelatedAccountIDs)
			}
		}
	}
	if !found {
		t.Fatalf("expected a disabled-account runtime warning, got %+v", disabledDiagnostics)
	}
}

// A valid cycle evaluation must not raise an account reference issue for its own
// table.
func TestValidateFinancialModelAcceptsLiveCycleFulfillmentEvaluation(t *testing.T) {
	model := &types.FinancialModel{
		SourcePath: "test",
		Accounts: []types.Account{
			{ID: "prime_card", Name: "Prime Card", Kind: types.AccountKindDebt, Enabled: true},
		},
		Checkpoints:  []types.Checkpoint{},
		Transactions: []types.Transaction{},
		Evaluations: types.EvaluationTables{Rows: map[string][]types.EvaluationInstance[types.JsonValue]{
			types.EvaluationTypeCycleFulfillment: {{
				InstanceID: "prime-cycle",
				Name:       "Prime cycle",
				Enabled:    true,
				Config:     map[string]any{"accountIds": []any{"prime_card"}, "statementDay": 15.0, "budget": 800.0},
			}},
		}},
	}
	for _, issue := range ValidateFinancialModel(model) {
		if issue.Code == "evaluation.cycleFulfillment.accountId.invalid" || issue.Code == "evaluation.config.invalid" {
			t.Fatalf("unexpected cycle issue: %+v", issue)
		}
	}
}

func TestResolveStatementCycleAnchors(t *testing.T) {
	start, exclusive := resolveStatementCycle("2026-09-20", 15)
	if start != "2026-09-15" || exclusive != "2026-10-15" {
		t.Fatalf("got %s/%s", start, exclusive)
	}
	start, exclusive = resolveStatementCycle("2026-09-10", 15)
	if start != "2026-08-15" || exclusive != "2026-09-15" {
		t.Fatalf("got %s/%s", start, exclusive)
	}
}

func TestEvaluateCycleFulfillmentSumsRecordedAndScheduled(t *testing.T) {
	card := "prime_card"
	transactions := []types.Transaction{{
		ID: "charge-sep-16", Name: "Groceries", SourceAccountID: &card,
		PostedTime: 1789516800, TransactionTime: 1789516800, Enabled: true,
	}}
	buckets := map[string]map[string]float64{"charge-sep-16": {"2026": 60}}
	events := []types.TransactionEvent{
		cycleEvent("2026-09-10", "before-window", card, -999, 1),
		cycleEvent("2026-09-22", "charge-sep-22", card, -40, 2),
		cycleEvent("2026-09-23", "payment", card, 200, 3),
		cycleEvent("2026-10-20", "after-window", card, -500, 4),
	}
	path := cyclePath("2026-09-20", transactions, events, buckets)
	result := EvaluateCycleFulfillmentTimeline(types.TimelineFromPath(path), types.CycleFulfillmentConfig{AccountIDs: []string{card}, StatementDay: 15, Budget: 800})
	if result.CycleStart != "2026-09-15" || result.CycleEnd != "2026-10-14" {
		t.Fatalf("window = %s/%s", result.CycleStart, result.CycleEnd)
	}
	if result.WindowStart != "2026-09-20" {
		t.Fatalf("windowStart = %s", result.WindowStart)
	}
	if result.RecordedSpend != 60 || result.ScheduledSpend != 40 || result.Spent != 100 {
		t.Fatalf("spend = recorded %v scheduled %v total %v", result.RecordedSpend, result.ScheduledSpend, result.Spent)
	}
	if !result.WithinBudget || result.Shortfall != 0 {
		t.Fatalf("expected within budget, got %+v", result)
	}
	if result.DaysLeft != 25 || result.DaysTotal != 30 {
		t.Fatalf("days = left %d total %d", result.DaysLeft, result.DaysTotal)
	}
}

func TestEvaluateCycleFulfillmentCombinesAccountSet(t *testing.T) {
	// One total budget covers both cards: spend sums across the set while
	// payments into either card stay out.
	events := []types.TransactionEvent{
		cycleEvent("2026-09-22", "prime-charge", "prime_card", -300, 1),
		cycleEvent("2026-09-23", "ultimate-charge", "ultimate_card", -250, 2),
		cycleEvent("2026-09-24", "payment", "prime_card", 1000, 3),
		cycleEvent("2026-09-25", "other-card", "other_card", -999, 4),
	}
	path := cyclePath("2026-09-20", nil, events, map[string]map[string]float64{})
	result := EvaluateCycleFulfillmentTimeline(types.TimelineFromPath(path), types.CycleFulfillmentConfig{AccountIDs: []string{"prime_card", "ultimate_card"}, StatementDay: 15, Budget: 800})
	if result.Spent != 550 {
		t.Fatalf("spent = %v, want 550", result.Spent)
	}
	if !result.WithinBudget {
		t.Fatalf("expected within budget, got %+v", result)
	}
	if len(result.AccountIDs) != 2 {
		t.Fatalf("accountIds = %v", result.AccountIDs)
	}
}

func TestEvaluateCycleFulfillmentSkipsStartDateDoubleCount(t *testing.T) { // A start-date occurrence covered by a transaction event (no checkpoint
	// suppression) must count once, through the event.
	card := "prime_card"
	transactions := []types.Transaction{{
		ID: "charge-start", Name: "Start charge", SourceAccountID: &card,
		PostedTime: 1789862400, TransactionTime: 1789862400, Enabled: true,
	}}
	buckets := map[string]map[string]float64{"charge-start": {"2026": 25}}
	events := []types.TransactionEvent{cycleEvent("2026-09-20", "charge-start", card, -25, 1)}
	path := cyclePath("2026-09-20", transactions, events, buckets)
	result := EvaluateCycleFulfillmentTimeline(types.TimelineFromPath(path), types.CycleFulfillmentConfig{AccountIDs: []string{card}, StatementDay: 15, Budget: 800})
	if result.Spent != 25 {
		t.Fatalf("spent = %v, want 25", result.Spent)
	}
}

func TestEvaluateCycleFulfillmentReportsShortfall(t *testing.T) {
	card := "prime_card"
	events := []types.TransactionEvent{cycleEvent("2026-09-22", "big-charge", card, -900, 1)}
	path := cyclePath("2026-09-20", nil, events, map[string]map[string]float64{})
	result := EvaluateCycleFulfillmentTimeline(types.TimelineFromPath(path), types.CycleFulfillmentConfig{AccountIDs: []string{card}, StatementDay: 15, Budget: 800})
	if result.WithinBudget {
		t.Fatalf("expected over budget, got %+v", result)
	}
	if result.Shortfall != 100 || result.Remaining != -100 {
		t.Fatalf("shortfall = %v remaining = %v", result.Shortfall, result.Remaining)
	}
}

func TestCycleFulfillmentStatusUsesDeterministicOnly(t *testing.T) {
	definition, _ := evaluationRegistryInstance.Get(types.EvaluationTypeCycleFulfillment)
	if definition.CreateAccumulator != nil || definition.Accumulate != nil || definition.Finalize != nil || definition.ProbabilisticType != nil {
		t.Fatalf("cycle fulfillment must declare no stochastic accumulation: %+v", definition)
	}
	over := &CycleFulfillmentPathResult{WithinBudget: false, Spent: 900}
	under := &CycleFulfillmentPathResult{WithinBudget: true, Spent: 100}
	if status := definition.Status(under, nil); status != types.StatusSatisfied {
		t.Fatalf("deterministic status = %v", status)
	}
	if status := definition.Status(over, nil); status != types.StatusNotSatisfied {
		t.Fatalf("deterministic status = %v", status)
	}
}
