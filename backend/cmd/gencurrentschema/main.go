// Command gencurrentschema prints the current-schema DDL block embedded
// in deploy/migrate.sh: the category, Gmail credential, and email receipt
// objects the offline migration provisions on pre-strict-schema
// candidates. The block is generated from the runtime setup statements
// (sqlite.SetupStatements), so a DDL change in Go fails the migration
// suites until this output is pasted back into migrate.sh. Marker inserts
// are runtime-only and are never generated here; the deploy body reads
// and writes its own schema_migrations markers in its upgrade steps.
package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/simhozebs/net-worth-estimator/backend/internal/store/adapters/sqlite"
)

// currentSchemaObjects is the block's object list, in block order: the
// tables, indexes, and triggers the deploy body provisions together.
var currentSchemaObjects = []string{
	"transaction_categories",
	"category_scan_progress",
	"category_evaluations",
	"category_evaluations_retry",
	"transactions_category_scan",
	"category_feedback",
	"category_feedback_user_txn",
	"category_evaluations_facts_insert",
	"category_evaluations_facts_update",
	"category_evaluations_facts_delete",
	"category_evaluations_transaction_update",
	"gmail_credentials",
	"email_receipts",
}

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("gencurrentschema", flag.ContinueOnError)
	flags.SetOutput(stderr)
	if err := flags.Parse(args); err != nil {
		return 2
	}
	if flags.NArg() != 0 {
		fmt.Fprintln(stderr, "usage: gencurrentschema (no arguments; prints the deploy/migrate.sh current-schema block)")
		return 2
	}
	block, err := currentSchemaBlock(sqlite.SetupStatements())
	if err != nil {
		fmt.Fprintf(stderr, "generate current schema: %v\n", err)
		return 1
	}
	fmt.Fprint(stdout, block)
	return 0
}

// currentSchemaBlock renders the wanted setup statements, in block order,
// each terminated with a semicolon for the sqlite3 CLI heredoc.
func currentSchemaBlock(statements []string) (string, error) {
	byName := map[string]string{}
	for _, statement := range statements {
		name, ok := createdObjectName(statement)
		if !ok {
			continue
		}
		if _, duplicate := byName[name]; duplicate {
			if contains(currentSchemaObjects, name) {
				return "", fmt.Errorf("duplicate setup statement for %s", name)
			}
			continue
		}
		byName[name] = statement
	}
	var block strings.Builder
	block.WriteString(".bail on\n")
	for _, name := range currentSchemaObjects {
		statement, ok := byName[name]
		if !ok {
			return "", fmt.Errorf("no setup statement creates %s", name)
		}
		block.WriteString(strings.TrimRight(statement, " \t\r\n;"))
		block.WriteString(";\n")
	}
	return block.String(), nil
}

func contains(names []string, name string) bool {
	for _, candidate := range names {
		if candidate == name {
			return true
		}
	}
	return false
}

// createdObjectName extracts the created object name from a
// CREATE TABLE|INDEX|TRIGGER [IF NOT EXISTS] statement.
func createdObjectName(statement string) (string, bool) {
	rest := strings.TrimSpace(statement)
	for _, kind := range []string{"CREATE TABLE ", "CREATE INDEX ", "CREATE TRIGGER "} {
		if strings.HasPrefix(rest, kind) {
			rest = strings.TrimSpace(strings.TrimPrefix(rest, kind))
			rest = strings.TrimPrefix(rest, "IF NOT EXISTS ")
			end := strings.IndexAny(rest, " \t\r\n(")
			if end <= 0 {
				return "", false
			}
			return rest[:end], true
		}
	}
	return "", false
}
