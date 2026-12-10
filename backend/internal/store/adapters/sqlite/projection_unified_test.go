package sqlite

import (
	"sync"
	"testing"

	"github.com/simhozebs/net-worth-estimator/backend/internal/store"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

func TestProjectionStateTrialCountDefaults(t *testing.T) {
	d := openSharedTestDatabase(t)
	s := privateTestPlan(t, d, "trial-default")
	state, err := s.GetProjectionState()
	if err != nil {
		t.Fatal(err)
	}
	if types.DefaultProjectionTrialCount != 400 {
		t.Fatalf("default trial count constant = %d, want 400", types.DefaultProjectionTrialCount)
	}
	if state.TrialCount != types.DefaultProjectionTrialCount {
		t.Fatalf("fresh trial count = %d, want 400", state.TrialCount)
	}
	state, err = s.SaveProjectionState(types.ProjectionState{ID: "default"})
	if err != nil {
		t.Fatal(err)
	}
	if state.TrialCount != 400 {
		t.Fatalf("unset trial count = %d, want 400", state.TrialCount)
	}
	state, err = s.SaveProjectionState(types.ProjectionState{ID: "default", TrialCount: 3})
	if err != nil {
		t.Fatal(err)
	}
	if state.TrialCount != 3 {
		t.Fatalf("deliberate trial count = %d, want 3", state.TrialCount)
	}
}

func TestInitializeProjectionStateFreezesOnce(t *testing.T) {
	d := openSharedTestDatabase(t)
	s := privateTestPlan(t, d, "initialize")
	const workers = 16
	var wait sync.WaitGroup
	errs := make(chan error, workers)
	for range workers {
		wait.Add(1)
		go func() {
			defer wait.Done()
			if _, err := s.InitializeProjectionState("2026-01-01", "2027-01-01", "scope", "v3"); err != nil {
				errs <- err
			}
		}()
	}
	wait.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("initialize: %v", err)
	}
	state, err := s.GetProjectionState()
	if err != nil {
		t.Fatal(err)
	}
	if state.ProjectionStart != "2026-01-01" || state.HorizonEnd != "2027-01-01" || state.ScopeID != "scope" {
		t.Fatalf("window = %+v", state)
	}
	if state.Revision != 1 {
		t.Fatalf("concurrent initialization advanced revision to %d", state.Revision)
	}
	if !state.Dirty {
		t.Fatal("freezing the window must mark it dirty")
	}
}

func TestProjectionStateIsolation(t *testing.T) {
	d := openSharedTestDatabase(t)
	a := privateTestPlan(t, d, "alpha")
	b := privateTestPlan(t, d, "beta")

	if _, err := a.MarkProjectionDirty(); err != nil {
		t.Fatalf("mark dirty alpha: %v", err)
	}
	bState, err := b.GetProjectionState()
	if err != nil {
		t.Fatalf("read beta state: %v", err)
	}
	if bState.Dirty || bState.Revision != 0 {
		t.Fatalf("dirty mark leaked across users: %+v", bState)
	}

	aState, err := a.GetProjectionState()
	if err != nil {
		t.Fatal(err)
	}
	write := store.DeterministicProjectionWrite{
		StateID: "default", Revision: aState.Revision, EvaluationsJSON: `{}`,
	}
	published, err := a.SaveDeterministicProjection(write)
	if err != nil || !published {
		t.Fatalf("publish alpha: %v %v", published, err)
	}
	bState, err = b.GetProjectionState()
	if err != nil {
		t.Fatal(err)
	}
	if bState.Dirty || bState.PublishedRevision != 0 {
		t.Fatalf("alpha publication leaked across users: %+v", bState)
	}
}

func TestProjectionDirtyAndPublish(t *testing.T) {
	d := openSharedTestDatabase(t)
	s := privateTestPlan(t, d, "gamma")

	first, err := s.MarkProjectionDirty()
	if err != nil {
		t.Fatalf("mark dirty: %v", err)
	}
	if !first.Dirty {
		t.Fatal("mark must set the dirty flag")
	}
	second, err := s.MarkProjectionDirty()
	if err != nil {
		t.Fatalf("mark dirty again: %v", err)
	}
	if !second.Dirty || second.Revision != first.Revision+1 {
		t.Fatalf("revision must increment, got %d then %d", first.Revision, second.Revision)
	}
	published, err := s.SaveDeterministicProjection(store.DeterministicProjectionWrite{
		StateID: "default", Revision: second.Revision, EvaluationsJSON: `{"a":true}`,
	})
	if err != nil || !published {
		t.Fatalf("publish: %v %v", published, err)
	}
	state, err := s.GetProjectionState()
	if err != nil {
		t.Fatal(err)
	}
	if state.Dirty || state.PublishedRevision != second.Revision || state.DetEvaluationsJSON != `{"a":true}` {
		t.Fatalf("publish should clear dirty and advance, got %+v", state)
	}
	// A newer authoritative write moves the revision; the old build must not
	// publish over it or move the fingerprint.
	if _, err := s.MarkProjectionDirty(); err != nil {
		t.Fatal(err)
	}
	stale, err := s.SaveDeterministicProjection(store.DeterministicProjectionWrite{
		StateID: "default", Revision: second.Revision, EvaluationsJSON: `{"stale":true}`,
	})
	if err != nil || stale {
		t.Fatalf("stale publish: %v %v", stale, err)
	}
	state, err = s.GetProjectionState()
	if err != nil {
		t.Fatal(err)
	}
	if state.DetEvaluationsJSON != `{"a":true}` {
		t.Fatalf("stale write replaced the fingerprint: %q", state.DetEvaluationsJSON)
	}
}

func TestRowWritesMarkDirty(t *testing.T) {
	d := openSharedTestDatabase(t)
	s := privateTestPlan(t, d, "dirty")
	if _, err := s.SaveProjectionState(types.ProjectionState{ID: "default", ScopeID: "dirty", ProjectionStart: "2026-01-01", HorizonEnd: "2056-01-01"}); err != nil {
		t.Fatalf("seed state: %v", err)
	}
	mustClean := func() {
		t.Helper()
		state, err := s.GetProjectionState()
		if err != nil {
			t.Fatal(err)
		}
		if _, err := s.SaveDeterministicProjection(store.DeterministicProjectionWrite{
			StateID: state.ID, Revision: state.Revision, EvaluationsJSON: `{}`,
		}); err != nil {
			t.Fatal(err)
		}
	}
	dirty := func() bool {
		t.Helper()
		state, err := s.GetProjectionState()
		if err != nil {
			t.Fatal(err)
		}
		return state.Dirty
	}
	expectDirty := func(label string) {
		t.Helper()
		if !dirty() {
			t.Fatalf("%s must mark the projection dirty", label)
		}
	}

	account, err := s.CreateAccount(types.Account{ID: "checking", Name: "Checking"})
	if err != nil {
		t.Fatalf("create account: %v", err)
	}
	expectDirty("account create")
	mustClean()
	renamed := account
	renamed.Name = "Renamed"
	if _, err := s.UpdateAccount(renamed); err != nil {
		t.Fatalf("rename: %v", err)
	}
	expectDirty("account edit")
	mustClean()

	bounded := renamed
	floor := 100.0
	bounded.MinBalance = &floor
	if _, err := s.UpdateAccount(bounded); err != nil {
		t.Fatalf("bound edit: %v", err)
	}
	expectDirty("bound edit")
	mustClean()

	if _, err := s.SaveCheckpoint(types.Checkpoint{AccountID: "checking", Balance: 50, ObservedAt: 1785974399}); err != nil {
		t.Fatalf("checkpoint: %v", err)
	}
	expectDirty("checkpoint")
	mustClean()

	transaction, err := s.CreateTransaction(types.Transaction{
		Name: "Groceries", SourceAccountID: &account.ID,
		Amount:          types.TransactionAmountResolution{Resolver: "expression", Config: map[string]any{"expression": "25"}, Inputs: map[string]types.AmountInputBinding{}},
		PostedTime:      1785811200,
		TransactionTime: 1785811200,
		Enabled:         true,
	})
	if err != nil {
		t.Fatalf("create transaction: %v", err)
	}
	expectDirty("transaction")
	mustClean()
	if err := s.DeleteTransaction(transaction.ID); err != nil {
		t.Fatalf("delete transaction: %v", err)
	}
	expectDirty("delete transaction")
	mustClean()

	rule, err := s.CreateSchedule(types.Schedule{
		Name: "Pay", SourceAccountID: &account.ID,
		Amount:     types.TransactionAmountResolution{Resolver: "expression", Config: map[string]any{"expression": "10"}, Inputs: map[string]types.AmountInputBinding{}},
		Recurrence: types.Recurrence{Unit: types.RecurrenceMonth, Interval: 1, MonthlyMode: types.RecurrenceMonthlyByDate}, StartDate: "2026-09-01", Priority: 1, Enabled: true,
	})
	if err != nil {
		t.Fatalf("create rule: %v", err)
	}
	expectDirty("rule")
	mustClean()
	if err := s.DeleteSchedule(rule.ID); err != nil {
		t.Fatalf("delete rule: %v", err)
	}
	expectDirty("rule delete")
	mustClean()

	if _, err := s.CreateAccountWithBalance(types.Account{ID: "savings", Name: "Savings"}, nil, 0); err != nil {
		t.Fatalf("create account without balance: %v", err)
	}
	expectDirty("account create without balance")
}

func TestDeterministicProjectionReplacesPayloadAndEvents(t *testing.T) {
	d := openSharedTestDatabase(t)
	s := privateTestPlan(t, d, "payload-replace")
	state, err := s.GetProjectionState()
	if err != nil {
		t.Fatal(err)
	}
	write := store.DeterministicProjectionWrite{
		StateID: state.ID, Revision: state.Revision, EvaluationsJSON: `{"tables":true}`,
		Rows: []types.ProjectionRow{{Date: "2026-06-01", NetWorth: 10}},
		Events: []store.ProjectionEvent{
			{StateID: state.ID, Revision: state.Revision, Date: "2026-06-01", Sequence: 1, EventJSON: `{"date":"2026-06-01","sequence":1}`},
		},
		Outputs: []types.EvaluationOutput{{StateID: state.ID, Kind: "deterministic", InstanceID: "t", BuiltRevision: state.Revision, DeterministicJSON: `{"reached":true}`}},
	}
	for attempt := 0; attempt < 2; attempt++ {
		published, err := s.SaveDeterministicProjection(write)
		if err != nil || !published {
			t.Fatalf("publish attempt %d: %v %v", attempt, published, err)
		}
	}
	payload, events, served, err := s.ReadDeterministicProjection(state.ID, state.Revision)
	if err != nil || !served {
		t.Fatalf("read: served=%v err=%v", served, err)
	}
	if len(payload.Rows) != 1 || payload.Rows[0].NetWorth != 10 {
		t.Fatalf("payload rows wrong: %+v", payload.Rows)
	}
	if len(events) != 1 || events[0].EventJSON != `{"date":"2026-06-01","sequence":1}` {
		t.Fatalf("events wrong: %+v", events)
	}
	outputs, err := s.ListEvaluationOutputs(state.ID, "deterministic")
	if err != nil || len(outputs) != 1 {
		t.Fatalf("outputs wrong: %d %v", len(outputs), err)
	}
	stateAfter, err := s.GetProjectionState()
	if err != nil {
		t.Fatal(err)
	}
	if stateAfter.Dirty || stateAfter.PublishedRevision != state.Revision {
		t.Fatalf("state not published: %+v", stateAfter)
	}
}

func TestDeterministicProjectionRollsBackOnFailure(t *testing.T) {
	d := openSharedTestDatabase(t)
	s := privateTestPlan(t, d, "payload-rollback")
	state, err := s.GetProjectionState()
	if err != nil {
		t.Fatal(err)
	}
	original := store.DeterministicProjectionWrite{
		StateID: state.ID, Revision: state.Revision, EvaluationsJSON: `{"first":true}`,
		Rows:   []types.ProjectionRow{{Date: "2026-06-01", NetWorth: 1}},
		Events: []store.ProjectionEvent{{StateID: state.ID, Revision: state.Revision, Date: "2026-06-01", Sequence: 1, EventJSON: `{"sequence":1}`}},
	}
	if ok, err := s.SaveDeterministicProjection(original); err != nil || !ok {
		t.Fatalf("seed: %v %v", ok, err)
	}
	// A duplicate event at the same (state, revision, date, sequence) violates
	// the primary key and must roll back the whole publication.
	broken := store.DeterministicProjectionWrite{
		StateID: state.ID, Revision: state.Revision, EvaluationsJSON: `{"broken":true}`,
		Rows: []types.ProjectionRow{{Date: "2026-06-02", NetWorth: 2}},
		Events: []store.ProjectionEvent{
			{StateID: state.ID, Revision: state.Revision, Date: "2026-06-02", Sequence: 1, EventJSON: `{"sequence":1}`},
			{StateID: state.ID, Revision: state.Revision, Date: "2026-06-02", Sequence: 1, EventJSON: `{"sequence":1}`},
		},
	}
	if ok, err := s.SaveDeterministicProjection(broken); err == nil || ok {
		t.Fatalf("duplicate event must fail: %v %v", ok, err)
	}
	payload, events, served, err := s.ReadDeterministicProjection(state.ID, state.Revision)
	if err != nil || !served {
		t.Fatalf("read after failure: served=%v err=%v", served, err)
	}
	if len(payload.Rows) != 1 || payload.Rows[0].NetWorth != 1 || len(events) != 1 {
		t.Fatalf("failed write changed published data: %+v %+v", payload.Rows, events)
	}
	current, err := s.GetProjectionState()
	if err != nil {
		t.Fatal(err)
	}
	if current.DetEvaluationsJSON != `{"first":true}` {
		t.Fatalf("failed write changed fingerprint: %q", current.DetEvaluationsJSON)
	}
}

// TestInitializeProjectionStateEngineVersionBinding pins the scoped
// trailing-scope binding of the engine-version update. A saved projection
// state with an old engine version must be updated, revision bumped, and
// dirty marked when InitializeProjectionState applies a new version, and
// must not advance the revision when the requested version is equal.
func TestInitializeProjectionStateEngineVersionBinding(t *testing.T) {
	d := openSharedTestDatabase(t)
	s := privateTestPlan(t, d, "engine-version-binding")

	saved, err := s.SaveProjectionState(types.ProjectionState{ID: "default", EngineVersion: "v2", Revision: 5, Dirty: false, CalendarTimezone: "UTC"})
	if err != nil {
		t.Fatal(err)
	}
	if saved.EngineVersion != "v2" || saved.Revision != 5 || saved.Dirty {
		t.Fatalf("seed state = %+v", saved)
	}

	updated, err := s.InitializeProjectionState("", "", "", "v3")
	if err != nil {
		t.Fatal(err)
	}
	if updated.EngineVersion != "v3" {
		t.Fatalf("old engine version not updated: %+v", updated)
	}
	if updated.Revision != saved.Revision+1 {
		t.Fatalf("revision not bumped on version change: %d -> %d", saved.Revision, updated.Revision)
	}
	if !updated.Dirty {
		t.Fatalf("engine version change must mark dirty: %+v", updated)
	}

	// Equal version must not bump revision.
	before, err := s.GetProjectionState()
	if err != nil {
		t.Fatal(err)
	}
	again, err := s.InitializeProjectionState("", "", "", "v3")
	if err != nil {
		t.Fatal(err)
	}
	if again.EngineVersion != "v3" || again.Revision != before.Revision {
		t.Fatalf("equal engine version advanced revision: %d -> %d", before.Revision, again.Revision)
	}
}

// TestInitializeProjectionStateEngineVersionUserIDCollision guards the
// parameter binding itself: a user whose ID equals the current engine
// version must not break the engine_version comparison or the user scope.
func TestInitializeProjectionStateEngineVersionUserIDCollision(t *testing.T) {
	d := openSharedTestDatabase(t)
	// Engine version defaults to "v3"; name the user "v3".
	s := privateTestPlan(t, d, "v3")

	before, err := s.GetProjectionState()
	if err != nil {
		t.Fatal(err)
	}
	if before.EngineVersion != "v3" {
		t.Fatalf("unexpected engine version %q", before.EngineVersion)
	}
	updated, err := s.InitializeProjectionState("", "", "", "v4")
	if err != nil {
		t.Fatal(err)
	}
	if updated.EngineVersion != "v4" || updated.Revision != before.Revision+1 || !updated.Dirty {
		t.Fatalf("user ID equal to engine version broke binding: %+v", updated)
	}
}

// TestInitializeProjectionStateEngineVersionPurgesArtifacts pins the upgrade
// contract: a v2 state holding a deterministic payload, Monte Carlo
// statistics (including the seeded zero-evaluation stochastic case, where
// statistics exist but no evaluation outputs were selected), and evaluation
// outputs serves nothing after the first v3 initialization, both
// fingerprints are cleared, and canonical model rows are untouched.
func TestInitializeProjectionStateEngineVersionPurgesArtifacts(t *testing.T) {
	d := openSharedTestDatabase(t)
	s := privateTestPlan(t, d, "engine-purge")

	// Canonical row that must survive the purge untouched.
	if _, err := s.CreateAccount(types.Account{ID: "checking", Name: "Checking"}); err != nil {
		t.Fatal(err)
	}

	seeded, err := s.SaveProjectionState(types.ProjectionState{
		ID: "default", EngineVersion: "v2", Revision: 5, Dirty: false,
		ProjectionStart: "2026-01-01", HorizonEnd: "2027-01-01", CalendarTimezone: "UTC",
		TrialCount: 400, DetEvaluationsJSON: "det-old", StochEvaluationsJSON: "stoch-empty",
	})
	if err != nil {
		t.Fatal(err)
	}
	if seeded.EngineVersion != "v2" || seeded.Revision != 5 {
		t.Fatalf("seeded state = %+v", seeded)
	}

	published, err := s.SaveDeterministicProjection(store.DeterministicProjectionWrite{
		StateID: "default", Revision: 5, EvaluationsJSON: "det-old",
		Rows: []types.ProjectionRow{{Date: "2026-01-02", NetWorth: 10}},
		Events: []store.ProjectionEvent{
			{StateID: "default", Revision: 5, Date: "2026-01-02", Sequence: 1, EventJSON: `{"date":"2026-01-02","sequence":1}`},
		},
		Outputs: []types.EvaluationOutput{{StateID: "default", Kind: "deterministic", InstanceID: "inst", BuiltRevision: 5, DeterministicJSON: `{"reached":true}`}},
	})
	if err != nil || !published {
		t.Fatalf("seed deterministic publish: %v %v", published, err)
	}

	// Zero selected evaluations: no stochastic outputs.
	seed := int64(42)
	published, err = s.SaveStochasticProjection(store.StochasticProjectionWrite{
		StateID: "default", Revision: 5, TrialCount: 400, Seed: &seed, EvaluationsJSON: "stoch-empty",
	})
	if err != nil || !published {
		t.Fatalf("seed stochastic publish: %v %v", published, err)
	}

	if _, _, served, err := s.ReadDeterministicProjection("default", 5); err != nil || !served {
		t.Fatalf("seeded deterministic payload not served: served=%v err=%v", served, err)
	}

	updated, err := s.InitializeProjectionState("", "", "", "v3")
	if err != nil {
		t.Fatal(err)
	}
	if updated.EngineVersion != "v3" || updated.Revision != 6 || !updated.Dirty {
		t.Fatalf("version change state = %+v", updated)
	}
	if updated.DetEvaluationsJSON != "" || updated.StochEvaluationsJSON != "" || updated.PublishedRevision != 0 {
		t.Fatalf("fingerprints/published not cleared: %+v", updated)
	}

	if _, _, served, err := s.ReadDeterministicProjection("default", 6); err != nil || served {
		t.Fatalf("pre-bump deterministic payload served after purge: served=%v err=%v", served, err)
	}
	for _, kind := range []string{"deterministic", "stochastic"} {
		outputs, err := s.ListEvaluationOutputs("default", kind)
		if err != nil || len(outputs) != 0 {
			t.Fatalf("pre-bump %s outputs survived purge: %d %v", kind, len(outputs), err)
		}
	}

	// Canonical financial rows are untouched: only derived artifacts purge.
	model, err := s.LoadModel()
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, account := range model.Accounts {
		if account.ID == "checking" {
			found = true
		}
	}
	if !found {
		t.Fatalf("canonical account lost in engine purge: %+v", model.Accounts)
	}
}

// TestDeterministicPublishDeletesPriorRevisions pins the 066 retention
// rule: publishing at a new revision deletes the previous revision's
// payload and events in the same transaction, leaving exactly one
// deterministic revision per state.
func TestDeterministicPublishDeletesPriorRevisions(t *testing.T) {
	d := openSharedTestDatabase(t)
	s := privateTestPlan(t, d, "publish-prunes")
	state, err := s.GetProjectionState()
	if err != nil {
		t.Fatal(err)
	}
	publish := func(revision int64, netWorth float64) {
		t.Helper()
		published, err := s.SaveDeterministicProjection(store.DeterministicProjectionWrite{
			StateID: state.ID, Revision: revision, EvaluationsJSON: `{}`,
			Rows:   []types.ProjectionRow{{Date: "2026-06-01", NetWorth: netWorth}},
			Events: []store.ProjectionEvent{{StateID: state.ID, Revision: revision, Date: "2026-06-01", Sequence: 1, EventJSON: `{"sequence":1}`}},
		})
		if err != nil || !published {
			t.Fatalf("publish revision %d: %v %v", revision, published, err)
		}
	}
	counts := func() (results, events int) {
		t.Helper()
		var userID string
		if err := s.db.DB.QueryRow(`SELECT user_id FROM projection_states WHERE id = ?`, state.ID).Scan(&userID); err != nil {
			t.Fatal(err)
		}
		if err := s.db.DB.QueryRow(`SELECT COUNT(*) FROM projection_results WHERE projection_state_id = ? AND user_id = ?`, state.ID, userID).Scan(&results); err != nil {
			t.Fatal(err)
		}
		if err := s.db.DB.QueryRow(`SELECT COUNT(*) FROM projection_events WHERE projection_state_id = ? AND user_id = ?`, state.ID, userID).Scan(&events); err != nil {
			t.Fatal(err)
		}
		return results, events
	}

	publish(state.Revision, 10)
	if results, events := counts(); results != 1 || events != 1 {
		t.Fatalf("after first publish: results=%d events=%d, want 1/1", results, events)
	}
	if _, err := s.MarkProjectionDirty(); err != nil {
		t.Fatal(err)
	}
	dirty, err := s.GetProjectionState()
	if err != nil {
		t.Fatal(err)
	}
	publish(dirty.Revision, 20)
	if results, events := counts(); results != 1 || events != 1 {
		t.Fatalf("after republish: results=%d events=%d, want exactly one revision", results, events)
	}
	payload, storedEvents, served, err := s.ReadDeterministicProjection(state.ID, dirty.Revision)
	if err != nil || !served {
		t.Fatalf("read republished: served=%v err=%v", served, err)
	}
	if len(payload.Rows) != 1 || payload.Rows[0].NetWorth != 20 || len(storedEvents) != 1 {
		t.Fatalf("republished payload wrong: %+v events=%d", payload.Rows, len(storedEvents))
	}
}
