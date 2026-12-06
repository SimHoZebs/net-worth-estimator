package domain

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

// Every kind's reference hooks list the IDs its config names, and rewrite
// them through one mapping. Threshold names none.
func TestEvaluationReferenceHooks(t *testing.T) {
	mapping := ReferenceMapping{
		Accounts:            map[string]string{"checking": "synced"},
		RemovedTransactions: map[string]bool{"tx-gone": true},
	}
	fiConfig := validFIPlanConfig()
	fiConfig["evaluationYears"] = 10.0
	fiConfig["sources"] = []any{
		map[string]any{"included": true, "type": "cashflow", "transactionId": "tx-gone"},
		map[string]any{"included": true, "type": "asset", "accountId": "checking"},
	}
	fiConfig["continuingTransactionIds"] = []any{"tx-gone", "tx-kept"}

	cases := []struct {
		kind             string
		config           any
		wantAccounts     []string
		wantTransactions []string
		wantChanged      bool
	}{
		{types.EvaluationTypeNetWorthThreshold, map[string]any{"target": 100.0}, nil, nil, false},
		{types.EvaluationTypeAccountBalance, map[string]any{"accountId": "checking", "target": 100.0}, []string{"checking"}, nil, true},
		{types.EvaluationTypeCycleFulfillment, map[string]any{"accountIds": []any{"checking"}, "statementDay": 15.0, "budget": 800.0}, []string{"checking"}, nil, true},
		{types.EvaluationTypeTransactionFulfillment, map[string]any{"transactionIds": []any{"tx-gone", "tx-kept"}}, nil, []string{"tx-gone", "tx-kept"}, true},
		{types.EvaluationTypeFinancialIndependence, fiConfig, []string{"checking"}, []string{"tx-gone", "tx-kept"}, true},
	}
	for _, tc := range cases {
		t.Run(tc.kind, func(t *testing.T) {
			definition, ok := RegisteredEvaluationDefinition(tc.kind)
			if !ok {
				t.Fatalf("no definition for %s", tc.kind)
			}
			accounts, transactions, schedules := definition.References(tc.config)
			if len(schedules) != 0 {
				t.Fatalf("schedules = %v, want none", schedules)
			}
			if !equalStrings(accounts, tc.wantAccounts) || !equalStrings(transactions, tc.wantTransactions) {
				t.Fatalf("references = (%v, %v), want (%v, %v)", accounts, transactions, tc.wantAccounts, tc.wantTransactions)
			}
			rewritten, changed, err := definition.RewriteReferences(tc.config, mapping)
			if err != nil {
				t.Fatalf("rewrite: %v", err)
			}
			if changed != tc.wantChanged {
				t.Fatalf("changed = %v, want %v (rewritten %+v)", changed, tc.wantChanged, rewritten)
			}
			accounts, transactions, _ = definition.References(rewritten)
			for _, id := range accounts {
				if id == "checking" {
					t.Fatalf("rewrite left manual account in %+v", rewritten)
				}
			}
			for _, id := range transactions {
				if id == "tx-gone" {
					t.Fatalf("rewrite left removed transaction in %+v", rewritten)
				}
			}
		})
	}
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// The account-balance rewrite keeps the typed stored bytes the supersede
// switch produced before the hooks existed.
func TestAccountBalanceRewriteKeepsStoredBytes(t *testing.T) {
	definition, ok := RegisteredEvaluationDefinition(types.EvaluationTypeAccountBalance)
	if !ok {
		t.Fatal("no account balance definition")
	}
	rewritten, changed, err := definition.RewriteReferences(
		map[string]any{"accountId": "checking", "target": 100.0},
		ReferenceMapping{Accounts: map[string]string{"checking": "synced"}},
	)
	if err != nil || !changed {
		t.Fatalf("rewrite = %+v, changed=%v, err=%v", rewritten, changed, err)
	}
	encoded, err := json.Marshal(rewritten)
	if err != nil {
		t.Fatal(err)
	}
	if string(encoded) != `{"accountId":"synced","target":100}` {
		t.Fatalf("rewritten bytes = %s", encoded)
	}
}

// A seventh kind with a test-local registry and an appended order flows
// through runtime construction, evaluation, and result tables generically.
func TestSeventhKindFlowsThroughRuntime(t *testing.T) {
	original := types.EvaluationTypeOrder
	types.EvaluationTypeOrder = append(append([]string{}, original...), "seventhKind")
	defer func() { types.EvaluationTypeOrder = original }()

	registry := NewEvaluationRegistry()
	registry.Register(&Evaluator{
		Type:              "seventhKind",
		Name:              "seventh",
		ParseConfig:       func(c any) (any, error) { return c, nil },
		References:        noReferences,
		RewriteReferences: rewriteNoReferences,
		EvaluatePath: func(ctx *EvaluationContext, cfg any) (PathResult, error) {
			return &freeResult{value: 7}, nil
		},
		Status: func(PathResult, types.JsonValue) types.EvaluationResultStatus { return types.StatusSatisfied },
	})

	tables := types.EmptyEvaluationTables()
	tables.Rows["seventhKind"] = []types.EvaluationInstance[types.JsonValue]{{
		InstanceID: "sev-1", Name: "Seventh", Enabled: true, Config: map[string]any{},
	}}
	set := NewEvaluationRuntimeSet(&tables, registry)
	path := &types.ProjectionPath{EffectiveModel: types.FinancialModel{Evaluations: tables}}
	set.EvaluateDeterministic(&EvaluationContext{Path: path})
	collection := set.Result()
	rows := collection.Evaluations.Rows["seventhKind"]
	if len(rows) != 1 || rows[0].InstanceID != "sev-1" || rows[0].Status != types.StatusSatisfied {
		t.Fatalf("seventh kind result = %+v", rows)
	}
	encoded, err := json.Marshal(collection.Evaluations)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(encoded), `"seventhKind":[{"instanceId":"sev-1"`) {
		t.Fatalf("seventh kind missing from result wire: %s", encoded)
	}
}

func TestValidateFinancialModelRejectsUnknownEvaluationKind(t *testing.T) {
	model := &types.FinancialModel{
		Evaluations: types.EvaluationTables{Rows: map[string][]types.EvaluationInstance[types.JsonValue]{
			"bogus": {{
				InstanceID: "x", Name: "X", Enabled: true, Config: map[string]any{},
			}},
		}},
	}
	found := false
	for _, issue := range ValidateFinancialModel(model) {
		if issue.Code == "evaluation.type.unknown" {
			found = true
		}
	}
	if !found {
		t.Fatal("model validation must reject an unknown evaluation kind")
	}
}
