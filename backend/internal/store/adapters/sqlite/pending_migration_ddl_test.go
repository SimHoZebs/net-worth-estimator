package sqlite

import (
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"
)

// TestPendingMigrationDDLMatchesRuntimeDDL pins finding 038: the pending
// migration script hand-copies three DDL blocks from the runtime schema
// (account_classifications, card_total_shares with its indexes, and the
// sharing_audit rebuild). Any drift between a copy and the runtime DDL
// would convert existing databases to a schema the runtime does not
// expect, so each block must stay identical after normalization.
func TestPendingMigrationDDLMatchesRuntimeDDL(t *testing.T) {
	script, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "..", "deploy", "pending-migration.sh"))
	if err != nil {
		t.Fatalf("read pending migration script: %v", err)
	}
	text := string(script)
	extractVar := func(name string) string {
		t.Helper()
		match := regexp.MustCompile(`(?s)` + regexp.QuoteMeta(name) + `="(.*?)"\n`).FindStringSubmatch(text)
		if match == nil {
			t.Fatalf("pending migration script has no %s variable", name)
		}
		return match[1]
	}
	normalize := func(ddl string) string {
		ddl = strings.ReplaceAll(ddl, "IF NOT EXISTS", "")
		ddl = strings.ReplaceAll(ddl, "sharing_audit_new", "sharing_audit")
		return strings.Join(strings.Fields(ddl), " ")
	}
	statements := func(block string) []string {
		var out []string
		for _, part := range strings.Split(block, ";") {
			if normalized := normalize(part); normalized != "" {
				out = append(out, normalized)
			}
		}
		return out
	}
	compare := func(name, scriptBlock string, runtime []string) {
		t.Helper()
		want := statements(strings.Join(runtime, ";"))
		got := statements(scriptBlock)
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("%s pending-migration DDL drifted from runtime DDL:\n script: %q\nruntime: %q", name, got, want)
		}
	}

	compare("account_classifications", extractVar("classifications_ddl"), []string{accountClassificationsDDL})
	compare("card_total_shares", extractVar("card_total_shares_ddl")+";"+extractVar("card_total_shares_index_ddl"), cardTotalShareSchemaStatements())
	audit := extractVar("audit_rebuild_sql")
	auditTable := regexp.MustCompile(`(?s)CREATE TABLE sharing_audit_new \(.*?\)\s*;`).FindString(audit)
	auditIndex := regexp.MustCompile(`CREATE INDEX sharing_audit_owner [^;]*;`).FindString(audit)
	if auditTable == "" || auditIndex == "" {
		t.Fatalf("audit rebuild block not found in pending migration script")
	}
	compare("sharing_audit", auditTable+auditIndex, sharingAuditSchemaStatements())
}
