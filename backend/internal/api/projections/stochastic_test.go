package projections

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humachi"
	"github.com/go-chi/chi/v5"
	"github.com/simhozebs/net-worth-estimator/backend/internal/api/apitest"
	"github.com/simhozebs/net-worth-estimator/backend/internal/store"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

// volatileStochasticBody builds a request whose rule actually samples: the
// attach test needs a run slow enough to join in flight. A fixed-amount
// model short-circuits to one simulation and finishes before attach.
func volatileStochasticBody(t *testing.T, runCount int, seed *int64) []byte {
	t.Helper()
	model := apitest.StochasticModel()
	model.Schedules[0].Amount = types.TransactionAmountResolution{
		Resolver: "expression",
		Config:   map[string]any{"expression": "(base) * (1 + rate)"},
		Inputs: map[string]types.AmountInputBinding{
			"base": {Source: "literal", Value: 100.0},
			"rate": {Source: "provider", Provider: "occurrence-rate", Arguments: map[string]any{"annualRate": 0.07, "volatility": 0.5}},
		},
	}
	raw, err := json.Marshal(map[string]any{
		"model": model,
		"settings": types.ProjectionRuntimeSettings{
			FallbackProjectionStartDate: "2026-06-01", HorizonYears: 1,
		},
		"config": map[string]any{"runCount": runCount, "seed": seed},
	})
	if err != nil {
		t.Fatalf("marshal volatile stochastic body: %v", err)
	}
	return raw
}

func resetSharedRunsForTest() {
	sharedStochasticRegistry.Lock()
	defer sharedStochasticRegistry.Unlock()
	sharedStochasticRegistry.byKey = map[string]*sharedStochasticRun{}
}

func projectionTestHandler(t *testing.T) http.Handler {
	t.Helper()
	return projectionTestHandlerWithStore(t, apitest.OpenStore(t))
}

func projectionTestHandlerWithStore(t *testing.T, st handlerStore) http.Handler {
	router := chi.NewRouter()
	api := humachi.New(router, huma.DefaultConfig("Test", "1.0.0"))
	Register(api, st, t.Name(), false)
	return router
}

type recordingStochasticStore struct {
	handlerStore
	reads     int
	hits      int
	writes    int
	lastWrite store.StochasticProjectionWrite
}

func (s *recordingStochasticStore) ReadStochasticProjection(stateID, kind string, revision int64, evaluationsJSON string) (*store.StochasticProjectionRead, bool, error) {
	s.reads++
	snapshot, served, err := s.handlerStore.ReadStochasticProjection(stateID, kind, revision, evaluationsJSON)
	if served {
		s.hits++
	}
	return snapshot, served, err
}

func (s *recordingStochasticStore) SaveStochasticProjection(write store.StochasticProjectionWrite) (bool, error) {
	s.writes++
	s.lastWrite = write
	return s.handlerStore.SaveStochasticProjection(write)
}

func TestStochasticSSEAttachJoinsInFlightRun(t *testing.T) {
	resetSharedRunsForTest()
	t.Cleanup(resetSharedRunsForTest)
	handler := projectionTestHandler(t)
	seed := int64(7)
	body := volatileStochasticBody(t, 2000, &seed)
	firstDone := make(chan *httptest.ResponseRecorder, 1)
	go func() {
		request := httptest.NewRequest(http.MethodPost, "/v1/projections/stochastic", bytes.NewReader(body))
		request.Header.Set("Content-Type", "application/json")
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		firstDone <- response
	}()
	deadline := time.Now().Add(10 * time.Second)
	for {
		sharedStochasticRegistry.Lock()
		inflight := len(sharedStochasticRegistry.byKey)
		sharedStochasticRegistry.Unlock()
		if inflight > 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("shared run never appeared in registry")
		}
		time.Sleep(10 * time.Millisecond)
	}
	second := apitest.PostStochastic(t, handler, body)
	secondEvents := apitest.SSEEvents(t, second.Body.String())
	if len(secondEvents["partial"]) != 0 {
		t.Fatalf("attached stream received %d partial events, want none, body %s", len(secondEvents["partial"]), second.Body.String())
	}
	if len(secondEvents["progress"]) == 0 {
		t.Fatalf("attached stream received no progress snapshot, body %s", second.Body.String())
	}
	if len(secondEvents["result"]) != 1 {
		t.Fatalf("attached stream has %d result events", len(secondEvents["result"]))
	}
	first := <-firstDone
	firstEvents := apitest.SSEEvents(t, first.Body.String())
	if len(firstEvents["result"]) != 1 {
		t.Fatalf("owner stream has %d result events", len(firstEvents["result"]))
	}
	if firstEvents["result"][0] != secondEvents["result"][0] {
		t.Fatal("attached result differs from owner result")
	}
}

func TestStochasticSSERequiresSeed(t *testing.T) {
	resetSharedRunsForTest()
	t.Cleanup(resetSharedRunsForTest)
	response := apitest.PostStochastic(t, projectionTestHandler(t), apitest.StochasticBody(t, 2, nil))
	if response.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, body %s", response.Code, response.Body.String())
	}
	sharedStochasticRegistry.Lock()
	inflight := len(sharedStochasticRegistry.byKey)
	sharedStochasticRegistry.Unlock()
	if inflight != 0 {
		t.Fatalf("rejected unseeded run leaked %d registry entries", inflight)
	}
}

type nonFlushingResponseWriter struct {
	header http.Header
	status int
	body   bytes.Buffer
}

func (w *nonFlushingResponseWriter) Header() http.Header {
	if w.header == nil {
		w.header = make(http.Header)
	}
	return w.header
}

func (w *nonFlushingResponseWriter) WriteHeader(status int) { w.status = status }
func (w *nonFlushingResponseWriter) Write(p []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	return w.body.Write(p)
}

func TestStochasticSSENonWritableStreamNeverRegistersRun(t *testing.T) {
	resetSharedRunsForTest()
	t.Cleanup(resetSharedRunsForTest)
	handler := projectionTestHandler(t)
	seed := int64(7)
	body := volatileStochasticBody(t, 2, &seed)
	request := httptest.NewRequest(http.MethodPost, "/v1/projections/stochastic", bytes.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	response := &nonFlushingResponseWriter{}
	handler.ServeHTTP(response, request)
	if response.status != http.StatusInternalServerError || response.body.String() != "streaming unsupported\n" {
		t.Fatalf("non-writable stream = %d %q", response.status, response.body.String())
	}
	sharedStochasticRegistry.Lock()
	inflight := len(sharedStochasticRegistry.byKey)
	sharedStochasticRegistry.Unlock()
	if inflight != 0 {
		t.Fatalf("non-writable stream leaked %d registry entries", inflight)
	}

	writable := apitest.PostStochastic(t, handler, body)
	if len(apitest.SSEEvents(t, writable.Body.String())["result"]) != 1 {
		t.Fatalf("later stream has no result: %s", writable.Body.String())
	}
}

func savedRangeBody(t *testing.T, model *types.FinancialModel, overrides types.ModelOverrides, runCount int, seed int64) []byte {
	t.Helper()
	body := map[string]any{
		"settings": types.ProjectionRuntimeSettings{
			FallbackProjectionStartDate: "2026-06-01", HorizonYears: 1,
		},
		"overrides": overrides,
		"config":    types.StochasticConfig{RunCount: runCount, Seed: &seed},
	}
	if model != nil {
		body["model"] = model
	}
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func allEvaluationKinds() types.EvaluationTables {
	tables := types.EmptyEvaluationTables()
	tables.Rows[types.EvaluationTypeFinancialIndependence] = []types.EvaluationInstance[types.JsonValue]{{
		InstanceID: types.EvaluationTypeFinancialIndependence, Name: "FI", Enabled: true,
		Config: map[string]any{
			"minimumNetWorth": 0.0, "annualExpenseTarget": 0.0, "annualExpenseGrowthRate": 0.0,
			"withdrawalRate": 0.0, "evaluationYears": 1.0, "requiredConfidence": 0.5,
			"sources": []any{}, "continuingTransactionIds": []any{}, "principalPolicy": "allow-drawdown",
		},
	}}
	tables.Rows[types.EvaluationTypeNetWorthThreshold] = []types.EvaluationInstance[types.JsonValue]{{
		InstanceID: types.EvaluationTypeNetWorthThreshold, Name: "Threshold", Enabled: true,
		Config: map[string]any{"target": 1.0},
	}}
	tables.Rows[types.EvaluationTypeAccountBalance] = []types.EvaluationInstance[types.JsonValue]{{
		InstanceID: types.EvaluationTypeAccountBalance, Name: "Balance", Enabled: true,
		Config: map[string]any{"accountId": "checking", "target": 1.0},
	}}
	tables.Rows[types.EvaluationTypeTransactionFulfillment] = []types.EvaluationInstance[types.JsonValue]{{
		InstanceID: types.EvaluationTypeTransactionFulfillment, Name: "Fulfillment", Enabled: true,
		Config: map[string]any{"transactionIds": []any{}},
	}}
	tables.Rows[types.EvaluationTypeCycleFulfillment] = []types.EvaluationInstance[types.JsonValue]{{
		InstanceID: types.EvaluationTypeCycleFulfillment, Name: "Cycle", Enabled: true,
		Config: map[string]any{"accountIds": []any{"checking"}, "statementDay": 15.0, "budget": 1000.0},
	}}
	return tables
}

func TestStochasticSavedRangeRoundTripsEveryEvaluationKind(t *testing.T) {
	resetSharedRunsForTest()
	t.Cleanup(resetSharedRunsForTest)
	base := apitest.OpenStore(t)
	saved := apitest.StochasticModel()
	saved.Evaluations = allEvaluationKinds()
	if _, err := base.ImportModel(saved); err != nil {
		t.Fatal(err)
	}
	recording := &recordingStochasticStore{handlerStore: base}
	handler := projectionTestHandlerWithStore(t, recording)
	seed := int64(42)
	body, err := json.Marshal(map[string]any{
		"settings": types.ProjectionRuntimeSettings{
			FallbackProjectionStartDate: "2026-06-01", HorizonYears: 1,
		},
		"config": types.StochasticConfig{RunCount: 2, Seed: &seed},
	})
	if err != nil {
		t.Fatal(err)
	}
	firstResponse := apitest.PostStochastic(t, handler, body)
	first := stochasticResult(t, firstResponse)
	firstRaw := apitest.SSEEvents(t, firstResponse.Body.String())["result"][0]
	secondResponse := apitest.PostStochastic(t, handler, body)
	second := stochasticResult(t, secondResponse)
	secondRaw := apitest.SSEEvents(t, secondResponse.Body.String())["result"][0]
	if firstRaw != secondRaw {
		t.Fatalf("cached stochastic response differs from computed response:\nfirst: %s\nsecond: %s", firstRaw, secondRaw)
	}
	if recording.writes != 1 || recording.reads != 1 || recording.hits != 1 {
		t.Fatalf("cache behavior changed: writes=%d reads=%d hits=%d", recording.writes, recording.reads, recording.hits)
	}
	if len(recording.lastWrite.Outputs) != len(types.EvaluationTypeOrder) {
		t.Fatalf("stored %d outputs, want %d", len(recording.lastWrite.Outputs), len(types.EvaluationTypeOrder))
	}
	seen := map[string]bool{}
	for _, output := range recording.lastWrite.Outputs {
		seen[output.InstanceID] = true
		if output.DeterministicJSON == "" {
			t.Fatalf("output %s lacks a deterministic side: %+v", output.InstanceID, output)
		}
		// Stochastic accumulation is scoped to financial independence, the
		// one probabilistic envelope the range consumer reads.
		if output.InstanceID == types.EvaluationTypeFinancialIndependence {
			if output.ProbabilisticJSON == "" {
				t.Fatalf("financial independence output lacks a probabilistic side: %+v", output)
			}
		} else if output.ProbabilisticJSON != "" {
			t.Fatalf("output %s accumulated stochastically outside financial independence: %+v", output.InstanceID, output)
		}
	}
	for _, evaluationType := range types.EvaluationTypeOrder {
		if !seen[evaluationType] {
			t.Fatalf("evaluation kind %s missing from stochastic cache", evaluationType)
		}
	}
	for _, result := range []*types.StochasticProjectionResult{first, second} {
		if len(result.Evaluations.Rows[types.EvaluationTypeFinancialIndependence]) != 1 || len(result.Evaluations.Rows[types.EvaluationTypeNetWorthThreshold]) != 1 ||
			len(result.Evaluations.Rows[types.EvaluationTypeAccountBalance]) != 1 || len(result.Evaluations.Rows[types.EvaluationTypeTransactionFulfillment]) != 1 ||
			len(result.Evaluations.Rows[types.EvaluationTypeCycleFulfillment]) != 1 {
			t.Fatalf("evaluation kind missing from response: %+v", result.Evaluations)
		}
		fi := result.Evaluations.Rows[types.EvaluationTypeFinancialIndependence][0]
		if fi.Probabilistic == nil {
			t.Fatalf("financial independence envelope lacks its probabilistic side: %+v", fi)
		}
		for _, kind := range types.EvaluationTypeOrder {
			if kind == types.EvaluationTypeFinancialIndependence {
				continue
			}
			if envelope := result.Evaluations.Rows[kind][0]; envelope.Probabilistic != nil || envelope.Deterministic == nil {
				t.Fatalf("%s envelope must carry only its deterministic side: %+v", kind, envelope)
			}
		}
	}
}

// TestStochasticSharedRunKeyDistinguishesSelections pins the run-key
// contract for evaluation selections: absent (all) and empty (none) must not
// collide even though omitempty marshals both away, a partial selection runs
// apart, and a selection naming every saved instance shares the run with no
// selection because the resolved tables are equal.
func TestStochasticSharedRunKeyDistinguishesSelections(t *testing.T) {
	h := &handler{resourceID: t.Name()}
	model := apitest.StochasticModel()
	model.Evaluations.Rows[types.EvaluationTypeNetWorthThreshold] = []types.EvaluationInstance[types.JsonValue]{
		{InstanceID: "threshold-a", Name: "Threshold A", Enabled: true, Config: map[string]any{"target": 1.0}},
		{InstanceID: "threshold-b", Name: "Threshold B", Enabled: true, Config: map[string]any{"target": 2.0}},
	}
	seed := int64(42)
	config := types.StochasticConfig{RunCount: 2, Seed: &seed}
	key := func(ids []string) string {
		settings := types.ProjectionRuntimeSettings{
			FallbackProjectionStartDate: "2026-06-01", HorizonYears: 1, EvaluationIDs: ids,
		}
		got, err := h.stochasticSharedRunKey(model, settings, types.ModelOverrides{}, config)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}

	all := key(nil)
	// The shared-run key is a SHA-256 hex digest of the whole request
	// content: bounded regardless of model size.
	if len(all) != 64 {
		t.Fatalf("shared run key length = %d, want 64 (hex SHA-256)", len(all))
	}
	if none := key([]string{}); none == all {
		t.Fatal("absent and empty selections share the run key; concurrent requests would join the wrong run")
	}
	if partial := key([]string{"threshold-a"}); partial == all {
		t.Fatal("partial selection shares the run key with no selection")
	}
	// Order in the ID list does not matter: selection resolves in table order.
	if full := key([]string{"threshold-b", "threshold-a"}); full != all {
		t.Fatal("selecting every saved instance must share the run key with no selection")
	}
	if repeat := key(nil); repeat != all {
		t.Fatal("identical requests must share the run key")
	}
}

func stochasticResult(t *testing.T, response *httptest.ResponseRecorder) *types.StochasticProjectionResult {
	t.Helper()
	if response.Code != http.StatusOK {
		t.Fatalf("stochastic status = %d, body %s", response.Code, response.Body.String())
	}
	events := apitest.SSEEvents(t, response.Body.String())
	if len(events["result"]) != 1 {
		t.Fatalf("stochastic result count = %d, body %s", len(events["result"]), response.Body.String())
	}
	var payload struct {
		Result *types.StochasticProjectionResult `json:"result"`
	}
	if err := json.Unmarshal([]byte(events["result"][0]), &payload); err != nil || payload.Result == nil {
		t.Fatalf("decode stochastic result: result=%+v err=%v", payload.Result, err)
	}
	return payload.Result
}

func TestSavedProjectionEligibility(t *testing.T) {
	for _, test := range []struct {
		name      string
		model     *types.FinancialModel
		overrides types.ModelOverrides
		want      bool
	}{
		{name: "saved model", want: true},
		{name: "empty slices", overrides: types.EmptyModelOverrides(), want: true},
		{name: "supplied model", model: &types.FinancialModel{}},
		{name: "added account", overrides: types.ModelOverrides{AddedAccounts: []types.Account{{ID: "a"}}}},
		{name: "added transaction", overrides: types.ModelOverrides{AddedTransactions: []types.Transaction{{ID: "t"}}}},
		{name: "added schedule", overrides: types.ModelOverrides{AddedRules: []types.Schedule{{ID: "s"}}}},
		{name: "disabled account", overrides: types.ModelOverrides{DisabledAccountIDs: []string{"a"}}},
		{name: "disabled transaction", overrides: types.ModelOverrides{DisabledTransactionIDs: []string{"t"}}},
		{name: "disabled schedule", overrides: types.ModelOverrides{DisabledScheduleIDs: []string{"s"}}},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := savedProjectionEligible(test.model, test.overrides); got != test.want {
				t.Fatalf("savedProjectionEligible = %v, want %v", got, test.want)
			}
		})
	}
}

func TestStochasticSavedRangeRebuildsOnDifferentSettings(t *testing.T) {
	resetSharedRunsForTest()
	t.Cleanup(resetSharedRunsForTest)
	for _, test := range []struct {
		name         string
		initialCount int
		runCount     int
		otherCount   int
		otherSeed    int64
	}{
		{name: "fresh default", runCount: 400, otherCount: 3, otherSeed: 43},
		{name: "legacy stored count", initialCount: 1000, runCount: 400, otherCount: 3, otherSeed: 43},
		{name: "deliberate count", initialCount: 3, runCount: 3, otherCount: 400, otherSeed: 43},
	} {
		t.Run(test.name, func(t *testing.T) {
			base := apitest.OpenStore(t)
			model, err := base.ImportModel(apitest.StochasticModel())
			if err != nil {
				t.Fatal(err)
			}
			if test.initialCount != 0 {
				state, err := base.GetProjectionState()
				if err != nil {
					t.Fatal(err)
				}
				state.TrialCount = test.initialCount
				if _, err := base.SaveProjectionState(state); err != nil {
					t.Fatal(err)
				}
			}
			recording := &recordingStochasticStore{handlerStore: base}
			handler := projectionTestHandlerWithStore(t, recording)
			body := savedRangeBody(t, nil, types.EmptyModelOverrides(), test.runCount, 42)
			first := stochasticResult(t, apitest.PostStochastic(t, handler, body))
			if recording.writes != 1 || recording.lastWrite.TrialCount != test.runCount {
				t.Fatalf("first build writes=%d trial=%d, want one write at %d", recording.writes, recording.lastWrite.TrialCount, test.runCount)
			}
			second := stochasticResult(t, apitest.PostStochastic(t, handler, body))
			if recording.reads != 1 || recording.hits != 1 || recording.writes != 1 {
				t.Fatalf("second request reads=%d hits=%d writes=%d, want one saved hit and no rewrite", recording.reads, recording.hits, recording.writes)
			}
			if first.Config.RunCount != test.runCount || second.Config.RunCount != test.runCount {
				t.Fatalf("saved range config changed: first=%+v second=%+v", first.Config, second.Config)
			}

			reads, writes := recording.reads, recording.writes
			explicit := savedRangeBody(t, model, types.EmptyModelOverrides(), test.runCount, 42)
			if got := stochasticResult(t, apitest.PostStochastic(t, handler, explicit)); got.Config.RunCount != test.runCount {
				t.Fatalf("supplied-model run count = %d", got.Config.RunCount)
			}
			if recording.reads != reads || recording.writes != writes {
				t.Fatalf("supplied model used saved range: reads %d->%d writes %d->%d", reads, recording.reads, writes, recording.writes)
			}
			overrides := types.ModelOverrides{DisabledScheduleIDs: []string{"salary"}}
			overridden := savedRangeBody(t, nil, overrides, test.runCount, 42)
			if got := stochasticResult(t, apitest.PostStochastic(t, handler, overridden)); got.Config.RunCount != test.runCount {
				t.Fatalf("override run count = %d", got.Config.RunCount)
			}
			if recording.reads != reads || recording.writes != writes {
				t.Fatalf("overrides used saved range: reads %d->%d writes %d->%d", reads, recording.reads, writes, recording.writes)
			}

			// A different run count rebuilds and replaces the stored
			// range instead of failing.
			other := savedRangeBody(t, nil, types.EmptyModelOverrides(), test.otherCount, 42)
			if got := stochasticResult(t, apitest.PostStochastic(t, handler, other)); got.Config.RunCount != test.otherCount {
				t.Fatalf("different-count run count = %d, want %d", got.Config.RunCount, test.otherCount)
			}
			if recording.writes != writes+1 {
				t.Fatalf("different count did not rebuild: writes %d->%d, want one more", writes, recording.writes)
			}
			reads, writes = recording.reads, recording.writes
			repeated := stochasticResult(t, apitest.PostStochastic(t, handler, other))
			if recording.reads != reads+1 || recording.hits != 1+1 || recording.writes != writes {
				t.Fatalf("rebuilt range not served: reads %d->%d hits writes %d->%d", reads, recording.reads, writes, recording.writes)
			}
			if repeated.Config.Seed == nil || *repeated.Config.Seed != 42 {
				t.Fatalf("rebuilt range config = %+v, want seed 42", repeated.Config)
			}
			state, err := base.GetProjectionState()
			if err != nil {
				t.Fatal(err)
			}
			if state.TrialCount != test.otherCount {
				t.Fatalf("stored range kept trial count %d, want the last build at %d", state.TrialCount, test.otherCount)
			}

			// A different seed rebuilds instead of failing as well.
			seeded := savedRangeBody(t, nil, types.EmptyModelOverrides(), test.otherCount, test.otherSeed)
			if got := stochasticResult(t, apitest.PostStochastic(t, handler, seeded)); got.Config.Seed == nil || *got.Config.Seed != test.otherSeed {
				t.Fatalf("different-seed config = %+v, want seed %d", got.Config, test.otherSeed)
			}
			if recording.writes != writes+1 {
				t.Fatalf("different seed did not rebuild: writes %d->%d, want one more", writes, recording.writes)
			}
			state, err = base.GetProjectionState()
			if err != nil {
				t.Fatal(err)
			}
			if state.StochasticSeed == nil || *state.StochasticSeed != test.otherSeed {
				t.Fatalf("stored range kept seed %+v, want the last build at %d", state.StochasticSeed, test.otherSeed)
			}
		})
	}
}

func TestSharedRunSlowSubscriberNeverBlocksPublish(t *testing.T) {
	resetSharedRunsForTest()
	t.Cleanup(resetSharedRunsForTest)
	run, owner := getOrStartSharedRun("test-key")
	if !owner {
		t.Fatal("expected ownership of fresh key")
	}
	ch, _, _, finished := run.subscribe()
	if finished {
		t.Fatal("fresh run reports finished")
	}
	defer run.unsubscribe(ch)
	published := make(chan struct{})
	go func() {
		defer close(published)
		for i := 0; i < 3*sharedRunSubscriberBuffer; i++ {
			run.publish(stochasticStreamEvent{progress: types.StochasticProgress{CompletedRuns: i}})
		}
	}()
	select {
	case <-published:
	case <-time.After(10 * time.Second):
		t.Fatal("publish blocked on a slow subscriber")
	}
	if got := run.latest.progress.CompletedRuns; got != 3*sharedRunSubscriberBuffer-1 {
		t.Fatalf("latest = %d, want newest event", got)
	}
}
