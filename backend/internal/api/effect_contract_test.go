package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	"github.com/danielgtaylor/huma/v2"
	"github.com/go-chi/chi/v5"

	"github.com/simhozebs/net-worth-estimator/backend/internal/authorization"
	"github.com/simhozebs/net-worth-estimator/backend/internal/receipts"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

var pathParamPattern = regexp.MustCompile(`\{[^}]*\}`)

// TestRegisteredNonSocialOperationsMatchIdentityActionMapping is the
// 069 contract test: every operation registered on the Huma API built
// here must carry (explicitly or by method default) the same effect
// classification the identity boundary derives from method and path,
// so a computing POST or a writing GET cannot drift between the two
// registries. The known deviations are asserted by operation ID.
//
// Social exclusion: buildAPI below gets an empty Config, so no Social
// registrars run and the groups, sharing, and inbox operations are
// never enumerated here. Those registrars cannot be imported from
// this in-package test: the groups, sharing, and inbox packages
// import this api package (for SocialProblem and
// OperationReadOnlyDetailKey), so importing them here would cycle.
// Their safety does not rest on this enumeration: social writes are
// non-safe methods carrying no effect metadata, so both registries
// take the method default (write) — registration through
// EffectForOperation and identity through EffectForRequest — and the
// read-only middleware enforces the kill switch for every write,
// rendering each social operation's registered read-only detail. The
// one social compute (the sharing-policy preview) declares its
// compute effect at registration and mirrors it in EffectForRequest.
// The representative social paths asserted after the enumeration pin
// both defaults without enumerating the registrars.
func TestRegisteredNonSocialOperationsMatchIdentityActionMapping(t *testing.T) {
	st := openAPIStore(t)
	router := chi.NewRouter()
	// Empty Config means nil Social: see the exclusion note above.
	api := buildAPI(router, st, Config{}, receipts.NewService(st, nil, t.Name()))

	byID := map[string]authorization.Effect{}
	count := 0
	for path, item := range api.OpenAPI().Paths {
		operations := []struct {
			method string
			op     *huma.Operation
		}{
			{http.MethodGet, item.Get},
			{http.MethodPut, item.Put},
			{http.MethodPost, item.Post},
			{http.MethodDelete, item.Delete},
			{http.MethodOptions, item.Options},
			{http.MethodHead, item.Head},
			{http.MethodPatch, item.Patch},
			{http.MethodTrace, item.Trace},
		}
		concretePath := pathParamPattern.ReplaceAllString(path, "x")
		for _, entry := range operations {
			if entry.op == nil {
				continue
			}
			count++
			registered := operationEffect(entry.op)
			mapped := authorization.EffectForRequest(entry.method, concretePath)
			if registered != mapped {
				t.Errorf("operation %s (%s %s): registered effect %q, identity mapping %q",
					entry.op.OperationID, entry.method, path, registered, mapped)
			}
			byID[entry.op.OperationID] = registered
		}
	}
	if count == 0 {
		t.Fatal("no registered operations enumerated")
	}

	// Social registrars are excluded from the enumeration above (see
	// the exclusion note on this test), so assert what can be asserted
	// in-package: representative real social paths classify identically
	// on both registries. The identity side is EffectForRequest; the
	// registration side is operationEffect on a social-style operation
	// (no effect metadata), which resolves through
	// EffectForOperation's method default exactly as the groups,
	// sharing, and inbox registrars register theirs — except the
	// sharing-policy preview, which declares compute at registration.
	// Every non-safe social write is write on both sides and every
	// social GET is read on both sides.
	for _, social := range []struct {
		method   string
		path     string
		metadata map[string]any
		want     authorization.Effect
	}{
		{http.MethodPost, "/v1/groups", nil, authorization.EffectWrite},
		{http.MethodPatch, "/v1/groups/x", nil, authorization.EffectWrite},
		{http.MethodDelete, "/v1/groups/x", nil, authorization.EffectWrite},
		{http.MethodPost, "/v1/invites/accept", nil, authorization.EffectWrite},
		{http.MethodPost, "/v1/shared/grants", nil, authorization.EffectWrite},
		{http.MethodDelete, "/v1/shared/grants", nil, authorization.EffectWrite},
		{http.MethodPut, "/v1/shared/policies/x", nil, authorization.EffectWrite},
		{http.MethodPost, "/v1/shared/copies", nil, authorization.EffectWrite},
		{http.MethodPost, "/v1/inbox/shares/accept", nil, authorization.EffectWrite},
		{http.MethodPost, "/v1/shared/policies/x/preview", map[string]any{authorization.OperationEffectKey: authorization.EffectCompute}, authorization.EffectCompute},
		{http.MethodGet, "/v1/groups", nil, authorization.EffectRead},
		{http.MethodGet, "/v1/inbox", nil, authorization.EffectRead},
	} {
		registered := operationEffect(&huma.Operation{
			Method:   social.method,
			Metadata: social.metadata,
		})
		mapped := authorization.EffectForRequest(social.method, social.path)
		if registered != social.want || mapped != social.want {
			t.Errorf("social %s %s: registered effect %q, identity mapping %q, want %q",
				social.method, social.path, registered, mapped, social.want)
		}
	}

	for id, want := range map[string]authorization.Effect{
		"preview-safe-spending-summary": authorization.EffectCompute,
		"project-deterministic":         authorization.EffectCompute,
		"project-stochastic":            authorization.EffectCompute,
		"resolve-current-position":      authorization.EffectCompute,
		"build-flow-graph":              authorization.EffectCompute,
		"get-gmail-auth-url":            authorization.EffectWrite,
		"get-financial-model":           authorization.EffectRead,
		"create-account":                authorization.EffectWrite,
		"import-model":                  authorization.EffectWrite,
	} {
		if got := byID[id]; got != want {
			t.Errorf("operation %s effect = %q, want %q", id, got, want)
		}
	}
}

// TestWritePermissionMiddlewareUsesClassification pins the 069
// behavior at the router: a write-classified GET (Gmail auth-url)
// requires write permission, while compute operations (the
// safe-spending preview) pass for a read-only-permission user even
// under the read-only kill switch.
func TestWritePermissionMiddlewareUsesClassification(t *testing.T) {
	st := openAPIStore(t)
	if _, err := st.CreateAccount(types.Account{ID: "checking", Name: "Checking", Kind: types.AccountKindCash, Enabled: true}); err != nil {
		t.Fatal(err)
	}
	noWrite := func(context.Context) bool { return false }

	authURL := New(st, Config{CanWrite: noWrite})
	response := httptest.NewRecorder()
	authURL.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/v1/integrations/gmail/auth-url", nil))
	if response.Code != http.StatusForbidden {
		t.Fatalf("gmail auth-url without write permission = %d, want 403, body %s", response.Code, response.Body.String())
	}
	if !strings.Contains(response.Body.String(), "Write permission is required") {
		t.Fatalf("gmail auth-url body = %s, want write-permission problem", response.Body.String())
	}

	readOnly := New(st, Config{ReadOnly: true, CanWrite: noWrite})
	response = httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPost, "/v1/safe-spending-summary/preview", strings.NewReader(`{"purchase":{"name":"Draft","fundingAccountId":"checking","cost":10,"earliestDate":"2026-01-01","enabled":true}}`))
	request.Header.Set("Content-Type", "application/json")
	readOnly.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("safe-spending preview under read-only = %d, want 200, body %s", response.Code, response.Body.String())
	}

	// A model write under the kill switch stays 403.
	response = httptest.NewRecorder()
	request = httptest.NewRequest(http.MethodPost, "/v1/accounts", strings.NewReader(`{"name":"Probe","kind":"cash","enabled":true}`))
	request.Header.Set("Content-Type", "application/json")
	readOnly.ServeHTTP(response, request)
	if response.Code != http.StatusForbidden {
		t.Fatalf("account write under read-only = %d, want 403, body %s", response.Code, response.Body.String())
	}
}
