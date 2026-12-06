package sqlite

import (
	"encoding/json"
	"testing"

	"github.com/simhozebs/net-worth-estimator/backend/internal/domain"
	"github.com/simhozebs/net-worth-estimator/backend/internal/store"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

// Every kind referencing the deleted account/transaction is dependent;
// the kind naming nothing is not. One outcome class for all kinds.
func TestDependentDeletionEvaluationsCoversEveryKind(t *testing.T) {
	model := &types.FinancialModel{Evaluations: types.EmptyEvaluationTables()}
	model.Evaluations.Rows[types.EvaluationTypeAccountBalance] = []types.EvaluationInstance[types.JsonValue]{{
		InstanceID: "bal", Name: "Balance", Enabled: true,
		Config: map[string]any{"accountId": "checking", "target": 100.0},
	}}
	model.Evaluations.Rows[types.EvaluationTypeCycleFulfillment] = []types.EvaluationInstance[types.JsonValue]{{
		InstanceID: "cyc", Name: "Cycle", Enabled: true,
		Config: map[string]any{"accountIds": []any{"checking"}, "statementDay": 15.0, "budget": 100.0},
	}}
	model.Evaluations.Rows[types.EvaluationTypeTransactionFulfillment] = []types.EvaluationInstance[types.JsonValue]{{
		InstanceID: "ful", Name: "Fulfillment", Enabled: true,
		Config: map[string]any{"transactionIds": []any{"tx-1"}},
	}}
	model.Evaluations.Rows[types.EvaluationTypeFinancialIndependence] = []types.EvaluationInstance[types.JsonValue]{{
		InstanceID: "fi", Name: "FI", Enabled: true,
		Config: fiStoredConfig("checking", "tx-1"),
	}}
	model.Evaluations.Rows[types.EvaluationTypeNetWorthThreshold] = []types.EvaluationInstance[types.JsonValue]{{
		InstanceID: "thr", Name: "Threshold", Enabled: true,
		Config: map[string]any{"target": 100.0},
	}}

	plan := accountDeletionPlan{
		accounts:     map[string]bool{"checking": true},
		transactions: map[string]bool{"tx-1": true},
		rules:        map[string]bool{},
	}
	got, err := dependentDeletionEvaluations(model, plan)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{"bal": true, "cyc": true, "ful": true, "fi": true}
	if len(got) != len(want) {
		t.Fatalf("dependent deletions = %v, want %v", got, want)
	}
	for _, id := range got {
		if !want[id] {
			t.Fatalf("unexpected dependent evaluation %q in %v", id, got)
		}
	}
}

func fiStoredConfig(accountID, transactionID string) map[string]any {
	return map[string]any{
		"minimumNetWorth":          0.0,
		"annualExpenseTarget":      1000.0,
		"annualExpenseTargetBasis": "fi-date-dollars",
		"annualExpenseGrowthRate":  0.0,
		"withdrawalRate":           0.04,
		"evaluationYears":          10.0,
		"requiredConfidence":       0.9,
		"sources": []any{
			map[string]any{"type": "asset", "accountId": accountID, "included": true},
			map[string]any{"type": "cashflow", "transactionId": transactionID, "included": true},
		},
		"continuingTransactionIds": []any{transactionID, "tx-kept"},
		"principalPolicy":          "allow-drawdown",
	}
}

// Supersede rewrites each referencing kind through its hook; the kind with
// no references keeps its exact stored bytes.
func TestSupersedeRewriteConfigCoversEveryKind(t *testing.T) {
	mapping := domain.ReferenceMapping{
		Accounts:            map[string]string{"checking": "synced"},
		RemovedTransactions: map[string]bool{"tx-1": true},
	}
	fiRaw, err := json.Marshal(types.FIPlan{
		MinimumNetWorth: 0, AnnualExpenseTarget: 1000, AnnualExpenseTargetBasis: types.ExpenseBasisFIDateDollars,
		WithdrawalRate: 0.04, EvaluationYears: 10, RequiredConfidence: 0.9,
		Sources: []types.FISource{
			{Type: "asset", AccountID: "checking", Included: true},
			{Type: "cashflow", TransactionID: "tx-1", Included: true},
		},
		ContinuingTransactionIDs: []string{"tx-1", "tx-kept"},
		PrincipalPolicy:          types.PrincipalAllowDrawdown,
	})
	if err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name string
		kind string
		raw  string
		want string // exact bytes, when non-empty
	}{
		{"balance", types.EvaluationTypeAccountBalance, `{"accountId":"checking","target":100}`, `{"accountId":"synced","target":100}`},
		{"cycle", types.EvaluationTypeCycleFulfillment, `{"accountIds":["checking","savings"],"statementDay":15,"budget":800}`, `{"accountIds":["synced","savings"],"statementDay":15,"budget":800}`},
		{"fulfillment", types.EvaluationTypeTransactionFulfillment, `{"transactionIds":["tx-1","tx-2"]}`, `{"transactionIds":["tx-2"]}`},
		{"threshold unchanged", types.EvaluationTypeNetWorthThreshold, `{"target":100}`, `{"target":100}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := supersedeRewriteConfig(tc.kind, tc.raw, mapping)
			if err != nil {
				t.Fatal(err)
			}
			if got != tc.want {
				t.Fatalf("rewritten = %s, want %s", got, tc.want)
			}
		})
	}

	t.Run("financial independence", func(t *testing.T) {
		got, err := supersedeRewriteConfig(types.EvaluationTypeFinancialIndependence, string(fiRaw), mapping)
		if err != nil {
			t.Fatal(err)
		}
		var plan types.FIPlan
		if err := json.Unmarshal([]byte(got), &plan); err != nil {
			t.Fatal(err)
		}
		if len(plan.Sources) != 1 || plan.Sources[0].AccountID != "synced" {
			t.Fatalf("sources after rewrite = %+v", plan.Sources)
		}
		if len(plan.ContinuingTransactionIDs) != 1 || plan.ContinuingTransactionIDs[0] != "tx-kept" {
			t.Fatalf("continuing after rewrite = %v", plan.ContinuingTransactionIDs)
		}
	})

	t.Run("unknown kind untouched", func(t *testing.T) {
		raw := `{"accountId":"checking"}`
		got, err := supersedeRewriteConfig("bogus", raw, mapping)
		if err != nil || got != raw {
			t.Fatalf("unknown kind rewrite = %q, %v", got, err)
		}
	})
}

// A malformed net-worth-threshold config that merely contains the deleted
// account ID as text is not a dependency: threshold names no references,
// so it gets no raw-ID fallback and survives the account delete.
func TestDeleteAccountKeepsMalformedThresholdNamingDeletedAccount(t *testing.T) {
	s := openSQLiteStore(t)
	for _, id := range []string{"delete-me", "source"} {
		seedAccount(t, s, id)
	}
	const evalID = "01900000-0000-7000-8000-0000000000e7"
	if _, err := s.CreateEvaluation(store.EvaluationUpdate{
		Type: types.EvaluationTypeNetWorthThreshold, InstanceID: evalID, Name: "Malformed", Enabled: true,
		Config: map[string]any{"target": "delete-me"},
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteAccount("delete-me"); err != nil {
		t.Fatalf("delete account: %v", err)
	}
	model, err := s.LoadModel()
	if err != nil {
		t.Fatal(err)
	}
	rows := model.Evaluations.Rows[types.EvaluationTypeNetWorthThreshold]
	if len(rows) != 1 || rows[0].InstanceID != evalID {
		t.Fatalf("malformed threshold evaluation must survive, got %+v", rows)
	}
}

// Unknown kinds are rejected at create and at update (type-changing),
// identically to import and model validation.
func TestUnknownEvaluationKindRejectedAtStoreWrites(t *testing.T) {
	store := openTestStore(t)
	if _, err := store.CreateEvaluation(EvaluationUpdate{Type: "bogus", Name: "Bogus", Config: map[string]any{}}); err == nil {
		t.Fatal("create with unknown kind must fail")
	}
	created, err := store.CreateEvaluation(EvaluationUpdate{Type: types.EvaluationTypeNetWorthThreshold, Name: "Goal", Config: map[string]any{"target": 1.0}})
	if err != nil {
		t.Fatal(err)
	}
	created.Type = "bogus"
	if _, err := store.UpdateEvaluation(created); err == nil {
		t.Fatal("update to unknown kind must fail")
	}
}
