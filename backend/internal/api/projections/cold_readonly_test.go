package projections

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humachi"
	"github.com/go-chi/chi/v5"
	"github.com/simhozebs/net-worth-estimator/backend/internal/api/apitest"
	"github.com/simhozebs/net-worth-estimator/backend/internal/store"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

// TestDeterministicColdResponseEqualsWarm pins the 067 cold path: the
// first (building) response is served from the computed result the
// build assembled for storage, and the immediately following warm
// response assembled from storage is JSON-equal to it.
func TestDeterministicColdResponseEqualsWarm(t *testing.T) {
	st := apitest.OpenStore(t)
	saved := apitest.StochasticModel()
	saved.Evaluations = thresholdSettings()
	model, err := st.ImportModel(saved)
	if err != nil {
		t.Fatal(err)
	}
	h := &handler{store: st, resourceID: t.Name()}
	settings := types.ProjectionRuntimeSettings{FallbackProjectionStartDate: "2026-06-01", HorizonYears: 1}
	rng := &projectionRange{StartDate: "2026-01-01", EndDate: "2028-01-01"}
	call := func() any {
		t.Helper()
		output, err := h.projectDeterministic(context.Background(), &struct{ Body projectionRequestBody }{
			Body: projectionRequestBody{Settings: settings, Range: rng},
		})
		if err != nil {
			t.Fatalf("deterministic: %v", err)
		}
		if output.Body.Result == nil {
			t.Fatalf("deterministic returned no result: %+v", output.Body)
		}
		encoded, err := json.Marshal(output.Body.Result)
		if err != nil {
			t.Fatal(err)
		}
		var decoded any
		if err := json.Unmarshal(encoded, &decoded); err != nil {
			t.Fatal(err)
		}
		return decoded
	}
	_ = model
	cold := call()
	warm := call()
	if !reflect.DeepEqual(cold, warm) {
		coldJSON, _ := json.Marshal(cold)
		warmJSON, _ := json.Marshal(warm)
		t.Fatalf("cold and warm deterministic responses differ:\ncold: %s\nwarm: %s", coldJSON, warmJSON)
	}
}

// probeProjectionStore fails every projection-state access the way an
// empty or unwritable projection schema would, and records the calls.
type probeProjectionStore struct {
	handlerStore
	calls     []string
	linkCalls int
}

// ListTransferLinks is an allowed read under the kill switch, so the
// probe counts it separately instead of failing it: projection-state
// accesses recorded in calls must stay zero while this read happens.
func (s *probeProjectionStore) ListTransferLinks() ([]types.TransferLink, error) {
	s.linkCalls++
	return s.handlerStore.ListTransferLinks()
}

func (s *probeProjectionStore) fail(name string) error {
	s.calls = append(s.calls, name)
	return errors.New("projection schema unavailable")
}

func (s *probeProjectionStore) GetProjectionState() (types.ProjectionState, error) {
	return types.ProjectionState{}, s.fail("GetProjectionState")
}

func (s *probeProjectionStore) InitializeProjectionState(projectionStart, horizonEnd, scopeID, engineVersion string) (types.ProjectionState, error) {
	return types.ProjectionState{}, s.fail("InitializeProjectionState")
}

func (s *probeProjectionStore) ReadDeterministicProjection(stateID string, revision int64) (*store.ProjectionPayload, []store.ProjectionEvent, bool, error) {
	return nil, nil, false, s.fail("ReadDeterministicProjection")
}

func (s *probeProjectionStore) SaveDeterministicProjection(write store.DeterministicProjectionWrite) (bool, error) {
	return false, s.fail("SaveDeterministicProjection")
}

func (s *probeProjectionStore) ListEvaluationOutputs(stateID, kind string) ([]types.EvaluationOutput, error) {
	return nil, s.fail("ListEvaluationOutputs")
}

func (s *probeProjectionStore) SaveStochasticProjection(write store.StochasticProjectionWrite) (bool, error) {
	return false, s.fail("SaveStochasticProjection")
}

func (s *probeProjectionStore) ReadStochasticProjection(stateID, kind string, revision int64, evaluationsJSON string) (*store.StochasticProjectionRead, bool, error) {
	return nil, false, s.fail("ReadStochasticProjection")
}

// TestReadOnlyProjectionsComputeInline pins the 068 read-only path:
// with read-only on, deterministic and seeded stochastic requests
// compute inline from the stored model without touching projection
// state at all, so they succeed even when the projection schema is
// unavailable and leave it untouched.
func TestReadOnlyProjectionsComputeInline(t *testing.T) {
	resetSharedRunsForTest()
	t.Cleanup(resetSharedRunsForTest)
	base := apitest.OpenStore(t)
	if _, err := base.ImportModel(apitest.StochasticModel()); err != nil {
		t.Fatal(err)
	}
	probe := &probeProjectionStore{handlerStore: base}
	router := chi.NewRouter()
	api := humachi.New(router, huma.DefaultConfig("Test", "1.0.0"))
	Register(api, probe, t.Name(), true)

	settings := types.ProjectionRuntimeSettings{FallbackProjectionStartDate: "2026-06-01", HorizonYears: 1}
	detBody, err := json.Marshal(map[string]any{
		"settings": settings,
		"range":    map[string]any{"startDate": "2026-01-01", "endDate": "2028-01-01"},
	})
	if err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodPost, "/v1/projections/deterministic", bytes.NewReader(detBody))
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("read-only deterministic status = %d, body %s", response.Code, response.Body.String())
	}
	var det struct {
		Result *types.ProjectionResult `json:"result"`
		Error  string                  `json:"error"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &det); err != nil {
		t.Fatalf("decode deterministic: %v", err)
	}
	if det.Result == nil || det.Error != "" {
		t.Fatalf("read-only deterministic result missing: %+v", det)
	}

	seed := int64(42)
	stochBody, err := json.Marshal(map[string]any{
		"settings": settings,
		"config":   map[string]any{"runCount": 3, "seed": seed},
	})
	if err != nil {
		t.Fatal(err)
	}
	request = httptest.NewRequest(http.MethodPost, "/v1/projections/stochastic", bytes.NewReader(stochBody))
	request.Header.Set("Content-Type", "application/json")
	response = httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("read-only stochastic status = %d, body %s", response.Code, response.Body.String())
	}
	events := apitest.SSEEvents(t, response.Body.String())
	if len(events["result"]) != 1 {
		t.Fatalf("read-only stochastic result events = %d, body %s", len(events["result"]), response.Body.String())
	}
	if len(probe.calls) != 0 {
		t.Fatalf("read-only projections touched projection storage: %v", probe.calls)
	}
}

// transferLinkStubStore serves one stored model and one confirmed
// transfer pair to the projections handler, delegating every other
// operation (including projection state) to the wrapped store. The
// pair stands in for a stored confirmed link as ListTransferLinks
// returns it; the store-level tests pin how such a link is created.
type transferLinkStubStore struct {
	handlerStore
	model     *types.FinancialModel
	links     []types.TransferLink
	listCalls int
}

func (s *transferLinkStubStore) LoadModel() (*types.FinancialModel, error) {
	return s.model, nil
}

func (s *transferLinkStubStore) ListTransferLinks() ([]types.TransferLink, error) {
	s.listCalls++
	return s.links, nil
}

// transferNettingModel mirrors one loan payment observed as two
// single-sided legs settling the same projected day: a checking
// outflow plus a loan inflow of 500 each, funded by a checkpoint
// before the projection start so both legs realize in full.
func transferNettingModel() *types.FinancialModel {
	checking := "checking"
	amount := func(value string) types.TransactionAmountResolution {
		return types.TransactionAmountResolution{
			Resolver: "expression",
			Config:   map[string]any{"expression": value},
			Inputs:   map[string]types.AmountInputBinding{},
		}
	}
	legDay := time.Date(2026, time.June, 10, 12, 0, 0, 0, time.UTC).Unix()
	return &types.FinancialModel{
		Accounts: []types.Account{
			{ID: "checking", Name: "Checking", Kind: types.AccountKindCash, Enabled: true, Display: types.PassthroughDisplay("checking", "Checking")},
			{ID: "loan", Name: "Loan", Kind: types.AccountKindCash, Enabled: true, Display: types.PassthroughDisplay("loan", "Loan")},
		},
		Checkpoints: []types.Checkpoint{{
			AccountID: "checking", Balance: 1000,
			ObservedAt: time.Date(2026, time.May, 31, 12, 0, 0, 0, time.UTC).Unix(),
		}},
		Transactions: []types.Transaction{
			{
				ID: "pay", Name: "Card payment", SourceAccountID: &checking,
				Amount: amount("500"), PostedTime: legDay, TransactionTime: legDay,
				Enabled: true, Source: "banksync",
			},
			{
				ID: "receive", Name: "Payment received", Destinations: []string{"loan"},
				Amount: amount("500"), PostedTime: legDay, TransactionTime: legDay,
				Enabled: true, Source: "banksync",
			},
		},
		Evaluations: types.EmptyEvaluationTables(),
	}
}

// TestReadOnlyDeterministicNetsConfirmedTransferLinkLikeSavedPath
// pins the read-only netting fix: with a confirmed transfer link
// stored, the read-only inline deterministic response nets the
// linked legs exactly as the saved-path response does (one 500
// internal transfer, no external inflow or outflow), while the
// probe records zero projection-state accesses — the transfer-link
// list read is allowed and counted separately.
func TestReadOnlyDeterministicNetsConfirmedTransferLinkLikeSavedPath(t *testing.T) {
	base := apitest.OpenStore(t)
	stub := &transferLinkStubStore{
		handlerStore: base,
		model:        transferNettingModel(),
		links:        []types.TransferLink{{LegA: "pay", LegB: "receive"}},
	}
	settings := types.ProjectionRuntimeSettings{FallbackProjectionStartDate: "2026-06-01", HorizonYears: 1}
	rng := &projectionRange{StartDate: "2026-01-01", EndDate: "2028-01-01"}
	decode := func(result *types.ProjectionResult) any {
		t.Helper()
		encoded, err := json.Marshal(result)
		if err != nil {
			t.Fatal(err)
		}
		var decoded any
		if err := json.Unmarshal(encoded, &decoded); err != nil {
			t.Fatal(err)
		}
		return decoded
	}

	// Saved path (writable): builds and publishes through canonical
	// projection state, netting via the builder's link load.
	savedHandler := &handler{store: stub, resourceID: t.Name()}
	savedOutput, err := savedHandler.projectDeterministic(context.Background(), &struct{ Body projectionRequestBody }{
		Body: projectionRequestBody{Settings: settings, Range: rng},
	})
	if err != nil {
		t.Fatalf("saved deterministic: %v", err)
	}
	if savedOutput.Body.Result == nil || savedOutput.Body.Error != "" {
		t.Fatalf("saved deterministic result missing: %+v", savedOutput.Body)
	}
	saved := decode(savedOutput.Body.Result)

	// Read-only path: the probe fails and records every
	// projection-state access, so succeeding here proves the inline
	// compute never touched projection storage.
	probe := &probeProjectionStore{handlerStore: stub}
	router := chi.NewRouter()
	api := humachi.New(router, huma.DefaultConfig("Test", "1.0.0"))
	Register(api, probe, t.Name(), true)
	detBody, err := json.Marshal(map[string]any{
		"settings": settings,
		"range":    map[string]any{"startDate": "2026-01-01", "endDate": "2028-01-01"},
	})
	if err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodPost, "/v1/projections/deterministic", bytes.NewReader(detBody))
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("read-only deterministic status = %d, body %s", response.Code, response.Body.String())
	}
	var det struct {
		Result *types.ProjectionResult `json:"result"`
		Error  string                  `json:"error"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &det); err != nil {
		t.Fatalf("decode deterministic: %v", err)
	}
	if det.Result == nil || det.Error != "" {
		t.Fatalf("read-only deterministic result missing: %+v", det)
	}
	if len(probe.calls) != 0 {
		t.Fatalf("read-only deterministic touched projection storage: %v", probe.calls)
	}
	if probe.linkCalls == 0 {
		t.Fatal("read-only deterministic never read the stored transfer links")
	}
	totals := det.Result.Totals
	if totals.InternalTransferAmount != 500 || totals.ExternalInflowAmount != 0 || totals.ExternalOutflowAmount != 0 {
		t.Fatalf("read-only totals = %+v, want one netted 500 transfer and no external flow", totals)
	}
	if readonly := decode(det.Result); !reflect.DeepEqual(saved, readonly) {
		savedJSON, _ := json.Marshal(saved)
		readonlyJSON, _ := json.Marshal(readonly)
		t.Fatalf("read-only and saved deterministic responses differ:\nsaved: %s\nread-only: %s", savedJSON, readonlyJSON)
	}
}
