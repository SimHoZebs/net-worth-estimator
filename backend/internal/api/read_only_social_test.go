package api_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/simhozebs/net-worth-estimator/backend/internal/api"
	"github.com/simhozebs/net-worth-estimator/backend/internal/api/apitest"
	"github.com/simhozebs/net-worth-estimator/backend/internal/groups"
	"github.com/simhozebs/net-worth-estimator/backend/internal/identity"
	authcontract "github.com/simhozebs/net-worth-estimator/backend/internal/identity/contracts"
	"github.com/simhozebs/net-worth-estimator/backend/internal/inbox"
	"github.com/simhozebs/net-worth-estimator/backend/internal/sharing"
	"github.com/simhozebs/net-worth-estimator/backend/internal/store/adapters/sqlite"
)

// The read-only middleware enforces the kill switch on every write
// operation, social writes included, rendering each social operation's
// registered legacy detail rather than the generic "server is
// read-only" middleware problem. The counts-only sharing preview
// persists nothing, registers as compute, and stays available in
// read-only mode. A user without write permission is rejected the same
// way, in the social shape.
func TestSocialReadOnlyThroughAPIRouter(t *testing.T) {
	const issuer = "https://issuer.test"
	database, err := sqlite.SetupDatabase(filepath.Join(t.TempDir(), "social-readonly.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close() })
	alice, err := database.EnsureGroupUser(issuer, "alice")
	if err != nil {
		t.Fatal(err)
	}
	group, err := database.CreateGroup(alice, "Cabin", "alice")
	if err != nil {
		t.Fatal(err)
	}
	handler := api.New(apitest.OpenStore(t), api.Config{
		ReadOnly: true,
		Social: []api.SocialRegistrar{
			groups.New(database, issuer),
			sharing.New(database, issuer),
			inbox.New(database, issuer),
		},
	})
	do := func(method, target, body string) *httptest.ResponseRecorder {
		t.Helper()
		request := httptest.NewRequest(method, target, strings.NewReader(body))
		request.Header.Set("Content-Type", "application/json")
		request = request.WithContext(identity.PrincipalContext(request.Context(), authcontract.Principal{Subject: "alice", Name: "alice"}))
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		return response
	}

	for _, route := range []struct {
		name, method, target, body, detail string
	}{
		{"create group", http.MethodPost, "/v1/groups", `{"name":"x"}`, "The server is read-only. Groups cannot be changed right now."},
		{"grant transaction", http.MethodPost, "/v1/shared/grants", `{"transactionId":"tx","audienceType":"user","audienceId":"user:x","requestId":"req"}`, "The server is read-only. Sharing cannot be changed right now."},
		{"accept inbox share", http.MethodPost, "/v1/inbox/shares/accept", `{}`, "The server is read-only. The inbox cannot be changed right now."},
	} {
		t.Run(route.name, func(t *testing.T) {
			response := do(route.method, route.target, route.body)
			if response.Code != http.StatusForbidden {
				t.Fatalf("status = %d, want 403, body %s", response.Code, response.Body.String())
			}
			var problem struct {
				Status int    `json:"status"`
				Title  string `json:"title"`
				Detail string `json:"detail"`
			}
			if err := json.Unmarshal(response.Body.Bytes(), &problem); err != nil {
				t.Fatalf("decode problem: %v, body %s", err, response.Body.String())
			}
			if problem.Status != http.StatusForbidden || problem.Title != "Forbidden" || problem.Detail != route.detail {
				t.Fatalf("problem = %+v, want legacy handler detail %q (not the generic middleware detail)", problem, route.detail)
			}
		})
	}

	// A social write by a user without write permission is rejected by
	// the same middleware, in the social problem shape.
	noWrite := api.New(apitest.OpenStore(t), api.Config{
		CanWrite: func(context.Context) bool { return false },
		Social:   []api.SocialRegistrar{groups.New(database, issuer)},
	})
	request := httptest.NewRequest(http.MethodPost, "/v1/groups", strings.NewReader(`{"name":"x"}`))
	request.Header.Set("Content-Type", "application/json")
	request = request.WithContext(identity.PrincipalContext(request.Context(), authcontract.Principal{Subject: "alice", Name: "alice"}))
	response := httptest.NewRecorder()
	noWrite.ServeHTTP(response, request)
	if response.Code != http.StatusForbidden {
		t.Fatalf("social write without permission = %d, want 403, body %s", response.Code, response.Body.String())
	}
	var denied struct {
		Status int    `json:"status"`
		Title  string `json:"title"`
		Detail string `json:"detail"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &denied); err != nil {
		t.Fatalf("decode permission problem: %v, body %s", err, response.Body.String())
	}
	if denied.Status != http.StatusForbidden || denied.Title != "Forbidden" || denied.Detail != "Write permission is required" {
		t.Fatalf("permission problem = %+v, want social-shaped write-permission problem", denied)
	}

	preview := do(http.MethodPost, "/v1/shared/policies/"+group.ID+"/preview", `{"accountIds":[]}`)
	if preview.Code != http.StatusOK {
		t.Fatalf("preview in read-only = %d, want 200, body %s", preview.Code, preview.Body.String())
	}
	var body struct {
		Preview json.RawMessage `json:"preview"`
	}
	if err := json.Unmarshal(preview.Body.Bytes(), &body); err != nil || len(body.Preview) == 0 {
		t.Fatalf("preview body = %s, want a preview payload", preview.Body.String())
	}
}
