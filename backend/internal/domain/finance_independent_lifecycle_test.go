package domain

import (
	"testing"

	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

// Finance-first lifecycle: ordinary records and historical current
// position work independently of every evaluation-owned check (config
// shape and instance identity), while simulation keeps full validation.
// Dangling evaluation references belong to no validation at all: they are
// runtime warnings on evaluation results.

func financeFixture(t *testing.T, kind string) *types.FinancialModel {
	t.Helper()
	model := observerFixture()
	switch kind {
	case "broken":
		model.Evaluations.Rows[types.EvaluationTypeNetWorthThreshold] = []types.EvaluationInstance[types.JsonValue]{{
			InstanceID: "broken-threshold", Name: "Broken", Enabled: true,
			Config: map[string]any{"target": "not-a-number"},
		}}
	case "dangling":
		model.Evaluations.Rows[types.EvaluationTypeAccountBalance] = []types.EvaluationInstance[types.JsonValue]{{
			InstanceID: "ghost-watch", Name: "Ghost", Enabled: true,
			Config: map[string]any{"accountId": "does-not-exist", "target": 100.0},
		}}
	case "duplicate":
		model.Evaluations.Rows[types.EvaluationTypeNetWorthThreshold] = []types.EvaluationInstance[types.JsonValue]{{
			InstanceID: "shared-id", Name: "First", Enabled: true,
			Config: map[string]any{"target": 100.0},
		}}
		model.Evaluations.Rows[types.EvaluationTypeAccountBalance] = []types.EvaluationInstance[types.JsonValue]{{
			InstanceID: "shared-id", Name: "Second", Enabled: true,
			Config: map[string]any{"accountId": "checking", "target": 100.0},
		}}
	default:
		t.Fatalf("unknown fixture kind %q", kind)
	}
	return model
}

func hasErrorCode(issues []types.ModelValidationIssue, code string) bool {
	for _, issue := range issues {
		if issue.Severity == types.SeverityError && issue.Code == code {
			return true
		}
	}
	return false
}

func hasAnyError(issues []types.ModelValidationIssue) bool {
	for _, issue := range issues {
		if issue.Severity == types.SeverityError {
			return true
		}
	}
	return false
}

func TestFinanceValidationIgnoresEveryEvaluationOwnedCheck(t *testing.T) {
	broken := financeFixture(t, "broken")
	if issues := ValidateFinanceModel(broken); hasAnyError(issues) {
		t.Fatalf("finance validation must pass with broken forecast config, got %+v", issues)
	}
	if issues := ValidateFinancialModel(broken); !hasErrorCode(issues, "evaluation.config.invalid") {
		t.Fatalf("full validation must still flag broken forecast config, got %+v", issues)
	}

	dangling := financeFixture(t, "dangling")
	if issues := ValidateFinanceModel(dangling); hasAnyError(issues) {
		t.Fatalf("finance validation must pass with dangling forecast reference, got %+v", issues)
	}
	// A dangling reference is a runtime warning, never a validation error,
	// so even full validation stays silent on it.
	if issues := ValidateFinancialModel(dangling); hasErrorCode(issues, "evaluation.accountBalance.accountId.invalid") || hasAnyError(issues) {
		t.Fatalf("full validation must not flag dangling forecast reference, got %+v", issues)
	}

	duplicate := financeFixture(t, "duplicate")
	if issues := ValidateFinanceModel(duplicate); hasAnyError(issues) {
		t.Fatalf("finance validation must pass with duplicate forecast ID, got %+v", issues)
	}
	if issues := ValidateFinancialModel(duplicate); !hasErrorCode(issues, "evaluation.instanceId.duplicate") {
		t.Fatalf("full validation must still flag duplicate forecast ID, got %+v", issues)
	}
}

func TestCurrentPositionIndependentOfEveryEvaluationOwnedCheck(t *testing.T) {
	models := map[string]*types.FinancialModel{
		"broken config": financeFixture(t, "broken"),
		"dangling ref":  financeFixture(t, "dangling"),
		"duplicate ID":  financeFixture(t, "duplicate"),
	}
	for name, model := range models {
		position, err := ResolveCurrentPosition(model, "2026-03-10T12:00:00Z", types.ModelOverrides{})
		if err != nil {
			t.Fatalf("%s: current position must not fail, got %v", name, err)
		}
		if got := position.Accounts[0].Balance; got != 900 {
			t.Fatalf("%s: current balance = %v, want 900", name, got)
		}
	}
}

func TestProjectionStillRejectsEveryEvaluationOwnedCheck(t *testing.T) {
	// Dangling references are runtime warnings now, so projection prep no
	// longer rejects for them; broken shapes and duplicate IDs still do.
	models := map[string]struct {
		model *types.FinancialModel
		code  string
	}{
		"broken config": {financeFixture(t, "broken"), "evaluation.config.invalid"},
		"duplicate ID":  {financeFixture(t, "duplicate"), "evaluation.instanceId.duplicate"},
	}
	for name, test := range models {
		settings := &types.ProjectionRuntimeSettings{
			FallbackProjectionStartDate: "2026-03-10",
			HorizonYears:                1,
		}
		_, err := PrepareSimulationRequest(test.model, settings, types.ModelOverrides{}, nil)
		preparationError, ok := err.(*SimulationPreparationError)
		if !ok {
			t.Fatalf("%s: projection must reject, got %v", name, err)
		}
		if !hasErrorCode(preparationError.Issues, test.code) {
			t.Fatalf("%s: rejection must carry %s, got %+v", name, test.code, preparationError.Issues)
		}
	}
}

func TestFinanceWriteChangeIgnoresEvaluationReferences(t *testing.T) {
	watched := observerFixture()
	watched.Evaluations.Rows[types.EvaluationTypeAccountBalance] = []types.EvaluationInstance[types.JsonValue]{{
		InstanceID: "watch-checking",
		Name:       "Watch",
		Enabled:    true,
		Config:     map[string]any{"accountId": "checking", "target": 100.0},
	}}

	// Deleting the referenced account orphans the evaluation, but the
	// orphan is a runtime warning now: no evaluation reference issue may
	// block (or even appear in) a finance write. Finance issues from the
	// emptied account set itself are unrelated and may remain.
	deleted := observerFixture()
	deleted.Accounts = []types.Account{}
	deleted.Evaluations.Rows[types.EvaluationTypeAccountBalance] = watched.Evaluations.Rows[types.EvaluationTypeAccountBalance]
	if issues := ValidateFinanceWriteChange(deleted); hasErrorCode(issues, "evaluation.accountBalance.accountId.invalid") {
		t.Fatalf("write must not report orphaned evaluation reference, got %+v", issues)
	}

	// Repairing an unrelated row with the reference intact: allowed.
	renamed := observerFixture()
	renamed.Accounts[0].Name = "Renamed"
	renamed.Evaluations.Rows[types.EvaluationTypeAccountBalance] = watched.Evaluations.Rows[types.EvaluationTypeAccountBalance]
	if issues := ValidateFinanceWriteChange(renamed); hasAnyError(issues) {
		t.Fatalf("write must allow unrelated repair, got %+v", issues)
	}

	// Preexisting dangling reference plus unrelated repair: allowed.
	repaired := financeFixture(t, "dangling")
	repaired.Accounts[0].Name = "Renamed"
	if issues := ValidateFinanceWriteChange(repaired); hasAnyError(issues) {
		t.Fatalf("write must tolerate preexisting dangling reference, got %+v", issues)
	}

	// Preexisting broken config plus unrelated repair: allowed.
	brokenRepaired := financeFixture(t, "broken")
	brokenRepaired.Accounts[0].Name = "Renamed"
	if issues := ValidateFinanceWriteChange(brokenRepaired); hasAnyError(issues) {
		t.Fatalf("write must tolerate preexisting broken config, got %+v", issues)
	}

	// Real finance errors still block, even with preexisting forecast breakage.
	invalid := financeFixture(t, "dangling")
	ghost := "does-not-exist"
	invalid.Transactions[0].SourceAccountID = &ghost
	if issues := ValidateFinanceWriteChange(invalid); !hasErrorCode(issues, "transaction.source.missing") {
		t.Fatalf("write must keep finance route checks, got %+v", issues)
	}
	if issues := ValidateFinanceModel(invalid); !hasErrorCode(issues, "transaction.source.missing") {
		t.Fatalf("finance validation must keep finance route checks, got %+v", issues)
	}

	// Finance warnings survive alongside tolerated forecast breakage.
	warned := financeFixture(t, "broken")
	warned.Accounts[0].Enabled = true
	warned.Accounts[0].Color = nil
	issues := ValidateFinanceWriteChange(warned)
	if hasAnyError(issues) {
		t.Fatalf("unrelated forecast config must not block write: %+v", issues)
	}
	for _, issue := range issues {
		if issue.Severity == types.SeverityWarning && issue.Code == "account.color.missing" {
			return
		}
	}
	t.Fatalf("finance write must retain finance warnings: %+v", issues)
}
