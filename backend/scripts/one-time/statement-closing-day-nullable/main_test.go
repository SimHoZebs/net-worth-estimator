package main

import (
	"database/sql"
	"os"
	"path/filepath"
	"testing"

	_ "modernc.org/sqlite"
)

const baseSchema = `
CREATE TABLE schema_migrations(name TEXT PRIMARY KEY);
INSERT INTO schema_migrations(name) VALUES ('statement-closing-day-v1');
CREATE TABLE users(id TEXT PRIMARY KEY, issuer TEXT, subject TEXT);
CREATE TABLE accounts (
	user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	id TEXT NOT NULL,
	position INTEGER NOT NULL,
	name TEXT NOT NULL,
	kind TEXT NOT NULL DEFAULT 'cash',
	min_balance REAL,
	max_balance REAL,
	color TEXT,
	display_basis TEXT NOT NULL DEFAULT 'available',
	statement_closing_day INTEGER NOT NULL DEFAULT 19,
	enabled INTEGER NOT NULL,
	PRIMARY KEY (user_id, id)
);
CREATE TABLE payment_terms (
	user_id TEXT NOT NULL,
	model_account_id TEXT NOT NULL,
	position INTEGER NOT NULL,
	minimum_fixed REAL NOT NULL,
	minimum_percent REAL,
	due_day INTEGER NOT NULL,
	PRIMARY KEY(user_id, model_account_id),
	FOREIGN KEY(user_id, model_account_id) REFERENCES accounts(user_id, id) DEFERRABLE INITIALLY DEFERRED
);
CREATE TABLE checkpoints (
	user_id TEXT NOT NULL,
	model_account_id TEXT NOT NULL,
	balance REAL NOT NULL,
	observed_at INTEGER NOT NULL,
	PRIMARY KEY(user_id, model_account_id, observed_at),
	FOREIGN KEY(user_id, model_account_id) REFERENCES accounts(user_id, id) DEFERRABLE INITIALLY DEFERRED
);
CREATE INDEX accounts_kind ON accounts(kind);
`

func openDB(t *testing.T, path string) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`PRAGMA foreign_keys=ON`); err != nil {
		t.Fatal(err)
	}
	return db
}

func seed(t *testing.T, db *sql.DB) {
	t.Helper()
	if _, err := db.Exec(`INSERT INTO users(id, issuer, subject) VALUES ('u','https://issuer.test','u')`); err != nil {
		t.Fatal(err)
	}
	rows := []struct {
		id, kind, name string
		day            int
	}{
		{"card-a", "credit_card", "Card A", 15},
		{"card-b", "credit_card", "Card B", 31},
		{"checking", "cash", "Checking", 19},
		{"loan", "debt", "Loan", 22},
		{"home", "property", "Home", 19},
	}
	for i, r := range rows {
		if _, err := db.Exec(`INSERT INTO accounts(user_id,id,position,name,kind,min_balance,max_balance,color,display_basis,statement_closing_day,enabled) VALUES ('u',?,?,?,?,NULL,NULL,NULL,'available',?,1)`,
			r.id, i, r.name, r.kind, r.day); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec(`INSERT INTO checkpoints(user_id,model_account_id,balance,observed_at) VALUES ('u','card-a',-100,1)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO payment_terms(user_id,model_account_id,position,minimum_fixed,due_day) VALUES ('u','card-a',0,25,10)`); err != nil {
		t.Fatal(err)
	}
}

func newSource(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "source.db")
	db := openDB(t, path)
	defer db.Close()
	if _, err := db.Exec(baseSchema); err != nil {
		t.Fatal(err)
	}
	seed(t, db)
	return path
}

func queryInt(t *testing.T, db *sql.DB, q string, args ...any) int {
	t.Helper()
	var n int
	if err := db.QueryRow(q, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func queryString(t *testing.T, db *sql.DB, q string, args ...any) string {
	t.Helper()
	var s string
	if err := db.QueryRow(q, args...).Scan(&s); err != nil {
		t.Fatal(err)
	}
	return s
}

func TestConversionNullsNonCardsKeepsCardsAndPreservesEverythingElse(t *testing.T) {
	path := newSource(t)
	before := openDB(t, path)
	var beforeCount int
	if err := before.QueryRow(`SELECT COUNT(*) FROM accounts`).Scan(&beforeCount); err != nil {
		t.Fatal(err)
	}
	before.Close()

	if err := upgrade(path); err != nil {
		t.Fatalf("upgrade: %v", err)
	}

	db := openDB(t, path)
	defer db.Close()

	// column nullable, no default
	if queryInt(t, db, `SELECT COUNT(*) FROM pragma_table_info('accounts') WHERE name='statement_closing_day' AND "notnull"=0 AND "dflt_value" IS NULL`) != 1 {
		t.Fatal("statement_closing_day is not nullable without a default")
	}
	// every original row preserved; count unchanged
	if queryInt(t, db, `SELECT COUNT(*) FROM accounts`) != beforeCount {
		t.Fatal("account count changed")
	}
	// other columns byte-equal
	if queryString(t, db, `SELECT name FROM accounts WHERE id='card-a'`) != "Card A" {
		t.Fatal("name changed")
	}
	if queryInt(t, db, `SELECT position FROM accounts WHERE id='loan'`) != 3 {
		t.Fatal("position changed")
	}
	// cards keep stored day unchanged
	if queryInt(t, db, `SELECT statement_closing_day FROM accounts WHERE id='card-a'`) != 15 {
		t.Fatal("card-a day changed")
	}
	if queryInt(t, db, `SELECT statement_closing_day FROM accounts WHERE id='card-b'`) != 31 {
		t.Fatal("card-b day changed")
	}
	// non-cards NULL
	for _, id := range []string{"checking", "loan", "home"} {
		if queryInt(t, db, `SELECT COUNT(*) FROM accounts WHERE id=? AND statement_closing_day IS NULL`, id) != 1 {
			t.Fatalf("%s not NULL", id)
		}
	}
	// foreign keys, indexes, triggers intact
	if queryInt(t, db, `SELECT COUNT(*) FROM pragma_foreign_key_check`) != 0 {
		t.Fatal("foreign key violation")
	}
	if queryInt(t, db, `SELECT COUNT(*) FROM pragma_foreign_key_list('accounts')`) != 1 {
		t.Fatal("foreign keys on accounts lost")
	}
	if queryInt(t, db, `SELECT COUNT(*) FROM sqlite_master WHERE type='index' AND name='accounts_kind' AND tbl_name='accounts'`) != 1 {
		t.Fatal("index lost")
	}
	// child rows preserved
	if queryInt(t, db, `SELECT COUNT(*) FROM checkpoints`) != 1 {
		t.Fatal("checkpoint lost")
	}
	if queryInt(t, db, `SELECT COUNT(*) FROM payment_terms`) != 1 {
		t.Fatal("payment terms lost")
	}
	// marker
	if queryInt(t, db, `SELECT COUNT(*) FROM schema_migrations WHERE name=?`, marker) != 1 {
		t.Fatal("marker not written")
	}
	if queryString(t, db, `PRAGMA integrity_check`) != "ok" {
		t.Fatal("integrity check failed")
	}
}

func TestIdempotentSecondRunVerifiesOnly(t *testing.T) {
	path := newSource(t)
	if err := upgrade(path); err != nil {
		t.Fatalf("first upgrade: %v", err)
	}
	if err := upgrade(path); err != nil {
		t.Fatalf("second upgrade: %v", err)
	}
	db := openDB(t, path)
	defer db.Close()
	if queryInt(t, db, `SELECT COUNT(*) FROM accounts WHERE kind!='credit_card' AND statement_closing_day IS NOT NULL`) != 0 {
		t.Fatal("non-card day not null on re-run")
	}
	if queryInt(t, db, `SELECT COUNT(*) FROM schema_migrations WHERE name=?`, marker) != 1 {
		t.Fatal("marker count changed")
	}
}

func TestFailsClosedOnInconsistentShapes(t *testing.T) {
	t.Run("missing column", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "x.db")
		db := openDB(t, path)
		if _, err := db.Exec(`CREATE TABLE schema_migrations(name TEXT PRIMARY KEY); INSERT INTO schema_migrations VALUES ('statement-closing-day-v1'); CREATE TABLE payment_terms(user_id TEXT, model_account_id TEXT, position INTEGER, minimum_fixed REAL, due_day INTEGER, PRIMARY KEY(user_id,model_account_id)); CREATE TABLE accounts(user_id TEXT, id TEXT, PRIMARY KEY(user_id,id));`); err != nil {
			t.Fatal(err)
		}
		db.Close()
		if err := upgrade(path); err == nil {
			t.Fatal("expected failure for missing statement_closing_day")
		}
	})

	t.Run("legacy payment_terms.statement_day", func(t *testing.T) {
		path := newSource(t)
		db := openDB(t, path)
		if _, err := db.Exec(`ALTER TABLE payment_terms ADD COLUMN statement_day INTEGER`); err != nil {
			t.Fatal(err)
		}
		db.Close()
		if err := upgrade(path); err == nil {
			t.Fatal("expected failure for legacy statement_day")
		}
	})

	t.Run("missing required marker", func(t *testing.T) {
		path := newSource(t)
		db := openDB(t, path)
		if _, err := db.Exec(`DELETE FROM schema_migrations WHERE name='statement-closing-day-v1'`); err != nil {
			t.Fatal(err)
		}
		db.Close()
		if err := upgrade(path); err == nil {
			t.Fatal("expected failure for missing statement-closing-day-v1 marker")
		}
	})

	t.Run("out of range day", func(t *testing.T) {
		path := newSource(t)
		db := openDB(t, path)
		if _, err := db.Exec(`UPDATE accounts SET statement_closing_day = 99 WHERE id='card-a'`); err != nil {
			t.Fatal(err)
		}
		db.Close()
		if err := upgrade(path); err == nil {
			t.Fatal("expected failure for out-of-range day")
		}
	})

	t.Run("marked but NOT NULL DEFAULT 19 shape", func(t *testing.T) {
		// marker `statement-closing-day-nullable-v1` present but the column
		// is still INTEGER NOT NULL DEFAULT 19 -> inconsistent, fail closed.
		path := newSource(t)
		db := openDB(t, path)
		if _, err := db.Exec(`INSERT OR IGNORE INTO schema_migrations(name) VALUES (?)`, marker); err != nil {
			t.Fatal(err)
		}
		db.Close()
		if n := notNullDefaultCount(t, path); n != 1 {
			t.Fatalf("setup did not produce NOT NULL DEFAULT 19 (got %d)", n)
		}
		before := readFileBytes(t, path)
		if err := upgrade(path); err == nil {
			t.Fatal("expected failure for marked but NOT NULL DEFAULT 19 shape")
		}
		if after := readFileBytes(t, path); string(after) != string(before) {
			t.Fatal("file not byte-identical after failed upgrade")
		}
	})

	t.Run("marked nullable but non-card carries a day", func(t *testing.T) {
		// marked converted + nullable shape, but a non-credit_card account
		// still has a day -> inconsistent, fail closed, no writes.
		path := newSource(t)
		if err := upgrade(path); err != nil {
			t.Fatal(err)
		}
		db := openDB(t, path)
		if _, err := db.Exec(`UPDATE accounts SET statement_closing_day = 19 WHERE kind != 'credit_card' AND id = 'checking'`); err != nil {
			t.Fatal(err)
		}
		db.Close()
		before := readFileBytes(t, path)
		if err := upgrade(path); err == nil {
			t.Fatal("expected failure for non-card carrying a closing day")
		}
		if after := readFileBytes(t, path); string(after) != string(before) {
			t.Fatal("file not byte-identical after failed upgrade")
		}
	})
}

func TestDataPreservationUnderForeignKeys(t *testing.T) {
	path := newSource(t)
	if err := upgrade(path); err != nil {
		t.Fatalf("upgrade: %v", err)
	}
	db := openDB(t, path)
	defer db.Close()
	if queryInt(t, db, `SELECT COUNT(*) FROM pragma_foreign_key_check`) != 0 {
		t.Fatal("foreign key violation after rebuild")
	}
	// can still insert child rows referencing accounts
	if _, err := db.Exec(`INSERT INTO checkpoints(user_id,model_account_id,balance,observed_at) VALUES ('u','card-b',-5,2)`); err != nil {
		t.Fatalf("insert child after rebuild: %v", err)
	}
	// can store NULL on a card
	if _, err := db.Exec(`UPDATE accounts SET statement_closing_day=NULL WHERE id='card-a'`); err != nil {
		t.Fatalf("set NULL on card: %v", err)
	}
}

func notNullDefaultCount(t *testing.T, path string) int {
	t.Helper()
	db := openDB(t, path)
	defer db.Close()
	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM pragma_table_info('accounts') WHERE name=? AND "notnull"!=0 AND "dflt_value" IS NOT NULL`, column).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func readFileBytes(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return b
}
