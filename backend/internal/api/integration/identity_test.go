package integration

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/simhozebs/net-worth-estimator/backend/internal/store/adapters/sqlite"
)

func openIdentityAPIStore(t *testing.T) *sqlite.SQLiteStore {
	t.Helper()
	database, err := sqlite.SetupDatabase(filepath.Join(t.TempDir(), "model.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close() })
	const issuer, subject = "https://identity.test", "api-identity-test-user"
	scoped, err := database.EnsureUser(subject, issuer, subject)
	if err != nil {
		t.Fatal(err)
	}
	return scoped
}

func TestCapabilitiesDriveReadOnlyStatusWithoutIdentityFallback(t *testing.T) {
	db := openIdentityAPIStore(t)
	for _, canWrite := range []bool{false, true} {
		h := New(db, Config{CanWrite: func(context.Context) bool { return canWrite }})
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/v1/status", nil))
		var status struct {
			ReadOnly bool `json:"readOnly"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &status); err != nil {
			t.Fatal(err)
		}
		if status.ReadOnly == canWrite {
			t.Fatalf("viewer status=%+v", status)
		}
		w = httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/v1/auth/session", nil))
		if w.Code != http.StatusNotFound {
			t.Fatalf("bare API must not provide an authentication bypass: %d %s", w.Code, w.Body.String())
		}
	}
}

func TestBareAPIStatusForFixtureHarness(t *testing.T) {
	db := openIdentityAPIStore(t)
	h := New(db, Config{})
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/v1/status", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("fixture status=%d", w.Code)
	}
}
