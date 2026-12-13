package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/simhozebs/net-worth-estimator/backend/internal/store/adapters/sqlite"
)

func TestFailedFinancialOnlyCopyIsAtomic(t *testing.T) {
	dir := t.TempDir()
	source, target := filepath.Join(dir, "source.db"), filepath.Join(dir, "target.db")
	seed(t, source)
	seed(t, target)
	if err := refresh(target, source, "other", "owner", true); err != nil {
		t.Fatal(err)
	}
	before := userRows(t, target, "owner")
	// A malformed snapshot passes shape checks but fails the destination's
	// deferred foreign-key constraint at commit, after every row copy.
	db, err := sqlite.OpenDatabase(source)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.SQL().Exec(`PRAGMA foreign_keys=OFF;
		INSERT INTO checkpoints(user_id, id, position, observed_at, model_account_id, balance)
		VALUES ('other', 1, 0, 1767311999, 'missing-account', 100)`)
	db.Close()
	if err != nil {
		t.Fatal(err)
	}
	sourceBefore, err := os.ReadFile(source)
	if err != nil {
		t.Fatal(err)
	}
	if err := refresh(target, source, "other", "owner", true); err == nil || !strings.Contains(err.Error(), "FOREIGN KEY") {
		t.Fatalf("expected foreign-key copy failure, got %v", err)
	}
	sourceAfter, err := os.ReadFile(source)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(sourceBefore, sourceAfter) {
		t.Fatal("source snapshot changed")
	}
	db, err = sqlite.OpenDatabase(target)
	if err != nil {
		t.Fatal(err)
	}
	hasDest, err := db.HasUser("owner")
	db.Close()
	if err != nil {
		t.Fatal(err)
	}
	if !hasDest {
		t.Fatal("destination user lost")
	}
	if after := userRows(t, target, "owner"); after != before {
		t.Fatal("failed copy changed destination financial rows")
	}
}

func userRows(t *testing.T, path, userID string) string {
	t.Helper()
	db, err := sqlite.OpenDatabase(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var result strings.Builder
	for _, table := range financialTables {
		rows, err := db.SQL().Query("SELECT * FROM "+quote(table)+" WHERE user_id=? ORDER BY rowid", userID)
		if err != nil {
			t.Fatal(err)
		}
		columns, err := rows.Columns()
		if err != nil {
			rows.Close()
			t.Fatal(err)
		}
		for rows.Next() {
			values := make([]any, len(columns))
			pointers := make([]any, len(columns))
			for i := range values {
				pointers[i] = &values[i]
			}
			if err := rows.Scan(pointers...); err != nil {
				rows.Close()
				t.Fatal(err)
			}
			fmt.Fprintln(&result, table, values)
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			t.Fatal(err)
		}
		rows.Close()
	}
	return result.String()
}

func seed(t *testing.T, path string) {
	t.Helper()
	db, err := sqlite.SetupDatabase(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, id := range []string{"owner", "other"} {
		if _, err := db.EnsureUser(id, "https://issuer.invalid", id); err != nil {
			t.Fatal(err)
		}
		if _, err := db.SQL().Exec("INSERT INTO accounts(user_id,id,position,name,kind,enabled) VALUES (?, 'checking', 0, ?, 'cash', 1)", id, id); err != nil {
			t.Fatal(err)
		}
		if _, err := db.SQL().Exec("UPDATE model_metadata SET document_present=1, source_path='private-source' WHERE user_id=?", id); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.SQL().Exec(`INSERT INTO sessions VALUES ('cookie', 'persistent-session', 999);
		INSERT INTO identity_grants VALUES ('grant', 'issuer', 'subject', 'sid', 999, 'sealed-credentials');
		INSERT INTO identity_logout_tokens VALUES ('issuer', 'replay-protection', 999);`); err != nil {
		t.Fatal(err)
	}
}

func query(t *testing.T, path, sql string, args ...any) string {
	t.Helper()
	db, err := sqlite.OpenDatabase(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var value string
	if err := db.SQL().QueryRow(sql, args...).Scan(&value); err != nil {
		t.Fatal(err)
	}
	return value
}

func TestRefreshRequiresSuppressionTable(t *testing.T) {
	dir := t.TempDir()
	source, target := filepath.Join(dir, "source.db"), filepath.Join(dir, "target.db")
	seed(t, source)
	seed(t, target)
	exec := func(path, sql string) {
		t.Helper()
		db, err := sqlite.OpenDatabase(path)
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		if _, err := db.SQL().Exec(sql); err != nil {
			t.Fatal(err)
		}
	}
	count := func(path, user string) string {
		t.Helper()
		db, err := sqlite.OpenDatabase(path)
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		var n string
		if err := db.SQL().QueryRow(`SELECT COUNT(*) FROM suppressed_sync_keys WHERE user_id=?`, user).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	// Suppressions travel with a refresh like sync keys do.
	exec(source, `INSERT INTO suppressed_sync_keys(provider, bridge_account_id, bank_transaction_id, suppressed_at, user_id) VALUES ('simplefin','bridge-prime','post9',1,'other')`)
	if err := refresh(target, source, "other", "owner", false); err != nil {
		t.Fatalf("refresh = %v", err)
	}
	if got := count(target, "owner"); got != "1" {
		t.Fatalf("suppressions carried = %s, want 1", got)
	}
	// A snapshot lacking the do-not-import list is no longer accepted:
	// migrate it to the current schema before refresh.
	exec(source, `DROP TABLE suppressed_sync_keys`)
	if err := refresh(target, source, "other", "owner", false); err == nil {
		t.Fatal("refresh from pre-table snapshot succeeded without the do-not-import list")
	}
}

func TestRefreshPreservesOtherUsersAndIdentity(t *testing.T) {
	dir := t.TempDir()
	source, target := filepath.Join(dir, "source.db"), filepath.Join(dir, "target.db")
	seed(t, source)
	seed(t, target)
	sourceDB, err := sqlite.OpenDatabase(source)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := sourceDB.SQL().Exec(`UPDATE sync_credentials SET access_url='https://user:pass@bridge.example/simplefin', bridge_host='bridge.example', updated_at='2026-01-01T00:00:00Z', cards_json='["prime_card"]' WHERE user_id='other'`); err != nil {
		t.Fatal(err)
	}
	sourceDB.Close()
	if err := refresh(target, source, "other", "owner", false); err != nil {
		t.Fatal(err)
	}
	if got := query(t, target, "SELECT access_url FROM sync_credentials WHERE user_id='owner'"); got != "" {
		t.Fatalf("refresh copied the Bridge secret: %q", got)
	}
	if got := query(t, target, `SELECT cards_json FROM sync_credentials WHERE user_id='owner'`); got != `["prime_card"]` {
		t.Fatalf("refresh dropped card selection: %q", got)
	}
	if got := query(t, target, "SELECT name FROM accounts WHERE user_id='owner'"); got != "other" {
		t.Fatal(got)
	}
	if got := query(t, target, "SELECT name FROM accounts WHERE user_id='other'"); got != "other" {
		t.Fatal(got)
	}
	if got := query(t, source, "SELECT name FROM accounts WHERE user_id='owner'"); got != "owner" {
		t.Fatal("source changed", got)
	}
	if got := query(t, target, "SELECT subject FROM users WHERE id='owner'"); got != "owner" {
		t.Fatal("ownership changed", got)
	}
	for _, check := range []struct{ sql, want string }{
		{"SELECT data FROM sessions", "persistent-session"},
		{"SELECT data FROM identity_grants", "sealed-credentials"},
		{"SELECT jti FROM identity_logout_tokens", "replay-protection"},
	} {
		if got := query(t, target, check.sql); got != check.want {
			t.Fatal(got)
		}
	}
}

func TestRefreshRevisionStrictlyIncreases(t *testing.T) {
	dir := t.TempDir()
	source, target := filepath.Join(dir, "source.db"), filepath.Join(dir, "target.db")
	seed(t, source)
	seed(t, target)
	revision := func() int {
		value := query(t, target, "SELECT revision FROM model_revisions WHERE user_id='owner'")
		var n int
		if _, err := fmt.Sscan(value, &n); err != nil {
			t.Fatalf("parse revision %q: %v", value, err)
		}
		return n
	}
	before := revision()
	if before <= 0 {
		t.Fatalf("seeded target revision = %d, want a positive counter", before)
	}
	if err := refresh(target, source, "other", "owner", false); err != nil {
		t.Fatal(err)
	}
	afterFirst := revision()
	if afterFirst <= before {
		t.Fatalf("refresh did not strictly increase the revision: %d -> %d", before, afterFirst)
	}
	// A second refresh of the same count-stable source must not reissue
	// any previously published revision value.
	if err := refresh(target, source, "other", "owner", false); err != nil {
		t.Fatal(err)
	}
	if afterSecond := revision(); afterSecond <= afterFirst {
		t.Fatalf("second refresh did not strictly increase the revision: %d -> %d", afterFirst, afterSecond)
	}
}

func TestFinancialOnlyPublicationStripsPrivateHistory(t *testing.T) {
	dir := t.TempDir()
	source, target := filepath.Join(dir, "source.db"), filepath.Join(dir, "target.db")
	seed(t, source)
	seed(t, target)
	db, err := sqlite.OpenDatabase(source)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.SQL().Exec(`INSERT INTO account_links(user_id, bridge_account_id, model_account_id) VALUES ('owner','secret-bridge-id','checking');
		UPDATE sync_state SET last_sync_at='2026-01-01' WHERE user_id='owner';
		UPDATE sync_credentials SET access_url='https://user:pass@bridge.example/simplefin', bridge_host='bridge.example', updated_at='2026-01-01T00:00:00Z', cards_json='["prime_card"]' WHERE user_id='owner';`)
	db.Close()
	if err != nil {
		t.Fatal(err)
	}
	seedCardTotalShare(t, source, target)
	if err := refresh(target, source, "owner", "owner", true); err != nil {
		t.Fatal(err)
	}
	if got := query(t, target, "SELECT name FROM accounts WHERE user_id='owner'"); got != "owner" {
		t.Fatal(got)
	}
	for _, table := range []string{"account_links", "account_classifications", "card_total_shares", "transaction_sync_keys", "provider_connections", "projection_states", "projection_results", "projection_events", "monte_carlo_statistics"} {
		if got := query(t, target, "SELECT COUNT(*) FROM "+table+" WHERE user_id='owner'"); got != "0" {
			t.Fatal(table, got)
		}
	}
	if got := query(t, target, "SELECT source_path FROM model_metadata WHERE user_id='owner'"); got != "sample" {
		t.Fatal(got)
	}
	if got := query(t, target, "SELECT last_sync_at FROM sync_state WHERE user_id='owner'"); got != "" {
		t.Fatal(got)
	}
	if got := query(t, target, "SELECT access_url FROM sync_credentials WHERE user_id='owner'"); got != "" {
		t.Fatalf("financial-only copied the Bridge secret: %q", got)
	}
	if got := query(t, target, "SELECT cards_json FROM sync_credentials WHERE user_id='owner'"); got != `["prime_card"]` {
		t.Fatalf("financial-only dropped card selection: %q", got)
	}
	if got := query(t, target, "SELECT data FROM identity_grants"); got != "sealed-credentials" {
		t.Fatal(got)
	}
}

// seedCardTotalShare plants one card-total grant in the source and the
// group it names in both databases (groups are application records the
// refresh never copies, so the target must already hold the group).
func seedCardTotalShare(t *testing.T, source, target string) {
	t.Helper()
	const groupID = "01900000-0000-7000-8000-0000000000d1"
	for _, path := range []string{source, target} {
		db, err := sqlite.OpenDatabase(path)
		if err != nil {
			t.Fatal(err)
		}
		_, err = db.SQL().Exec(`INSERT OR IGNORE INTO user_groups(id, name, created_by_user_id, created_at) VALUES (?, 'Club', 'owner', 1)`, groupID)
		if err != nil {
			db.Close()
			t.Fatal(err)
		}
		db.Close()
	}
	db, err := sqlite.OpenDatabase(source)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.SQL().Exec(`INSERT INTO card_total_shares(id, user_id, group_id, account_id, created_at, revoked_at) VALUES ('share-1', 'owner', ?, 'visa', 1, NULL)`, groupID); err != nil {
		t.Fatal(err)
	}
}

func TestRefreshCarriesCardTotalShares(t *testing.T) {
	dir := t.TempDir()
	source, target := filepath.Join(dir, "source.db"), filepath.Join(dir, "target.db")
	seed(t, source)
	seed(t, target)
	seedCardTotalShare(t, source, target)
	if err := refresh(target, source, "owner", "owner", false); err != nil {
		t.Fatal(err)
	}
	if got := query(t, target, "SELECT COUNT(*) FROM card_total_shares WHERE user_id='owner' AND account_id='visa' AND revoked_at IS NULL;"); got != "1" {
		t.Fatalf("full refresh card-total shares = %s, want 1", got)
	}
}

func TestRefreshFailsClosedAndRollsBack(t *testing.T) {
	dir := t.TempDir()
	source, target := filepath.Join(dir, "source.db"), filepath.Join(dir, "target.db")
	seed(t, source)
	seed(t, target)
	for _, args := range []struct {
		source, sourceUser, user string
		financialOnly            bool
	}{
		{target, "owner", "owner", false},
		{source, "missing", "owner", false},
		{source, "owner", "missing", false},
		{source, "owner", "", false},
	} {
		if err := refresh(target, args.source, args.sourceUser, args.user, args.financialOnly); err == nil {
			t.Fatal("unsafe operation accepted", args)
		}
	}
	db, err := sqlite.OpenDatabase(target)
	if err != nil {
		t.Fatal(err)
	}
	// A late insert failure must roll back the earlier deletes.
	_, err = db.SQL().Exec(`CREATE TRIGGER reject_copy BEFORE INSERT ON accounts WHEN NEW.user_id='owner' BEGIN SELECT RAISE(ABORT,'copy blocked'); END`)
	db.Close()
	if err != nil {
		t.Fatal(err)
	}
	if err := refresh(target, source, "other", "owner", false); err == nil {
		t.Fatal("expected insert failure")
	}
	if got := query(t, target, "SELECT name FROM accounts WHERE user_id='owner'"); got != "owner" {
		t.Fatal("transaction did not roll back", got)
	}
	db, err = sqlite.OpenDatabase(target)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.SQL().Exec(`CREATE TABLE future_financial_data(user_id TEXT, value TEXT)`)
	db.Close()
	if err != nil {
		t.Fatal(err)
	}
	if err := refresh(target, source, "other", "owner", false); err == nil || !strings.Contains(err.Error(), "unknown user-scoped table") {
		t.Fatal(err)
	}
}
