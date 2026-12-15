package sqlite

import (
	"bytes"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/simhozebs/net-worth-estimator/backend/internal/store"
)

func TestOpenDatabaseMissingNeverCreates(t *testing.T) {
	for _, name := range []string{"missing.db", "missing/parent/app.db"} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			path := filepath.Join(root, name)
			if d, err := OpenDatabase(path); !errors.Is(err, ErrSetupRequired) {
				if d != nil {
					d.Close()
				}
				t.Fatalf("open missing = %v", err)
			}
			entries, err := os.ReadDir(root)
			if err != nil || len(entries) != 0 {
				t.Fatalf("open created files: %v, %v", entries, err)
			}
		})
	}
}

func TestDatabaseRejectedSourcesStayUnchanged(t *testing.T) {
	for _, tc := range []struct {
		name, ddl string
		want      error
	}{
		{"empty", "", ErrSetupRequired},
		{"marker-accounts-only", `CREATE TABLE schema_migrations(name TEXT PRIMARY KEY); INSERT INTO schema_migrations VALUES ('shared-accounts-v1')`, ErrSetupRequired},
		{"missing-identity", `DROP TABLE sessions`, ErrSetupRequired},
		{"missing-groups", `DROP TABLE group_members`, ErrSetupRequired},
		{"missing-sharing", `DROP TABLE sharing_grants`, ErrSetupRequired},
		{"missing-sharing-policies", `DROP TABLE sharing_policies`, ErrSetupRequired},
		{"missing-card-total-shares", `DROP TABLE card_total_shares`, ErrSetupRequired},
		{"missing-card-total-marker", `DELETE FROM schema_migrations WHERE name = 'card-total-shares-v1'`, ErrSetupRequired},
		{"missing-sharing-visibility", `DROP TABLE sharing_visibility`, ErrSetupRequired},
		{"missing-sharing-audit", `DROP TABLE sharing_audit`, ErrSetupRequired},
		{"missing-sharing-requests", `DROP TABLE sharing_requests`, ErrSetupRequired},
		{"missing-sharing-index", `DROP INDEX sharing_grants_grantee`, ErrSetupRequired},
		{"missing-category-table", `DROP TABLE transaction_categories`, ErrSetupRequired},
		{"missing-category-feedback", `DROP TABLE category_feedback`, ErrSetupRequired},
		{"missing-category-index", `DROP INDEX category_evaluations_retry`, ErrSetupRequired},
		{"missing-category-trigger", `DROP TRIGGER category_evaluations_facts_insert`, ErrSetupRequired},
		{"missing-gmail", `DROP TABLE gmail_credentials`, ErrSetupRequired},
		{"missing-gmail-column", `ALTER TABLE gmail_credentials DROP COLUMN lookback_days`, ErrSetupRequired},
		{"missing-email-receipts", `DROP TABLE email_receipts`, ErrSetupRequired},
		{"missing-email-receipt-column", `ALTER TABLE email_receipts DROP COLUMN correction_json`, ErrSetupRequired},
		{"missing-analysis-dirty", `DROP TABLE analysis_fact_dirty`, ErrSetupRequired},
		{"missing-analysis-streams", `DROP TABLE analysis_payment_streams`, ErrSetupRequired},
		{"stale-analysis-trigger", `DROP TRIGGER analysis_facts_insert; CREATE TRIGGER analysis_facts_insert AFTER INSERT ON transaction_source_facts BEGIN SELECT 1; END`, ErrSetupRequired},
		{"missing-financial", `DROP TABLE account_links`, ErrSetupRequired},
		{"missing-suppressed-sync-keys", `DROP TABLE suppressed_sync_keys`, ErrSetupRequired},
		{"missing-checkpoint-available-balances", `DROP TABLE checkpoint_available_balances`, ErrSetupRequired},
		{"missing-purchases", `DROP TABLE planned_purchases`, ErrSetupRequired},
		{"missing-column", `ALTER TABLE sessions DROP COLUMN data`, ErrSetupRequired},
		{"missing-transaction-sim", `DROP TABLE transaction_sim`, ErrSetupRequired},
		{"missing-transaction-claims", `DROP TABLE transaction_claims`, ErrSetupRequired},
		{"missing-destination-field", `ALTER TABLE transactions DROP COLUMN destination_account_ids`, ErrSetupRequired},
		{"missing-void-field", `DROP TRIGGER analysis_transaction_lifecycle; ALTER TABLE transactions DROP COLUMN void`, ErrSetupRequired},
		{"missing-index", `DROP INDEX identity_grant_subject`, ErrSetupRequired},
		{"missing-blob-index", `DROP INDEX blob_cleanup`, ErrSetupRequired},
		{"missing-receipt-index", `DROP INDEX receipt_blob_key`, ErrSetupRequired},
		{"missing-blob-trigger", `DROP TRIGGER receipt_blob_delete`, ErrSetupRequired},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "source.db")
			if tc.name != "empty" && tc.name != "marker-accounts-only" {
				d, err := SetupDatabase(path)
				if err != nil {
					t.Fatal(err)
				}
				if _, err := d.SQL().Exec(tc.ddl); err != nil {
					t.Fatal(err)
				}
				if err := d.Close(); err != nil {
					t.Fatal(err)
				}
			} else {
				if err := os.WriteFile(path, nil, 0600); err != nil {
					t.Fatal(err)
				}
				if tc.ddl != "" {
					db, err := sql.Open("sqlite", path)
					if err != nil {
						t.Fatal(err)
					}
					if _, err := db.Exec(tc.ddl); err != nil {
						t.Fatal(err)
					}
					if err := db.Close(); err != nil {
						t.Fatal(err)
					}
				}
			}
			if err := os.Chmod(path, 0640); err != nil {
				t.Fatal(err)
			}
			before, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			for _, open := range []struct {
				name string
				call func(string, ...DatabaseOption) (*Database, error)
			}{{"runtime", OpenDatabase}, {"setup", SetupDatabase}} {
				if tc.name == "empty" && open.name == "setup" {
					continue
				}
				if d, err := open.call(path); !errors.Is(err, tc.want) {
					if d != nil {
						d.Close()
					}
					t.Fatalf("%s = %v, want %v", open.name, err, tc.want)
				}
				after, err := os.ReadFile(path)
				if err != nil || !bytes.Equal(before, after) {
					t.Fatalf("%s changed source: %v", open.name, err)
				}
				assertFileMode(t, path, 0640)
				for _, suffix := range []string{"-wal", "-shm"} {
					if _, err := os.Lstat(path + suffix); !os.IsNotExist(err) {
						t.Fatalf("rejected %s created %s: %v", open.name, suffix, err)
					}
				}
			}
		})
	}
}

func TestSetupDatabaseAndRepeatedOpenPreserveSchemaAndData(t *testing.T) {
	path := filepath.Join(t.TempDir(), "new", "app.db")
	d, err := SetupDatabase(path)
	if err != nil {
		t.Fatal(err)
	}
	privateTestPlan(t, d, "a")
	if _, err := d.SQL().Exec(`INSERT INTO sessions VALUES ('session', X'0102', 123)`); err != nil {
		t.Fatal(err)
	}
	schema := databaseSchemaSnapshot(t, d)
	if err := d.Close(); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := os.Chmod(path, 0664); err != nil {
			t.Fatal(err)
		}
		d, err = OpenDatabase(path)
		if err != nil {
			t.Fatal(err)
		}
		assertFileMode(t, path, 0664)
		if got := databaseSchemaSnapshot(t, d); !reflect.DeepEqual(got, schema) {
			t.Fatal("runtime changed schema")
		}
		var token string
		if err := d.SQL().QueryRow(`SELECT token FROM sessions`).Scan(&token); err != nil || token != "session" {
			t.Fatalf("session = %q, %v", token, err)
		}
		if exists, err := d.HasUser("a"); err != nil || !exists {
			t.Fatalf("user = %v, %v", exists, err)
		}
		if err := d.Close(); err != nil {
			t.Fatal(err)
		}
	}
	d, err = SetupDatabase(path)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	assertFileMode(t, path, 0600)
	if got := databaseSchemaSnapshot(t, d); !reflect.DeepEqual(got, schema) {
		t.Fatal("idempotent setup changed schema")
	}
}

func databaseSchemaSnapshot(t *testing.T, d *Database) []string {
	t.Helper()
	rows, err := d.SQL().Query(`SELECT type || ':' || name || ':' || COALESCE(sql, '') FROM sqlite_master ORDER BY type, name`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var result []string
	for rows.Next() {
		var row string
		if err := rows.Scan(&row); err != nil {
			t.Fatal(err)
		}
		result = append(result, row)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return result
}

func TestSetupDatabaseAcceptsEmptyFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "app.db")
	if err := os.WriteFile(path, nil, 0644); err != nil {
		t.Fatal(err)
	}
	d, err := SetupDatabase(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := checkExistingSchema(d.SQL()); err != nil {
		t.Fatal(err)
	}
	var count int
	if err := d.SQL().QueryRow(`SELECT COUNT(*) FROM users`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("setup provisioned users: %d, %v", count, err)
	}
	if err := d.Close(); err != nil {
		t.Fatal(err)
	}
	d, err = OpenDatabase(path)
	if err != nil {
		t.Fatal(err)
	}
	d.Close()
}

func TestSetupDatabaseFreshSchemaContainsOnlyCurrentTables(t *testing.T) {
	d, err := SetupDatabase(filepath.Join(t.TempDir(), "app.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	rows, err := d.SQL().Query(`SELECT name FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite_%' ORDER BY name`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var tables []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatal(err)
		}
		tables = append(tables, name)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(tables, expectedSchemaTables()) {
		t.Fatalf("fresh tables differ:\ngot  %v\nwant %v", tables, expectedSchemaTables())
	}
	for _, name := range []string{
		"friendships", "splits", "split_allocations", "split_settlements", "split_settlement_requests",
		"sharing_visibility_group",
	} {
		var count int
		if err := d.SQL().QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE name = ?`, name).Scan(&count); err != nil {
			t.Fatal(err)
		}
		if count != 0 {
			t.Fatalf("fresh schema provisioned retired object %s", name)
		}
	}
}

func TestOrdinarySchemaReadsDoNotChangeSQLiteMaster(t *testing.T) {
	d, err := SetupDatabase(filepath.Join(t.TempDir(), "app.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	s := privateTestPlan(t, d, "owner")
	before := databaseSchemaSnapshot(t, d)
	if _, err := s.LoadTransactionCategories([]string{"missing"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ListTransactionCategoryCandidates(1); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ListCategoryFeedback("", 100); err != nil {
		t.Fatal(err)
	}
	if _, err := s.GetGmailCredential(); err != nil {
		t.Fatal(err)
	}
	if scanned, err := s.IsGmailMessageScanned("missing"); err != nil || scanned {
		t.Fatalf("scanned=%v err=%v", scanned, err)
	}
	if _, err := s.ListEmailReceipts(store.EmailReceiptFilter{}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AnalysisInputRevision(); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ListAnalysisDirtyFacts(0); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ListAnalysisPaymentStreams(); err != nil {
		t.Fatal(err)
	}
	if _, err := s.GetAnalysisPaymentStream("missing"); !store.IsNotFound(err) {
		t.Fatalf("missing analysis stream = %v", err)
	}
	if after := databaseSchemaSnapshot(t, d); !reflect.DeepEqual(after, before) {
		t.Fatal("ordinary read changed sqlite_master")
	}
}

func TestSetupDatabaseAllowsRetiredTablesWithoutChangingThem(t *testing.T) {
	path := filepath.Join(t.TempDir(), "app.db")
	d, err := SetupDatabase(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"friendships", "splits", "split_allocations", "split_settlements", "split_settlement_requests"} {
		if _, err := d.SQL().Exec(`CREATE TABLE ` + name + `(user_id TEXT, retired TEXT)`); err != nil {
			t.Fatal(err)
		}
		if _, err := d.SQL().Exec(`INSERT INTO ` + name + `(user_id, retired) VALUES ('existing', 'kept')`); err != nil {
			t.Fatal(err)
		}
	}
	if err := d.Close(); err != nil {
		t.Fatal(err)
	}
	d, err = SetupDatabase(path)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	for _, name := range []string{"friendships", "splits", "split_allocations", "split_settlements", "split_settlement_requests"} {
		var value string
		if err := d.SQL().QueryRow(`SELECT retired FROM ` + name + ` WHERE user_id = 'existing'`).Scan(&value); err != nil || value != "kept" {
			t.Fatalf("retired %s data changed: %q %v", name, value, err)
		}
	}
}
