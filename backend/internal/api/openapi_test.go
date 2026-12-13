package api_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/danielgtaylor/huma/v2"

	"github.com/simhozebs/net-worth-estimator/backend/internal/api"
	"github.com/simhozebs/net-worth-estimator/backend/internal/api/apitest"
	"github.com/simhozebs/net-worth-estimator/backend/internal/groups"
	"github.com/simhozebs/net-worth-estimator/backend/internal/inbox"
	"github.com/simhozebs/net-worth-estimator/backend/internal/sharing"
	"github.com/simhozebs/net-worth-estimator/backend/internal/store/adapters/sqlite"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

// openAPIHandler builds the router under the full production
// registration, social handlers included, so the served spec is the
// generated-client contract. Social operations register from handlers
// over the application database; the spec never calls them.
func openAPIHandler(t *testing.T) http.Handler {
	t.Helper()
	st := apitest.OpenStore(t)
	// Registration alone builds the spec, so the social handlers carry
	// their own throwaway application database.
	full, err := sqlite.SetupDatabase(filepath.Join(t.TempDir(), "openapi-social.db"))
	if err != nil {
		t.Fatalf("setup social database: %v", err)
	}
	t.Cleanup(func() { _ = full.Close() })
	return api.New(st, api.Config{Social: []api.SocialRegistrar{
		groups.New(full, "https://issuer.test", groups.Config{}),
		sharing.New(full, "https://issuer.test", sharing.Config{}),
		inbox.New(full, "https://issuer.test", inbox.Config{}),
	}})
}

// validSpecKeys mirrors the production generator-safety check for the
// served spec: every component key matches the OpenAPI key pattern and
// every local schema reference resolves. The production check lives in
// package api, which this external test package cannot call.
func validSpecKeys(names []string, raw []byte) error {
	for _, key := range names {
		if !specKeyPattern.MatchString(key) {
			return fmt.Errorf("invalid schema key %q", key)
		}
	}
	var decoded any
	if err := json.Unmarshal(raw, &decoded); err != nil {
		return fmt.Errorf("round-trip spec: %w", err)
	}
	present := make(map[string]struct{}, len(names))
	for _, name := range names {
		present[name] = struct{}{}
	}
	var refs []string
	var walk func(node any)
	walk = func(node any) {
		switch value := node.(type) {
		case map[string]any:
			for field, child := range value {
				if field == "$ref" {
					if ref, ok := child.(string); ok {
						refs = append(refs, ref)
					}
					continue
				}
				walk(child)
			}
		case []any:
			for _, child := range value {
				walk(child)
			}
		}
	}
	walk(decoded)
	for _, ref := range refs {
		const prefix = "#/components/schemas/"
		if !strings.HasPrefix(ref, prefix) {
			continue
		}
		if _, ok := present[strings.TrimPrefix(ref, prefix)]; !ok {
			return fmt.Errorf("dangling schema reference %q", ref)
		}
	}
	return nil
}

var specKeyPattern = regexp.MustCompile(`^[a-zA-Z0-9.\-_]+$`)

func TestServedOpenAPIMatchesSnapshot(t *testing.T) {
	response := httptest.NewRecorder()
	openAPIHandler(t).ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/openapi.json", nil))
	if response.Code != http.StatusOK {
		t.Fatalf("OpenAPI status = %d", response.Code)
	}
	snapshot, err := os.ReadFile(filepath.Join(apitest.ProjectRoot(t), "frontend", "openapi.snapshot.json"))
	if err != nil {
		t.Fatal(err)
	}
	var served, expected any
	if err := json.Unmarshal(response.Body.Bytes(), &served); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(snapshot, &expected); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(served, expected) {
		t.Fatal("served OpenAPI differs from the checked-in client contract")
	}
}

func TestRawRoutesAppearInOpenAPI(t *testing.T) {
	recorder := httptest.NewRecorder()
	openAPIHandler(t).ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/openapi.json", nil))
	var document struct {
		Paths map[string]map[string]struct {
			OperationID string `json:"operationId"`
		} `json:"paths"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &document); err != nil {
		t.Fatal(err)
	}
	for path, methods := range map[string][]string{
		"/v1/auth/session": {"get"}, "/v1/auth/logout": {"post"},
		"/v1/auth/profile": {"get", "patch"}, "/v1/auth/change-password": {"post"},
		"/v1/auth/sessions": {"get", "delete"}, "/v1/projections/stochastic": {"post"},
		"/v1/groups": {"get", "post"}, "/v1/groups/{groupId}": {"get", "patch", "delete"},
		"/v1/groups/{groupId}/invites": {"get", "post"}, "/v1/invites/accept": {"post"},
		"/v1/groups/{groupId}/card-total-shares":           {"get", "post"},
		"/v1/groups/{groupId}/card-total-shares/{shareId}": {"delete"},
		"/v1/shared/card-totals":                           {"get"},
		"/v1/shared/grants":                                {"get", "post", "delete"},
		"/v1/shared/policies/{groupId}":                    {"get", "put"},
		"/v1/inbox":                                        {"get"}, "/v1/inbox/shares/accept": {"post"},
		"/v1/auth/device/start": {"post"}, "/v1/auth/device/poll": {"post"},
		"/v1/auth/device/refresh": {"post"}, "/v1/payment-terms": {"get", "post"},
	} {
		for _, method := range methods {
			if document.Paths[path][method].OperationID == "" {
				t.Errorf("missing operation for %s %s", method, path)
			}
		}
	}
	// Export without a running identity service or access to financial data.
	if target := os.Getenv("OPENAPI_SNAPSHOT"); target != "" {
		var pretty any
		if err := json.Unmarshal(recorder.Body.Bytes(), &pretty); err != nil {
			t.Fatal(err)
		}
		data, err := json.MarshalIndent(pretty, "", "\t")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(target, append(data, '\n'), 0644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestFinancialModelContract(t *testing.T) {
	response := httptest.NewRecorder()
	openAPIHandler(t).ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/openapi.json", nil))
	if response.Code != http.StatusOK {
		t.Fatalf("OpenAPI status = %d", response.Code)
	}
	type schemaContract struct {
		Properties map[string]struct {
			Ref string `json:"$ref"`
		} `json:"properties"`
	}
	var spec struct {
		Components struct {
			Schemas map[string]*schemaContract `json:"schemas"`
		} `json:"components"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &spec); err != nil {
		t.Fatal(err)
	}
	schemas := spec.Components.Schemas
	model := schemas["FinancialModel"]
	if model == nil {
		t.Fatal("financial model schema is missing")
	}
	for _, name := range []string{"sourcePath", "accounts", "checkpoints", "transactions", "schedules", "paymentTerms", "plannedPurchases", "evaluations"} {
		if _, ok := model.Properties[name]; !ok {
			t.Errorf("financial model field %q is missing", name)
		}
	}
	for _, name := range []string{"FinancialModelResponse", "ProjectionRequestBody", "StochasticRequest", "PositionRequestBody"} {
		schema := schemas[name]
		if schema == nil {
			t.Errorf("%s schema is missing", name)
			continue
		}
		field, ok := schema.Properties["model"]
		if !ok {
			t.Errorf("%s must expose its financial model as model", name)
			continue
		}
		if got := field.Ref; got != "#/components/schemas/FinancialModel" {
			t.Errorf("%s model schema = %q", name, got)
		}
	}
}

func TestStochasticStreamDocumentsHumaErrors(t *testing.T) {
	response := httptest.NewRecorder()
	openAPIHandler(t).ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/openapi.json", nil))
	var document struct {
		Paths map[string]*huma.PathItem `json:"paths"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &document); err != nil {
		t.Fatal(err)
	}
	operation := document.Paths["/v1/projections/stochastic"].Post
	if operation.OperationID != "project-stochastic" || operation.Responses["200"].Content["text/event-stream"] == nil || operation.Responses["default"].Content["application/problem+json"] == nil {
		t.Fatalf("stream is not a documented Huma operation: %+v", operation)
	}
}

func TestServedSpecKeysAreGeneratorSafe(t *testing.T) {
	router := openAPIHandler(t)
	request := httptest.NewRequest(http.MethodGet, "/openapi.json", nil)
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusOK {
		t.Fatalf("GET /openapi.json status = %d, want 200", recorder.Code)
	}
	var document struct {
		Components struct {
			Schemas map[string]json.RawMessage `json:"schemas"`
		} `json:"components"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &document); err != nil {
		t.Fatalf("decode served spec: %v", err)
	}
	names := make([]string, 0, len(document.Components.Schemas))
	for key := range document.Components.Schemas {
		names = append(names, key)
	}
	if len(names) == 0 {
		t.Fatal("served spec declares no component schemas")
	}
	if err := validSpecKeys(names, recorder.Body.Bytes()); err != nil {
		t.Fatal(err)
	}
}

// TestCategoryContractEnumMatchesCategoryKeys pins the category enums in the
// served contract to the server key sets: the categorize request and receipt
// item categories accept only assignable keys (receipt items also allow
// empty), while read rows expose every key (a group value is an inferred
// hint).
func TestCategoryContractEnumMatchesCategoryKeys(t *testing.T) {
	response := httptest.NewRecorder()
	openAPIHandler(t).ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/openapi.json", nil))
	if response.Code != http.StatusOK {
		t.Fatalf("OpenAPI status = %d", response.Code)
	}
	var spec struct {
		Components struct {
			Schemas map[string]struct {
				Properties map[string]struct {
					Enum []any `json:"enum"`
				} `json:"properties"`
			} `json:"schemas"`
		} `json:"components"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &spec); err != nil {
		t.Fatal(err)
	}
	cases := map[string][]string{
		"TransactionCategoryBody":       types.CategoryAssignableKeys,
		"TransactionCategoryOutputBody": types.AllCategoryKeys,
		"TransactionRow":                types.AllCategoryKeys,
		"ReceiptItem":                   append([]string{""}, types.CategoryAssignableKeys...),
	}
	for schema, want := range cases {
		entry, ok := spec.Components.Schemas[schema]
		if !ok {
			t.Fatalf("schema %s missing", schema)
		}
		prop, ok := entry.Properties["category"]
		if !ok {
			t.Fatalf("schema %s has no category property", schema)
		}
		gotSet := map[string]bool{}
		for _, value := range prop.Enum {
			if text, isString := value.(string); isString {
				gotSet[text] = true
			}
		}
		if len(gotSet) != len(want) {
			t.Fatalf("%s category enum has %d string values, want %d: %v", schema, len(gotSet), len(want), gotSet)
		}
		for _, key := range want {
			if !gotSet[key] {
				t.Fatalf("%s category enum missing %q", schema, key)
			}
		}
	}
}
