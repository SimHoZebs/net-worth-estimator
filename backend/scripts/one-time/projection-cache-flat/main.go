// This standalone, one-time operator script replaces the partitioned
// projection cache with the flat revision-keyed cache: one assembled
// deterministic payload, a dedicated projection_events table, one coarse dirty
// flag, and Monte Carlo statistics keyed by projection state and date. It drops
// the old derived cache tables and the retired generated-event columns from
// transactions. Canonical financial rows are copied byte-identically and never
// converted, rewritten, or deleted. Neither the server nor setupdb calls it.
package main

import (
	"database/sql"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	_ "modernc.org/sqlite"
)

const (
	canonicalTransactionColumns = `user_id, id, name, source_account_id, destination_account_ids, amount_resolution_json, posted_time, transaction_time, source, pending, void`
	stateColumns                = `user_id, id, scope_id, revision, published_revision, dirty, projection_start, horizon_end, calendar_timezone, engine_version, trial_count, stochastic_seed, det_evaluations_json, stoch_evaluations_json`
)

type result struct {
	StateRows      int
	EventsDropped  int
	StatsDropped   int
	CanonicalRows  int
	AlreadyCurrent bool
}

func main() { os.Exit(run(os.Args[1:], os.Stdout, os.Stderr)) }

func run(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("projection-cache-flat", flag.ContinueOnError)
	flags.SetOutput(stderr)
	dbPath := flags.String("db", "", "existing SQLite database to upgrade in place, with the app stopped")
	dryRun := flags.Bool("dry-run", false, "report the detected shape and planned changes without writing")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	if strings.TrimSpace(*dbPath) == "" || flags.NArg() != 0 {
		fmt.Fprintln(stderr, "usage: go run ./scripts/one-time/projection-cache-flat --db PATH [--dry-run]")
		return 2
	}
	out, err := upgrade(*dbPath, *dryRun)
	if err != nil {
		fmt.Fprintf(stderr, "projection cache flatten: %v\n", err)
		return 1
	}
	if out.AlreadyCurrent {
		fmt.Fprintf(stdout, "projection cache flatten: current shape, no changes (%d canonical transactions)\n", out.CanonicalRows)
		return 0
	}
	if *dryRun {
		fmt.Fprintf(stdout, "projection cache flatten dry run (%d state rows, %d generated events, %d statistics, %d canonical transactions)\n",
			out.StateRows, out.EventsDropped, out.StatsDropped, out.CanonicalRows)
		return 0
	}
	fmt.Fprintf(stdout, "projection cache flatten complete (%d state rows, %d generated events, %d statistics, %d canonical transactions preserved)\n",
		out.StateRows, out.EventsDropped, out.StatsDropped, out.CanonicalRows)
	return 0
}

func upgrade(path string, dryRun bool) (result, error) {
	var out result
	abs, err := filepath.Abs(path)
	if err != nil {
		return out, err
	}
	if info, err := os.Lstat(abs); err != nil {
		return out, err
	} else if !info.Mode().IsRegular() {
		return out, fmt.Errorf("database must be an existing regular file")
	}
	if _, err := os.Lstat(abs + "-journal"); err == nil {
		return out, fmt.Errorf("database has a hot rollback journal; stop every writer and retry")
	} else if !os.IsNotExist(err) {
		return out, err
	}

	// Open the file directly: the application's OpenDatabase validates the
	// current schema and would reject the legacy shape this tool must upgrade.
	db, err := sql.Open("sqlite", abs+"?mode=rw&_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)")
	if err != nil {
		return out, err
	}
	defer db.Close()
	if err := db.Ping(); err != nil {
		return out, err
	}

	tables, err := tableSet(db)
	if err != nil {
		return out, err
	}
	stateCols, hasStates := tables["projection_states"]
	txCols, hasTransactions := tables["transactions"]
	if !hasStates || !hasTransactions {
		return out, fmt.Errorf("missing projection_states or transactions table")
	}
	_, hasResults := tables["projection_results"]
	_, hasEvents := tables["projection_events"]
	_, hasSlices := tables["projection_slices"]
	_, hasRows := tables["projection_rows"]

	hasDirty := contains(stateCols, "dirty")
	hasDirtyFrom := contains(stateCols, "dirty_from")
	hasSliceColumn := contains(txCols, "projection_slice_id")

	current := hasResults && hasEvents && hasDirty && !hasSlices && !hasRows && !hasDirtyFrom && !hasSliceColumn
	if current {
		out.AlreadyCurrent = true
		out.CanonicalRows, err = countRows(db, "transactions")
		return out, err
	}
	legacy := !hasResults && !hasEvents && !hasDirty && hasDirtyFrom && hasSlices && hasRows && hasSliceColumn
	if !legacy {
		return out, fmt.Errorf("unrecognized projection cache shape; refusing partial conversion")
	}
	for _, table := range []string{"monte_carlo_statistics", "evaluation_outputs"} {
		if _, ok := tables[table]; !ok {
			return out, fmt.Errorf("missing %s table; refusing partial conversion", table)
		}
	}

	out.StateRows, err = countRows(db, "projection_states")
	if err != nil {
		return out, err
	}
	out.EventsDropped, err = countGeneratedEvents(db)
	if err != nil {
		return out, err
	}
	out.StatsDropped, err = countRows(db, "monte_carlo_statistics")
	if err != nil {
		return out, err
	}
	out.CanonicalRows, err = countCanonicalRows(db)
	if err != nil {
		return out, err
	}
	if dryRun {
		return out, nil
	}

	before, err := transactionSnapshot(db, `WHERE projection_slice_id IS NULL`)
	if err != nil {
		return out, err
	}
	tx, err := db.Begin()
	if err != nil {
		return out, fmt.Errorf("begin upgrade: %w", err)
	}
	defer tx.Rollback()

	// Rebuild the state table with a coarse dirty flag. Every state is marked
	// dirty because its derived cache is discarded; the next canonical request
	// recomputes the full window before serving anything.
	if err := execAll(tx, []string{
		`CREATE TABLE projection_states_new (` + stateTableDDL() + `)`,
		`INSERT INTO projection_states_new (` + stateColumns + `)
			SELECT user_id, id, scope_id, revision, published_revision, 1,
				projection_start, horizon_end, calendar_timezone, engine_version,
				trial_count, stochastic_seed, '', ''
			FROM projection_states`,
		`DROP TABLE projection_states`,
		`ALTER TABLE projection_states_new RENAME TO projection_states`,
	}...); err != nil {
		return out, err
	}

	// The derived cache is invalidated by the dirty flag, so its rows are
	// discarded rather than converted. Empty tables with the current shape are
	// provisioned for the next build.
	if err := execAll(tx, []string{
		`DROP TABLE projection_slices`,
		`DROP TABLE projection_rows`,
		`DROP TABLE monte_carlo_statistics`,
		`DELETE FROM evaluation_outputs`,
		`CREATE TABLE projection_results (
			user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			projection_state_id TEXT NOT NULL,
			revision INTEGER NOT NULL,
			payload TEXT NOT NULL,
			PRIMARY KEY(user_id, projection_state_id, revision)
		)`,
		`CREATE TABLE projection_events (
			user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			projection_state_id TEXT NOT NULL,
			revision INTEGER NOT NULL,
			date TEXT NOT NULL,
			sequence INTEGER NOT NULL DEFAULT 0,
			event_json TEXT NOT NULL,
			PRIMARY KEY(user_id, projection_state_id, revision, date, sequence)
		)`,
		`CREATE TABLE monte_carlo_statistics (
			user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			projection_state_id TEXT NOT NULL,
			account_id TEXT NOT NULL,
			as_of_at TEXT NOT NULL,
			is_historical INTEGER NOT NULL DEFAULT 0,
			p10 REAL NOT NULL DEFAULT 0,
			p25 REAL NOT NULL DEFAULT 0,
			p50 REAL NOT NULL DEFAULT 0,
			p75 REAL NOT NULL DEFAULT 0,
			p90 REAL NOT NULL DEFAULT 0,
			PRIMARY KEY(user_id, projection_state_id, account_id, as_of_at)
		)`,
	}...); err != nil {
		return out, err
	}

	// Generated events leave the canonical table. Only rows carrying a slice
	// key are engine output; canonical owner and bank rows are untouched and
	// never rewritten. Dropping the columns keeps every index and trigger on
	// transactions intact.
	if err := execAll(tx, []string{
		`DELETE FROM transactions WHERE projection_slice_id IS NOT NULL`,
		`DROP INDEX IF EXISTS transactions_projection_slice`,
		`ALTER TABLE transactions DROP COLUMN projection_slice_id`,
		`ALTER TABLE transactions DROP COLUMN event_json`,
		`ALTER TABLE transactions DROP COLUMN applied_amount`,
		`ALTER TABLE transactions DROP COLUMN outcome`,
	}...); err != nil {
		return out, err
	}

	after, err := transactionSnapshot(tx, "")
	if err != nil {
		return out, err
	}
	if before != after {
		return out, fmt.Errorf("canonical transactions changed during upgrade; refusing to publish")
	}
	if integrity, err := integrityCheck(tx); err != nil || integrity != "ok" {
		return out, fmt.Errorf("candidate integrity check = %q, %v", integrity, err)
	}
	if violations, err := foreignKeyCheck(tx); err != nil || len(violations) != 0 {
		return out, fmt.Errorf("candidate foreign key violations: %v, %v", violations, err)
	}
	if err := verifyCurrentShape(tx); err != nil {
		return out, err
	}
	if err := tx.Commit(); err != nil {
		return out, fmt.Errorf("commit upgrade: %w", err)
	}
	return out, nil
}

func stateTableDDL() string {
	return `user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
		id TEXT NOT NULL,
		scope_id TEXT NOT NULL,
		revision INTEGER NOT NULL DEFAULT 0,
		published_revision INTEGER NOT NULL DEFAULT 0,
		dirty INTEGER NOT NULL DEFAULT 0 CHECK (dirty IN (0, 1)),
		projection_start TEXT NOT NULL DEFAULT '',
		horizon_end TEXT NOT NULL DEFAULT '',
		calendar_timezone TEXT NOT NULL DEFAULT 'UTC',
		engine_version TEXT NOT NULL DEFAULT 'v1',
		trial_count INTEGER NOT NULL DEFAULT 400,
		stochastic_seed INTEGER,
		det_evaluations_json TEXT NOT NULL DEFAULT '',
		stoch_evaluations_json TEXT NOT NULL DEFAULT '',
		PRIMARY KEY(user_id, id)`
}

func execAll(db interface {
	Exec(string, ...any) (sql.Result, error)
}, statements ...string) error {
	for _, statement := range statements {
		if _, err := db.Exec(statement); err != nil {
			return fmt.Errorf("upgrade statement %q: %w", statement, err)
		}
	}
	return nil
}

type queryer interface {
	Query(string, ...any) (*sql.Rows, error)
	QueryRow(string, ...any) *sql.Row
}

func tableSet(db queryer) (map[string][]string, error) {
	rows, err := db.Query(`SELECT name FROM sqlite_master WHERE type = 'table'`)
	if err != nil {
		return nil, err
	}
	names := []string{}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			rows.Close()
			return nil, err
		}
		names = append(names, name)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	out := map[string][]string{}
	for _, name := range names {
		columns, err := tableColumns(db, name)
		if err != nil {
			return nil, err
		}
		out[name] = columns
	}
	return out, nil
}

func tableColumns(db queryer, table string) ([]string, error) {
	rows, err := db.Query(`PRAGMA table_info(` + table + `)`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	columns := []string{}
	for rows.Next() {
		var cid, notNull, pk int
		var name, columnType string
		var defaultValue any
		if err := rows.Scan(&cid, &name, &columnType, &notNull, &defaultValue, &pk); err != nil {
			return nil, err
		}
		columns = append(columns, name)
	}
	return columns, rows.Err()
}

func contains(columns []string, name string) bool {
	for _, column := range columns {
		if column == name {
			return true
		}
	}
	return false
}

func countRows(db queryer, table string) (int, error) {
	var count int
	err := db.QueryRow(`SELECT COUNT(*) FROM ` + table).Scan(&count)
	return count, err
}

func countGeneratedEvents(db queryer) (int, error) {
	var count int
	err := db.QueryRow(`SELECT COUNT(*) FROM transactions WHERE projection_slice_id IS NOT NULL`).Scan(&count)
	return count, err
}

func countCanonicalRows(db queryer) (int, error) {
	var count int
	err := db.QueryRow(`SELECT COUNT(*) FROM transactions WHERE projection_slice_id IS NULL`).Scan(&count)
	return count, err
}

func transactionSnapshot(db queryer, filter string) (string, error) {
	rows, err := db.Query(`SELECT ` + canonicalTransactionColumns + ` FROM transactions ` + filter + ` ORDER BY user_id, id`)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	var snapshot string
	for rows.Next() {
		values := make([]any, 11)
		pointers := make([]any, len(values))
		for i := range values {
			pointers[i] = &values[i]
		}
		if err := rows.Scan(pointers...); err != nil {
			return "", err
		}
		parts := make([]string, len(values))
		for i, value := range values {
			switch v := value.(type) {
			case nil:
				parts[i] = "NULL"
			case []byte:
				parts[i] = string(v)
			default:
				parts[i] = fmt.Sprint(v)
			}
		}
		snapshot += strings.Join(parts, "|") + "\n"
	}
	return snapshot, rows.Err()
}

func integrityCheck(db queryer) (string, error) {
	var value string
	err := db.QueryRow(`PRAGMA integrity_check`).Scan(&value)
	return value, err
}

func foreignKeyCheck(db queryer) ([]string, error) {
	rows, err := db.Query(`PRAGMA foreign_key_check`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	violations := []string{}
	for rows.Next() {
		values := make([]any, 4)
		pointers := make([]any, len(values))
		for i := range values {
			pointers[i] = &values[i]
		}
		if err := rows.Scan(pointers...); err != nil {
			return nil, err
		}
		parts := make([]string, len(values))
		for i, value := range values {
			parts[i] = fmt.Sprint(value)
		}
		violations = append(violations, strings.Join(parts, "|"))
	}
	sort.Strings(violations)
	return violations, rows.Err()
}

func verifyCurrentShape(db queryer) error {
	tables, err := tableSet(db)
	if err != nil {
		return err
	}
	state := tables["projection_states"]
	transactions := tables["transactions"]
	for _, table := range []string{"projection_results", "projection_events", "monte_carlo_statistics", "evaluation_outputs"} {
		if _, ok := tables[table]; !ok {
			return fmt.Errorf("missing rebuilt table %s", table)
		}
	}
	for _, table := range []string{"projection_slices", "projection_rows"} {
		if _, ok := tables[table]; ok {
			return fmt.Errorf("old table %s still present", table)
		}
	}
	for _, column := range []string{"dirty_from"} {
		if contains(state, column) {
			return fmt.Errorf("old state column %s still present", column)
		}
	}
	for _, column := range []string{"dirty", "projection_start", "horizon_end", "trial_count"} {
		if !contains(state, column) {
			return fmt.Errorf("state column %s missing", column)
		}
	}
	for _, column := range []string{"projection_slice_id", "event_json", "applied_amount", "outcome"} {
		if contains(transactions, column) {
			return fmt.Errorf("old transactions column %s still present", column)
		}
	}
	stats := tables["monte_carlo_statistics"]
	if !contains(stats, "projection_state_id") || contains(stats, "projection_slice_id") || !contains(stats, "is_historical") {
		return fmt.Errorf("monte_carlo_statistics shape is wrong")
	}
	return nil
}
