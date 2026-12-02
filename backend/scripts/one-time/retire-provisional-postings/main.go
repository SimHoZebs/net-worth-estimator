// This standalone one-time operator tool retires the provisional-posting
// satellite. Claimed bank holds whose positive posted_time is still the
// provisional copy of occurred time return to pending with that instant
// cleared; claims, amounts, and enablement are preserved. Neither setupdb nor
// the server calls it. deploy/migrate.sh runs it on the verified candidate
// copy after the claimed posted-time repair and before current-schema
// validation.
package main

import (
	"database/sql"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	_ "modernc.org/sqlite"
)

// legacyCandidates selects existing claimed bank rows whose lifecycle and
// equality shape matches a fabricated provisional posting: settled,
// non-void, positive posted_time copied from transaction_time. The
// source-facts predicate in factsProvePendingOrigin decides which of these
// rows carry pending-origin evidence; the rest stay unknown and unchanged.
const legacyCandidates = `SELECT p.user_id, p.id, f.facts_json
	FROM transactions p
	JOIN transaction_claims c ON c.user_id = p.user_id AND c.transaction_id = p.id
	LEFT JOIN transaction_source_facts f ON f.user_id = p.user_id AND f.transaction_id = p.id
	WHERE p.source NOT IN ('user', 'model', '')
	  AND p.pending = 0
	  AND p.void = 0
	  AND p.posted_time > 0
	  AND p.posted_time = p.transaction_time`

// zeroPostedTime matches JSON numeric spellings whose exact mathematical value
// is zero. The decoder validates number syntax; the caller must also verify the
// separate pending boolean before treating a candidate as pending evidence.
var zeroPostedTime = regexp.MustCompile(`^-?0(?:\.0+)?(?:[eE][+-]?[0-9]+)?$`)

type legacyCandidate struct {
	userID, transactionID string
}

type counts struct {
	RePended int
	Dropped  bool
}

func main() { os.Exit(run(os.Args[1:], os.Stdout, os.Stderr)) }

func run(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("retire-provisional-postings", flag.ContinueOnError)
	flags.SetOutput(stderr)
	dbPath := flags.String("db", "", "existing SQLite database to repair in place, with the app stopped")
	dryRun := flags.Bool("dry-run", false, "report re-pendable rows without writing")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	if strings.TrimSpace(*dbPath) == "" || flags.NArg() != 0 {
		fmt.Fprintln(stderr, "usage: go run ./scripts/one-time/retire-provisional-postings --db PATH [--dry-run]")
		return 2
	}
	if *dryRun {
		rependable, err := countRetirable(*dbPath)
		if err != nil {
			fmt.Fprintf(stderr, "provisional posting retirement: %v\n", err)
			return 1
		}
		fmt.Fprintf(stdout, "provisional posting retirement dry run (%d rows to re-pend)\n", rependable)
		return 0
	}
	result, err := upgrade(*dbPath)
	if err != nil {
		fmt.Fprintf(stderr, "provisional posting retirement: %v\n", err)
		return 1
	}
	if result.RePended == 0 && !result.Dropped {
		fmt.Fprintln(stdout, "provisional posting retirement complete (already retired, nothing to do)")
		return 0
	}
	fmt.Fprintf(stdout, "provisional posting retirement complete (%d rows re-pended, satellite dropped)\n", result.RePended)
	return 0
}

// countRetirable reports how many rows carry a provisional posted instant
// without writing. Satellite-listed rows and facts-proven legacy rows both
// count; unknown facts stay out. Malformed candidate facts fail closed.
func countRetirable(path string) (int, error) {
	db, txDone, err := openTx(path)
	if err != nil {
		return 0, err
	}
	defer txDone()
	ids, err := retirementIDs(db)
	if err != nil {
		return 0, err
	}
	return len(ids), nil
}

func upgrade(path string) (counts, error) {
	var result counts
	db, txDone, err := openTx(path)
	if err != nil {
		return result, err
	}
	tx, err := db.Begin()
	if err != nil {
		txDone()
		return result, err
	}
	defer tx.Rollback()
	committed := false
	defer func() {
		if !committed {
			txDone()
		}
	}()

	exists, err := tableExists(tx, "transactions")
	if err != nil {
		return result, err
	}
	if !exists {
		return result, fmt.Errorf("transactions table is missing")
	}
	exists, err = tableExists(tx, "transaction_claims")
	if err != nil {
		return result, err
	}
	if !exists {
		return result, fmt.Errorf("transaction_claims table is missing; run the transaction satellite split first")
	}

	ids, err := retirementIDsTx(tx)
	if err != nil {
		return result, err
	}
	for _, id := range ids {
		updated, err := tx.Exec(`UPDATE transactions SET pending = 1, posted_time = 0 WHERE user_id = ? AND id = ?`, id.userID, id.transactionID)
		if err != nil {
			return result, fmt.Errorf("re-pend provisional posting for %s/%s: %w", id.userID, id.transactionID, err)
		}
		count, err := updated.RowsAffected()
		if err != nil {
			return result, err
		}
		if count != 1 {
			return result, fmt.Errorf("re-pended %d provisional postings for %s/%s, want 1", count, id.userID, id.transactionID)
		}
	}
	result.RePended = len(ids)

	if exists, err := tableExists(tx, "transaction_provisional_postings"); err != nil {
		return result, err
	} else if exists {
		if _, err := tx.Exec(`DROP TABLE transaction_provisional_postings`); err != nil {
			return result, fmt.Errorf("drop provisional posting satellite: %w", err)
		}
		result.Dropped = true
	}

	if err := checkRetirement(tx); err != nil {
		return result, err
	}
	var integrity string
	if err := tx.QueryRow(`PRAGMA integrity_check`).Scan(&integrity); err != nil {
		return result, err
	}
	if integrity != "ok" {
		return result, fmt.Errorf("integrity check failed: %s", integrity)
	}
	var violations int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM pragma_foreign_key_check`).Scan(&violations); err != nil {
		return result, err
	}
	if violations != 0 {
		return result, fmt.Errorf("foreign key violations: %d", violations)
	}
	if err := tx.Commit(); err != nil {
		return result, err
	}
	committed = true
	txDone()
	return result, nil
}

// retirementIDs unions the satellite-listed rows with the facts-proven legacy
// rows. Satellite rows are validated to describe claimed bank occurrences;
// legacy rows must carry pending-origin source facts. Unknown or missing facts
// stay out. Malformed candidate facts fail closed.
func retirementIDs(db *sql.DB) ([]legacyCandidate, error) {
	tx, err := db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	return retirementIDsTx(tx)
}

func retirementIDsTx(tx *sql.Tx) ([]legacyCandidate, error) {
	seen := map[legacyCandidate]struct{}{}
	var ids []legacyCandidate
	if exists, err := tableExists(tx, "transaction_provisional_postings"); err != nil {
		return nil, err
	} else if exists {
		rows, err := tx.Query(`SELECT user_id, transaction_id FROM transaction_provisional_postings ORDER BY user_id, transaction_id`)
		if err != nil {
			return nil, fmt.Errorf("read provisional posting satellite: %w", err)
		}
		var listed []legacyCandidate
		for rows.Next() {
			var id legacyCandidate
			if err := rows.Scan(&id.userID, &id.transactionID); err != nil {
				rows.Close()
				return nil, err
			}
			listed = append(listed, id)
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return nil, err
		}
		rows.Close()
		if err := verifySatelliteRows(tx, listed); err != nil {
			return nil, err
		}
		for _, id := range listed {
			if _, ok := seen[id]; !ok {
				seen[id] = struct{}{}
				ids = append(ids, id)
			}
		}
	}
	candidates, err := pendingOriginCandidates(tx)
	if err != nil {
		return nil, err
	}
	for _, id := range candidates {
		if _, ok := seen[id]; !ok {
			seen[id] = struct{}{}
			ids = append(ids, id)
		}
	}
	return ids, nil
}

// verifySatelliteRows requires every listed marker to describe a claimed bank
// occurrence that still carries a fabricated posted instant. Anything else
// fails closed before any row is rewritten.
func verifySatelliteRows(tx *sql.Tx, listed []legacyCandidate) error {
	for _, id := range listed {
		var invalid int
		err := tx.QueryRow(`SELECT COUNT(*)
			FROM transactions p
			LEFT JOIN transaction_claims c ON c.user_id = p.user_id AND c.transaction_id = p.id
			WHERE p.user_id = ? AND p.id = ?
			  AND (p.source IN ('user', 'model', '')
			    OR c.transaction_id IS NULL
			    OR p.pending != 0
			    OR p.void != 0
			    OR p.posted_time <= 0
			    OR p.posted_time != p.transaction_time)`, id.userID, id.transactionID).Scan(&invalid)
		if err != nil {
			return err
		}
		if invalid != 0 {
			return fmt.Errorf("provisional posting marker for %s/%s does not describe a claimed bank occurrence", id.userID, id.transactionID)
		}
	}
	return nil
}

func pendingOriginCandidates(tx *sql.Tx) ([]legacyCandidate, error) {
	exists, err := tableExists(tx, "transaction_source_facts")
	if err != nil {
		return nil, err
	}
	if !exists {
		return nil, nil
	}
	rows, err := tx.Query(legacyCandidates + ` ORDER BY p.user_id, p.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var candidates []legacyCandidate
	for rows.Next() {
		var candidate legacyCandidate
		var facts sql.NullString
		if err := rows.Scan(&candidate.userID, &candidate.transactionID, &facts); err != nil {
			return nil, err
		}
		if !facts.Valid {
			continue
		}
		pending, err := factsProvePendingOrigin(facts.String)
		if err != nil {
			return nil, fmt.Errorf("source facts for legacy candidate %s/%s: %w", candidate.userID, candidate.transactionID, err)
		}
		if pending {
			candidates = append(candidates, candidate)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return candidates, nil
}

// factsProvePendingOrigin requires both a present boolean pending equal to true
// and a present numeric postedTime whose exact value is zero. Missing fields,
// null, non-boolean pending, non-numeric posted times, non-object documents, and
// every nonzero posted time are unknown rather than pending evidence. Malformed
// JSON is an error so a candidate fails closed before publication.
func factsProvePendingOrigin(raw string) (bool, error) {
	decoder := json.NewDecoder(strings.NewReader(raw))
	decoder.UseNumber()
	var document any
	if err := decoder.Decode(&document); err != nil {
		return false, fmt.Errorf("malformed source facts JSON: %w", err)
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		if err == nil {
			return false, fmt.Errorf("malformed source facts JSON: multiple values")
		}
		return false, fmt.Errorf("malformed source facts JSON: %w", err)
	}
	facts, ok := document.(map[string]any)
	if !ok {
		return false, nil
	}
	pending, ok := facts["pending"].(bool)
	if !ok || !pending {
		return false, nil
	}
	value, exists := facts["postedTime"]
	if !exists {
		return false, nil
	}
	number, ok := value.(json.Number)
	if !ok {
		return false, nil
	}
	return zeroPostedTime.MatchString(number.String()), nil
}

// checkRetirement verifies the retired shape: no satellite table remains and no
// claimed bank row still carries a fabricated posted instant that source facts
// prove is pending origin. Unknown facts stay out of this verdict; only proven
// pending origin fails it.
func checkRetirement(tx *sql.Tx) error {
	if exists, err := tableExists(tx, "transaction_provisional_postings"); err != nil {
		return err
	} else if exists {
		return fmt.Errorf("provisional posting satellite still present")
	}
	remaining, err := pendingOriginCandidates(tx)
	if err != nil {
		return err
	}
	if len(remaining) != 0 {
		return fmt.Errorf("%d claimed bank rows still carry a pending-origin posted instant", len(remaining))
	}
	return nil
}

func openTx(path string) (*sql.DB, func(), error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, func() {}, err
	}
	info, err := os.Lstat(abs)
	if err != nil {
		return nil, func() {}, err
	}
	if !info.Mode().IsRegular() {
		return nil, func() {}, fmt.Errorf("database must be an existing regular file")
	}
	if _, err := os.Lstat(abs + "-journal"); err == nil {
		return nil, func() {}, fmt.Errorf("database has a hot rollback journal; stop every writer and retry")
	} else if !os.IsNotExist(err) {
		return nil, func() {}, err
	}
	u := &url.URL{Scheme: "file", Path: abs}
	db, err := sql.Open("sqlite", u.String()+"?_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)")
	if err != nil {
		return nil, func() {}, err
	}
	db.SetMaxOpenConns(1)
	return db, func() { db.Close() }, nil
}

func tableExists(tx *sql.Tx, table string) (bool, error) {
	var count int
	err := tx.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = ?`, table).Scan(&count)
	return count == 1, err
}
