// This standalone, one-time operator script rebuilds the accounts table so
// statement_closing_day is nullable with no default. Neither the server nor
// setupdb calls it. The deployment migration body runs it inside its verified
// candidate copy, after the statement-closing-day reconciliation.
//
// Conversion: statement_closing_day is set to NULL for every account whose
// kind is not credit_card; credit cards keep their stored value unchanged
// (NULL stays NULL). Unknown closing day is a valid credit-card state. No day
// is detected, inferred, or filled.
//
// SQLite cannot drop NOT NULL in place, so the table is rebuilt using
// SQLite's documented twelve-step procedure: foreign_keys off before the
// transaction, create accounts_new, copy every row, drop accounts, rename,
// recreate indexes and triggers, PRAGMA foreign_key_check, commit,
// foreign_keys on. Every original account row is preserved with every other
// column byte-equal.
//
// The tool is idempotent: a schema_migrations marker distinguishes a
// converted source from an unconverted one, and a converted source is only
// verified. Inconsistent shapes fail closed before any write.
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
	marker         = "statement-closing-day-nullable-v1"
	requiredMarker = "statement-closing-day-v1"
	column         = "statement_closing_day"
)

func main() { os.Exit(run(os.Args[1:], os.Stdout, os.Stderr)) }

func run(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("statement-closing-day-nullable", flag.ContinueOnError)
	flags.SetOutput(stderr)
	dbPath := flags.String("db", "", "existing SQLite database to upgrade in place, with the app stopped")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	if strings.TrimSpace(*dbPath) == "" || flags.NArg() != 0 {
		fmt.Fprintln(stderr, "usage: go run ./scripts/one-time/statement-closing-day-nullable --db PATH")
		return 2
	}
	if err := upgrade(*dbPath); err != nil {
		fmt.Fprintf(stderr, "statement closing day nullable upgrade: %v\n", err)
		return 1
	}
	fmt.Fprintln(stdout, "statement closing day nullable upgrade complete")
	return 0
}

func columnExists(db *sql.DB, table, column string) (bool, error) {
	var count int
	err := db.QueryRow(`SELECT COUNT(*) FROM pragma_table_info(?) WHERE name = ?`, table, column).Scan(&count)
	return count > 0, err
}

func markerExists(db *sql.DB, name string) (bool, error) {
	var count int
	err := db.QueryRow(`SELECT COUNT(*) FROM schema_migrations WHERE name = ?`, name).Scan(&count)
	return count > 0, err
}

// columnShape reports whether statement_closing_day is NOT NULL and has a default.
func columnShape(db *sql.DB) (notNull bool, hasDefault bool, err error) {
	var n int
	err = db.QueryRow(`SELECT COUNT(*) FROM pragma_table_info('accounts') WHERE name = ? AND "notnull" != 0`, column).Scan(&n)
	if err != nil {
		return false, false, err
	}
	notNull = n != 0
	err = db.QueryRow(`SELECT COUNT(*) FROM pragma_table_info('accounts') WHERE name = ? AND "dflt_value" IS NOT NULL`, column).Scan(&n)
	if err != nil {
		return false, false, err
	}
	return notNull, n != 0, nil
}

func tableColumns(db *sql.DB, table string) ([]string, error) {
	rows, err := db.Query(`SELECT name FROM pragma_table_info(?) ORDER BY cid`, table)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var names []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		names = append(names, name)
	}
	return names, rows.Err()
}

func quoteIdent(name string) string { return `"` + strings.ReplaceAll(name, `"`, `""`) + `"` }

// rowSnapshot is one account row. day holds SQLite quote() of the closing
// day; others holds quote() of every other column keyed by column name.
type rowSnapshot struct {
	key    string
	kind   string
	day    string
	dayTyp string
	others map[string]string
}

func snapshotAccounts(db *sql.DB) ([]rowSnapshot, error) {
	cols, err := tableColumns(db, "accounts")
	if err != nil {
		return nil, err
	}
	var kept []string
	for _, c := range cols {
		if c != column {
			kept = append(kept, c)
		}
	}
	selects := []string{"user_id", "id", "kind", `quote(` + quoteIdent(column) + `)`, `typeof(` + quoteIdent(column) + `)`}
	for _, c := range kept {
		selects = append(selects, `quote(`+quoteIdent(c)+`)`)
	}
	query := `SELECT ` + strings.Join(selects, ", ") + ` FROM accounts ORDER BY user_id, id`
	rows, err := db.Query(query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []rowSnapshot
	for rows.Next() {
		snap := rowSnapshot{others: map[string]string{}}
		var userID, id string
		dest := []any{&userID, &id, &snap.kind, &snap.day, &snap.dayTyp}
		boxes := make([]*stringBox, len(kept))
		for i := range boxes {
			boxes[i] = &stringBox{}
			dest = append(dest, boxes[i])
		}
		if err := rows.Scan(dest...); err != nil {
			return nil, err
		}
		for i, c := range kept {
			snap.others[c] = boxes[i].value
		}
		snap.key = userID + "\x00" + id
		out = append(out, snap)
	}
	return out, rows.Err()
}

// stringBox lets Scan targets be collected then read back.
type stringBox struct{ value string }

func (b *stringBox) Scan(src any) error {
	switch v := src.(type) {
	case nil:
		b.value = "NULL"
	case []byte:
		b.value = string(v)
	case string:
		b.value = v
	default:
		b.value = fmt.Sprintf("%v", v)
	}
	return nil
}

// objectSnapshot records indexes and triggers on accounts plus foreign keys.
type objectSnapshot struct {
	indexes  []string
	triggers []string
	fks      []string
}

func snapshotObjects(db *sql.DB) (objectSnapshot, error) {
	var snap objectSnapshot
	rows, err := db.Query(`SELECT type, name, COALESCE(sql, '') FROM sqlite_master WHERE tbl_name = 'accounts' AND type IN ('index', 'trigger') AND name NOT LIKE 'sqlite_autoindex%' ORDER BY type, name`)
	if err != nil {
		return snap, err
	}
	for rows.Next() {
		var typ, name, sqlText string
		if err := rows.Scan(&typ, &name, &sqlText); err != nil {
			rows.Close()
			return snap, err
		}
		if typ == "index" {
			snap.indexes = append(snap.indexes, name+"\x00"+sqlText)
		} else {
			snap.triggers = append(snap.triggers, name+"\x00"+sqlText)
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return snap, err
	}
	rows.Close()
	fkRows, err := db.Query(`SELECT id, seq, "table", "from", "to", on_update, on_delete, match FROM pragma_foreign_key_list('accounts') ORDER BY id, seq`)
	if err != nil {
		return snap, err
	}
	defer fkRows.Close()
	for fkRows.Next() {
		var id, seq int
		var table, from, to, onUpdate, onDelete, match string
		if err := fkRows.Scan(&id, &seq, &table, &from, &to, &onUpdate, &onDelete, &match); err != nil {
			return snap, err
		}
		snap.fks = append(snap.fks, fmt.Sprintf("%d\x00%d\x00%s\x00%s\x00%s\x00%s\x00%s\x00%s", id, seq, table, from, to, onUpdate, onDelete, match))
	}
	sort.Strings(snap.fks)
	return snap, fkRows.Err()
}

func foreignKeyCheck(queryer interface {
	Query(string, ...any) (*sql.Rows, error)
}) error {
	rows, err := queryer.Query(`PRAGMA foreign_key_check`)
	if err != nil {
		return err
	}
	defer rows.Close()
	var violations int
	for rows.Next() {
		violations++
	}
	if violations != 0 {
		return fmt.Errorf("foreign key check failed (%d violations)", violations)
	}
	return rows.Err()
}

func stringsEqual(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func upgrade(path string) error {
	abs, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	if info, err := os.Lstat(abs); err != nil {
		return err
	} else if !info.Mode().IsRegular() {
		return fmt.Errorf("database must be an existing regular file")
	}
	if _, err := os.Lstat(abs + "-journal"); err == nil {
		return fmt.Errorf("database has a hot rollback journal; stop every writer and retry")
	} else if !os.IsNotExist(err) {
		return err
	}
	db, err := sql.Open("sqlite", abs)
	if err != nil {
		return err
	}
	defer db.Close()
	if err := db.Ping(); err != nil {
		return err
	}
	db.SetMaxOpenConns(1)

	// Shape preflight, read-only: fail closed on inconsistent shapes.
	hasColumn, err := columnExists(db, "accounts", column)
	if err != nil {
		return err
	}
	if !hasColumn {
		return fmt.Errorf("accounts.%s is missing", column)
	}
	hasLegacy, err := columnExists(db, "payment_terms", "statement_day")
	if err != nil {
		return err
	}
	if hasLegacy {
		return fmt.Errorf("legacy payment_terms.statement_day survives; run the statement-closing-day tool first")
	}
	marked, err := markerExists(db, requiredMarker)
	if err != nil {
		return err
	}
	if !marked {
		return fmt.Errorf("accounts carry %s without the %s marker", column, requiredMarker)
	}
	notNull, hasDefault, err := columnShape(db)
	if err != nil {
		return err
	}
	// Every stored non-NULL value must be an integer day 1..31.
	var bad int
	if err := db.QueryRow(`SELECT COUNT(*) FROM accounts WHERE ` + quoteIdent(column) + ` IS NOT NULL AND (typeof(` + quoteIdent(column) + `) != 'integer' OR ` + quoteIdent(column) + ` < 1 OR ` + quoteIdent(column) + ` > 31)`).Scan(&bad); err != nil {
		return err
	}
	if bad != 0 {
		return fmt.Errorf("%d accounts carry a closing day outside 1..31", bad)
	}

	before, err := snapshotAccounts(db)
	if err != nil {
		return err
	}
	objectsBefore, err := snapshotObjects(db)
	if err != nil {
		return err
	}

	already, err := markerExists(db, marker)
	if err != nil {
		return err
	}
	if already {
		if notNull || hasDefault {
			return fmt.Errorf("marked converted database has inconsistent %s shape (notNull=%v hasDefault=%v)", column, notNull, hasDefault)
		}
		return verifyShape(db, before, objectsBefore)
	}

	if err := rebuild(db); err != nil {
		return err
	}
	after, err := snapshotAccounts(db)
	if err != nil {
		return err
	}
	objectsAfter, err := snapshotObjects(db)
	if err != nil {
		return err
	}
	if err := checkPreserved(before, after); err != nil {
		return err
	}
	if !stringsEqual(objectsBefore.indexes, objectsAfter.indexes) || !stringsEqual(objectsBefore.triggers, objectsAfter.triggers) || !stringsEqual(objectsBefore.fks, objectsAfter.fks) {
		return fmt.Errorf("indexes, triggers, or foreign keys on accounts changed during rebuild")
	}
	if err := verifyShape(db, after, objectsAfter); err != nil {
		return err
	}
	// Rebuild committed; mark the source in the same store. Idempotent.
	if _, err := db.Exec(`INSERT OR IGNORE INTO schema_migrations(name) VALUES (?)`, marker); err != nil {
		return err
	}
	return nil
}

// rebuild performs SQLite's documented twelve-step table rebuild inside one
// transaction with foreign key enforcement suspended before BEGIN.
func rebuild(db *sql.DB) error {
	// Capture recreatable index/trigger DDL before dropping the table.
	rows, err := db.Query(`SELECT sql FROM sqlite_master WHERE tbl_name = 'accounts' AND type IN ('index','trigger') AND sql IS NOT NULL AND name NOT LIKE 'sqlite_autoindex%' ORDER BY name`)
	if err != nil {
		return err
	}
	var ddl []string
	for rows.Next() {
		var sqlText string
		if err := rows.Scan(&sqlText); err != nil {
			rows.Close()
			return err
		}
		ddl = append(ddl, sqlText)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()

	cols, err := tableColumns(db, "accounts")
	if err != nil {
		return err
	}
	colList := make([]string, len(cols))
	for i, c := range cols {
		colList[i] = quoteIdent(c)
	}

	var createSQL string
	if err := db.QueryRow(`SELECT sql FROM sqlite_master WHERE type = 'table' AND name = 'accounts'`).Scan(&createSQL); err != nil {
		return err
	}
	newTable := normalizeClosingDayColumn(rewriteCreateTableName(createSQL, "accounts_new"))

	if _, err := db.Exec(`PRAGMA foreign_keys=OFF`); err != nil {
		return err
	}
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	rollback := func(e error) error { _ = tx.Rollback(); return e }
	if _, err := tx.Exec(`DROP TABLE IF EXISTS accounts_new`); err != nil {
		return rollback(err)
	}
	if _, err := tx.Exec(newTable); err != nil {
		return rollback(err)
	}
	if _, err := tx.Exec(`INSERT INTO accounts_new (` + strings.Join(colList, ", ") + `) SELECT ` + strings.Join(colList, ", ") + ` FROM accounts`); err != nil {
		return rollback(err)
	}
	// Preserve byte-equal other columns; only the closing day changes.
	if _, err := tx.Exec(`UPDATE accounts_new SET ` + quoteIdent(column) + ` = NULL WHERE kind != 'credit_card'`); err != nil {
		return rollback(err)
	}
	if _, err := tx.Exec(`DROP TABLE accounts`); err != nil {
		return rollback(err)
	}
	if _, err := tx.Exec(`ALTER TABLE accounts_new RENAME TO accounts`); err != nil {
		return rollback(err)
	}
	for _, stmt := range ddl {
		if _, err := tx.Exec(stmt); err != nil {
			return rollback(err)
		}
	}
	// foreign_key_check inside the transaction; a violation rolls back.
	fkRows, err := tx.Query(`PRAGMA foreign_key_check`)
	if err != nil {
		return rollback(err)
	}
	violation := false
	for fkRows.Next() {
		violation = true
	}
	fkRows.Close()
	if violation {
		return rollback(fmt.Errorf("foreign key check failed after rebuild"))
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	if _, err := db.Exec(`PRAGMA foreign_keys=ON`); err != nil {
		return err
	}
	return nil
}

func rewriteCreateTableName(createSQL, newName string) string {
	upper := strings.ToUpper(createSQL)
	idx := strings.Index(upper, "CREATE TABLE")
	if idx < 0 {
		return createSQL
	}
	rest := createSQL[idx+len("CREATE TABLE"):]
	rest = strings.TrimLeft(rest, " \t\r\n")
	if rest == "" {
		return createSQL
	}
	var nameEnd int
	if strings.HasPrefix(rest, `"`) {
		end := strings.Index(rest[1:], `"`)
		if end < 0 {
			return createSQL
		}
		nameEnd = end + 2
	} else if strings.HasPrefix(rest, "`") {
		end := strings.Index(rest[1:], "`")
		if end < 0 {
			return createSQL
		}
		nameEnd = end + 2
	} else if strings.HasPrefix(rest, "[") {
		end := strings.Index(rest[1:], "]")
		if end < 0 {
			return createSQL
		}
		nameEnd = end + 2
	} else {
		end := strings.IndexAny(rest, " \t\r\n(")
		if end < 0 {
			nameEnd = len(rest)
		} else {
			nameEnd = end
		}
	}
	remainder := rest[nameEnd:]
	return createSQL[:idx] + "CREATE TABLE " + quoteIdent(newName) + remainder
}

// normalizeClosingDayColumn rewrites the statement_closing_day column
// definition to `statement_closing_day INTEGER` (nullable, no default),
// dropping NOT NULL and DEFAULT. The match is on the exact column name:
// statement_closing_day_source shares the prefix and must never match.
func normalizeClosingDayColumn(createSQL string) string {
	lower := strings.ToLower(createSQL)
	search := 0
	for {
		rel := strings.Index(lower[search:], column)
		if rel < 0 {
			return createSQL
		}
		pos := search + rel
		if isColumnChar(byteAt(lower, pos-1)) || isColumnChar(byteAt(lower, pos+len(column))) {
			search = pos + len(column)
			continue
		}
		start := pos + len(column)
		end := len(createSQL)
		depth := 0
		for i := start; i < len(createSQL); i++ {
			c := createSQL[i]
			if c == '(' {
				depth++
			} else if c == ')' {
				if depth == 0 {
					end = i
					break
				}
				depth--
			} else if c == ',' && depth == 0 {
				end = i
				break
			}
		}
		nameStart := pos
		for nameStart > 0 {
			prev := createSQL[nameStart-1]
			if prev == '(' || prev == ',' || prev == ' ' || prev == '\n' || prev == '\t' || prev == '\r' {
				break
			}
			nameStart--
		}
		return createSQL[:nameStart] + quoteIdent(column) + " INTEGER" + createSQL[end:]
	}
}

func byteAt(text string, index int) byte {
	if index < 0 || index >= len(text) {
		return 0
	}
	return text[index]
}

func isColumnChar(c byte) bool {
	return c == '_' || c == '$' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}

func checkPreserved(before, after []rowSnapshot) error {
	if len(before) != len(after) {
		return fmt.Errorf("account row count changed %d -> %d", len(before), len(after))
	}
	beforeByKey := map[string]rowSnapshot{}
	for _, b := range before {
		beforeByKey[b.key] = b
	}
	for _, a := range after {
		b, ok := beforeByKey[a.key]
		if !ok {
			return fmt.Errorf("account %q missing after rebuild", a.key)
		}
		if a.kind != b.kind {
			return fmt.Errorf("account %q kind changed", a.key)
		}
		for k, v := range b.others {
			if a.others[k] != v {
				return fmt.Errorf("account %q column %s changed", a.key, k)
			}
		}
		if a.kind == "credit_card" {
			if a.day != b.day || a.dayTyp != b.dayTyp {
				return fmt.Errorf("card %q closing day changed %s -> %s", a.key, b.day, a.day)
			}
		} else {
			if a.dayTyp != "null" {
				return fmt.Errorf("non-card %q closing day not NULL", a.key)
			}
		}
	}
	return nil
}

func verifyShape(db *sql.DB, rows []rowSnapshot, _ objectSnapshot) error {
	notNull, hasDefault, err := columnShape(db)
	if err != nil {
		return err
	}
	if notNull {
		return fmt.Errorf("%s is NOT NULL", column)
	}
	if hasDefault {
		return fmt.Errorf("%s has a default", column)
	}
	for _, r := range rows {
		if r.kind != "credit_card" && r.dayTyp != "null" {
			return fmt.Errorf("non-card %q carries a closing day", r.key)
		}
		if r.dayTyp != "null" && r.dayTyp != "integer" {
			return fmt.Errorf("%q closing day is not an integer", r.key)
		}
	}
	if err := foreignKeyCheck(db); err != nil {
		return err
	}
	return nil
}
