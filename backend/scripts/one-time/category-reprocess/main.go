// This standalone, one-time operator script prepares a verified candidate
// copy of the database for category reprocessing after a classifier change.
// It deletes every inferred category assignment and every non-deferred
// category evaluation, and resets the per-user scan cursors, so the running
// worker reclassifies bank transactions with the current classifier
// composition. Bank assignments and the category feedback journal are never
// touched; deferred evaluations are kept so their retry schedule survives.
// User assignments already holding an assignable key are likewise untouched.
// Stored keys are checked verbatim: a key with surrounding whitespace is not
// assignable, so it is converted like any other non-assignable key. A user
// assignment holding a non-assignable key (a pre-leaf broad group, a padded
// key, or an unknown key) converts automatically only to a keyword leaf
// within its stored group; otherwise the tool refuses without writing and
// prints the transaction IDs so the operator can supply --map ID=KEY. An
// explicit map is an owner decision and may target any assignable key,
// including a leaf of another group: start with --dry-run, collect the
// unresolved IDs, and supply a map for each. The candidate must be
// checkpointed (absent or empty -wal): a non-empty WAL is refused before
// any connection opens, so the refusal leaves every file byte-identical.
// Neither setupdb nor the server calls it.
package main

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/simhozebs/net-worth-estimator/backend/internal/categorization"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
	_ "modernc.org/sqlite"
)

type counts struct {
	InferredDeleted     int
	EvaluationsDeleted  int
	DeferredKept        int
	ScanProgressDeleted int
	UserConverted       int
	Conversions         []plannedConversion
}

// plannedConversion is one user assignment the tool rewrites from a group
// key to a leaf key.
type plannedConversion struct {
	UserID        string
	TransactionID string
	From          string
	To            string
}

// mapFlag collects repeatable --map ID=KEY conversions.
type mapFlag []string

func (m *mapFlag) String() string { return strings.Join(*m, ",") }

func (m *mapFlag) Set(value string) error {
	*m = append(*m, value)
	return nil
}

func main() { os.Exit(run(os.Args[1:], os.Stdout, os.Stderr)) }

func run(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("category-reprocess", flag.ContinueOnError)
	flags.SetOutput(stderr)
	dbPath := flags.String("db", "", "existing SQLite database copy to prepare in place, with the app stopped")
	dryRun := flags.Bool("dry-run", false, "report rows the reprocess would delete or convert without writing")
	var mappings mapFlag
	flags.Var(&mappings, "map", "explicit user-category conversion as TRANSACTION_ID=KEY (repeatable)")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	if strings.TrimSpace(*dbPath) == "" || flags.NArg() != 0 {
		fmt.Fprintln(stderr, "usage: go run ./scripts/one-time/category-reprocess --db PATH [--dry-run] [--map ID=KEY ...]")
		return 2
	}
	result, err := upgrade(*dbPath, *dryRun, mappings)
	if err != nil {
		fmt.Fprintf(stderr, "category reprocess: %v\n", err)
		return 1
	}
	if *dryRun {
		fmt.Fprintf(stdout, "category reprocess dry run (%d inferred assignments, %d non-deferred evaluations, %d deferred evaluations kept, %d scan cursors, %d user assignments converted)\n",
			result.InferredDeleted, result.EvaluationsDeleted, result.DeferredKept, result.ScanProgressDeleted, result.UserConverted)
	} else {
		fmt.Fprintf(stdout, "category reprocess complete (%d inferred assignments deleted, %d non-deferred evaluations deleted, %d deferred evaluations kept, %d scan cursors reset, %d user assignments converted)\n",
			result.InferredDeleted, result.EvaluationsDeleted, result.DeferredKept, result.ScanProgressDeleted, result.UserConverted)
	}
	for _, conversion := range result.Conversions {
		fmt.Fprintf(stdout, "convert user category %s %s -> %s\n", conversion.TransactionID, conversion.From, conversion.To)
	}
	return 0
}

func upgrade(path string, dryRun bool, mappings []string) (counts, error) {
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
	// The candidate must be checkpointed before any connection opens: a
	// non-empty WAL is refused on sight, before SQLite can recover or
	// checkpoint the triplet, so the refusal leaves the main file, -wal,
	// and -shm byte-identical. Operators checkpoint by staging the
	// candidate from a verified backup with sqlite3 .backup.
	if wal, err := os.Stat(abs + "-wal"); err == nil && wal.Size() > 0 {
		return result, fmt.Errorf("database has a non-empty WAL (%d bytes); checkpoint it into a verified candidate copy (for example with sqlite3 .backup) and retry", wal.Size())
	} else if err != nil && !os.IsNotExist(err) {
		return result, err
	}
	// Plan on a read-only, immutable connection first: with the WAL absent
	// or empty, immutable reads see every committed row and create no
	// sidecars. Only once nothing can be refused (tables present, every
	// conversion planned) does the real run open read-write, and it
	// re-plans inside the write transaction before writing anything.
	planDB, err := openReprocessDB(abs, true)
	if err != nil {
		return result, err
	}
	if err := requireCategoryTables(planDB); err != nil {
		planDB.Close()
		return result, err
	}
	conversions, err := planUserConversions(planDB, mappings)
	if err != nil {
		planDB.Close()
		return counts{}, err
	}
	result, err = categoryCounts(planDB)
	if err != nil {
		planDB.Close()
		return counts{}, err
	}
	result.Conversions = conversions
	result.UserConverted = len(conversions)
	if err := planDB.Close(); err != nil {
		return counts{}, err
	}
	if dryRun {
		return result, nil
	}
	db, err := openReprocessDB(abs, false)
	if err != nil {
		return counts{}, err
	}
	defer db.Close()
	tx, err := db.Begin()
	if err != nil {
		return counts{}, err
	}
	defer tx.Rollback()
	// Recheck the plan inside the write transaction, before any write: a
	// row that became unconvertible since planning refuses here and rolls
	// back without publishing.
	conversions, err = planUserConversions(tx, mappings)
	if err != nil {
		return counts{}, err
	}
	result, err = categoryCounts(tx)
	if err != nil {
		return counts{}, err
	}
	result.Conversions = conversions
	result.UserConverted = len(conversions)
	before, err := protectedSnapshotConverted(tx, conversions)
	if err != nil {
		return counts{}, err
	}
	for _, conversion := range conversions {
		updated, err := tx.Exec(`UPDATE transaction_categories SET category = ?
			WHERE user_id = ? AND transaction_id = ? AND source = 'user' AND category = ?`,
			conversion.To, conversion.UserID, conversion.TransactionID, conversion.From)
		if err != nil {
			return counts{}, fmt.Errorf("convert user category %s: %w", conversion.TransactionID, err)
		}
		affected, err := updated.RowsAffected()
		if err != nil {
			return counts{}, err
		}
		if affected != 1 {
			return counts{}, fmt.Errorf("convert user category %s: %d rows updated, want exactly 1; refusing to publish", conversion.TransactionID, affected)
		}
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
		return counts{}, fmt.Errorf("user/bank assignments (beyond the planned conversions) or feedback journal changed during reprocess; refusing to publish")
	}
	if err := requireAssignableUserCategories(tx); err != nil {
		return counts{}, err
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

// openReprocessDB opens the candidate. A read-only open is also immutable:
// the caller has already refused a non-empty WAL, so immutable reads see
// every committed row, never create sidecars, and never checkpoint.
func openReprocessDB(abs string, readOnly bool) (*sql.DB, error) {
	mode := "rw"
	if readOnly {
		mode = "ro"
	}
	u := &url.URL{Scheme: "file", Path: abs}
	dsn := u.String() + "?mode=" + mode + "&_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)"
	if readOnly {
		dsn += "&immutable=1"
	}
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	return db, nil
}

// assignableVerbatim reports whether a stored key is exactly an assignable
// key. Unlike types.AssignableCategory it does not trim: the reprocess
// checks raw stored keys verbatim, so a padded key needs conversion.
var assignableVerbatim = func() map[string]bool {
	keys := make(map[string]bool, len(types.CategoryAssignableKeys))
	for _, key := range types.CategoryAssignableKeys {
		keys[key] = true
	}
	return keys
}()

// parseConversionMappings validates the operator's --map ID=KEY entries.
// Keys must be assignable. An explicit map is an owner decision: it may
// target any assignable key, including a leaf of another group than the
// stored key, so no within-group check applies here or per row.
func parseConversionMappings(mappings []string) (map[string]string, error) {
	parsed := map[string]string{}
	for _, entry := range mappings {
		id, key, found := strings.Cut(entry, "=")
		id = strings.TrimSpace(id)
		key = strings.TrimSpace(key)
		if !found || id == "" || key == "" {
			return nil, fmt.Errorf("invalid --map %q: want TRANSACTION_ID=KEY", entry)
		}
		if _, duplicate := parsed[id]; duplicate {
			return nil, fmt.Errorf("invalid --map %q: duplicate mapping for transaction %s", entry, id)
		}
		if !types.AssignableCategory(key) {
			return nil, fmt.Errorf("invalid --map %q: %q is not an assignable category key", entry, key)
		}
		parsed[id] = key
	}
	return parsed, nil
}

// planUserConversions decides, for every user assignment whose stored key
// is not verbatim assignable, the key it converts to. An explicit --map
// entry wins and may target any assignable key, including another group
// (an explicit map is an owner decision); otherwise the current keyword
// classifier runs on the row's current bank evidence and its leaf is used
// only when it lies within the stored group. A row with no such leaf is
// unresolved: the returned error names its transaction ID so the operator
// can supply --map ID=KEY, and no conversion is planned at all.
func planUserConversions(q rowQuerier, mappings []string) ([]plannedConversion, error) {
	explicit, err := parseConversionMappings(mappings)
	if err != nil {
		return nil, err
	}
	rows, err := q.Query(`SELECT c.user_id, c.transaction_id, c.category, t.name,
			CASE WHEN t.source_account_id IS NULL THEN 'in' ELSE 'out' END, f.facts_json
		FROM transaction_categories c
		JOIN transactions t ON t.user_id = c.user_id AND t.id = c.transaction_id
		LEFT JOIN transaction_source_facts f ON f.user_id = c.user_id AND f.transaction_id = c.transaction_id
		WHERE c.source = 'user' ORDER BY c.user_id, c.transaction_id`)
	if err != nil {
		return nil, fmt.Errorf("plan user category conversions: %w", err)
	}
	type pendingRow struct {
		conversion plannedConversion
		name       string
		direction  string
		factsJSON  sql.NullString
	}
	var pending []pendingRow
	for rows.Next() {
		var row pendingRow
		if err := rows.Scan(&row.conversion.UserID, &row.conversion.TransactionID, &row.conversion.From, &row.name, &row.direction, &row.factsJSON); err != nil {
			rows.Close()
			return nil, err
		}
		pending = append(pending, row)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	var conversions []plannedConversion
	var unresolved []string
	matched := map[string]bool{}
	classifier := categorization.KeywordClassifier{}
	for _, row := range pending {
		from := row.conversion.From
		// Stored keys are checked verbatim: surrounding whitespace makes a
		// key non-assignable here even though the runtime trims it.
		if assignableVerbatim[from] {
			continue
		}
		storedGroup := types.CategoryGroup(from)
		if mapped, ok := explicit[row.conversion.TransactionID]; ok {
			matched[row.conversion.TransactionID] = true
			// An explicit map is an owner decision and may cross groups.
			row.conversion.To = mapped
			conversions = append(conversions, row.conversion)
			continue
		}
		var facts *types.TransactionFacts
		if row.factsJSON.Valid && strings.TrimSpace(row.factsJSON.String) != "" {
			var decoded types.TransactionFacts
			if err := json.Unmarshal([]byte(row.factsJSON.String), &decoded); err != nil {
				return nil, fmt.Errorf("decode transaction facts for %s: %w", row.conversion.TransactionID, err)
			}
			facts = &decoded
		}
		results, err := classifier.Classify(context.Background(), []categorization.Input{{
			TransactionID: row.conversion.TransactionID,
			Name:          row.name,
			Direction:     row.direction,
			Facts:         facts,
		}})
		if err != nil {
			return nil, err
		}
		result := results[row.conversion.TransactionID]
		_, isLeaf := types.CategoryLeaves[result.Category]
		if result.Outcome == categorization.OutcomeAssigned && isLeaf && types.CategoryGroup(result.Category) == storedGroup {
			row.conversion.To = result.Category
			conversions = append(conversions, row.conversion)
			continue
		}
		unresolved = append(unresolved, row.conversion.TransactionID)
	}
	for id := range explicit {
		if !matched[id] {
			return nil, fmt.Errorf("--map %s names no user assignment needing conversion; refusing to run", id)
		}
	}
	if len(unresolved) > 0 {
		return nil, fmt.Errorf("cannot convert user categories for transactions %s: no keyword leaf within the stored group; supply --map ID=KEY for each", strings.Join(unresolved, ", "))
	}
	return conversions, nil
}

// requireAssignableUserCategories proves the post-conversion user rows all
// hold assignable keys, checked verbatim: a padded stored key fails even
// though the runtime would trim it.
func requireAssignableUserCategories(q rowQuerier) error {
	rows, err := q.Query(`SELECT transaction_id, category FROM transaction_categories WHERE source = 'user'`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var transactionID, category string
		if err := rows.Scan(&transactionID, &category); err != nil {
			return err
		}
		if !assignableVerbatim[category] {
			return fmt.Errorf("user category for %s remains non-assignable %q; refusing to publish", transactionID, category)
		}
	}
	return rows.Err()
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
// inferred assignments, terminal evaluations, scan cursors, and the planned
// user conversions.
func protectedSnapshot(q rowQuerier) (string, error) {
	return protectedSnapshotConverted(q, nil)
}

// protectedSnapshotConverted is protectedSnapshot with the planned user
// conversions already applied to the hashed categories: the before snapshot
// taken with conversions must equal the raw after snapshot, which proves
// every user row except the converted ones, every bank row, and every
// journal row is unchanged in count and content, and the converted rows
// changed exactly from their stored key to the planned key (their
// updated_at, producer, and source are hashed too and are not rewritten).
func protectedSnapshotConverted(q rowQuerier, conversions []plannedConversion) (string, error) {
	substitutions := map[string]string{}
	for _, conversion := range conversions {
		substitutions[conversion.UserID+"\x00"+conversion.TransactionID] = conversion.To
	}
	hash := sha256.New()
	count, err := hashAssignments(hash, q, substitutions)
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

func hashAssignments(w io.Writer, q rowQuerier, substitutions map[string]string) (int, error) {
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
		if substituted, ok := substitutions[userID+"\x00"+transactionID]; ok {
			category = substituted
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
