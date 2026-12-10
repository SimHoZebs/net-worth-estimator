package main

import (
	"bytes"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/simhozebs/net-worth-estimator/backend/internal/store"
	"github.com/simhozebs/net-worth-estimator/backend/internal/store/adapters/sqlite"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

func seedBankRow(t *testing.T, scoped store.Store, name, bridgeID string) string {
	t.Helper()
	source := "checking"
	transaction := types.Transaction{
		Name:            name,
		Source:          store.SourceBankSync,
		SourceAccountID: &source,
		Amount:          types.TransactionAmountResolution{Resolver: "expression", Config: map[string]any{"expression": "10.00"}, Inputs: map[string]types.AmountInputBinding{}},
		PostedTime:      1794657600,
		TransactionTime: 1794657600,
		Enabled:         true,
	}
	summary, err := scoped.ApplySync(nil, []store.BankDirective{{Upsert: &store.BankUpsert{
		Transaction: transaction,
		Keys:        []store.BankKey{{Provider: store.ProviderSimpleFIN, AccountID: "bridge-checking", TransactionID: bridgeID}},
		Facts:       &types.TransactionFacts{Description: name, Amount: "-10.00", Currency: "USD", PostedTime: 1794657600},
	}}})
	if err != nil {
		t.Fatal(err)
	}
	if summary.SettledInserted != 1 {
		t.Fatalf("seed %s = %+v", name, summary)
	}
	rows, err := scoped.LoadBankTransactions()
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range rows {
		if row.Transaction.Name == name {
			return row.Transaction.ID
		}
	}
	t.Fatalf("seeded transaction %q not found", name)
	return ""
}

// protectedRows renders the user/bank assignments and the feedback journal in
// content order, the same rows the tool must never touch.
func protectedRows(t *testing.T, db *sql.DB) string {
	t.Helper()
	var out strings.Builder
	rows, err := db.Query(`SELECT user_id, transaction_id, category, source, producer, updated_at
		FROM transaction_categories WHERE source IN ('user', 'bank') ORDER BY user_id, transaction_id`)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var userID, transactionID, category, source, producer string
		var updatedAt int64
		if err := rows.Scan(&userID, &transactionID, &category, &source, &producer, &updatedAt); err != nil {
			rows.Close()
			t.Fatal(err)
		}
		fmt.Fprintf(&out, "assign %q %q %q %q %q %d\n", userID, transactionID, category, source, producer, updatedAt)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	rows.Close()
	rows, err = db.Query(`SELECT seq, user_id, transaction_id, action, category, name, direction, facts_json, created_at
		FROM category_feedback ORDER BY seq`)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var seq, createdAt int64
		var userID, transactionID, action, name, direction string
		var category, facts sql.NullString
		if err := rows.Scan(&seq, &userID, &transactionID, &action, &category, &name, &direction, &facts, &createdAt); err != nil {
			rows.Close()
			t.Fatal(err)
		}
		fmt.Fprintf(&out, "journal %d %q %q %q %q %q %q %q %d\n", seq, userID, transactionID, action, category.String, name, direction, facts.String, createdAt)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	rows.Close()
	return out.String()
}

func countRows(t *testing.T, db *sql.DB, query string, args ...any) int {
	t.Helper()
	var n int
	if err := db.QueryRow(query, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// seedReprocessDatabase builds a database with inferred, user, and bank
// assignments, assigned/evaluated/deferred evaluations, scan cursors for two
// users, and journal rows, then closes it.
func seedReprocessDatabase(t *testing.T) (path string, ids map[string]string) {
	t.Helper()
	path = filepath.Join(t.TempDir(), "app.db")
	database, err := sqlite.SetupDatabase(path)
	if err != nil {
		t.Fatal(err)
	}
	scoped, err := database.EnsureUser("alice", "https://issuer.test", "alice")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := database.EnsureUser("bob", "https://issuer.test", "bob"); err != nil {
		t.Fatal(err)
	}
	if _, err := scoped.CreateAccount(types.Account{ID: "checking", Name: "Checking", Enabled: true}); err != nil {
		t.Fatal(err)
	}
	ids = map[string]string{
		"inferred-a": seedBankRow(t, scoped, "INFERRED A", "row-a"),
		"inferred-b": seedBankRow(t, scoped, "INFERRED B", "row-b"),
		"user":       seedBankRow(t, scoped, "USER ROW", "row-user"),
		"bank":       seedBankRow(t, scoped, "BANK ROW", "row-bank"),
		"terminal":   seedBankRow(t, scoped, "TERMINAL ROW", "row-terminal"),
		"deferred":   seedBankRow(t, scoped, "DEFERRED ROW", "row-deferred"),
	}
	db := database.SQL()
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := db.Exec(query, args...); err != nil {
			t.Fatalf("seed %s: %v", query, err)
		}
	}
	for _, key := range []string{"inferred-a", "inferred-b"} {
		exec(`INSERT INTO transaction_categories(user_id, transaction_id, category, source, producer, updated_at)
			VALUES ('alice', ?, 'PERSONAL_CARE', 'inferred', 'keyword-v1', 100)`, ids[key])
	}
	exec(`INSERT INTO transaction_categories(user_id, transaction_id, category, source, producer, updated_at)
		VALUES ('alice', ?, 'MEDICAL', 'user', '', 200)`, ids["user"])
	exec(`INSERT INTO transaction_categories(user_id, transaction_id, category, source, producer, updated_at)
		VALUES ('alice', ?, 'GENERAL_MERCHANDISE', 'bank', 'simplefin', 300)`, ids["bank"])
	for transactionID, outcome := range map[string]string{
		ids["inferred-a"]: "assigned",
		ids["inferred-b"]: "assigned",
		ids["terminal"]:   "evaluated",
		ids["deferred"]:   "deferred",
	} {
		exec(`INSERT INTO category_evaluations(user_id, transaction_id, evidence_hash, classifier_version, outcome, attempts, next_attempt_at, problem_code, evaluated_at)
			VALUES ('alice', ?, 'hash', 'composite/test', ?, 1, 0, '', 400)`, transactionID, outcome)
	}
	exec(`INSERT INTO category_scan_progress(user_id, posted_time, transaction_id, updated_at) VALUES ('alice', 1794657600, ?, 500)`, ids["inferred-a"])
	exec(`INSERT INTO category_scan_progress(user_id, posted_time, transaction_id, updated_at) VALUES ('bob', 1794657600, 'gone', 500)`)
	exec(`INSERT INTO category_feedback(user_id, transaction_id, action, category, name, direction, facts_json, created_at)
		VALUES ('alice', ?, 'assign', 'MEDICAL', 'USER ROW', 'out', '{"description":"USER ROW"}', 600)`, ids["user"])
	exec(`INSERT INTO category_feedback(user_id, transaction_id, action, category, name, direction, facts_json, created_at)
		VALUES ('alice', ?, 'clear', 'FOOD_AND_DRINK', 'USER ROW', 'out', NULL, 700)`, ids["user"])
	if err := database.Close(); err != nil {
		t.Fatal(err)
	}
	return path, ids
}

func TestUpgradeReprocessDeletesOnlyInferredAndTerminal(t *testing.T) {
	path, ids := seedReprocessDatabase(t)

	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	before := protectedRows(t, db)
	if got := countRows(t, db, `SELECT COUNT(*) FROM transaction_categories WHERE source = 'inferred'`); got != 2 {
		t.Fatalf("seed inferred=%d, want 2", got)
	}
	db.Close()

	dry, err := upgrade(path, true)
	if err != nil {
		t.Fatal(err)
	}
	wantDry := counts{InferredDeleted: 2, EvaluationsDeleted: 3, DeferredKept: 1, ScanProgressDeleted: 2}
	if dry != wantDry {
		t.Fatalf("dry run=%+v, want %+v", dry, wantDry)
	}

	db, err = sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if got := countRows(t, db, `SELECT COUNT(*) FROM transaction_categories WHERE source = 'inferred'`); got != 2 {
		t.Fatalf("dry run deleted inferred rows: %d remain", got)
	}
	if got := protectedRows(t, db); got != before {
		t.Fatalf("dry run changed protected rows:\nbefore %s\nafter %s", before, got)
	}
	db.Close()

	done, err := upgrade(path, false)
	if err != nil {
		t.Fatal(err)
	}
	if done != wantDry {
		t.Fatalf("reprocess=%+v, want %+v", done, wantDry)
	}

	db, err = sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if got := countRows(t, db, `SELECT COUNT(*) FROM transaction_categories WHERE source = 'inferred'`); got != 0 {
		t.Fatalf("inferred rows remain: %d", got)
	}
	if got := countRows(t, db, `SELECT COUNT(*) FROM category_evaluations WHERE outcome != 'deferred'`); got != 0 {
		t.Fatalf("non-deferred evaluations remain: %d", got)
	}
	if got := countRows(t, db, `SELECT COUNT(*) FROM category_evaluations WHERE outcome = 'deferred' AND transaction_id = ?`, ids["deferred"]); got != 1 {
		t.Fatalf("deferred evaluation not kept: %d", got)
	}
	if got := countRows(t, db, `SELECT COUNT(*) FROM category_scan_progress`); got != 0 {
		t.Fatalf("scan cursors remain: %d", got)
	}
	if got := countRows(t, db, `SELECT COUNT(*) FROM transaction_categories WHERE source = 'user' AND transaction_id = ? AND category = 'MEDICAL'`, ids["user"]); got != 1 {
		t.Fatalf("user assignment changed: %d", got)
	}
	if got := countRows(t, db, `SELECT COUNT(*) FROM transaction_categories WHERE source = 'bank' AND transaction_id = ? AND category = 'GENERAL_MERCHANDISE'`, ids["bank"]); got != 1 {
		t.Fatalf("bank assignment changed: %d", got)
	}
	if got := protectedRows(t, db); got != before {
		t.Fatalf("protected rows changed:\nbefore %s\nafter %s", before, got)
	}
	db.Close()

	again, err := upgrade(path, false)
	if err != nil {
		t.Fatal(err)
	}
	wantAgain := counts{InferredDeleted: 0, EvaluationsDeleted: 0, DeferredKept: 1, ScanProgressDeleted: 0}
	if again != wantAgain {
		t.Fatalf("repeat reprocess=%+v, want %+v", again, wantAgain)
	}
}

func TestUpgradeReprocessDryRunIsPure(t *testing.T) {
	path, _ := seedReprocessDatabase(t)
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	sidecarsBefore := map[string]bool{}
	for _, suffix := range []string{"-journal", "-wal", "-shm"} {
		_, err := os.Lstat(path + suffix)
		sidecarsBefore[suffix] = err == nil
		if err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
	}

	dry, err := upgrade(path, true)
	if err != nil {
		t.Fatal(err)
	}
	if dry.InferredDeleted != 2 {
		t.Fatalf("dry run=%+v, want 2 inferred assignments", dry)
	}

	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, after) {
		t.Fatal("dry run changed the database file")
	}
	for suffix, existed := range sidecarsBefore {
		_, err := os.Lstat(path + suffix)
		if existed && !os.IsNotExist(err) {
			continue
		}
		if !existed && err == nil {
			t.Fatalf("dry run created the %s sidecar", suffix)
		}
		if err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
	}

	db, err := sql.Open("sqlite", "file:"+path+"?mode=ro")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if got := countRows(t, db, `SELECT COUNT(*) FROM transaction_categories WHERE source = 'inferred'`); got != 2 {
		t.Fatalf("dry run deleted inferred rows: %d remain", got)
	}
}

func writeRawDatabase(t *testing.T, statements ...string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "raw.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	for _, statement := range statements {
		if _, err := db.Exec(statement); err != nil {
			db.Close()
			t.Fatalf("seed %s: %v", statement, err)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestUpgradeReprocessRejectsPartialSchemaWithoutWriting(t *testing.T) {
	goodCategories := `CREATE TABLE transaction_categories (user_id TEXT, transaction_id TEXT, category TEXT, source TEXT, producer TEXT, updated_at INTEGER)`
	goodEvaluations := `CREATE TABLE category_evaluations (user_id TEXT, transaction_id TEXT, evidence_hash TEXT, classifier_version TEXT, outcome TEXT, attempts INTEGER, next_attempt_at INTEGER, problem_code TEXT, evaluated_at INTEGER)`
	goodScan := `CREATE TABLE category_scan_progress (user_id TEXT, posted_time INTEGER, transaction_id TEXT, updated_at INTEGER)`
	for _, test := range []struct {
		name       string
		statements []string
		want       string
	}{
		{
			name:       "missing category tables",
			statements: []string{`CREATE TABLE unrelated (id TEXT)`, `INSERT INTO unrelated VALUES ('x')`},
			want:       "missing the transaction_categories table",
		},
		{
			name: "feedback table missing a column",
			statements: []string{
				goodCategories, goodEvaluations, goodScan,
				`CREATE TABLE category_feedback (user_id TEXT, seq INTEGER, transaction_id TEXT, action TEXT, category TEXT, name TEXT, direction TEXT, created_at INTEGER)`,
			},
			want: "category_feedback table has unexpected columns",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			path := writeRawDatabase(t, test.statements...)
			before, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := upgrade(path, false); err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("upgrade error = %v, want %q", err, test.want)
			}
			after, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(before, after) {
				t.Fatal("partial schema refusal changed the database file")
			}
		})
	}
}

func TestUpgradeReprocessRejectsHotJournalWithoutWriting(t *testing.T) {
	path, _ := seedReprocessDatabase(t)
	if err := os.WriteFile(path+"-journal", []byte("hot"), 0o600); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := upgrade(path, true); err == nil || !strings.Contains(err.Error(), "hot rollback journal") {
		t.Fatalf("upgrade error = %v, want hot journal refusal", err)
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, after) {
		t.Fatal("hot journal refusal changed the database file")
	}
}
