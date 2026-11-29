package main

import (
	"bytes"
	"database/sql"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/simhozebs/net-worth-estimator/backend/internal/store/adapters/sqlite"
)

func legacyProjectionDB(t *testing.T, dirtyFrom int64) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "legacy.db")
	database, err := sqlite.SetupDatabase(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := database.EnsureUser("owner", "https://issuer.test", "owner"); err != nil {
		t.Fatal(err)
	}
	db := database.SQL()
	ddl := []string{
		`DROP TABLE projection_results`,
		`DROP TABLE projection_events`,
		`CREATE TABLE projection_states_legacy (
			user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			id TEXT NOT NULL, scope_id TEXT NOT NULL,
			revision INTEGER NOT NULL DEFAULT 0,
			published_revision INTEGER NOT NULL DEFAULT 0,
			dirty_from INTEGER NOT NULL DEFAULT 0,
			projection_start TEXT NOT NULL DEFAULT '', horizon_end TEXT NOT NULL DEFAULT '',
			calendar_timezone TEXT NOT NULL DEFAULT 'UTC', engine_version TEXT NOT NULL DEFAULT 'v1',
			trial_count INTEGER NOT NULL DEFAULT 400, stochastic_seed INTEGER,
			det_evaluations_json TEXT NOT NULL DEFAULT '', stoch_evaluations_json TEXT NOT NULL DEFAULT '',
			PRIMARY KEY(user_id, id))`,
		`INSERT INTO projection_states_legacy (user_id, id, scope_id, revision, published_revision, dirty_from, projection_start, horizon_end, engine_version)
			SELECT user_id, id, scope_id, revision, published_revision, ` + sqlInt(dirtyFrom) + `, projection_start, horizon_end, engine_version FROM projection_states`,
		`DROP TABLE projection_states`,
		`ALTER TABLE projection_states_legacy RENAME TO projection_states`,
		`INSERT INTO projection_states (user_id, id, scope_id, revision, published_revision, dirty_from, projection_start, horizon_end, engine_version)
			VALUES ('owner', 'default', 'scope', 1, 0, ` + sqlInt(dirtyFrom) + `, '2026-06-01', '2027-06-01', 'v2')`,
		`ALTER TABLE transactions ADD COLUMN projection_slice_id TEXT`,
		`ALTER TABLE transactions ADD COLUMN event_json TEXT`,
		`ALTER TABLE transactions ADD COLUMN applied_amount REAL`,
		`ALTER TABLE transactions ADD COLUMN outcome TEXT`,
		`CREATE INDEX transactions_projection_slice ON transactions(user_id, projection_slice_id)`,
		`CREATE TABLE projection_slices (
			user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			id TEXT NOT NULL, projection_state_id TEXT NOT NULL,
			from_at INTEGER NOT NULL, to_at INTEGER NOT NULL,
			built_revision INTEGER NOT NULL DEFAULT 0, status TEXT NOT NULL DEFAULT '',
			PRIMARY KEY(user_id, id))`,
		`CREATE TABLE projection_rows (
			user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			projection_slice_id TEXT NOT NULL, date TEXT NOT NULL, payload TEXT NOT NULL,
			PRIMARY KEY(user_id, projection_slice_id, date))`,
		`CREATE TABLE monte_carlo_statistics_legacy (
			user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			id TEXT NOT NULL, projection_slice_id TEXT NOT NULL, account_id TEXT NOT NULL,
			as_of_at TEXT NOT NULL, p10 REAL NOT NULL DEFAULT 0, p25 REAL NOT NULL DEFAULT 0,
			p50 REAL NOT NULL DEFAULT 0, p75 REAL NOT NULL DEFAULT 0, p90 REAL NOT NULL DEFAULT 0,
			PRIMARY KEY(user_id, id))`,
		`DROP TABLE monte_carlo_statistics`,
		`ALTER TABLE monte_carlo_statistics_legacy RENAME TO monte_carlo_statistics`,
		`INSERT INTO transactions (user_id, id, name, source_account_id, destination_account_ids, amount_resolution_json, posted_time, transaction_time, source, pending, void)
			VALUES ('owner', 'canonical', 'Grocer', NULL, 'null', '{}', 1785811200, 1785811200, 'user', 0, 0)`,
		`INSERT INTO transactions (user_id, id, name, source_account_id, destination_account_ids, amount_resolution_json, posted_time, transaction_time, source, pending, void)
			VALUES ('owner', 'canonical-two', 'Second Grocer', NULL, 'null', '{}', 1785811200, 1785811200, 'banksync', 0, 0)`,
		`INSERT INTO transactions (user_id, id, name, source_account_id, destination_account_ids, amount_resolution_json, posted_time, transaction_time, source, pending, void, projection_slice_id, event_json, applied_amount, outcome)
			VALUES ('owner', 'generated', 'Generated', NULL, 'null', '{}', 1785811200, 1785811200, 'projected', 0, 0, 'slice', '{"date":"2026-06-01"}', 25, 'fulfilled')`,
		`INSERT INTO projection_slices (user_id, id, projection_state_id, from_at, to_at, built_revision, status)
			VALUES ('owner', 'slice', 'default', 1780272000, 1809379200, 1, 'ready')`,
		`INSERT INTO projection_rows (user_id, projection_slice_id, date, payload)
			VALUES ('owner', 'slice', '2026-06-01', '{}')`,
		`INSERT INTO monte_carlo_statistics (user_id, id, projection_slice_id, account_id, as_of_at, p50)
			VALUES ('owner', 'stat', 'slice', '', '2026-06-01T00:00:00Z', 10)`,
	}
	if err := execAll(db, ddl...); err != nil {
		t.Fatal(err)
	}
	if err := database.Close(); err != nil {
		t.Fatal(err)
	}
	return path
}

func sqlInt(value int64) string { return strconv.FormatInt(value, 10) }

func openRaw(t *testing.T, path string) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	return db
}

func testTableColumns(t *testing.T, db *sql.DB, table string) []string {
	t.Helper()
	columns, err := tableColumns(db, table)
	if err != nil {
		t.Fatal(err)
	}
	return columns
}

func tableExists(t *testing.T, db *sql.DB, table string) bool {
	t.Helper()
	var count int
	if err := db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name=?`, table).Scan(&count); err != nil {
		t.Fatal(err)
	}
	return count > 0
}

func TestUpgradeFlattensLegacyProjectionCache(t *testing.T) {
	path := legacyProjectionDB(t, 1780272000)
	out, err := upgrade(path, false)
	if err != nil {
		t.Fatal(err)
	}
	if out.AlreadyCurrent || out.StateRows != 1 || out.EventsDropped != 1 || out.StatsDropped != 1 || out.CanonicalRows != 2 {
		t.Fatalf("unexpected result: %+v", out)
	}
	db := openRaw(t, path)
	defer db.Close()
	columns := testTableColumns(t, db, "projection_states")
	if !contains(columns, "dirty") || contains(columns, "dirty_from") {
		t.Fatalf("state columns = %v", columns)
	}
	var dirty int
	if err := db.QueryRow(`SELECT dirty FROM projection_states WHERE user_id='owner'`).Scan(&dirty); err != nil || dirty != 1 {
		t.Fatalf("dirty = %d, %v", dirty, err)
	}
	var detFingerprint, stochFingerprint string
	if err := db.QueryRow(`SELECT det_evaluations_json, stoch_evaluations_json FROM projection_states WHERE user_id='owner'`).Scan(&detFingerprint, &stochFingerprint); err != nil {
		t.Fatal(err)
	}
	if detFingerprint != "" || stochFingerprint != "" {
		t.Fatalf("discarded cache must not keep evaluation fingerprints: %q %q", detFingerprint, stochFingerprint)
	}
	for _, table := range []string{"projection_slices", "projection_rows"} {
		if tableExists(t, db, table) {
			t.Fatalf("old table %s still present", table)
		}
	}
	txColumns := testTableColumns(t, db, "transactions")
	for _, column := range []string{"projection_slice_id", "event_json", "applied_amount", "outcome"} {
		if contains(txColumns, column) {
			t.Fatalf("retired transactions column %s still present", column)
		}
	}
	var count int
	if err := db.QueryRow(`SELECT COUNT(*) FROM transactions`).Scan(&count); err != nil || count != 2 {
		t.Fatalf("canonical rows = %d, %v", count, err)
	}
	var name, amount string
	var posted int64
	if err := db.QueryRow(`SELECT name, amount_resolution_json, posted_time FROM transactions WHERE user_id='owner' AND id='canonical'`).Scan(&name, &amount, &posted); err != nil {
		t.Fatal(err)
	}
	if name != "Grocer" || amount != "{}" || posted != 1785811200 {
		t.Fatalf("canonical row changed: %q %q %d", name, amount, posted)
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM projection_results`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("projection_results = %d, %v", count, err)
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM projection_events`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("projection_events = %d, %v", count, err)
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM monte_carlo_statistics`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("statistics = %d, %v", count, err)
	}
	if columns := testTableColumns(t, db, "monte_carlo_statistics"); !contains(columns, "projection_state_id") || contains(columns, "projection_slice_id") {
		t.Fatalf("statistics columns = %v", columns)
	}
	var integrity string
	if err := db.QueryRow(`PRAGMA integrity_check`).Scan(&integrity); err != nil || integrity != "ok" {
		t.Fatalf("integrity = %q, %v", integrity, err)
	}
}

func TestUpgradeIsIdempotentAndDryRunIsReadOnly(t *testing.T) {
	path := legacyProjectionDB(t, 0)
	dry, err := upgrade(path, true)
	if err != nil || dry.AlreadyCurrent {
		t.Fatalf("dry run: %+v %v", dry, err)
	}
	db := openRaw(t, path)
	if !contains(testTableColumns(t, db, "projection_states"), "dirty_from") {
		t.Fatal("dry run changed the state table")
	}
	db.Close()

	first, err := upgrade(path, false)
	if err != nil {
		t.Fatal(err)
	}
	second, err := upgrade(path, false)
	if err != nil || !second.AlreadyCurrent {
		t.Fatalf("repeat: %+v %v", second, err)
	}
	if first.CanonicalRows != 2 {
		t.Fatalf("canonical rows = %d", first.CanonicalRows)
	}
}

func TestUpgradeRejectsPartialShape(t *testing.T) {
	path := filepath.Join(t.TempDir(), "partial.db")
	database, err := sqlite.SetupDatabase(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := database.SQL().Exec(`DROP TABLE projection_results`); err != nil {
		t.Fatal(err)
	}
	if err := database.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := upgrade(path, false); err == nil || !strings.Contains(err.Error(), "unrecognized") {
		t.Fatalf("partial shape must fail closed, got %v", err)
	}
}

func TestRunUsageAndDryRunOutput(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := run([]string{}, &stdout, &stderr); code != 2 {
		t.Fatalf("missing db exit = %d", code)
	}
	path := legacyProjectionDB(t, 0)
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"--db", path, "--dry-run"}, &stdout, &stderr); code != 0 || !strings.Contains(stdout.String(), "dry run") {
		t.Fatalf("dry run = %d, %q, %q", code, stdout.String(), stderr.String())
	}
}
