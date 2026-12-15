// Package socialtest is the shared test scaffold for the social handler
// suites (groups, inbox, sharing). It mounts handlers through the
// production API registrar (api.New with Social), so tests exercise the
// same CORS, read-only, and write-permission middleware production
// depends on. Test-only: production builds exclude this package (see
// .dockerignore and the release reuse paths, like integrationfixtures
// and storetest).
package socialtest

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/simhozebs/net-worth-estimator/backend/internal/api"
	"github.com/simhozebs/net-worth-estimator/backend/internal/api/apitest"
	"github.com/simhozebs/net-worth-estimator/backend/internal/identity"
	authcontract "github.com/simhozebs/net-worth-estimator/backend/internal/identity/contracts"
	"github.com/simhozebs/net-worth-estimator/backend/internal/store"
	"github.com/simhozebs/net-worth-estimator/backend/internal/store/adapters/sqlite"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

// Issuer is the test identity issuer every social suite shares.
const Issuer = "https://issuer.test"

// Setup opens a fresh application database and mounts the registrar
// built by ctor for it through the production router.
func Setup(t *testing.T, name string, readOnly bool, ctor func(*sqlite.Database) api.SocialRegistrar) (http.Handler, *sqlite.Database) {
	t.Helper()
	db, err := sqlite.SetupDatabase(filepath.Join(t.TempDir(), name))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return Mount(t, db, readOnly, ctor(db)), db
}

// Mount serves registrar on the production-shaped router over an
// existing application database, for suites that need a second
// read-only (or otherwise reconfigured) mount of the same database.
func Mount(t *testing.T, db *sqlite.Database, readOnly bool, registrar api.SocialRegistrar) http.Handler {
	t.Helper()
	return api.New(apitest.OpenStore(t), api.Config{
		ReadOnly: readOnly,
		Social:   []api.SocialRegistrar{registrar},
	})
}

// Do sends one request with a principal for subject (when non-empty)
// through the mounted handler. The optional headers map is applied
// verbatim (a nil map is ignored).
func Do(t *testing.T, h http.Handler, method, target, subject, body string, headers ...map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequest(method, target, strings.NewReader(body))
	if body != "" {
		r.Header.Set("Content-Type", "application/json")
	}
	for _, extra := range headers {
		for key, value := range extra {
			r.Header.Set(key, value)
		}
	}
	if subject != "" {
		r = r.WithContext(identity.PrincipalContext(r.Context(), authcontract.Principal{Subject: subject, Name: subject}))
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

// MustUser ensures one group user plus its scoped financial store with
// a checking account, returning the user ID and scoped store. Safe to
// call again for the same subject: the checking account creation is
// idempotent.
func MustUser(t *testing.T, db *sqlite.Database, subject string) (string, store.Store) {
	t.Helper()
	user, err := db.EnsureGroupUser(Issuer, subject)
	if err != nil {
		t.Fatal(err)
	}
	scoped, err := db.EnsureUser(user, Issuer, subject)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := scoped.CreateAccount(types.Account{ID: "checking", Name: "Checking", Enabled: true}); err != nil && !store.IsIDConflict(err) {
		t.Fatal(err)
	}
	return user, scoped
}

// MustTransaction creates one settled owner transaction funded from the
// checking account MustUser provisions.
func MustTransaction(t *testing.T, scoped store.Store, id string) {
	t.Helper()
	source := "checking"
	if _, err := scoped.CreateTransaction(types.Transaction{
		ID: id, Name: "Transaction " + id, SourceAccountID: &source,
		Amount:          types.TransactionAmountResolution{Resolver: "expression", Config: map[string]any{"expression": "10"}, Inputs: map[string]types.AmountInputBinding{}},
		PostedTime:      1782950400,
		TransactionTime: 1782950400,
		Enabled:         true,
	}); err != nil {
		t.Fatal(err)
	}
}
