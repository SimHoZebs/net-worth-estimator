// Package apitest supplies disposable data and wire fixtures for API tests.
// It does not import the API composition root or any HTTP feature package.
package apitest

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/simhozebs/net-worth-estimator/backend/internal/integrationfixtures"
	"github.com/simhozebs/net-worth-estimator/backend/internal/store"
	"github.com/simhozebs/net-worth-estimator/backend/internal/store/adapters/sqlite"
)

func OpenStore(t *testing.T) *sqlite.SQLiteStore {
	t.Helper()
	database, err := sqlite.SetupDatabase(filepath.Join(t.TempDir(), "api.db"))
	if err != nil {
		t.Fatalf("open API database: %v", err)
	}
	t.Cleanup(func() { _ = database.Close() })
	const issuer, subject = "https://apitest.test", "api-test-user"
	scoped, err := database.EnsureUser(subject, issuer, subject)
	if err != nil {
		t.Fatalf("ensure API test user: %v", err)
	}
	return scoped
}

// SeedBaseline seeds the store from the baseline integration pack.
func SeedBaseline(t *testing.T, s store.FinanceStore) {
	t.Helper()
	pack, err := integrationfixtures.Load(integrationfixtures.PackBaseline)
	if err != nil {
		t.Fatalf("load baseline pack: %v", err)
	}
	if err := integrationfixtures.Apply(s, pack); err != nil {
		t.Fatalf("seed baseline pack: %v", err)
	}
}

func ProjectRoot(t *testing.T) string {
	t.Helper()
	directory, err := os.Getwd()
	if err != nil {
		t.Fatalf("get working directory: %v", err)
	}
	for {
		if _, err := os.Stat(filepath.Join(directory, "backend", "go.mod")); err == nil {
			return directory
		}
		parent := filepath.Dir(directory)
		if parent == directory {
			t.Fatal("project root not found")
		}
		directory = parent
	}
}
