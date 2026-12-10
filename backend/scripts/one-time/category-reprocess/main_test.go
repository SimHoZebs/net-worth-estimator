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

// groupUserSeed is one extra user assignment still holding a
// non-assignable group key, as production carried before leaves.
type groupUserSeed struct {
	key     string
	name    string
	bridge  string
	group   string
	updated int64
}

func seedReprocessDatabase(t *testing.T) (path string, ids map[string]string) {
	t.Helper()
	return seedReprocessDatabaseWithGroupUsers(t, nil)
}

// seedReprocessDatabase builds a database with inferred, user, and bank
// assignments, assigned/evaluated/deferred evaluations, scan cursors for two
// users, and journal rows, then closes it. Extra group-user seeds add user
// assignments holding non-assignable group keys for conversion tests.
func seedReprocessDatabaseWithGroupUsers(t *testing.T, extras []groupUserSeed) (path string, ids map[string]string) {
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
	for _, extra := range extras {
		ids[extra.key] = seedBankRow(t, scoped, extra.name, extra.bridge)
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
		VALUES ('alice', ?, 'MEDICAL_CARE', 'user', '', 200)`, ids["user"])
	exec(`INSERT INTO transaction_categories(user_id, transaction_id, category, source, producer, updated_at)
		VALUES ('alice', ?, 'GENERAL_MERCHANDISE_GENERAL_SHOPPING', 'bank', 'simplefin', 300)`, ids["bank"])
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
	for _, extra := range extras {
		exec(`INSERT INTO transaction_categories(user_id, transaction_id, category, source, producer, updated_at)
			VALUES ('alice', ?, ?, 'user', '', ?)`, ids[extra.key], extra.group, extra.updated)
	}
	exec(`INSERT INTO category_feedback(user_id, transaction_id, action, category, name, direction, facts_json, created_at)
		VALUES ('alice', ?, 'assign', 'MEDICAL', 'USER ROW', 'out', '{"description":"USER ROW"}', 600)`, ids["user"])
	exec(`INSERT INTO category_feedback(user_id, transaction_id, action, category, name, direction, facts_json, created_at)
		VALUES ('alice', ?, 'clear', 'FOOD_AND_DRINK', 'USER ROW', 'out', NULL, 700)`, ids["user"])
	if err := database.Close(); err != nil {
		t.Fatal(err)
	}
	return path, ids
}

func sameCounts(a, b counts) bool {
	return a.InferredDeleted == b.InferredDeleted &&
		a.EvaluationsDeleted == b.EvaluationsDeleted &&
		a.DeferredKept == b.DeferredKept &&
		a.ScanProgressDeleted == b.ScanProgressDeleted &&
		a.UserConverted == b.UserConverted &&
		len(a.Conversions) == len(b.Conversions)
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

	dry, err := upgrade(path, true, nil)
	if err != nil {
		t.Fatal(err)
	}
	wantDry := counts{InferredDeleted: 2, EvaluationsDeleted: 3, DeferredKept: 1, ScanProgressDeleted: 2}
	if !sameCounts(dry, wantDry) {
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

	done, err := upgrade(path, false, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !sameCounts(done, wantDry) {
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
	if got := countRows(t, db, `SELECT COUNT(*) FROM transaction_categories WHERE source = 'user' AND transaction_id = ? AND category = 'MEDICAL_CARE'`, ids["user"]); got != 1 {
		t.Fatalf("user assignment changed: %d", got)
	}
	if got := countRows(t, db, `SELECT COUNT(*) FROM transaction_categories WHERE source = 'bank' AND transaction_id = ? AND category = 'GENERAL_MERCHANDISE_GENERAL_SHOPPING'`, ids["bank"]); got != 1 {
		t.Fatalf("bank assignment changed: %d", got)
	}
	if got := protectedRows(t, db); got != before {
		t.Fatalf("protected rows changed:\nbefore %s\nafter %s", before, got)
	}
	db.Close()

	again, err := upgrade(path, false, nil)
	if err != nil {
		t.Fatal(err)
	}
	wantAgain := counts{InferredDeleted: 0, EvaluationsDeleted: 0, DeferredKept: 1, ScanProgressDeleted: 0}
	if !sameCounts(again, wantAgain) {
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

	dry, err := upgrade(path, true, nil)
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
			if _, err := upgrade(path, false, nil); err == nil || !strings.Contains(err.Error(), test.want) {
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

func userCategoryOf(t *testing.T, db *sql.DB, transactionID string) string {
	t.Helper()
	var category string
	if err := db.QueryRow(`SELECT category FROM transaction_categories WHERE transaction_id = ? AND source = 'user'`, transactionID).Scan(&category); err != nil {
		t.Fatalf("read user category %s: %v", transactionID, err)
	}
	return category
}

func conversionExtras() []groupUserSeed {
	return []groupUserSeed{
		{key: "conv-food", name: "WHOLE FOODS MARKET", bridge: "row-conv-food", group: "FOOD_AND_DRINK", updated: 210},
		{key: "conv-gas", name: "SHELL OIL", bridge: "row-conv-gas", group: "TRANSPORTATION", updated: 220},
		{key: "conv-zelle", name: "Zelle payment to Alex Example", bridge: "row-conv-zelle", group: "TRANSFER_OUT", updated: 230},
	}
}

func TestUpgradeConvertsGroupUserAssignmentsViaKeyword(t *testing.T) {
	path, ids := seedReprocessDatabaseWithGroupUsers(t, conversionExtras())
	want := map[string]string{
		ids["conv-food"]:  types.CategoryFoodAndDrinkGroceries,
		ids["conv-gas"]:   types.CategoryTransportationGas,
		ids["conv-zelle"]: types.CategoryTransferOutPaymentsToPeople,
	}
	from := map[string]string{
		ids["conv-food"]:  "FOOD_AND_DRINK",
		ids["conv-gas"]:   "TRANSPORTATION",
		ids["conv-zelle"]: "TRANSFER_OUT",
	}
	updated := map[string]int64{ids["conv-food"]: 210, ids["conv-gas"]: 220, ids["conv-zelle"]: 230}

	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	before := protectedRows(t, db)
	db.Close()

	dry, err := upgrade(path, true, nil)
	if err != nil {
		t.Fatal(err)
	}
	if dry.UserConverted != 3 || len(dry.Conversions) != 3 {
		t.Fatalf("dry run=%+v, want 3 conversions", dry)
	}

	db, err = sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	for id, group := range from {
		if got := userCategoryOf(t, db, id); got != group {
			t.Fatalf("dry run converted %s to %q, want still %q", id, got, group)
		}
	}
	db.Close()

	done, err := upgrade(path, false, nil)
	if err != nil {
		t.Fatal(err)
	}
	if done.UserConverted != 3 {
		t.Fatalf("reprocess=%+v, want 3 conversions", done)
	}
	planned := map[string]string{}
	for _, conversion := range done.Conversions {
		planned[conversion.TransactionID] = conversion.To
		if conversion.From != from[conversion.TransactionID] {
			t.Fatalf("conversion=%+v, want from %q", conversion, from[conversion.TransactionID])
		}
	}
	for id, leaf := range want {
		if planned[id] != leaf {
			t.Fatalf("planned[%s]=%q, want %q (all=%v)", id, planned[id], leaf, planned)
		}
	}

	db, err = sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for id, leaf := range want {
		if got := userCategoryOf(t, db, id); got != leaf {
			t.Fatalf("converted %s=%q, want %q", id, got, leaf)
		}
	}
	// Every other protected row is byte-identical: the after snapshot is the
	// before snapshot with exactly the converted lines' categories swapped.
	expected := before
	for id, leaf := range want {
		beforeLine := fmt.Sprintf("assign %q %q %q %q %q %d\n", "alice", id, from[id], "user", "", updated[id])
		afterLine := fmt.Sprintf("assign %q %q %q %q %q %d\n", "alice", id, leaf, "user", "", updated[id])
		if !strings.Contains(expected, beforeLine) {
			t.Fatalf("before snapshot missing %q in:\n%s", beforeLine, expected)
		}
		expected = strings.Replace(expected, beforeLine, afterLine, 1)
	}
	if got := protectedRows(t, db); got != expected {
		t.Fatalf("protected rows changed beyond conversions:\nbefore %s\nafter %s\nwant %s", before, got, expected)
	}
	if got := countRows(t, db, `SELECT COUNT(*) FROM transaction_categories WHERE source = 'inferred'`); got != 0 {
		t.Fatalf("inferred rows remain: %d", got)
	}
}

func TestUpgradeRefusesUnconvertibleGroupUserRowWithoutWriting(t *testing.T) {
	extras := []groupUserSeed{
		{key: "conv-mystery", name: "MYSTERY MERCHANT XYZ", bridge: "row-conv-mystery", group: "FOOD_AND_DRINK", updated: 210},
	}
	path, ids := seedReprocessDatabaseWithGroupUsers(t, extras)
	for _, dryRun := range []bool{true, false} {
		_, err := upgrade(path, dryRun, nil)
		if err == nil || !strings.Contains(err.Error(), ids["conv-mystery"]) {
			t.Fatalf("dryRun=%v error=%v, want refusal naming %s", dryRun, err, ids["conv-mystery"])
		}
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if got := userCategoryOf(t, db, ids["conv-mystery"]); got != "FOOD_AND_DRINK" {
		t.Fatalf("refusal rewrote the row: %q", got)
	}
	if got := countRows(t, db, `SELECT COUNT(*) FROM transaction_categories WHERE source = 'inferred'`); got != 2 {
		t.Fatalf("refusal deleted inferred rows: %d remain", got)
	}
}

func TestUpgradeRefusesOutOfGroupClassifierLeafWithoutWriting(t *testing.T) {
	extras := []groupUserSeed{
		{key: "conv-wrong", name: "WHOLE FOODS MARKET", bridge: "row-conv-wrong", group: "TRANSPORTATION", updated: 210},
	}
	path, ids := seedReprocessDatabaseWithGroupUsers(t, extras)
	_, err := upgrade(path, false, nil)
	if err == nil || !strings.Contains(err.Error(), ids["conv-wrong"]) {
		t.Fatalf("error=%v, want refusal naming %s", err, ids["conv-wrong"])
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if got := userCategoryOf(t, db, ids["conv-wrong"]); got != "TRANSPORTATION" {
		t.Fatalf("refusal rewrote the row: %q", got)
	}
	if got := countRows(t, db, `SELECT COUNT(*) FROM transaction_categories WHERE source = 'inferred'`); got != 2 {
		t.Fatalf("refusal deleted inferred rows: %d remain", got)
	}
}

func TestUpgradeExplicitMapConvertsUnconvertibleAndOverridesClassifier(t *testing.T) {
	extras := []groupUserSeed{
		{key: "conv-mystery", name: "MYSTERY MERCHANT XYZ", bridge: "row-conv-mystery", group: "FOOD_AND_DRINK", updated: 210},
		{key: "conv-wrong", name: "WHOLE FOODS MARKET", bridge: "row-conv-wrong", group: "TRANSPORTATION", updated: 220},
	}
	path, ids := seedReprocessDatabaseWithGroupUsers(t, extras)
	mappings := []string{
		ids["conv-mystery"] + "=FOOD_AND_DRINK_DINING_OUT",
		ids["conv-wrong"] + "=TRANSPORTATION_PARKING_AND_TOLLS",
	}
	done, err := upgrade(path, false, mappings)
	if err != nil {
		t.Fatal(err)
	}
	if done.UserConverted != 2 {
		t.Fatalf("reprocess=%+v, want 2 conversions", done)
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if got := userCategoryOf(t, db, ids["conv-mystery"]); got != types.CategoryFoodAndDrinkDiningOut {
		t.Fatalf("mapped mystery=%q", got)
	}
	if got := userCategoryOf(t, db, ids["conv-wrong"]); got != types.CategoryTransportationParkingAndTolls {
		t.Fatalf("mapped override=%q", got)
	}
}

func TestUpgradeRejectsInvalidExplicitMapsWithoutWriting(t *testing.T) {
	extras := []groupUserSeed{
		{key: "conv-mystery", name: "MYSTERY MERCHANT XYZ", bridge: "row-conv-mystery", group: "FOOD_AND_DRINK", updated: 210},
	}
	cases := map[string]func(string) []string{
		"missing equals": func(id string) []string { return []string{id} },
		"group key":      func(id string) []string { return []string{id + "=FOOD_AND_DRINK"} },
		"unknown key":    func(id string) []string { return []string{id + "=NOPE"} },
		"unknown id":     func(id string) []string { return []string{"no-such-transaction=FOOD_AND_DRINK_DINING_OUT"} },
		"duplicate id": func(id string) []string {
			return []string{id + "=FOOD_AND_DRINK_DINING_OUT", id + "=FOOD_AND_DRINK_COFFEE"}
		},
		"unneeded id": func(id string) []string { return []string{id + "=FOOD_AND_DRINK_DINING_OUT"} },
	}
	for name, build := range cases {
		t.Run(name, func(t *testing.T) {
			path, ids := seedReprocessDatabaseWithGroupUsers(t, extras)
			mappings := build(ids["conv-mystery"])
			if name == "unneeded id" {
				// The needed row converts by map, but a second entry names
				// the base user row, which already holds an assignable key.
				mappings = append(mappings, ids["user"]+"=MEDICAL_CARE")
			}
			if _, err := upgrade(path, false, mappings); err == nil {
				t.Fatalf("mappings %v were accepted", mappings)
			}
			db, err := sql.Open("sqlite", path)
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			if got := userCategoryOf(t, db, ids["conv-mystery"]); got != "FOOD_AND_DRINK" {
				t.Fatalf("invalid map rewrote the row: %q", got)
			}
			if got := countRows(t, db, `SELECT COUNT(*) FROM transaction_categories WHERE source = 'inferred'`); got != 2 {
				t.Fatalf("invalid map deleted inferred rows: %d remain", got)
			}
		})
	}
}

// TestUpgradeExplicitMapCrossesGroupsForOwnerDecisions covers the two
// production owner decisions: automatic keyword conversion stays within
// the stored group (both rows refuse without a map), but an explicit
// --map may target any assignable key, including another group.
func TestUpgradeExplicitMapCrossesGroupsForOwnerDecisions(t *testing.T) {
	extras := []groupUserSeed{
		{key: "conv-anjum", name: "Zelle payment to Anjum", bridge: "row-conv-anjum", group: "FOOD_AND_DRINK", updated: 210},
		{key: "conv-boa", name: "ORIG CO NAME:BANK OF AMERICA ONLINE PMT", bridge: "row-conv-boa", group: "TRANSPORTATION", updated: 220},
	}
	path, ids := seedReprocessDatabaseWithGroupUsers(t, extras)
	if _, err := upgrade(path, false, nil); err == nil ||
		!strings.Contains(err.Error(), ids["conv-anjum"]) || !strings.Contains(err.Error(), ids["conv-boa"]) {
		t.Fatalf("automatic conversion error=%v, want refusal naming both owner-decision rows", err)
	}
	mappings := []string{
		ids["conv-anjum"] + "=FOOD_AND_DRINK_DINING_OUT",
		ids["conv-boa"] + "=LOAN_PAYMENTS",
	}
	done, err := upgrade(path, false, mappings)
	if err != nil {
		t.Fatal(err)
	}
	if done.UserConverted != 2 {
		t.Fatalf("reprocess=%+v, want 2 conversions", done)
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if got := userCategoryOf(t, db, ids["conv-anjum"]); got != types.CategoryFoodAndDrinkDiningOut {
		t.Fatalf("anjum row=%q, want %q", got, types.CategoryFoodAndDrinkDiningOut)
	}
	if got := userCategoryOf(t, db, ids["conv-boa"]); got != types.CategoryLoanPayments {
		t.Fatalf("boa row=%q, want %q", got, types.CategoryLoanPayments)
	}
}

// TestUpgradeVerbatimStoredKeysConvert covers the raw stored-key check: a
// padded leaf and a padded group are not assignable verbatim, so both
// convert through the keyword classifier to the exact leaf.
func TestUpgradeVerbatimStoredKeysConvert(t *testing.T) {
	extras := []groupUserSeed{
		{key: "conv-padded-leaf", name: "WHOLE FOODS MARKET", bridge: "row-conv-padded-leaf", group: " FOOD_AND_DRINK_GROCERIES ", updated: 210},
		{key: "conv-padded-group", name: "TRADER JOES #123", bridge: "row-conv-padded-group", group: " FOOD_AND_DRINK ", updated: 220},
	}
	path, ids := seedReprocessDatabaseWithGroupUsers(t, extras)
	done, err := upgrade(path, false, nil)
	if err != nil {
		t.Fatal(err)
	}
	if done.UserConverted != 2 {
		t.Fatalf("reprocess=%+v, want 2 conversions", done)
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, key := range []string{"conv-padded-leaf", "conv-padded-group"} {
		if got := userCategoryOf(t, db, ids[key]); got != types.CategoryFoodAndDrinkGroceries {
			t.Fatalf("padded %s=%q, want exact %q", key, got, types.CategoryFoodAndDrinkGroceries)
		}
	}
}

// TestUpgradeUnknownStoredKeyNeedsExplicitMap: an unknown stored key has
// no group for automatic conversion to stay within, so it refuses until
// the operator supplies an explicit map to any assignable key.
func TestUpgradeUnknownStoredKeyNeedsExplicitMap(t *testing.T) {
	extras := []groupUserSeed{
		{key: "conv-unknown", name: "WHOLE FOODS MARKET", bridge: "row-conv-unknown", group: "NOPE_KEY", updated: 210},
	}
	path, ids := seedReprocessDatabaseWithGroupUsers(t, extras)
	if _, err := upgrade(path, false, nil); err == nil || !strings.Contains(err.Error(), ids["conv-unknown"]) {
		t.Fatalf("error=%v, want refusal naming %s", err, ids["conv-unknown"])
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if got := userCategoryOf(t, db, ids["conv-unknown"]); got != "NOPE_KEY" {
		t.Fatalf("refusal rewrote the row: %q", got)
	}
	db.Close()
	done, err := upgrade(path, false, []string{ids["conv-unknown"] + "=FOOD_AND_DRINK_GROCERIES"})
	if err != nil {
		t.Fatal(err)
	}
	if done.UserConverted != 1 {
		t.Fatalf("reprocess=%+v, want 1 conversion", done)
	}
	db, err = sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if got := userCategoryOf(t, db, ids["conv-unknown"]); got != types.CategoryFoodAndDrinkGroceries {
		t.Fatalf("mapped unknown=%q", got)
	}
}

// TestUpgradeRefusesHotWALWithoutTouchingFiles: a non-checkpointed
// candidate (main plus a live -wal and -shm) is refused before any
// connection opens, so all three files stay byte-identical even though
// the database also holds an unconvertible row. After the probe
// connection closes and checkpoints, the planning refusal names that row
// and still leaves the main file unchanged.
func TestUpgradeRefusesHotWALWithoutTouchingFiles(t *testing.T) {
	extras := []groupUserSeed{
		{key: "conv-mystery", name: "MYSTERY MERCHANT XYZ", bridge: "row-conv-mystery", group: "FOOD_AND_DRINK", updated: 210},
	}
	path, ids := seedReprocessDatabaseWithGroupUsers(t, extras)

	probe, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	probe.SetMaxOpenConns(1)
	if _, err := probe.Exec(`PRAGMA journal_mode=WAL`); err != nil {
		t.Fatal(err)
	}
	tx, err := probe.Begin()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(`UPDATE transaction_categories SET producer = 'hot-wal-probe' WHERE user_id = 'alice' AND transaction_id = ?`, ids["user"]); err != nil {
		t.Fatal(err)
	}
	// Commit while the probe stays open: the frames sit in the WAL,
	// uncheckpointed, so the triplet is genuinely hot.
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	walInfo, err := os.Stat(path + "-wal")
	if err != nil {
		t.Fatal(err)
	}
	if walInfo.Size() == 0 {
		t.Fatal("probe write left an empty WAL; expected a hot WAL triplet")
	}
	if _, err := os.Stat(path + "-shm"); err != nil {
		t.Fatalf("hot WAL has no -shm: %v", err)
	}
	snapshot := func() map[string][]byte {
		out := map[string][]byte{}
		for _, suffix := range []string{"", "-wal", "-shm"} {
			data, err := os.ReadFile(path + suffix)
			if err != nil {
				t.Fatal(err)
			}
			out[suffix] = data
		}
		return out
	}
	before := snapshot()
	for _, dryRun := range []bool{true, false} {
		if _, err := upgrade(path, dryRun, nil); err == nil || !strings.Contains(err.Error(), "non-empty WAL") {
			t.Fatalf("dryRun=%v error=%v, want hot WAL refusal", dryRun, err)
		}
	}
	for suffix, data := range before {
		after, err := os.ReadFile(path + suffix)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(data, after) {
			t.Fatalf("hot WAL refusal changed %q file", suffix)
		}
	}
	if err := probe.Close(); err != nil {
		t.Fatal(err)
	}

	mainBefore, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := upgrade(path, false, nil); err == nil || !strings.Contains(err.Error(), ids["conv-mystery"]) {
		t.Fatalf("error=%v, want planning refusal naming %s", err, ids["conv-mystery"])
	}
	mainAfter, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(mainBefore, mainAfter) {
		t.Fatal("planning refusal changed the checkpointed database file")
	}
	for _, suffix := range []string{"-wal", "-shm"} {
		if _, err := os.Lstat(path + suffix); !os.IsNotExist(err) {
			t.Fatalf("planning refusal left a %s sidecar (err=%v)", suffix, err)
		}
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
	if _, err := upgrade(path, true, nil); err == nil || !strings.Contains(err.Error(), "hot rollback journal") {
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
