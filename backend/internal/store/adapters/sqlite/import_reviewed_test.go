package sqlite

import (
	"testing"

	"github.com/simhozebs/net-worth-estimator/backend/internal/store"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

// TestImportReviewedModelRollsBackLateFailure is the 065 atomicity
// proof: the reviewed diff runs in one transaction, so a failure late
// in the plan (the evaluation update, after the account update) leaves
// the stored model and the projection revision unchanged. Clearing the
// fault then applies the same diff with a single dirty bump.
func TestImportReviewedModelRollsBackLateFailure(t *testing.T) {
	database := openSQLiteStore(t)
	seed := &types.FinancialModel{
		Accounts: []types.Account{{ID: "checking", Name: "Checking", Kind: types.AccountKindCash, Enabled: true,
			Display: types.PassthroughDisplay("checking", "Checking")}},
		Evaluations: types.EmptyEvaluationTables(),
	}
	seed.Evaluations.Rows[types.EvaluationTypeNetWorthThreshold] = []types.EvaluationInstance[types.JsonValue]{
		{InstanceID: "threshold-first", Name: "Threshold", Enabled: true, Config: map[string]any{"target": 100.0}},
	}
	if _, err := database.ImportModel(seed); err != nil {
		t.Fatalf("seed: %v", err)
	}
	current, err := database.LoadModel()
	if err != nil {
		t.Fatal(err)
	}
	before, err := database.GetProjectionState()
	if err != nil {
		t.Fatal(err)
	}
	published, err := database.SaveDeterministicProjection(store.DeterministicProjectionWrite{
		StateID: before.ID, Revision: before.Revision, EvaluationsJSON: `{}`,
	})
	if err != nil || !published {
		t.Fatalf("publish clean: %v %v", published, err)
	}

	candidate := *current
	candidate.Accounts = append([]types.Account(nil), current.Accounts...)
	candidate.Accounts[0].Name = "Renamed checking"
	candidate.Evaluations = types.EmptyEvaluationTables()
	candidate.Evaluations.Rows[types.EvaluationTypeNetWorthThreshold] = []types.EvaluationInstance[types.JsonValue]{
		{InstanceID: "threshold-first", Name: "Threshold renamed", Enabled: true, Config: map[string]any{"target": 200.0}},
	}

	if _, err := database.db.DB.Exec(`CREATE TRIGGER fail_evaluation_update
		BEFORE UPDATE ON evaluations
		BEGIN SELECT RAISE(ABORT, 'injected late failure'); END`); err != nil {
		t.Fatalf("install trigger: %v", err)
	}
	if err := database.ImportReviewedModel(current, &candidate); err == nil {
		t.Fatal("reviewed import succeeded despite injected late failure")
	}
	stored, err := database.LoadModel()
	if err != nil {
		t.Fatal(err)
	}
	if stored.Accounts[0].Name != "Checking" {
		t.Fatalf("account name = %q, want rolled-back original", stored.Accounts[0].Name)
	}
	rows := stored.Evaluations.Rows[types.EvaluationTypeNetWorthThreshold]
	if len(rows) != 1 || rows[0].Name != "Threshold" {
		t.Fatalf("evaluations changed after rollback: %+v", rows)
	}
	after, err := database.GetProjectionState()
	if err != nil {
		t.Fatal(err)
	}
	if after.Revision != before.Revision || after.Dirty {
		t.Fatalf("projection state changed after rollback: before %+v after %+v", before, after)
	}

	if _, err := database.db.DB.Exec(`DROP TRIGGER fail_evaluation_update`); err != nil {
		t.Fatal(err)
	}
	if err := database.ImportReviewedModel(current, &candidate); err != nil {
		t.Fatalf("reviewed import after fault cleared: %v", err)
	}
	stored, err = database.LoadModel()
	if err != nil {
		t.Fatal(err)
	}
	if stored.Accounts[0].Name != "Renamed checking" {
		t.Fatalf("account name = %q, want imported", stored.Accounts[0].Name)
	}
	rows = stored.Evaluations.Rows[types.EvaluationTypeNetWorthThreshold]
	if len(rows) != 1 || rows[0].Name != "Threshold renamed" {
		t.Fatalf("evaluations not imported: %+v", rows)
	}
	after, err = database.GetProjectionState()
	if err != nil {
		t.Fatal(err)
	}
	if !after.Dirty || after.Revision != before.Revision+1 {
		t.Fatalf("import must bump dirty exactly once: before rev %d after %+v", before.Revision, after)
	}
}
