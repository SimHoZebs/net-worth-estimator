// This standalone, one-time operator script prepares a verified candidate
// copy of the database for category reprocessing after a classifier change.
// It deletes every inferred category assignment and every non-deferred
// category evaluation, and resets the per-user scan cursors, so the running
// worker reclassifies bank transactions with the current classifier
// composition. Owner (user) and bank assignments and the category feedback
// journal are never touched; deferred evaluations are kept so their retry
// schedule survives. Neither setupdb nor the server calls it.
package main

import (
	"crypto/sha256"
	"database/sql"
	"flag"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	_ "modernc.org/sqlite"
)

type counts struct {
	InferredDeleted     int
	EvaluationsDeleted  int
	DeferredKept        int
	ScanProgressDeleted int
}

func main() { os.Exit(run(os.Args[1:], os.Stdout, os.Stderr)) }

func run(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("category-reprocess", flag.ContinueOnError)
	flags.SetOutput(stderr)
	dbPath := flags.String("db", "", "existing SQLite database copy to prepare in place, with the app stopped")
	dryRun := flags.Bool("dry-run", false, "report rows the reprocess would delete without writing")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	if strings.TrimSpace(*dbPath) == "" || flags.NArg() != 0 {
		fmt.Fprintln(stderr, "usage: go run ./scripts/one-time/category-reprocess --db PATH [--dry-run]")
		return 2
	}
	result, err := upgrade(*dbPath, *dryRun)
	if err != nil {
		fmt.Fprintf(stderr, "category reprocess: %v\n", err)
		return 1
	}
	if *dryRun {
		fmt.Fprintf(stdout, "category reprocess dry run (%d inferred assignments, %d non-deferred evaluations, %d deferred evaluations kept, %d scan cursors)\n",
			result.InferredDeleted, result.EvaluationsDeleted, result.DeferredKept, result.ScanProgressDeleted)
		return 0
	}
	fmt.Fprintf(stdout, "category reprocess complete (%d inferred assignments deleted, %d non-deferred evaluations deleted, %d deferred evaluations kept, %d scan cursors reset)\n",
		result.InferredDeleted, result.EvaluationsDeleted, result.DeferredKept, result.ScanProgressDeleted)
	return 0
}

func upgrade(path string, dryRun bool) (counts, error) {
	var result counts
	abs, err := filepath.Abs(path)
	if err != nil {
		return result, err
	}
	if info, err := os.Lstat(abs); err != nil {
		return result, err
	} else if !info.Mode().IsRegular() {
		return result, fmt.Errorf("database must be an existing regular file")
	}
	if _, err := os.Lstat(abs + "-journal"); err == nil {
		return result, fmt.Errorf("database has a hot rollback journal; stop every writer and retry")
	} else if !os.IsNotExist(err) {
		return result, err
	}
	for _, suffix := range []string{"-wal", "-shm"} {
		sidecar, err := os.Lstat(abs + suffix)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return result, err
		}
		if !sidecar.Mode().IsRegular() {
			return result, fmt.Errorf("database sidecars must be regular files without symlinks")
		}
	}
	// A dry run opens read-only so it can never create or checkpoint
	// sidecars; the real run opens read-write on the candidate copy.
	mode := "rw"
	if dryRun {
		mode = "ro"
	}
	u := &url.URL{Scheme: "file", Path: abs}
	dsn := u.String() + "?mode=" + mode + "&_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)"
	// Without a WAL, immutable reads prevent SQLite from creating sidecars
	// merely to open a WAL-mode candidate. A nonempty WAL stays visible so
	// the dry run counts the same committed rows a reader would see.
	if dryRun {
		if wal, err := os.Stat(abs + "-wal"); os.IsNotExist(err) || (err == nil && wal.Size() == 0) {
			dsn += "&immutable=1"
		}
	}
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return result, err
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if err := requireCategoryTables(db); err != nil {
		return result, err
	}
	result, err = categoryCounts(db)
	if err != nil {
		return counts{}, err
	}
	if dryRun {
		return result, nil
	}
	tx, err := db.Begin()
	if err != nil {
		return counts{}, err
	}
	defer tx.Rollback()
	before, err := protectedSnapshot(tx)
	if err != nil {
		return counts{}, err
	}
	if _, err := tx.Exec(`DELETE FROM transaction_categories WHERE source = 'inferred'`); err != nil {
		return counts{}, fmt.Errorf("delete inferred categories: %w", err)
	}
	if _, err := tx.Exec(`DELETE FROM category_evaluations WHERE outcome != 'deferred'`); err != nil {
		return counts{}, fmt.Errorf("delete terminal category evaluations: %w", err)
	}
	if _, err := tx.Exec(`DELETE FROM category_scan_progress`); err != nil {
		return counts{}, fmt.Errorf("reset category scan progress: %w", err)
	}
	after, err := protectedSnapshot(tx)
	if err != nil {
		return counts{}, err
	}
	if after != before {
		return counts{}, fmt.Errorf("user/bank assignments or feedback journal changed during reprocess; refusing to publish")
	}
	remaining, err := categoryCounts(tx)
	if err != nil {
		return counts{}, err
	}
	if remaining.InferredDeleted != 0 || remaining.EvaluationsDeleted != 0 || remaining.ScanProgressDeleted != 0 {
		return counts{}, fmt.Errorf("reprocess left %d inferred assignments, %d non-deferred evaluations, %d scan cursors; refusing to publish",
			remaining.InferredDeleted, remaining.EvaluationsDeleted, remaining.ScanProgressDeleted)
	}
	if remaining.DeferredKept != result.DeferredKept {
		return counts{}, fmt.Errorf("reprocess changed deferred evaluations from %d to %d; refusing to publish", result.DeferredKept, remaining.DeferredKept)
	}
	var integrity string
	if err := tx.QueryRow(`PRAGMA integrity_check`).Scan(&integrity); err != nil {
		return counts{}, err
	}
	if integrity != "ok" {
		return counts{}, fmt.Errorf("integrity check failed: %s", integrity)
	}
	var violations int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM pragma_foreign_key_check`).Scan(&violations); err != nil {
		return counts{}, err
	}
	if violations != 0 {
		return counts{}, fmt.Errorf("foreign key violations: %d", violations)
	}
	if err := tx.Commit(); err != nil {
		return counts{}, err
	}
	return result, nil
}

// categoryTableColumns is the current column set of every category table,
// mirroring the DDL in the sqlite store adapter. The tool fails closed on a
// missing table or any other column set before it writes anything.
var categoryTableColumns = []struct {
	name    string
	columns []string
}{
	{"transaction_categories", []string{"user_id", "transaction_id", "category", "source", "producer", "updated_at"}},
	{"category_evaluations", []string{"user_id", "transaction_id", "evidence_hash", "classifier_version", "outcome", "attempts", "next_attempt_at", "problem_code", "evaluated_at"}},
	{"category_scan_progress", []string{"user_id", "posted_time", "transaction_id", "updated_at"}},
	{"category_feedback", []string{"user_id", "seq", "transaction_id", "action", "category", "name", "direction", "facts_json", "created_at"}},
}

func requireCategoryTables(db *sql.DB) error {
	for _, table := range categoryTableColumns {
		rows, err := db.Query(`PRAGMA table_info(` + table.name + `)`)
		if err != nil {
			return err
		}
		seen := map[string]bool{}
		var got []string
		for rows.Next() {
			var cid, notNull, pk int
			var name, columnType string
			var defaultValue sql.NullString
			if err := rows.Scan(&cid, &name, &columnType, &notNull, &defaultValue, &pk); err != nil {
				rows.Close()
				return err
			}
			seen[name] = true
			got = append(got, name)
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return err
		}
		if err := rows.Close(); err != nil {
			return err
		}
		if len(got) == 0 {
			return fmt.Errorf("database is missing the %s table; refusing to run against a partial category schema", table.name)
		}
		if len(got) != len(table.columns) {
			return fmt.Errorf("database %s table has unexpected columns %q; refusing to run against a partial category schema", table.name, strings.Join(got, ","))
		}
		for _, column := range table.columns {
			if !seen[column] {
				return fmt.Errorf("database %s table has unexpected columns %q; refusing to run against a partial category schema", table.name, strings.Join(got, ","))
			}
		}
	}
	return nil
}

type countQuerier interface {
	QueryRow(query string, args ...any) *sql.Row
}

func categoryCounts(q countQuerier) (counts, error) {
	var result counts
	queries := []struct {
		target int
		query  string
	}{
		{0, `SELECT COUNT(*) FROM transaction_categories WHERE source = 'inferred'`},
		{1, `SELECT COUNT(*) FROM category_evaluations WHERE outcome != 'deferred'`},
		{2, `SELECT COUNT(*) FROM category_evaluations WHERE outcome = 'deferred'`},
		{3, `SELECT COUNT(*) FROM category_scan_progress`},
	}
	for _, item := range queries {
		var n int
		if err := q.QueryRow(item.query).Scan(&n); err != nil {
			return counts{}, err
		}
		switch item.target {
		case 0:
			result.InferredDeleted = n
		case 1:
			result.EvaluationsDeleted = n
		case 2:
			result.DeferredKept = n
		case 3:
			result.ScanProgressDeleted = n
		}
	}
	return result, nil
}

type rowQuerier interface {
	Query(query string, args ...any) (*sql.Rows, error)
}

// protectedSnapshot hashes every user and bank assignment and every feedback
// journal row in content order. Comparing the snapshot before and after the
// deletes inside the same transaction proves the reprocess touched only
// inferred assignments, terminal evaluations, and scan cursors.
func protectedSnapshot(q rowQuerier) (string, error) {
	hash := sha256.New()
	count, err := hashAssignments(hash, q)
	if err != nil {
		return "", err
	}
	fmt.Fprintf(hash, "assignments=%d\x00", count)
	count, err = hashJournal(hash, q)
	if err != nil {
		return "", err
	}
	fmt.Fprintf(hash, "journal=%d\x00", count)
	return fmt.Sprintf("%x", hash.Sum(nil)), nil
}

func hashAssignments(w io.Writer, q rowQuerier) (int, error) {
	rows, err := q.Query(`SELECT user_id, transaction_id, category, source, producer, updated_at
		FROM transaction_categories WHERE source IN ('user', 'bank')
		ORDER BY user_id, transaction_id`)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	count := 0
	for rows.Next() {
		var userID, transactionID, category, source, producer string
		var updatedAt int64
		if err := rows.Scan(&userID, &transactionID, &category, &source, &producer, &updatedAt); err != nil {
			return 0, err
		}
		fmt.Fprintf(w, "%q\x00%q\x00%q\x00%q\x00%q\x00%d\n", userID, transactionID, category, source, producer, updatedAt)
		count++
	}
	return count, rows.Err()
}

func hashJournal(w io.Writer, q rowQuerier) (int, error) {
	rows, err := q.Query(`SELECT seq, user_id, transaction_id, action, category, name, direction, facts_json, created_at
		FROM category_feedback ORDER BY seq`)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	count := 0
	for rows.Next() {
		var seq, createdAt int64
		var userID, transactionID, action, name, direction string
		var category, facts sql.NullString
		if err := rows.Scan(&seq, &userID, &transactionID, &action, &category, &name, &direction, &facts, &createdAt); err != nil {
			return 0, err
		}
		fmt.Fprintf(w, "%d\x00%q\x00%q\x00%q\x00%t:%q\x00%q\x00%q\x00%t:%q\x00%d\n",
			seq, userID, transactionID, action, category.Valid, category.String, name, direction, facts.Valid, facts.String, createdAt)
		count++
	}
	return count, rows.Err()
}
