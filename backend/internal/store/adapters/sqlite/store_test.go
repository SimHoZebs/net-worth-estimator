package sqlite

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/simhozebs/net-worth-estimator/backend/internal/integrationfixtures"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

func TestRowWritesMarkModelPresent(t *testing.T) {
	scoped := openTestStore(t)
	exists, err := scoped.ModelExists()
	if err != nil || exists {
		t.Fatalf("fresh presence = %v, err %v", exists, err)
	}
	if _, err := scoped.CreateAccount(types.Account{ID: "checking", Name: "Checking"}); err != nil {
		t.Fatalf("create account: %v", err)
	}
	exists, err = scoped.ModelExists()
	if err != nil || !exists {
		t.Fatalf("presence after write = %v, err %v", exists, err)
	}
	if err := scoped.Clear(); err != nil {
		t.Fatalf("clear: %v", err)
	}
	exists, err = scoped.ModelExists()
	if err != nil || exists {
		t.Fatalf("presence after clear = %v, err %v", exists, err)
	}
	if _, err := scoped.CreateAccount(types.Account{ID: "checking", Name: "Checking"}); err != nil {
		t.Fatalf("recreate after clear: %v", err)
	}
}

func TestStoreRoundTripsPaymentTerms(t *testing.T) {
	scoped := openTestStore(t)
	percent := 0.02
	if _, err := scoped.CreateAccount(types.Account{ID: "prime_card", Name: "Prime Card", Enabled: true}); err != nil {
		t.Fatalf("create prime: %v", err)
	}
	if _, err := scoped.CreateAccount(types.Account{ID: "checking", Name: "Checking", Enabled: true}); err != nil {
		t.Fatalf("create checking: %v", err)
	}
	want := []types.PaymentTerms{
		{AccountID: "prime_card", MinimumFixed: 25, MinimumPercent: &percent, DueDay: 10},
		{AccountID: "checking", MinimumFixed: 0, DueDay: 1},
	}
	for _, terms := range want {
		if _, err := scoped.SavePaymentTerms(terms); err != nil {
			t.Fatalf("save terms: %v", err)
		}
	}
	loaded, err := scoped.LoadModel()
	if err != nil {
		t.Fatalf("load model: %v", err)
	}
	if !reflect.DeepEqual(loaded.PaymentTerms, want) {
		t.Fatalf("payment terms changed: got %+v, want %+v", loaded.PaymentTerms, want)
	}
}

func openTestStore(t *testing.T) *sqliteStore {
	t.Helper()
	return openSQLiteStore(t)
}

func seedAccount(t *testing.T, scoped *sqliteStore, id string) {
	t.Helper()
	if _, err := scoped.CreateAccount(types.Account{ID: id, Name: id, Enabled: true}); err != nil {
		t.Fatal(err)
	}
}

const (
	testUserID  = "sqlite-test-user"
	testIssuer  = "https://sqlite.test"
	testSubject = "sqlite-test-user"
)

// openSQLiteStore opens the embedded-SQLite backend directly with an explicit
// test identity. SQL-level and behavioral tests share these helpers.
func openSQLiteStore(t *testing.T) *sqliteStore {
	t.Helper()
	return openSQLiteStoreAt(t, filepath.Join(t.TempDir(), "store.db"))
}

func openSQLiteStoreAt(t *testing.T, path string) *sqliteStore {
	t.Helper()
	database, err := SetupDatabase(path)
	if err != nil {
		t.Fatalf("setup test store: %v", err)
	}
	scoped, err := database.EnsureUser(testUserID, testIssuer, testSubject)
	if err != nil {
		_ = database.Close()
		t.Fatalf("ensure test user: %v", err)
	}
	t.Cleanup(func() { _ = database.Close() })
	return scoped
}

func reopenSQLiteStoreAt(t *testing.T, path string) *sqliteStore {
	t.Helper()
	database, err := OpenDatabase(path)
	if err != nil {
		t.Fatalf("reopen test store: %v", err)
	}
	scoped, err := database.User(testUserID)
	if err != nil {
		_ = database.Close()
		t.Fatalf("load test user: %v", err)
	}
	t.Cleanup(func() { _ = database.Close() })
	return scoped
}

func projectRoot(t *testing.T) string {
	t.Helper()
	workingDirectory, err := os.Getwd()
	if err != nil {
		t.Fatalf("get working directory: %v", err)
	}
	return filepath.Clean(filepath.Join(workingDirectory, "..", "..", "..", "..", ".."))
}

func seedBaseline(t *testing.T, s *sqliteStore) {
	t.Helper()
	pack, err := integrationfixtures.Load(integrationfixtures.PackBaseline)
	if err != nil {
		t.Fatalf("load baseline pack: %v", err)
	}
	if err := integrationfixtures.Apply(s, pack); err != nil {
		t.Fatalf("seed baseline pack: %v", err)
	}
}
