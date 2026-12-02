package main

import (
	"bytes"
	"database/sql"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/simhozebs/net-worth-estimator/backend/internal/store"
	"github.com/simhozebs/net-worth-estimator/backend/internal/store/adapters/sqlite"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

const retireOccurred = int64(1775044800) // 2026-04-01 12:00 UTC

// seedFabricatedClaim seeds a settled claimed bank row in the legacy fabricated
// shape: pending = 0 with posted_time copied from transaction_time. Under the
// current runtime claims keep pending holds pending, so only a pre-retirement
// database carries this shape.
func seedFabricatedClaim(t *testing.T, path, key, name, amount string, facts *types.TransactionFacts) string {
	t.Helper()
	db, err := sqlite.OpenDatabase(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	scoped, err := db.EnsureUser("alice", "https://issuer.test", "alice")
	if err != nil {
		t.Fatal(err)
	}
	account := "checking"
	if _, err := scoped.CreateAccount(types.Account{ID: account, Name: "Checking", Kind: types.AccountKindCash, Enabled: true}); err != nil {
		if !store.IsIDConflict(err) {
			t.Fatal(err)
		}
	}
	if _, err := scoped.CreateSchedule(types.Schedule{
		ID: "rent", Name: "Rent", SourceAccountID: &account, Enabled: true, StartDate: "2026-04-01",
		Recurrence: types.Recurrence{Unit: types.RecurrenceMonth, Interval: 1, MonthlyMode: types.RecurrenceMonthlyByDate},
		Amount:     types.TransactionAmountResolution{Resolver: "expression", Config: map[string]any{"expression": "100"}},
	}); err != nil {
		if !store.IsIDConflict(err) {
			t.Fatal(err)
		}
	}
	row := types.Transaction{
		Name: name, Source: store.SourceBankSync, SourceAccountID: &account, Enabled: true,
		TransactionTime: retireOccurred, PostedTime: retireOccurred,
		Amount: types.TransactionAmountResolution{Resolver: "expression", Config: map[string]any{"expression": amount}},
	}
	if _, err := scoped.ApplySync(nil, []store.BankDirective{{Upsert: &store.BankUpsert{
		Transaction: row,
		Keys:        []store.BankKey{{Provider: store.ProviderSimpleFIN, AccountID: "bridge-checking", TransactionID: key}},
		Facts:       facts,
	}}}); err != nil {
		t.Fatal(err)
	}
	model, err := scoped.LoadModel()
	if err != nil {
		t.Fatal(err)
	}
	var id string
	for _, transaction := range model.Transactions {
		if transaction.Name == name {
			id = transaction.ID
		}
	}
	if id == "" {
		t.Fatalf("seeded row %q missing from %+v", name, model.Transactions)
	}
	if _, err := scoped.SetTransactionClaims([]types.TransactionClaimUpdate{{
		TransactionID: id,
		Claim:         types.TransactionClaim{ScheduleID: "rent", OccurrenceDate: "2026-04-01"},
	}}); err != nil {
		t.Fatal(err)
	}
	return id
}

func seedRetireDB(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "app.db")
	db, err := sqlite.SetupDatabase(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestRetireRePendsSatelliteRows(t *testing.T) {
	path := seedRetireDB(t)
	id := seedFabricatedClaim(t, path, "pend", "Claimed provisional", "100",
		&types.TransactionFacts{Pending: true, PostedTime: 0})
	execSQL(t, path, `CREATE TABLE transaction_provisional_postings(
		user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
		transaction_id TEXT NOT NULL,
		PRIMARY KEY (user_id, transaction_id),
		FOREIGN KEY (user_id, transaction_id) REFERENCES transactions(user_id, id) ON DELETE CASCADE
	);`)
	execSQL(t, path, `INSERT INTO transaction_provisional_postings(user_id, transaction_id)
		SELECT user_id, id FROM transactions WHERE id = '`+id+`';`)

	var dryOut bytes.Buffer
	if code := run([]string{"--db", path, "--dry-run"}, &dryOut, &bytes.Buffer{}); code != 0 {
		t.Fatalf("dry run exit = %d, output %q", code, dryOut.String())
	}
	if !strings.Contains(dryOut.String(), "(1 rows to re-pend)") {
		t.Fatalf("dry run output = %q, want 1 row to re-pend", dryOut.String())
	}
	if got := queryValue(t, path, `SELECT pending || '/' || posted_time FROM transactions WHERE id = '`+id+`';`); got != "0/1775044800" {
		t.Fatalf("dry run rewrote the row: %s", got)
	}

	result, err := upgrade(path)
	if err != nil {
		t.Fatal(err)
	}
	if result.RePended != 1 || !result.Dropped {
		t.Fatalf("upgrade = %+v, want 1 row re-pended and satellite dropped", result)
	}
	if got := queryValue(t, path, `SELECT pending || '/' || posted_time FROM transactions WHERE id = '`+id+`';`); got != "1/0" {
		t.Fatalf("retired row = %s, want pending with cleared posted time", got)
	}
	if got := queryValue(t, path, `SELECT COUNT(*) FROM transaction_claims WHERE transaction_id = '`+id+`';`); got != "1" {
		t.Fatalf("claim lost during retirement")
	}
	if got := queryValue(t, path, `SELECT amount_resolution_json FROM transactions WHERE id = '`+id+`';`); !strings.Contains(got, "100") {
		t.Fatalf("amount changed during retirement: %s", got)
	}
	if got := queryValue(t, path, `SELECT enabled FROM transaction_sim WHERE transaction_id = '`+id+`';`); got != "1" {
		t.Fatalf("enablement changed during retirement: %s", got)
	}
	if got := queryValue(t, path, `SELECT COUNT(*) FROM sqlite_schema WHERE type='table' AND name='transaction_provisional_postings';`); got != "0" {
		t.Fatalf("satellite survived retirement")
	}

	repeat, err := upgrade(path)
	if err != nil {
		t.Fatal(err)
	}
	if repeat.RePended != 0 || repeat.Dropped {
		t.Fatalf("repeat = %+v, want idempotent no-op", repeat)
	}
}

func TestRetireRePendsFactsProvenLegacyRows(t *testing.T) {
	path := seedRetireDB(t)
	provenID := seedFabricatedClaim(t, path, "proven", "Facts proven", "100",
		&types.TransactionFacts{Pending: false, PostedTime: retireOccurred})
	execSQL(t, path, `UPDATE transaction_source_facts SET facts_json = '{"pending":true,"postedTime":0}'
		WHERE transaction_id = '`+provenID+`';`)
	settledID := seedFabricatedClaim(t, path, "settled", "Settled evidence", "100",
		&types.TransactionFacts{Pending: false, PostedTime: retireOccurred})
	unclaimedID := seedFabricatedClaim(t, path, "unclaimed", "Unclaimed", "100",
		&types.TransactionFacts{Pending: true, PostedTime: 0})
	execSQL(t, path, `DELETE FROM transaction_claims WHERE transaction_id = '`+unclaimedID+`';`)

	result, err := upgrade(path)
	if err != nil {
		t.Fatal(err)
	}
	if result.RePended != 1 {
		t.Fatalf("upgrade = %+v, want exactly the facts-proven row re-pended", result)
	}
	if got := queryValue(t, path, `SELECT pending || '/' || posted_time FROM transactions WHERE id = '`+provenID+`';`); got != "1/0" {
		t.Fatalf("facts-proven row = %s, want pending with cleared posted time", got)
	}
	if got := queryValue(t, path, `SELECT pending || '/' || posted_time FROM transactions WHERE id = '`+settledID+`';`); got != "0/1775044800" {
		t.Fatalf("settled-evidence row changed: %s", got)
	}
	if got := queryValue(t, path, `SELECT pending || '/' || posted_time FROM transactions WHERE id = '`+unclaimedID+`';`); got != "0/1775044800" {
		t.Fatalf("unclaimed row changed: %s", got)
	}
	if got := queryValue(t, path, `SELECT COUNT(*) FROM sqlite_schema WHERE type='table' AND name='transaction_provisional_postings';`); got != "0" {
		t.Fatalf("retirement created a satellite table")
	}
}

func TestRetireLeavesUnknownAndMissingFactsUntouched(t *testing.T) {
	for _, test := range []struct {
		name  string
		facts string
	}{
		{name: "missing facts row", facts: ""},
		{name: "settled facts", facts: `{"pending":false,"postedTime":1775044800}`},
		{name: "null pending", facts: `{"pending":null,"postedTime":0}`},
		{name: "pending without posted", facts: `{"pending":true}`},
		{name: "positive posted with pending", facts: `{"pending":true,"postedTime":1775044800}`},
		{name: "non-object", facts: `[]`},
	} {
		t.Run(test.name, func(t *testing.T) {
			path := seedRetireDB(t)
			id := seedFabricatedClaim(t, path, "row", "Unknown", "100",
				&types.TransactionFacts{Pending: false, PostedTime: retireOccurred})
			if test.facts == "" {
				execSQL(t, path, `DELETE FROM transaction_source_facts WHERE transaction_id = '`+id+`';`)
			} else {
				execSQL(t, path, `UPDATE transaction_source_facts SET facts_json = '`+test.facts+`' WHERE transaction_id = '`+id+`';`)
			}
			before := transactionSnapshot(t, path)
			result, err := upgrade(path)
			if err != nil {
				t.Fatal(err)
			}
			if result.RePended != 0 {
				t.Fatalf("upgrade = %+v, want unknown row untouched", result)
			}
			if got := transactionSnapshot(t, path); got != before {
				t.Fatalf("unknown row changed:\nbefore %s\nafter %s", before, got)
			}
		})
	}
}

func TestRetireAbortsOnMalformedFacts(t *testing.T) {
	path := seedRetireDB(t)
	id := seedFabricatedClaim(t, path, "row", "Broken", "100",
		&types.TransactionFacts{Pending: false, PostedTime: retireOccurred})
	// The analysis update trigger parses replacement facts; drop it so the
	// malformed fixture lands and the tool is the component that fails.
	execSQL(t, path, `DROP TRIGGER analysis_facts_update;
		UPDATE transaction_source_facts SET facts_json = '{"pending":true,"postedTime":' WHERE transaction_id = '`+id+`';`)
	before := transactionSnapshot(t, path)
	_, err := upgrade(path)
	if err == nil || !strings.Contains(err.Error(), "malformed source facts JSON") || !strings.Contains(err.Error(), id) {
		t.Fatalf("upgrade error = %v, want malformed candidate facts failure for %s", err, id)
	}
	if got := transactionSnapshot(t, path); got != before {
		t.Fatalf("failed retirement rewrote rows:\nbefore %s\nafter %s", before, got)
	}
	if got := queryValue(t, path, `SELECT COUNT(*) FROM sqlite_schema WHERE type='table' AND name='transaction_provisional_postings';`); got != "0" {
		t.Fatalf("failed retirement published a satellite table")
	}
}

func TestRetireIsIdempotentWithoutSatellite(t *testing.T) {
	path := seedRetireDB(t)
	id := seedFabricatedClaim(t, path, "row", "Proven", "100",
		&types.TransactionFacts{Pending: true, PostedTime: 0})
	first, err := upgrade(path)
	if err != nil {
		t.Fatal(err)
	}
	if first.RePended != 1 {
		t.Fatalf("first upgrade = %+v, want 1 row re-pended", first)
	}
	afterFirst := transactionSnapshot(t, path)
	second, err := upgrade(path)
	if err != nil {
		t.Fatal(err)
	}
	if second.RePended != 0 || second.Dropped {
		t.Fatalf("second upgrade = %+v, want no-op", second)
	}
	if got := transactionSnapshot(t, path); got != afterFirst {
		t.Fatalf("idempotent rerun changed rows:\nfirst %s\nsecond %s", afterFirst, got)
	}
	if got := queryValue(t, path, `SELECT pending || '/' || posted_time FROM transactions WHERE id = '`+id+`';`); got != "1/0" {
		t.Fatalf("row = %s, want pending with cleared posted time", got)
	}
}

func execSQL(t *testing.T, path, statement string) {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(statement); err != nil {
		t.Fatal(err)
	}
}

func queryValue(t *testing.T, path, query string) string {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var value string
	if err := db.QueryRow(query).Scan(&value); err != nil {
		t.Fatal(err)
	}
	return value
}

func transactionSnapshot(t *testing.T, path string) string {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	rows, err := db.Query(`SELECT user_id, id, name, source_account_id, destination_account_ids, amount_resolution_json, posted_time, transaction_time, source, pending, void FROM transactions ORDER BY user_id, id`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var snapshot strings.Builder
	for rows.Next() {
		var userID, id, name, destinations, amount, source string
		var sourceAccount sql.NullString
		var posted, transacted int64
		var pending, voided int64
		if err := rows.Scan(&userID, &id, &name, &sourceAccount, &destinations, &amount, &posted, &transacted, &source, &pending, &voided); err != nil {
			t.Fatal(err)
		}
		fmt.Fprintf(&snapshot, "%s|%s|%s|%v|%s|%s|%d|%d|%s|%d|%d\n", userID, id, name, sourceAccount, destinations, amount, posted, transacted, source, pending, voided)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return snapshot.String()
}
