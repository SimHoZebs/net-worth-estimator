package sqlite

// Regression tests for scoped statements whose restructured form keeps a
// single trailing scope placeholder. Each test pins observable correctness
// of the restructured statement across users.

import (
	"strconv"
	"testing"

	"github.com/simhozebs/net-worth-estimator/backend/internal/store"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

func seedRawAnalysisRuns(t *testing.T, s *sqliteStore, userID string, n int, prefix string) {
	t.Helper()
	for i := 0; i < n; i++ {
		id := prefix + strconv.Itoa(i)
		if _, err := s.db.DB.Exec(`INSERT INTO analysis_runs (id, type, version, input_revision, state, started_at, completed_at, problem, lease_until, user_id) VALUES (?, 'transfer', 'x', 0, 'succeeded', ?, ?, '', 0, ?)`, id, i, i, userID); err != nil {
			t.Fatalf("seed raw run %d: %v", i, err)
		}
	}
}

func countAnalysisRuns(t *testing.T, s *sqliteStore, userID string) int {
	t.Helper()
	var n int
	if err := s.db.DB.QueryRow(`SELECT COUNT(*) FROM analysis_runs WHERE user_id = ?`, userID).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// TestCompleteAnalysisPrunesOldRunsKeepingRecent pins the correlated
// subquery replacing a second scope placeholder in the bounded recent-run-log DELETE.
func TestCompleteAnalysisPrunesOldRunsKeepingRecent(t *testing.T) {
	d := openSharedTestDatabase(t)
	s := privateTestPlan(t, d, "prune-runs")
	other := privateTestPlan(t, d, "prune-runs-other")

	const seeded = 130
	seedRawAnalysisRuns(t, s, "prune-runs", seeded, "old-")
	seedRawAnalysisRuns(t, other, "prune-runs-other", seeded, "other-")

	run, _, claimed, err := s.ClaimAnalysis("transfer", "prune-trigger")
	if err != nil || !claimed {
		t.Fatalf("claim=%v claimed=%v", run, claimed)
	}
	if err := s.CompleteAnalysis(run, nil, ""); err != nil {
		t.Fatal(err)
	}

	got := countAnalysisRuns(t, s, "prune-runs")
	if got != 128 {
		t.Fatalf("pruned count=%d want 128", got)
	}
	// The most recent runs survive; the oldest are removed.
	var oldest int
	if err := s.db.DB.QueryRow(`SELECT COUNT(*) FROM analysis_runs WHERE user_id = ? AND id = 'old-0'`, "prune-runs").Scan(&oldest); err != nil {
		t.Fatal(err)
	}
	if oldest != 0 {
		t.Fatal("oldest unreferenced run was not pruned")
	}
	var newest int
	if err := s.db.DB.QueryRow(`SELECT COUNT(*) FROM analysis_runs WHERE user_id = ? AND id = ?`, "prune-runs", "old-"+strconv.Itoa(seeded-1)).Scan(&newest); err != nil {
		t.Fatal(err)
	}
	if newest != 1 {
		t.Fatal("newest run was pruned")
	}
	// Pruning is scoped per user; another user's runs are untouched.
	if n := countAnalysisRuns(t, other, "prune-runs-other"); n != seeded {
		t.Fatalf("other user runs pruned: %d", n)
	}
}

// TestCompleteAnalysisPaymentStreamsPrunesOldRuns pins the same correlated
// subquery on the publish path (analysis_publish.go).
func TestCompleteAnalysisPaymentStreamsPrunesOldRuns(t *testing.T) {
	d := openSharedTestDatabase(t)
	s := privateTestPlan(t, d, "prune-publish")

	const seeded = 130
	seedRawAnalysisRuns(t, s, "prune-publish", seeded, "old-")

	run, _, claimed, err := s.ClaimAnalysis("transfer", "prune-publish-trigger")
	if err != nil || !claimed {
		t.Fatalf("claim=%v claimed=%v", run, claimed)
	}
	if err := s.CompleteAnalysisPaymentStreams(run, store.AnalysisPaymentPublish{}); err != nil {
		t.Fatal(err)
	}
	if got := countAnalysisRuns(t, s, "prune-publish"); got != 128 {
		t.Fatalf("pruned count=%d want 128", got)
	}
}

// TestImportModelSeedsEntityIDs pins import.go rebuilding the ID registry
// with a single trailing scope placeholder (inserted user_id column + WHERE filter) across
// accounts, transactions, planned purchases, rules, and evaluations.
func TestImportModelSeedsEntityIDs(t *testing.T) {
	s := openSQLiteStore(t)
	model := &types.FinancialModel{
		Accounts: []types.Account{{ID: "acct-1", Name: "Checking", Enabled: true, Kind: types.AccountKindCash}},
		Transactions: []types.Transaction{{
			ID: "txn-1", Name: "Coffee", Source: store.SourceUser, Enabled: true,
			Amount: types.TransactionAmountResolution{Resolver: "expression", Config: map[string]any{"expression": "5.00"}, Inputs: map[string]types.AmountInputBinding{}},
		}},
		PlannedPurchases: []types.PlannedPurchase{{ID: "pp-1", Name: "Phone", Enabled: true, Cost: 100, EarliestDate: "2026-01-01", FundingAccountID: strptr("acct-1")}},
		Schedules:        []types.Schedule{{ID: "rule-1", Name: "Rent", Enabled: true, Recurrence: types.Recurrence{Unit: types.RecurrenceMonth, Interval: 1}}},
	}
	if _, err := s.ImportModel(model); err != nil {
		t.Fatalf("import: %v", err)
	}
	rows, err := s.db.Query(`SELECT id, kind, user_id FROM entity_ids WHERE user_id = ? ORDER BY kind, id`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	got := map[string]string{}
	for rows.Next() {
		var id, kind, userID string
		if err := rows.Scan(&id, &kind, &userID); err != nil {
			t.Fatal(err)
		}
		if userID != s.db.userID {
			t.Fatalf("entity row wrong user %q", userID)
		}
		got[kind+"/"+id] = kind
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"account/acct-1", "transaction/txn-1", "planned-purchase/pp-1", "rule/rule-1"} {
		if _, ok := got[key]; !ok {
			t.Fatalf("missing entity_ids entry %s; have %+v", key, got)
		}
	}
}

// TestClearSharingRemovesUserRows pins sharing.go deleting audit/copy rows
// where the user is either side with a single trailing scope placeholder (IN (...)).
func TestClearSharingRemovesUserRows(t *testing.T) {
	d := openSharedTestDatabase(t)
	s := privateTestPlan(t, d, "share-clear")
	other := privateTestPlan(t, d, "share-other")
	uid := s.db.userID
	oid := other.db.userID

	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := d.db.Exec(q, args...); err != nil {
			t.Fatalf("seed sharing: %v", err)
		}
	}
	// sharing_audit: user as owner, user as actor, other user untouched.
	exec(`INSERT INTO sharing_audit (owner_user_id, actor_user_id, kind, created_at) VALUES (?, ?, 'grant', 1)`, uid, uid)
	exec(`INSERT INTO sharing_audit (owner_user_id, actor_user_id, kind, created_at) VALUES (?, ?, 'grant', 1)`, oid, uid)
	exec(`INSERT INTO sharing_audit (owner_user_id, actor_user_id, kind, created_at) VALUES (?, ?, 'grant', 1)`, uid, oid)
	exec(`INSERT INTO sharing_audit (owner_user_id, actor_user_id, kind, created_at) VALUES (?, ?, 'grant', 1)`, oid, oid)
	// sharing_copies: user as recipient, user as source owner, other untouched.
	exec(`INSERT INTO sharing_copies (recipient_user_id, copy_transaction_id, source_owner_id, source_transaction_id, link_id, copied_at) VALUES (?, 'c1', ?, 't1', 'l1', 1)`, uid, oid)
	exec(`INSERT INTO sharing_copies (recipient_user_id, copy_transaction_id, source_owner_id, source_transaction_id, link_id, copied_at) VALUES (?, 'c2', ?, 't2', 'l2', 1)`, oid, uid)
	exec(`INSERT INTO sharing_copies (recipient_user_id, copy_transaction_id, source_owner_id, source_transaction_id, link_id, copied_at) VALUES (?, 'c3', ?, 't3', 'l3', 1)`, oid, oid)

	tx, err := s.db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	if err := clearSharingForUser(tx); err != nil {
		t.Fatalf("clear sharing: %v", err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}

	// No sharing row involving uid survives; rows among others remain.
	var auditUid, auditOid int
	_ = d.db.QueryRow(`SELECT COUNT(*) FROM sharing_audit WHERE actor_user_id = ? OR owner_user_id = ?`, uid, uid).Scan(&auditUid)
	_ = d.db.QueryRow(`SELECT COUNT(*) FROM sharing_audit WHERE actor_user_id = ? AND owner_user_id = ?`, oid, oid).Scan(&auditOid)
	if auditUid != 1 { // only the policies-cleared marker written for uid
		t.Fatalf("audit rows involving uid=%d", auditUid)
	}
	if auditOid != 1 {
		t.Fatalf("audit rows among others=%d", auditOid)
	}
	var copiesUid, copiesOid int
	_ = d.db.QueryRow(`SELECT COUNT(*) FROM sharing_copies WHERE recipient_user_id = ? OR source_owner_id = ?`, uid, uid).Scan(&copiesUid)
	_ = d.db.QueryRow(`SELECT COUNT(*) FROM sharing_copies WHERE recipient_user_id = ? AND source_owner_id = ?`, oid, oid).Scan(&copiesOid)
	if copiesUid != 0 {
		t.Fatalf("sharing_copies rows involving uid=%d", copiesUid)
	}
	if copiesOid != 1 {
		t.Fatalf("sharing_copies rows among others=%d", copiesOid)
	}
}

// TestSaveCheckpointAssignsPerUserIDs pins the checkpoints restructure: the
// per-user next id is computed in its own scoped SELECT, id is passed as a
// placeholder, the scope placeholder is last, and PK(user_id, id) + UNIQUE(user_id, account,
// instant) hold across inserts, conflicts, and users.
func TestSaveCheckpointAssignsPerUserIDs(t *testing.T) {
	d := openSharedTestDatabase(t)
	s := privateTestPlan(t, d, "cp-a")
	other := privateTestPlan(t, d, "cp-b")

	mustAccount := func(st *sqliteStore, id string) {
		if _, err := st.CreateAccount(types.Account{ID: id, Name: id, Enabled: true}); err != nil && !store.IsIDConflict(err) {
			t.Fatal(err)
		}
	}
	mustAccount(s, "checking")
	mustAccount(other, "checking")

	// Two checkpoints for user A on different instants.
	if _, err := s.SaveCheckpoint(types.Checkpoint{AccountID: "checking", Balance: 1, ObservedAt: 100}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SaveCheckpoint(types.Checkpoint{AccountID: "checking", Balance: 2, ObservedAt: 200}); err != nil {
		t.Fatal(err)
	}
	// Conflict update on existing (user, account, instant).
	if _, err := s.SaveCheckpoint(types.Checkpoint{AccountID: "checking", Balance: 3, ObservedAt: 100}); err != nil {
		t.Fatal(err)
	}
	// User B has independent ids starting at 1.
	if _, err := other.SaveCheckpoint(types.Checkpoint{AccountID: "checking", Balance: 9, ObservedAt: 100}); err != nil {
		t.Fatal(err)
	}

	idsA := checkpointIDs(t, d, "cp-a")
	if len(idsA) != 2 || idsA[0] != 1 || idsA[1] != 2 {
		t.Fatalf("user A ids=%v", idsA)
	}
	// Conflict updated balance in place, no extra row.
	var balance float64
	if err := d.db.QueryRow(`SELECT balance FROM checkpoints WHERE user_id = ? AND observed_at = 100`, "cp-a").Scan(&balance); err != nil {
		t.Fatal(err)
	}
	if balance != 3 {
		t.Fatalf("conflict update balance=%v", balance)
	}
	idsB := checkpointIDs(t, d, "cp-b")
	if len(idsB) != 1 || idsB[0] != 1 {
		t.Fatalf("user B ids=%v", idsB)
	}
}

func checkpointIDs(t *testing.T, d *Database, userID string) []int64 {
	t.Helper()
	rows, err := d.db.Query(`SELECT id FROM checkpoints WHERE user_id = ? ORDER BY id`, userID)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	return ids
}

func strptr(s string) *string { return &s }
