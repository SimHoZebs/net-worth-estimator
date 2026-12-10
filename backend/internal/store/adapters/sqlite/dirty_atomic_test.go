package sqlite

import (
	"strings"
	"testing"

	"github.com/simhozebs/net-worth-estimator/backend/internal/store"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

// TestRowWriteDirtyFailureRollsBack is the 063 fault-injection proof: a
// trigger aborts the projection-dirty UPDATE inside a row writer's
// transaction, so the row write must roll back with it instead of
// committing first and failing afterwards. No production test seam is
// needed; the schema itself injects the failure.
func TestRowWriteDirtyFailureRollsBack(t *testing.T) {
	database := openSQLiteStore(t)
	seedAccount(t, database, "checking")
	state, err := database.GetProjectionState()
	if err != nil {
		t.Fatal(err)
	}
	published, err := database.SaveDeterministicProjection(store.DeterministicProjectionWrite{
		StateID: state.ID, Revision: state.Revision, EvaluationsJSON: `{}`,
	})
	if err != nil || !published {
		t.Fatalf("publish = %v %v", published, err)
	}
	cleanRevision := state.Revision

	if _, err := database.db.DB.Exec(`CREATE TRIGGER fail_projection_dirty
		BEFORE UPDATE ON projection_states
		BEGIN SELECT RAISE(ABORT, 'injected dirty failure'); END`); err != nil {
		t.Fatalf("install trigger: %v", err)
	}
	t.Cleanup(func() {
		_, _ = database.db.DB.Exec(`DROP TRIGGER IF EXISTS fail_projection_dirty`)
	})

	source := "checking"
	if _, err := database.CreateTransaction(types.Transaction{
		Name: "Groceries", SourceAccountID: &source,
		Amount:          types.TransactionAmountResolution{Resolver: "expression", Config: map[string]any{"expression": "25"}, Inputs: map[string]types.AmountInputBinding{}},
		PostedTime:      1785811200,
		TransactionTime: 1785811200,
		Enabled:         true,
	}); err == nil || !strings.Contains(err.Error(), "injected dirty failure") {
		t.Fatalf("create transaction err = %v, want injected dirty failure", err)
	}
	if _, err := database.SaveCheckpoint(types.Checkpoint{AccountID: "checking", Balance: 50, ObservedAt: 1785974399}); err == nil {
		t.Fatal("save checkpoint succeeded despite injected dirty failure")
	}

	model, err := database.LoadModel()
	if err != nil {
		t.Fatal(err)
	}
	if len(model.Transactions) != 0 || len(model.Checkpoints) != 0 {
		t.Fatalf("rolled-back writes leaked: transactions=%+v checkpoints=%+v", model.Transactions, model.Checkpoints)
	}
	after, err := database.GetProjectionState()
	if err != nil {
		t.Fatal(err)
	}
	if after.Dirty || after.Revision != cleanRevision {
		t.Fatalf("dirty failure changed projection state: clean rev %d after %+v", cleanRevision, after)
	}
	if _, _, served, err := database.ReadDeterministicProjection(state.ID, cleanRevision); err != nil || !served {
		t.Fatalf("clean projection lost after rolled-back writes: served=%v err=%v", served, err)
	}

	// Without the fault the same writes commit row and dirty together.
	if _, err := database.db.DB.Exec(`DROP TRIGGER fail_projection_dirty`); err != nil {
		t.Fatal(err)
	}
	if _, err := database.CreateTransaction(types.Transaction{
		Name: "Groceries", SourceAccountID: &source,
		Amount:          types.TransactionAmountResolution{Resolver: "expression", Config: map[string]any{"expression": "25"}, Inputs: map[string]types.AmountInputBinding{}},
		PostedTime:      1785811200,
		TransactionTime: 1785811200,
		Enabled:         true,
	}); err != nil {
		t.Fatalf("create transaction after fault cleared: %v", err)
	}
	after, err = database.GetProjectionState()
	if err != nil {
		t.Fatal(err)
	}
	if !after.Dirty || after.Revision != cleanRevision+1 {
		t.Fatalf("successful write did not dirty in its transaction: %+v", after)
	}
}

// TestPlainAccountCreateDirtiesCleanProjection is the 127 proof: a
// plain CreateAccount and a nil-balance CreateAccountWithBalance each
// change the model, so each must dirty inside its transaction and the
// previously published clean revision must stop being served.
func TestPlainAccountCreateDirtiesCleanProjection(t *testing.T) {
	database := openSQLiteStore(t)
	seedAccount(t, database, "checking")

	publishClean := func(revision int64) {
		t.Helper()
		published, err := database.SaveDeterministicProjection(store.DeterministicProjectionWrite{
			StateID: defaultProjectionStateID, Revision: revision, EvaluationsJSON: `{}`,
			Rows: []types.ProjectionRow{{Date: "2026-06-01", NetWorth: 10}},
		})
		if err != nil || !published {
			t.Fatalf("publish clean revision %d: published=%v err=%v", revision, published, err)
		}
		if _, _, served, err := database.ReadDeterministicProjection(defaultProjectionStateID, revision); err != nil || !served {
			t.Fatalf("clean revision %d not served before create: served=%v err=%v", revision, served, err)
		}
	}
	assertDirtied := func(label string, cleanRevision int64) {
		t.Helper()
		after, err := database.GetProjectionState()
		if err != nil {
			t.Fatal(err)
		}
		if !after.Dirty || after.Revision != cleanRevision+1 {
			t.Fatalf("%s did not dirty exactly once: clean rev %d after %+v", label, cleanRevision, after)
		}
		if _, _, served, err := database.ReadDeterministicProjection(defaultProjectionStateID, cleanRevision); err != nil || served {
			t.Fatalf("%s left stale clean revision %d served: served=%v err=%v", label, cleanRevision, served, err)
		}
	}

	state, err := database.GetProjectionState()
	if err != nil {
		t.Fatal(err)
	}
	publishClean(state.Revision)
	if _, err := database.CreateAccount(types.Account{ID: "plain-new", Name: "Plain New", Enabled: true}); err != nil {
		t.Fatalf("plain create: %v", err)
	}
	assertDirtied("plain CreateAccount", state.Revision)

	state, err = database.GetProjectionState()
	if err != nil {
		t.Fatal(err)
	}
	publishClean(state.Revision)
	if _, err := database.CreateAccountWithBalance(types.Account{ID: "nil-balance-new", Name: "Nil Balance New", Enabled: true}, nil, 0); err != nil {
		t.Fatalf("nil-balance create: %v", err)
	}
	assertDirtied("nil-balance CreateAccountWithBalance", state.Revision)
}
