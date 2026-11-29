package domain

import (
	"math"
	"testing"

	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

func validFIPlanConfig() map[string]any {
	return map[string]any{
		"sources": []any{
			map[string]any{"included": true, "type": "cashflow", "transactionId": "pay"},
			map[string]any{"included": true, "type": "asset", "accountId": "brokerage", "withdrawalRateOverride": 2.0},
		},
		"continuingTransactionIds": []any{"pay", "rent"},
		"principalPolicy":          string(types.PrincipalPreserveReal),
		"annualExpenseTargetBasis": string(types.ExpenseBasisProjectionStart),
		"minimumNetWorth":          -5.0,
		"annualExpenseTarget":      60000.0,
		"annualExpenseGrowthRate":  0.02,
		"withdrawalRate":           0.05,
		"evaluationYears":          10.7,
		"requiredConfidence":       2.0,
	}
}

func TestParseFIPlanKeepsDiagnostics(t *testing.T) {
	const invalidConfig = "Financial independence configuration is invalid."
	cases := []struct {
		name    string
		mutate  func(map[string]any)
		wantErr string
	}{
		{"valid", func(map[string]any) {}, ""},
		{"missing sources", func(c map[string]any) { delete(c, "sources") }, invalidConfig},
		{"bad source", func(c map[string]any) { c["sources"] = []any{map[string]any{"type": "unknown"}} }, invalidConfig},
		{"extra source key", func(c map[string]any) {
			c["sources"] = []any{map[string]any{"included": true, "type": "cashflow", "transactionId": "pay", "extra": 1}}
		}, invalidConfig},
		{"missing continuing ids", func(c map[string]any) { delete(c, "continuingTransactionIds") }, invalidConfig},
		{"unknown policy", func(c map[string]any) { c["principalPolicy"] = "else" }, invalidConfig},
		{"unknown basis", func(c map[string]any) { c["annualExpenseTargetBasis"] = "else" }, invalidConfig},
		{"missing numeric", func(c map[string]any) { delete(c, "withdrawalRate") }, "Financial independence withdrawalRate must be a finite number."},
		{"nan numeric", func(c map[string]any) { c["evaluationYears"] = math.NaN() }, "Financial independence evaluationYears must be a finite number."},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			config := validFIPlanConfig()
			testCase.mutate(config)
			_, err := ParseFIPlan(config)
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

func TestParseFIPlanNormalizationIsUnchanged(t *testing.T) {
	plan, err := ParseFIPlan(validFIPlanConfig())
	if err != nil {
		t.Fatal(err)
	}
	if plan.MinimumNetWorth != 0 || plan.WithdrawalRate != 0.05 {
		t.Fatalf("rates = %v/%v", plan.MinimumNetWorth, plan.WithdrawalRate)
	}
	if plan.EvaluationYears != 10 || plan.RequiredConfidence != 1 {
		t.Fatalf("years/confidence = %v/%v", plan.EvaluationYears, plan.RequiredConfidence)
	}
	if plan.AnnualExpenseTargetBasis != types.ExpenseBasisProjectionStart {
		t.Fatalf("basis = %v", plan.AnnualExpenseTargetBasis)
	}
	if plan.PrincipalPolicy != types.PrincipalPreserveReal {
		t.Fatalf("policy = %v", plan.PrincipalPolicy)
	}
	if len(plan.Sources) != 2 || plan.Sources[1].WithdrawalRateOverride == nil || *plan.Sources[1].WithdrawalRateOverride != 1 {
		t.Fatalf("sources = %+v", plan.Sources)
	}
	if len(plan.ContinuingTransactionIDs) != 1 || plan.ContinuingTransactionIDs[0] != "rent" {
		t.Fatalf("continuing ids = %v", plan.ContinuingTransactionIDs)
	}
}

func TestParseThresholdConfigKeepsDiagnostics(t *testing.T) {
	for _, config := range []any{nil, map[string]any{}, map[string]any{"target": "100"}} {
		_, err := ParseThresholdConfig(config)
		if err == nil || err.Error() != "Net worth threshold target must be a finite number." {
			t.Fatalf("config %v: error = %v", config, err)
		}
	}
}

func TestParseFulfillmentConfigKeepsNullAndEmptySemantics(t *testing.T) {
	for _, config := range []any{
		map[string]any{},
		map[string]any{"transactionIds": nil},
		map[string]any{"transactionIds": []any{}},
	} {
		parsed, err := ParseFulfillmentConfig(config)
		if err != nil {
			t.Fatalf("config %v: %v", config, err)
		}
		if parsed.TransactionIDs != nil {
			t.Fatalf("config %v: ids = %v, want nil", config, parsed.TransactionIDs)
		}
	}
	parsed, err := ParseFulfillmentConfig(map[string]any{"transactionIds": []any{"a", "a", "b"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(parsed.TransactionIDs) != 2 || parsed.TransactionIDs[0] != "a" || parsed.TransactionIDs[1] != "b" {
		t.Fatalf("ids = %v", parsed.TransactionIDs)
	}
	const invalid = "Transaction fulfillment transactionIds must be null or an array of IDs."
	for _, config := range []any{
		"not an object",
		map[string]any{"transactionIds": "a"},
		map[string]any{"transactionIds": []any{""}},
	} {
		_, err := ParseFulfillmentConfig(config)
		if config == "not an object" {
			if err == nil || err.Error() != "Transaction fulfillment configuration must be an object." {
				t.Fatalf("error = %v", err)
			}
			continue
		}
		if err == nil || err.Error() != invalid {
			t.Fatalf("config %v: error = %v", config, err)
		}
	}
}

func TestParseWhatIfConfigKeepsDiagnostics(t *testing.T) {
	cases := []struct {
		config  any
		wantErr string
	}{
		{"not an object", "What-if config must be an object."},
		{map[string]any{"unknown": []any{}}, `What-if field "unknown" is not supported.`},
		{map[string]any{"addedAccounts": "x"}, `What-if field "addedAccounts" must be an array.`},
		{map[string]any{"disabledAccountIds": []any{""}}, `What-if field "disabledAccountIds" must be an array of non-empty IDs.`},
		{map[string]any{"addedSchedules": []any{map[string]any{}}}, `What-if field "addedSchedules" items must include an id.`},
	}
	for _, testCase := range cases {
		_, err := parseWhatIfConfig(testCase.config)
		if err == nil || err.Error() != testCase.wantErr {
			t.Fatalf("config %v: error = %v, want %q", testCase.config, err, testCase.wantErr)
		}
	}
	if _, err := parseWhatIfConfig(map[string]any{"disabledAccountIds": []any{"checking"}}); err != nil {
		t.Fatalf("valid what-if config: %v", err)
	}
}

// Model validation and the runtime must report the same text through the one
// parser each evaluator owns.
func TestEvaluatorValidationSharesParser(t *testing.T) {
	definition, ok := evaluationRegistryInstance.Get(types.EvaluationTypeAccountBalance)
	if !ok {
		t.Fatal("account balance evaluator is not registered")
	}
	bad := map[string]any{"accountId": "", "target": 1.0}
	const want = "Account balance evaluation must name an account."
	if err := definition.Base().ValidateConfig(bad); err == nil || err.Error() != want {
		t.Fatalf("validate = %v, want %q", err, want)
	}
	if _, err := definition.ParseConfig(bad); err == nil || err.Error() != want {
		t.Fatalf("parse = %v, want %q", err, want)
	}

	model := &types.FinancialModel{
		SourcePath:   "test",
		Accounts:     []types.Account{},
		Checkpoints:  []types.Checkpoint{},
		Transactions: []types.Transaction{},
		Evaluations: types.EvaluationTables{
			AccountBalance: []types.BalanceEvaluation{{
				InstanceID: "invalid", Name: "Invalid", Enabled: true, Config: bad,
			}},
		},
	}
	found := false
	for _, issue := range ValidateFinancialModel(model) {
		if issue.Code == "evaluation.config.invalid" && issue.Message == want {
			found = true
		}
	}
	if !found {
		t.Fatal("model validation did not preserve the parser diagnostic")
	}
}
