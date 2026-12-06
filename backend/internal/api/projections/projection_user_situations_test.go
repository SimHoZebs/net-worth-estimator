package projections

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sort"
	"testing"

	"github.com/simhozebs/net-worth-estimator/backend/internal/api/apitest"
	"github.com/simhozebs/net-worth-estimator/backend/internal/store"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

// sameDayCheckpointModel is a saved model with a balance check recorded on
// the projection start date: recorded history covers the boundary day.
func sameDayCheckpointModel() *types.FinancialModel {
	model := apitest.StochasticModel()
	model.Checkpoints = []types.Checkpoint{
		{AccountID: "checking", Balance: 500, ObservedAt: 1780358399},
	}
	return model
}

func decodeStochasticBands(t *testing.T, raw string) []types.StochasticBandRow {
	t.Helper()
	var payload struct {
		Result *types.StochasticProjectionResult `json:"result"`
	}
	if err := json.Unmarshal([]byte(raw), &payload); err != nil || payload.Result == nil {
		t.Fatalf("decode stochastic result: result=%+v err=%v", payload.Result, err)
	}
	return payload.Result.Bands
}

// seedSameDayStoredRange publishes a stored range whose statistics already
// cover the boundary day the saved model's balance check covers. The kernel
// suppresses start-date occurrences the history already applied, so no real
// build produces this overlap; the read path must still obey the persisted
// flags when it meets one.
func seedSameDayStoredRange(t *testing.T, st store.FixtureStore, settings *types.ProjectionRuntimeSettings, seed int64) {
	t.Helper()
	h := &handler{store: st, resourceID: t.Name()}
	if _, canonical, err := h.ensureCanonicalState(settings); err != nil || !canonical {
		t.Fatalf("canonical state: canonical=%v err=%v", canonical, err)
	}
	state, err := st.GetProjectionState()
	if err != nil {
		t.Fatal(err)
	}
	empty := types.EmptyEvaluationTables()
	evalJSON, err := canonicalEvalJSON(&empty)
	if err != nil {
		t.Fatal(err)
	}
	payloadRows := []types.ProjectionRow{{Date: "2026-06-01"}, {Date: "2026-07-01"}}
	if published, err := st.SaveDeterministicProjection(store.DeterministicProjectionWrite{
		StateID: state.ID, Revision: state.Revision, EvaluationsJSON: evalJSON, Rows: payloadRows,
	}); err != nil || !published {
		t.Fatalf("seed deterministic payload: published=%v err=%v", published, err)
	}
	stat := func(asOfAt string, p50 float64) types.MonteCarloStatistic {
		return types.MonteCarloStatistic{
			StateID: state.ID, AsOfAt: asOfAt,
			P10: p50 - 10, P25: p50 - 5, P50: p50, P75: p50 + 5, P90: p50 + 10,
		}
	}
	statistics := []types.MonteCarloStatistic{
		stat("2026-06-01T00:00:00Z", 500),
		stat("2026-07-01T00:00:00Z", 600),
	}
	if published, err := st.SaveStochasticProjection(store.StochasticProjectionWrite{
		StateID: state.ID, Revision: state.Revision,
		TrialCount: 2, Seed: &seed, EvaluationsJSON: evalJSON,
		Statistics: statistics,
	}); err != nil || !published {
		t.Fatalf("seed stochastic range: published=%v err=%v", published, err)
	}
}

// TestBalanceCheckOnFirstProjectedDateStaysProjected serves the stored range
// over a saved model whose balance check covers the first stored date. The
// boundary day yields one band marked projected from its persisted flag, and
// a second identical request serves the stored row bit-identically.
func TestBalanceCheckOnFirstProjectedDateStaysProjected(t *testing.T) {
	resetSharedRunsForTest()
	t.Cleanup(resetSharedRunsForTest)
	base := apitest.OpenStore(t)
	if _, err := base.ImportModel(sameDayCheckpointModel()); err != nil {
		t.Fatal(err)
	}
	handler := projectionTestHandlerWithStore(t, base)
	settings := &types.ProjectionRuntimeSettings{FallbackProjectionStartDate: "2026-06-01", HorizonYears: 1}
	seed := int64(42)
	seedSameDayStoredRange(t, base, settings, seed)
	body := savedRangeBody(t, nil, types.EmptyModelOverrides(), 2, seed)

	first := apitest.PostStochastic(t, handler, body)
	firstEvents := apitest.SSEEvents(t, first.Body.String())
	if first.Code != 200 || len(firstEvents["result"]) != 1 {
		t.Fatalf("first = %d %s", first.Code, first.Body.String())
	}
	bands := decodeStochasticBands(t, firstEvents["result"][0])
	sameDay := 0
	for _, band := range bands {
		if string(band.Date) != "2026-06-01" {
			continue
		}
		sameDay++
		if band.IsHistorical {
			t.Fatalf("same-day band served as historical: %+v", band)
		}
		if band.NetWorth.P50 != 500 {
			t.Fatalf("same-day band does not carry the stored percentiles: %+v", band)
		}
	}
	if sameDay != 1 {
		t.Fatalf("same-day bands = %d, want exactly one for 2026-06-01", sameDay)
	}

	second := apitest.PostStochastic(t, handler, body)
	secondEvents := apitest.SSEEvents(t, second.Body.String())
	if second.Code != 200 || len(secondEvents["result"]) != 1 {
		t.Fatalf("second = %d %s", second.Code, second.Body.String())
	}
	if secondEvents["result"][0] != firstEvents["result"][0] {
		t.Fatalf("second request did not serve the stored row bit-identically:\nfirst:  %s\nsecond: %s", firstEvents["result"][0], secondEvents["result"][0])
	}
}

// volatileRangeModel is a saved model with a sampled variable amount, so
// different seeds draw different ranges.
func volatileRangeModel() *types.FinancialModel {
	model := apitest.StochasticModel()
	model.Schedules[0].Amount = types.TransactionAmountResolution{
		Resolver: "expression",
		Config:   map[string]any{"expression": "(base) * (1 + rate)"},
		Inputs: map[string]types.AmountInputBinding{
			"base": {Source: "literal", Value: 100.0},
			"rate": {Source: "provider", Provider: "occurrence-rate", Arguments: map[string]any{"annualRate": 0.07, "volatility": 0.5}},
		},
	}
	return model
}

func rangeSettings(ids []string) types.ProjectionRuntimeSettings {
	return types.ProjectionRuntimeSettings{FallbackProjectionStartDate: "2026-06-01", HorizonYears: 1, EvaluationIDs: ids}
}

func evalRangeBody(t *testing.T, ids []string, runCount int, seed *int64) []byte {
	t.Helper()
	raw, err := json.Marshal(map[string]any{
		"settings": rangeSettings(ids),
		"config":   map[string]any{"runCount": runCount, "seed": seed},
	})
	if err != nil {
		t.Fatalf("marshal range body: %v", err)
	}
	return raw
}

func bandsEqual(first, second []types.StochasticBandRow) bool {
	if len(first) != len(second) {
		return false
	}
	for i := range first {
		if first[i] != second[i] {
			return false
		}
	}
	return true
}

// TestChangingScenarioSeedOrSizeRebuildsTheRange covers the owner who tweaks
// the saved range's seed or scenario count. Seed and run count are
// request-local: a different seed or size rebuilds and replaces the stored
// range instead of failing, and the stored parameters track the last build.
func TestChangingScenarioSeedOrSizeRebuildsTheRange(t *testing.T) {
	resetSharedRunsForTest()
	t.Cleanup(resetSharedRunsForTest)
	base := apitest.OpenStore(t)
	if _, err := base.ImportModel(volatileRangeModel()); err != nil {
		t.Fatal(err)
	}
	// A stored legacy default count self-heals to the requested count.
	state, err := base.GetProjectionState()
	if err != nil {
		t.Fatal(err)
	}
	state.TrialCount = 1000
	if _, err := base.SaveProjectionState(state); err != nil {
		t.Fatal(err)
	}
	handler := projectionTestHandlerWithStore(t, base)

	first := stochasticResult(t, apitest.PostStochastic(t, handler, evalRangeBody(t, nil, 400, ptrInt64(42))))
	if first.Config.RunCount != 400 || first.Config.Seed == nil || *first.Config.Seed != 42 {
		t.Fatalf("first config = %+v, want 400 runs at seed 42", first.Config)
	}
	state, err = base.GetProjectionState()
	if err != nil {
		t.Fatal(err)
	}
	if state.TrialCount != 400 || state.StochasticSeed == nil || *state.StochasticSeed != 42 {
		t.Fatalf("stored range kept %+v, want the last build at 400 runs seed 42", state)
	}

	second := stochasticResult(t, apitest.PostStochastic(t, handler, evalRangeBody(t, nil, 400, ptrInt64(43))))
	if second.Config.Seed == nil || *second.Config.Seed != 43 {
		t.Fatalf("second config = %+v, want seed 43", second.Config)
	}
	if bandsEqual(first.Bands, second.Bands) {
		t.Fatal("different seed served identical bands; the range did not rebuild")
	}
	state, err = base.GetProjectionState()
	if err != nil {
		t.Fatal(err)
	}
	if state.StochasticSeed == nil || *state.StochasticSeed != 43 {
		t.Fatalf("stored range kept seed %+v, want the last build at seed 43", state.StochasticSeed)
	}

	smaller := stochasticResult(t, apitest.PostStochastic(t, handler, evalRangeBody(t, nil, 5, ptrInt64(43))))
	if smaller.Config.RunCount != 5 {
		t.Fatalf("smaller config = %+v, want 5 runs", smaller.Config)
	}
	state, err = base.GetProjectionState()
	if err != nil {
		t.Fatal(err)
	}
	if state.TrialCount != 5 {
		t.Fatalf("stored range kept trial count %d, want the last build at 5 runs", state.TrialCount)
	}
}

func ptrInt64(value int64) *int64 { return &value }

// TestChangedEvaluationSelectionBypassesTheStoredRange covers the owner who
// saves an evaluation the range did not carry before. The saved set is the
// only source evaluations come from: the changed fingerprint bypasses the
// stored range and serves the rebuilt tables, and repeating the request
// then serves the stored build bit-identically.
func TestChangedEvaluationSelectionBypassesTheStoredRange(t *testing.T) {
	resetSharedRunsForTest()
	t.Cleanup(resetSharedRunsForTest)
	base := apitest.OpenStore(t)
	if _, err := base.ImportModel(apitest.StochasticModel()); err != nil {
		t.Fatal(err)
	}
	handler := projectionTestHandlerWithStore(t, base)

	plain := apitest.PostStochastic(t, handler, evalRangeBody(t, nil, 2, ptrInt64(42)))
	plainResult := stochasticResult(t, plain)
	if len(plainResult.Evaluations.Rows[types.EvaluationTypeNetWorthThreshold]) != 0 {
		t.Fatalf("plain range carries evaluations: %+v", plainResult.Evaluations.Rows[types.EvaluationTypeNetWorthThreshold])
	}
	state, err := base.GetProjectionState()
	if err != nil {
		t.Fatal(err)
	}
	plainFingerprint := state.StochEvaluationsJSON
	if plainFingerprint == "" {
		t.Fatal("plain range stored no evaluation fingerprint")
	}

	saved := apitest.StochasticModel()
	saved.Evaluations.Rows[types.EvaluationTypeNetWorthThreshold] = []types.EvaluationInstance[types.JsonValue]{{InstanceID: "threshold", Name: "Threshold", Enabled: true, Config: map[string]any{"target": 1.0}}}
	if _, err := base.ImportModel(saved); err != nil {
		t.Fatal(err)
	}
	withEval := apitest.PostStochastic(t, handler, evalRangeBody(t, nil, 2, ptrInt64(42)))
	withEvalResult := stochasticResult(t, withEval)
	if len(withEvalResult.Evaluations.Rows[types.EvaluationTypeNetWorthThreshold]) != 1 {
		t.Fatalf("saved evaluation did not bypass the stored empty tables: %+v", withEvalResult.Evaluations)
	}
	state, err = base.GetProjectionState()
	if err != nil {
		t.Fatal(err)
	}
	if state.StochEvaluationsJSON == plainFingerprint {
		t.Fatal("saving an evaluation did not change the stored range fingerprint")
	}

	repeated := apitest.PostStochastic(t, handler, evalRangeBody(t, nil, 2, ptrInt64(42)))
	repeatedEvents := apitest.SSEEvents(t, repeated.Body.String())
	withEvalEvents := apitest.SSEEvents(t, withEval.Body.String())
	if repeated.Code != 200 || len(repeatedEvents["result"]) != 1 || repeatedEvents["result"][0] != withEvalEvents["result"][0] {
		t.Fatalf("repeated request did not serve the rebuilt range bit-identically: %d %s", repeated.Code, repeated.Body.String())
	}
}

// TestEvaluationIDsSelectSavedInstancesOnly covers the request that scopes
// evaluations by saved instance ID. Only the named saved instances are
// evaluated, in both the stochastic and deterministic paths; an unknown ID
// is ignored, an empty selection evaluates none, and an absent selection
// evaluates every saved instance. Only IDs travel, so no config can be
// injected through settings.
func TestEvaluationIDsSelectSavedInstancesOnly(t *testing.T) {
	resetSharedRunsForTest()
	t.Cleanup(resetSharedRunsForTest)
	base := apitest.OpenStore(t)
	saved := apitest.StochasticModel()
	saved.Evaluations.Rows[types.EvaluationTypeNetWorthThreshold] = []types.EvaluationInstance[types.JsonValue]{
		{InstanceID: "threshold-a", Name: "Threshold A", Enabled: true, Config: map[string]any{"target": 1.0}},
		{InstanceID: "threshold-b", Name: "Threshold B", Enabled: true, Config: map[string]any{"target": 2.0}},
	}
	if _, err := base.ImportModel(saved); err != nil {
		t.Fatal(err)
	}
	handler := projectionTestHandlerWithStore(t, base)
	thresholds := func(result *types.StochasticProjectionResult) []types.EvaluationResultEnvelope {
		return result.Evaluations.Rows[types.EvaluationTypeNetWorthThreshold]
	}

	selected := stochasticResult(t, apitest.PostStochastic(t, handler, evalRangeBody(t, []string{"threshold-b"}, 2, ptrInt64(42))))
	if rows := thresholds(selected); len(rows) != 1 || rows[0].InstanceID != "threshold-b" {
		t.Fatalf("selected range = %+v, want only threshold-b", rows)
	}

	unknown := stochasticResult(t, apitest.PostStochastic(t, handler, evalRangeBody(t, []string{"no-such-instance"}, 2, ptrInt64(42))))
	if rows := thresholds(unknown); len(rows) != 0 {
		t.Fatalf("unknown ID must be ignored, got %+v", rows)
	}

	// An empty selection travels as a present empty list on the wire. Go's
	// omitempty marshaling would drop it from the settings struct, so this
	// body is built raw.
	emptyBody, err := json.Marshal(map[string]any{
		"settings": map[string]any{"fallbackProjectionStartDate": "2026-06-01", "horizonYears": 1, "evaluationIds": []string{}},
		"config":   map[string]any{"runCount": 2, "seed": ptrInt64(42)},
	})
	if err != nil {
		t.Fatal(err)
	}
	empty := stochasticResult(t, apitest.PostStochastic(t, handler, emptyBody))
	if rows := thresholds(empty); len(rows) != 0 {
		t.Fatalf("empty selection must evaluate none, got %+v", rows)
	}

	all := stochasticResult(t, apitest.PostStochastic(t, handler, evalRangeBody(t, nil, 2, ptrInt64(42))))
	if rows := thresholds(all); len(rows) != 2 || rows[0].InstanceID != "threshold-a" || rows[1].InstanceID != "threshold-b" {
		t.Fatalf("absent selection must evaluate every saved instance in table order, got %+v", rows)
	}

	detBody, err := json.Marshal(map[string]any{
		"settings": rangeSettings([]string{"threshold-a"}),
		"range":    map[string]any{"startDate": "2026-01-01", "endDate": "2028-01-01"},
	})
	if err != nil {
		t.Fatal(err)
	}
	detResponse := postDeterministic(t, handler, detBody)
	if detResponse.Code != 200 {
		t.Fatalf("deterministic = %d %s", detResponse.Code, detResponse.Body.String())
	}
	var detPayload struct {
		Result *types.ProjectionResult `json:"result"`
	}
	if err := json.Unmarshal(detResponse.Body.Bytes(), &detPayload); err != nil || detPayload.Result == nil {
		t.Fatalf("decode deterministic result: result=%+v err=%v", detPayload.Result, err)
	}
	if rows := detPayload.Result.Evaluations.Rows[types.EvaluationTypeNetWorthThreshold]; len(rows) != 1 || rows[0].InstanceID != "threshold-a" {
		t.Fatalf("deterministic selection = %+v, want only threshold-a", rows)
	}
}

// TestSettingsEvaluationsFieldIsRejected pins the skew contract: the retired
// settings.evaluations tables are not silently accepted. A request still
// carrying them fails validation with 422 until the client reloads, while
// the same request without the field succeeds.
func TestSettingsEvaluationsFieldIsRejected(t *testing.T) {
	base := apitest.OpenStore(t)
	if _, err := base.ImportModel(apitest.StochasticModel()); err != nil {
		t.Fatal(err)
	}
	handler := projectionTestHandlerWithStore(t, base)
	rangeJSON := `"range":{"startDate":"2026-06-01","endDate":"2027-06-01"}`
	settingsJSON := `"fallbackProjectionStartDate":"2026-06-01","horizonYears":1`

	rejected := postDeterministic(t, handler, []byte(
		`{"settings":{`+settingsJSON+`,"evaluations":{"netWorthThreshold":[]}},`+rangeJSON+`}`,
	))
	if rejected.Code != 422 {
		t.Fatalf("settings.evaluations must be rejected, got %d %s", rejected.Code, rejected.Body.String())
	}

	accepted := postDeterministic(t, handler, []byte(
		`{"settings":{`+settingsJSON+`},`+rangeJSON+`}`,
	))
	if accepted.Code != 200 {
		t.Fatalf("request without settings.evaluations = %d %s", accepted.Code, accepted.Body.String())
	}
}

// TestUnseededRangeNeverTouchesStoredRows covers the owner who previews one
// fresh draw. An unseeded request computes inline without reading or
// replacing the stored range, and the next seeded request still builds.
func TestUnseededRangeNeverTouchesStoredRows(t *testing.T) {
	resetSharedRunsForTest()
	t.Cleanup(resetSharedRunsForTest)
	base := apitest.OpenStore(t)
	if _, err := base.ImportModel(volatileRangeModel()); err != nil {
		t.Fatal(err)
	}
	recording := &recordingStochasticStore{handlerStore: base}
	handler := projectionTestHandlerWithStore(t, recording)

	unseeded := apitest.PostStochastic(t, handler, evalRangeBody(t, nil, 4, nil))
	if unseeded.Code != 200 || len(apitest.SSEEvents(t, unseeded.Body.String())["result"]) != 1 {
		t.Fatalf("unseeded = %d %s", unseeded.Code, unseeded.Body.String())
	}
	if recording.reads != 0 || recording.writes != 0 {
		t.Fatalf("unseeded range touched stored rows: reads=%d writes=%d", recording.reads, recording.writes)
	}
	seeded := stochasticResult(t, apitest.PostStochastic(t, handler, evalRangeBody(t, nil, 4, ptrInt64(42))))
	if seeded.Config.Seed == nil || *seeded.Config.Seed != 42 {
		t.Fatalf("seeded config = %+v, want seed 42", seeded.Config)
	}
	if recording.writes != 1 {
		t.Fatalf("seeded build writes = %d, want one stored build", recording.writes)
	}
}

func postDeterministic(t *testing.T, handler http.Handler, body []byte) *httptest.ResponseRecorder {
	t.Helper()
	request := httptest.NewRequest(http.MethodPost, "/v1/projections/deterministic", bytes.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	return response
}

// TestStoredRangeCoversEveryProjectedDate covers the owner who compares the
// ranged chart against the full projection. Every projected timeline date
// carries exactly one range band, and the band dates match the deterministic
// projected dates exactly.
func TestStoredRangeCoversEveryProjectedDate(t *testing.T) {
	resetSharedRunsForTest()
	t.Cleanup(resetSharedRunsForTest)
	base := apitest.OpenStore(t)
	if _, err := base.ImportModel(volatileRangeModel()); err != nil {
		t.Fatal(err)
	}
	handler := projectionTestHandlerWithStore(t, base)

	stochastic := stochasticResult(t, apitest.PostStochastic(t, handler, evalRangeBody(t, nil, 4, ptrInt64(42))))
	detBody, err := json.Marshal(map[string]any{
		"settings": rangeSettings(nil),
		"range":    map[string]any{"startDate": "2026-01-01", "endDate": "2028-01-01"},
	})
	if err != nil {
		t.Fatal(err)
	}
	detResponse := postDeterministic(t, handler, detBody)
	if detResponse.Code != 200 {
		t.Fatalf("deterministic = %d %s", detResponse.Code, detResponse.Body.String())
	}
	var detPayload struct {
		Result *types.ProjectionResult `json:"result"`
	}
	if err := json.Unmarshal(detResponse.Body.Bytes(), &detPayload); err != nil || detPayload.Result == nil {
		t.Fatalf("decode deterministic result: result=%+v err=%v", detPayload.Result, err)
	}
	projected := map[string]bool{}
	for _, row := range detPayload.Result.Timeline.Rows {
		if !row.IsHistorical {
			projected[string(row.Date)] = true
		}
	}
	seen := map[string]bool{}
	for _, band := range stochastic.Bands {
		if band.IsHistorical {
			continue
		}
		date := string(band.Date)
		if seen[date] {
			t.Fatalf("projected date %s carries two range bands", date)
		}
		seen[date] = true
		if !projected[date] {
			t.Fatalf("range band %s has no projected timeline date", date)
		}
	}
	if len(seen) != len(projected) {
		missing := []string{}
		for date := range projected {
			if !seen[date] {
				missing = append(missing, date)
			}
		}
		sort.Strings(missing)
		t.Fatalf("range misses projected dates %v", missing)
	}
}
