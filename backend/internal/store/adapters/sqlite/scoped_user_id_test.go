package sqlite

// Guard for the scoped userTx/userDB placeholder-order invariant documented in
// scoped.go: the modernc sqlite driver binds arguments to placeholders
// sequentially by index and ignores sql.Named names, and userArgs appends
// sql.Named("user_id", ...) as the LAST argument. Every statement issued
// through userTx/userDB that mentions :user_id must therefore keep the
// :user_id named placeholder textually last: no ? and no other :name, @name,
// or $name placeholder may appear after the first :user_id occurrence.
//
// This test parses every non-test .go file in this package with go/ast,
// collects SQL string literals (raw and interpreted) containing :user_id,
// including string concatenations combined with + (non-constant segments are
// treated as opaque holes), and fails on any placeholder after :user_id.
//
// Scope check: userTx and userDB are unexported and only constructed inside
// this package; grep for userTx/userDB/:user_id across backend shows no
// other package issuing SQL through the scoped wrapper, and SQL in _test.go
// files is not scanned (per this guard's contract). Statements executed on
// the embedded *sql.DB / *sql.Tx directly (bypassing userTx/userDB) get no
// appended :user_id argument and are out of scope.
//
// Blind spots (dynamic SQL the static scan cannot fully evaluate):
//   - fmt.Sprintf / strings.Join and other runtime string building can inject
//     placeholders or SQL invisible to go/ast; literal fragments are still
//     checked individually and combined across + where possible, but a ? or
//     :name produced at runtime cannot be seen.
//   - SQL assembled across helper functions, variables, or non-string
//     constants is not constant-folded.
//   - Non-constant concatenation segments become opaque holes; their runtime
//     content is not validated (e.g. sqlArgs-generated ? placeholders, which
//     in existing callers are emitted before :user_id).
//   - sql.Named("user_id", ...) passed explicitly by callers through the raw
//     embedded *sql.DB is not checked.
//   - Placeholder-looking text inside SQL string literals ('...', "...", `...`,
//     [...]) and SQL comments (--, /* */) is skipped.
//   - Numbered ?NNN parameters are treated as ? violations; @name and $name
//     named parameters are flagged like :name even though the requirement
//     names only :name, because sequential binding breaks equally.

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// scopedUserIDParam is the named parameter appended last by userArgs.
const scopedUserIDParam = "user_id"

// sqlPlaceholder is one placeholder token found in a SQL statement.
type sqlPlaceholder struct {
	kind byte   // '?', ':', '@', or '$'
	name string // named parameter name; empty for ?
}

// concatHole marks a non-constant segment inside a + concatenation.
const concatHole = "\x00"

func TestScopedUserIDPlaceholderOrdering(t *testing.T) {
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	scanned := 0
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		path := filepath.Join(dir, name)
		fset := token.NewFileSet()
		file, err := parser.ParseFile(fset, path, nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatalf("parse %s: %v", name, err)
		}
		for _, cand := range sqlCandidates(file) {
			placeholder, ok := userIDPlaceholderViolation(cand.sql)
			if !ok {
				continue
			}
			t.Errorf("%s: %s must keep :%s textually last; placeholder %s appears after it in:\n%s",
				fset.Position(cand.pos), scopedUserIDParam, scopedUserIDParam, describeSQLPlaceholder(placeholder), indentSQL(cand.sql))
		}
		scanned++
	}
	if scanned == 0 {
		t.Fatal("no non-test Go files scanned; guard misconfigured")
	}
}

// sqlCandidate is one SQL string to check with its source position.
type sqlCandidate struct {
	sql string
	pos token.Pos
}

// sqlCandidates collects every string literal containing :user_id plus every
// + concatenation root combining string literals (with opaque holes for
// non-constant segments) whose combined text contains :user_id.
func sqlCandidates(file *ast.File) []sqlCandidate {
	var out []sqlCandidate
	ast.Inspect(file, func(node ast.Node) bool {
		switch n := node.(type) {
		case *ast.BasicLit:
			if n.Kind != token.STRING {
				return true
			}
			s, err := strconv.Unquote(n.Value)
			if err != nil {
				return true
			}
			if containsUserIDParam(s) {
				out = append(out, sqlCandidate{sql: s, pos: n.Pos()})
			}
		case *ast.BinaryExpr:
			if n.Op != token.ADD {
				return true
			}
			var b strings.Builder
			flattenStringConcat(n, &b)
			combined := b.String()
			if containsUserIDParam(combined) {
				out = append(out, sqlCandidate{sql: combined, pos: n.Pos()})
			}
		}
		return true
	})
	return out
}

// flattenStringConcat appends the constant string parts of expr to b; any
// non-constant segment appends concatHole.
func flattenStringConcat(expr ast.Expr, b *strings.Builder) {
	switch e := expr.(type) {
	case *ast.BasicLit:
		if e.Kind == token.STRING {
			if s, err := strconv.Unquote(e.Value); err == nil {
				b.WriteString(s)
				return
			}
		}
		b.WriteString(concatHole)
	case *ast.BinaryExpr:
		if e.Op == token.ADD {
			flattenStringConcat(e.X, b)
			flattenStringConcat(e.Y, b)
			return
		}
		b.WriteString(concatHole)
	case *ast.ParenExpr:
		flattenStringConcat(e.X, b)
	default:
		b.WriteString(concatHole)
	}
}

func containsUserIDParam(s string) bool {
	for _, p := range scanSQLPlaceholders(s) {
		if p.kind == ':' && p.name == scopedUserIDParam {
			return true
		}
	}
	return false
}

// userIDPlaceholderViolation returns the first placeholder token appearing
// after the first :user_id occurrence in sql, if any. Scanning skips SQL
// string literals, quoted identifiers, and comments.
func userIDPlaceholderViolation(sql string) (sqlPlaceholder, bool) {
	placeholders := scanSQLPlaceholders(sql)
	first := -1
	for i, p := range placeholders {
		if p.kind == ':' && p.name == scopedUserIDParam {
			first = i
			break
		}
	}
	if first < 0 || len(placeholders) == first+1 {
		return sqlPlaceholder{}, false
	}
	return placeholders[first+1], true
}

func describeSQLPlaceholder(p sqlPlaceholder) string {
	if p.kind == '?' {
		return "?"
	}
	return string(p.kind) + p.name
}

func indentSQL(sql string) string {
	lines := strings.Split(sql, "\n")
	for i, line := range lines {
		lines[i] = "    " + strings.TrimRight(line, " \t\r")
	}
	return strings.Join(lines, "\n")
}

// scanSQLPlaceholders extracts placeholder tokens from sql in textual order.
func scanSQLPlaceholders(sql string) []sqlPlaceholder {
	var out []sqlPlaceholder
	for i := 0; i < len(sql); {
		switch c := sql[i]; {
		case c == '\'':
			i = skipSQLQuoted(sql, i, '\'')
		case c == '"':
			i = skipSQLQuoted(sql, i, '"')
		case c == '`':
			i = skipSQLQuoted(sql, i, '`')
		case c == '[':
			if j := strings.IndexByte(sql[i+1:], ']'); j < 0 {
				return out
			} else {
				i += j + 2
			}
		case c == '-' && i+1 < len(sql) && sql[i+1] == '-':
			j := strings.IndexByte(sql[i+2:], '\n')
			if j < 0 {
				return out
			}
			i += j + 3
		case c == '/' && i+1 < len(sql) && sql[i+1] == '*':
			j := strings.Index(sql[i+2:], "*/")
			if j < 0 {
				return out
			}
			i += j + 4
		case c == '?':
			j := i + 1
			for j < len(sql) && sql[j] >= '0' && sql[j] <= '9' {
				j++
			}
			out = append(out, sqlPlaceholder{kind: '?'})
			i = j
		case c == ':' || c == '@' || c == '$':
			j := i + 1
			for j < len(sql) && isSQLNameByte(sql[j]) {
				j++
			}
			if j > i+1 {
				out = append(out, sqlPlaceholder{kind: c, name: sql[i+1 : j]})
			}
			i = j
		default:
			i++
		}
	}
	return out
}

func skipSQLQuoted(s string, i int, quote byte) int {
	i++
	for i < len(s) {
		if s[i] == quote {
			if i+1 < len(s) && s[i+1] == quote {
				i += 2
				continue
			}
			return i + 1
		}
		i++
	}
	return i
}

func isSQLNameByte(c byte) bool {
	return c == '_' || (c >= '0' && c <= '9') || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || c >= 0x80
}

// --- unit checks for the scanner itself ---

func TestScopedUserIDPlaceholderScanner(t *testing.T) {
	cases := []struct {
		name string
		sql  string
		want bool
	}{
		{"question mark after", "WHERE user_id = :user_id AND x = ?", true},
		{"named after", "WHERE user_id = :user_id AND x = :other", true},
		{"at named after", "WHERE user_id = :user_id AND x = @other", true},
		{"dollar named after", "WHERE user_id = :user_id AND x = $other", true},
		{"numbered question after", "WHERE user_id = :user_id AND x = ?1", true},
		{"user id not last", "WHERE user_id = :user_id AND x = ? AND y = ?", true},
		{"second user id", "WHERE user_id = :user_id AND x = :user_id", true},
		{"user id last", "WHERE x = ? AND user_id = :user_id", false},
		{"user id last after placeholders", "WHERE a = ? AND b = ? AND user_id = :user_id", false},
		{"user id in insert", "INSERT INTO t (a, user_id) VALUES (?, :user_id)", false},
		{"user id then excluded", "INSERT ... VALUES (?, :user_id) ON CONFLICT(user_id, id) DO UPDATE SET x = excluded.x", false},
		{"question inside string", "WHERE user_id = :user_id AND x = '?'", false},
		{"named inside string", "WHERE user_id = :user_id AND x = ':other'", false},
		{"doubled quote inside string", "WHERE user_id = :user_id AND x = 'it''s ?'", false},
		{"quoted identifier", `WHERE user_id = :user_id AND "x?" = 1`, false},
		{"backtick identifier", "WHERE user_id = :user_id AND `x?` = 1", false},
		{"bracket identifier", "WHERE user_id = :user_id AND [x?] = 1", false},
		{"line comment", "WHERE user_id = :user_id -- trailing ? comment\n", false},
		{"block comment", "WHERE user_id = :user_id /* ? */", false},
		{"user id inside string not counted", `WHERE x = ':user_id'`, false},
		{"user id name prefix not counted", "WHERE user_id = :user_idx AND x = ?", false},
		{"no user id", "WHERE x = ?", false},
		{"opaque hole is not placeholder", "WHERE user_id = :user_id AND x = " + concatHole, false},
		{"placeholder after hole", "WHERE user_id = :user_id AND x = " + concatHole + " ?", true},
		{"conflict clause after insert", "INSERT INTO t (a, user_id) VALUES (?, :user_id) ON CONFLICT(user_id, a) DO NOTHING", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, got := userIDPlaceholderViolation(tc.sql)
			if got != tc.want {
				t.Fatalf("userIDPlaceholderViolation(%q) = %v, want %v", tc.sql, got, tc.want)
			}
		})
	}
}
