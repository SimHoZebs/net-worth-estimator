package projections

import (
	"encoding/json"
	"errors"
	"math"
	"sync"
	"testing"
	"time"

	"github.com/simhozebs/net-worth-estimator/backend/internal/api/apitest"
	"github.com/simhozebs/net-worth-estimator/backend/internal/domain"
	"github.com/simhozebs/net-worth-estimator/backend/internal/store"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

func TestCanonicalEvalJSONStable(t *testing.T) {
	tables := types.EmptyEvaluationTables()
	tables.Rows[types.EvaluationTypeNetWorthThreshold] = []types.EvaluationInstance[types.JsonValue]{
		{InstanceID: "t", Name: "T", Enabled: true, Config: map[string]any{"target": 50.0}},
	}
	first, err := canonicalEvalJSON(&tables)
	if err != nil {
		t.Fatal(err)
	}
	second, err := canonicalEvalJSON(&tables)
	if err != nil {
		t.Fatal(err)
	}
	if first != second || first == "" {
		t.Fatal("eval JSON must be stable and non-empty")
	}
	empty, err := canonicalEvalJSON(&types.EvaluationTables{})
	if err != nil {
		t.Fatal(err)
	}
	if empty == first {
		t.Fatal("different tables must serialize differently")
	}
}

func TestSummarizeSamples(t *testing.T) {
	stat := summarizeSamples("state", "2026-06-01", []float64{100, 200, 300}, false)
	if stat.StateID != "state" || stat.AsOfAt != midnightRFC3339("2026-06-01") {
		t.Fatalf("stat identity wrong: %+v", stat)
	}
	if stat.IsHistorical {
		t.Fatalf("projected samples must persist as projected: %+v", stat)
	}
	if stat.P10 != 120 || stat.P25 != 150 || stat.P50 != 200 || stat.P75 != 250 || stat.P90 != 280 {
		t.Fatalf("quantile bands wrong: %+v", stat)
	}
}

func TestSummarizeSamplesUsesDomainPercentilesExactly(t *testing.T) {
	for _, values := range [][]float64{
		nil,
		{42},
		{-731271.5117751976, 694867.4738744653},
		{9, 1, 5, 3},
	} {
		stat := summarizeSamples("state", "2026-06-01", values, false)
		want := domain.ComputePercentiles(values)
		got := types.PercentileBands{P10: stat.P10, P25: stat.P25, P50: stat.P50, P75: stat.P75, P90: stat.P90}
		if got != want {
			t.Fatalf("samples %v: bands = %+v, want %+v", values, got, want)
		}
	}
	stat := summarizeSamples("state", "2026-06-01", []float64{-731271.5117751976, 694867.4738744653}, true)
	if !stat.IsHistorical {
		t.Fatalf("historical flag not persisted: %+v", stat)
	}
	// Percentile outputs round to cents after interpolation.
	if stat.P25 != -374736.77 {
		t.Fatalf("rounding-sensitive P25 = %v, want cent-rounded domain helper result", stat.P25)
	}
}

func TestAssembleEvaluationsRoundTrip(t *testing.T) {
	st := apitest.OpenStore(t)
	h := &handler{store: st, resourceID: t.Name()}
	rows := []types.EvaluationOutput{{
		StateID: "default", Kind: "deterministic", InstanceID: "t", Position: 0,
		Name: "T", Status: "satisfied", DiagnosticsJSON: "[]", BuiltRevision: 2,
		DeterministicJSON: `{"firstReachedDate":"2027-01-01","reached":true}`,
		ProbabilisticJSON: `{"medianReachedDate":"2027-01-01","p10ReachedDate":"2027-01-01","p90ReachedDate":"2027-01-01","probability":0.75}`,
	}}
	if _, err := st.SaveProjectionState(types.ProjectionState{ID: "default", Revision: 2}); err != nil {
		t.Fatal(err)
	}
	published, err := st.SaveDeterministicProjection(store.DeterministicProjectionWrite{
		StateID: "default", Revision: 2, EvaluationsJSON: `{}`, Outputs: rows,
	})
	if err != nil || !published {
		t.Fatalf("publish outputs: published=%v err=%v", published, err)
	}
	tables := types.EmptyEvaluationTables()
	tables.Rows[types.EvaluationTypeNetWorthThreshold] = []types.EvaluationInstance[types.JsonValue]{{InstanceID: "t"}}
	assembled, served, err := h.assembleEvaluations("default", "deterministic", &tables, 2)
	if err != nil || !served {
		t.Fatalf("assemble = %v, %v", served, err)
	}
	if len(assembled.Rows[types.EvaluationTypeNetWorthThreshold]) != 1 {
		t.Fatalf("threshold table wrong: %+v", assembled.Rows[types.EvaluationTypeNetWorthThreshold])
	}
	got := assembled.Rows[types.EvaluationTypeNetWorthThreshold][0]
	if got.InstanceID != "t" || got.Status != types.StatusSatisfied {
		t.Fatalf("envelope identity wrong: %+v", got)
	}
	encoded, err := json.Marshal(got.Deterministic)
	if err != nil {
		t.Fatal(err)
	}
	if string(encoded) != `{"firstReachedDate":"2027-01-01","reached":true}` {
		t.Fatalf("deterministic mismatch: %s", encoded)
	}
	encoded, err = json.Marshal(got.Probabilistic)
	if err != nil {
		t.Fatal(err)
	}
	if string(encoded) != `{"medianReachedDate":"2027-01-01","p10ReachedDate":"2027-01-01","p90ReachedDate":"2027-01-01","probability":0.75}` {
		t.Fatalf("probabilistic mismatch: %s", encoded)
	}
}

func TestOutputsSatisfy(t *testing.T) {
	st := apitest.OpenStore(t)
	h := &handler{store: st, resourceID: t.Name()}
	if _, err := st.SaveProjectionState(types.ProjectionState{ID: "default", Revision: 2}); err != nil {
		t.Fatal(err)
	}
	tables := types.EmptyEvaluationTables()
	if served, err := h.outputsSatisfy("default", "deterministic", &tables, 3); err != nil || !served {
		t.Fatal("empty tables need no outputs")
	}
	tables.Rows[types.EvaluationTypeNetWorthThreshold] = []types.EvaluationInstance[types.JsonValue]{{InstanceID: "t"}}
	if served, err := h.outputsSatisfy("default", "deterministic", &tables, 3); err != nil || served {
		t.Fatal("configured tables with no outputs must not satisfy")
	}
	save := func(revision int64) error {
		published, err := st.SaveDeterministicProjection(store.DeterministicProjectionWrite{
			StateID: "default", Revision: revision, EvaluationsJSON: `{}`,
			Outputs: []types.EvaluationOutput{{
				StateID: "default", Kind: "deterministic", InstanceID: "t", BuiltRevision: revision,
				DeterministicJSON: `{"reached":true,"firstReachedDate":null}`,
			}},
		})
		if err != nil {
			return err
		}
		if !published {
			return errors.New("deterministic publish rejected")
		}
		return nil
	}
	if err := save(2); err != nil {
		t.Fatal(err)
	}
	if served, err := h.outputsSatisfy("default", "deterministic", &tables, 3); err != nil || served {
		t.Fatal("stale revision must not satisfy")
	}
	if _, err := st.MarkProjectionDirty(); err != nil {
		t.Fatal(err)
	}
	if err := save(3); err != nil {
		t.Fatal(err)
	}
	if served, err := h.outputsSatisfy("default", "deterministic", &tables, 3); err != nil || !served {
		t.Fatal("current outputs must satisfy")
	}
}

func TestMarshalJSONPreservesNilAndPropagatesErrors(t *testing.T) {
	if got, err := marshalJSON(nil); err != nil || got != "null" {
		t.Fatalf("marshal nil = %q, %v", got, err)
	}
	if got, err := marshalJSON(map[string]any{"value": 1}); err != nil || got != `{"value":1}` {
		t.Fatalf("marshal object = %q, %v", got, err)
	}
	if _, err := marshalJSON(map[string]any{"value": math.NaN()}); err == nil {
		t.Fatal("serialization failure must return an error")
	}
}

func TestEvaluationRowsRejectSerializationFailure(t *testing.T) {
	tables := types.EvaluationResultTables{Rows: map[string][]types.EvaluationResultEnvelope{
		types.EvaluationTypeNetWorthThreshold: {{
			InstanceID: "invalid", Status: types.StatusWarning,
			Diagnostics:   []types.EvaluationDiagnostic{},
			Deterministic: map[string]any{"target": math.NaN()},
		}},
	}}
	if _, err := evaluationRows("state", "stochastic", tables, nil, 7); err == nil {
		t.Fatal("evaluation row serialization failure must propagate")
	}
}

func TestAssembleEvaluationRowsUsesSnapshotOutputsDirectly(t *testing.T) {
	rows := []types.EvaluationOutput{
		{StateID: "state", Kind: "stochastic", InstanceID: "fi", Position: 0, Name: "FI", Status: "satisfied", DiagnosticsJSON: "[]", BuiltRevision: 7, DeterministicJSON: `{"firstCoverageDate":null}`, ProbabilisticJSON: `{"fiCycleSuccessProbability":1}`},
		{StateID: "state", Kind: "stochastic", InstanceID: "threshold", Position: 1, Name: "Threshold", Status: "satisfied", DiagnosticsJSON: "[]", BuiltRevision: 7, DeterministicJSON: `{"reached":true}`, ProbabilisticJSON: `{"probability":0.75}`},
	}
	tables := types.EmptyEvaluationTables()
	tables.Rows[types.EvaluationTypeFinancialIndependence] = []types.EvaluationInstance[types.JsonValue]{{InstanceID: "fi"}}
	tables.Rows[types.EvaluationTypeNetWorthThreshold] = []types.EvaluationInstance[types.JsonValue]{{InstanceID: "threshold"}}
	assembled, served, err := assembleEvaluationRows(rows, &tables, 7)
	if err != nil || !served {
		t.Fatalf("assemble snapshot: served=%v err=%v", served, err)
	}
	if len(assembled.Rows[types.EvaluationTypeFinancialIndependence]) != 1 || len(assembled.Rows[types.EvaluationTypeNetWorthThreshold]) != 1 {
		t.Fatalf("snapshot rows were lost or duplicated: %+v", assembled)
	}
}

func TestStatisticsMatchDatesRequiresExactSet(t *testing.T) {
	stat := func(accountID, asOfAt string) types.MonteCarloStatistic {
		return types.MonteCarloStatistic{AccountID: accountID, AsOfAt: asOfAt}
	}
	dates := []string{"2026-06-01", "2026-07-01"}
	if !statisticsMatchDates([]types.MonteCarloStatistic{stat("", "2026-06-01T00:00:00Z"), stat("", "2026-07-01T00:00:00Z")}, dates) {
		t.Fatal("exact persisted set must match")
	}
	if statisticsMatchDates([]types.MonteCarloStatistic{stat("", "2026-06-01T00:00:00Z")}, dates) {
		t.Fatal("a subset of the projected dates must not match")
	}
	if statisticsMatchDates([]types.MonteCarloStatistic{stat("", "2026-06-01T00:00:00Z"), stat("", "2026-07-01T00:00:00Z"), stat("", "2026-08-01T00:00:00Z")}, dates) {
		t.Fatal("extra persisted dates must not match")
	}
	// Coverage stays portfolio-only: per-account rows never decide the set.
	if !statisticsMatchDates([]types.MonteCarloStatistic{stat("", "2026-06-01T00:00:00Z"), stat("", "2026-07-01T00:00:00Z"), stat("checking", "2026-08-01T00:00:00Z")}, dates) {
		t.Fatal("per-account rows must not affect the coverage set")
	}
}

func TestDeterministicWriteAssemblesRowsEventsAndOutputs(t *testing.T) {
	state := types.ProjectionState{ID: "default", Revision: 4, ProjectionStart: "2026-06-01"}
	path := &types.ProjectionPath{Rows: []types.ProjectionRow{
		{Date: "2026-05-01", IsHistorical: true},
		{Date: "2026-06-01"},
		{Date: "2026-06-02"},
	}}
	result := types.ProjectionResult{}
	result.TransactionEvents = []types.TransactionEventWire{
		{Date: "2026-06-01", Sequence: 1, RealizedAmount: 10},
	}
	tables := types.EmptyEvaluationTables()
	tables.Rows[types.EvaluationTypeNetWorthThreshold] = []types.EvaluationInstance[types.JsonValue]{{InstanceID: "threshold", Name: "Threshold", Enabled: true, Config: map[string]any{"target": 1.0}}}
	result.Evaluations = domain.EvaluateProjectionPath(path, &tables, nil)

	write, err := (&handler{}).deterministicWrite(state, path, result, `{"tables":true}`, &tables)
	if err != nil {
		t.Fatal(err)
	}
	if write.StateID != "default" || write.Revision != 4 || write.EvaluationsJSON != `{"tables":true}` {
		t.Fatalf("write identity wrong: %+v", write)
	}
	if len(write.Rows) != 2 || write.Rows[0].Date != "2026-06-01" || write.Rows[1].Date != "2026-06-02" {
		t.Fatalf("projected rows wrong: %+v", write.Rows)
	}
	if len(write.Events) != 1 || write.Events[0].Date != "2026-06-01" || write.Events[0].Sequence != 1 || write.Events[0].StateID != "default" || write.Events[0].Revision != 4 {
		t.Fatalf("projection events wrong: %+v", write.Events)
	}
	var event types.TransactionEvent
	if err := json.Unmarshal([]byte(write.Events[0].EventJSON), &event); err != nil || event.RealizedAmount != 10 {
		t.Fatalf("event JSON wrong: %s %v", write.Events[0].EventJSON, err)
	}
	if len(write.Outputs) != 1 || write.Outputs[0].InstanceID != "threshold" || write.Outputs[0].BuiltRevision != 4 {
		t.Fatalf("outputs wrong: %+v", write.Outputs)
	}
}

func thresholdSettings() types.EvaluationTables {
	tables := types.EmptyEvaluationTables()
	tables.Rows[types.EvaluationTypeNetWorthThreshold] = []types.EvaluationInstance[types.JsonValue]{{InstanceID: "threshold", Name: "Threshold", Enabled: true, Config: map[string]any{"target": 1.0}}}
	return tables
}

func TestDeterministicFlightKeySeparatesUserWindowAndEvaluations(t *testing.T) {
	settings := func(years int, ids []string) *types.ProjectionRuntimeSettings {
		return &types.ProjectionRuntimeSettings{FallbackProjectionStartDate: "2026-06-01", HorizonYears: years, EvaluationIDs: ids}
	}
	plainModel := &types.FinancialModel{Evaluations: types.EmptyEvaluationTables()}
	evalModel := &types.FinancialModel{Evaluations: thresholdSettings()}
	base, err := (&handler{resourceID: "user-a"}).deterministicFlightKey(plainModel, settings(1, nil))
	if err != nil {
		t.Fatal(err)
	}
	same, err := (&handler{resourceID: "user-a"}).deterministicFlightKey(plainModel, settings(1, nil))
	if err != nil || same != base {
		t.Fatalf("identical requests must share a flight: %q vs %q (%v)", base, same, err)
	}
	// Selecting the model's only instance fingerprints the same as
	// selecting all of them.
	selected, err := (&handler{resourceID: "user-a"}).deterministicFlightKey(evalModel, settings(1, []string{"threshold"}))
	if err != nil {
		t.Fatal(err)
	}
	all, err := (&handler{resourceID: "user-a"}).deterministicFlightKey(evalModel, settings(1, nil))
	if err != nil || selected != all {
		t.Fatalf("selecting the only instance must match selecting all: %q vs %q (%v)", selected, all, err)
	}
	for name, other := range map[string]*types.ProjectionRuntimeSettings{
		"window": settings(2, nil),
	} {
		key, err := (&handler{resourceID: "user-a"}).deterministicFlightKey(plainModel, other)
		if err != nil {
			t.Fatal(err)
		}
		if key == base {
			t.Fatalf("%s shares the flight key %q", name, key)
		}
	}
	if key, err := (&handler{resourceID: "user-a"}).deterministicFlightKey(evalModel, settings(1, nil)); err != nil || key == base {
		t.Fatalf("different evaluations share the flight key %q (%v)", key, err)
	}
	if key, err := (&handler{resourceID: "user-b"}).deterministicFlightKey(plainModel, settings(1, nil)); err != nil || key == base {
		t.Fatalf("another user shares the flight key %q (%v)", key, err)
	}
}

// slowDeterministicStore widens the build flight window so concurrent
// builds genuinely overlap instead of serializing by accident.
type slowDeterministicStore struct {
	handlerStore
	mu     sync.Mutex
	writes int
}

func (s *slowDeterministicStore) SaveDeterministicProjection(write store.DeterministicProjectionWrite) (bool, error) {
	time.Sleep(500 * time.Millisecond)
	s.mu.Lock()
	s.writes++
	s.mu.Unlock()
	return s.handlerStore.SaveDeterministicProjection(write)
}

func (s *slowDeterministicStore) writeCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.writes
}

func runConcurrentBuilds(t *testing.T, h *handler, model *types.FinancialModel, first, second *types.ProjectionRuntimeSettings) []error {
	t.Helper()
	ready := make(chan struct{}, 2)
	start := make(chan struct{})
	errs := make([]error, 2)
	var wg sync.WaitGroup
	for i, settings := range []*types.ProjectionRuntimeSettings{first, second} {
		wg.Add(1)
		go func(i int, settings *types.ProjectionRuntimeSettings) {
			defer wg.Done()
			ready <- struct{}{}
			<-start
			errs[i] = h.buildDeterministic(model, settings)
		}(i, settings)
	}
	<-ready
	<-ready
	close(start)
	wg.Wait()
	return errs
}

func TestConcurrentDeterministicBuildsWithDifferentEvaluations(t *testing.T) {
	base := apitest.OpenStore(t)
	saved := apitest.StochasticModel()
	saved.Evaluations = thresholdSettings()
	model, err := base.ImportModel(saved)
	if err != nil {
		t.Fatal(err)
	}
	slow := &slowDeterministicStore{handlerStore: base}
	h := &handler{store: slow, resourceID: t.Name()}
	plain := &types.ProjectionRuntimeSettings{FallbackProjectionStartDate: "2026-06-01", HorizonYears: 1, EvaluationIDs: []string{}}
	withEval := &types.ProjectionRuntimeSettings{FallbackProjectionStartDate: "2026-06-01", HorizonYears: 1}
	for i, err := range runConcurrentBuilds(t, h, model, plain, withEval) {
		if err != nil {
			t.Fatalf("build %d: %v", i, err)
		}
	}
	if got := slow.writeCount(); got != 2 {
		t.Fatalf("different evaluations shared one build: writes = %d, want 2", got)
	}
	// Each request's own build serves its own selection.
	want := map[*types.ProjectionRuntimeSettings]int{plain: 0, withEval: 1}
	for _, settings := range []*types.ProjectionRuntimeSettings{plain, withEval} {
		if err := h.buildDeterministic(model, settings); err != nil {
			t.Fatal(err)
		}
		result, served, err := h.readDeterministic(model, settings)
		if err != nil || !served {
			t.Fatalf("own build not served: served=%v err=%v", served, err)
		}
		if len(result.Evaluations.Rows[types.EvaluationTypeNetWorthThreshold]) != want[settings] {
			t.Fatalf("served evaluations %+v do not match the selection, want %d", result.Evaluations.Rows[types.EvaluationTypeNetWorthThreshold], want[settings])
		}
	}
}

func TestConcurrentIdenticalDeterministicBuildsShareOneFlight(t *testing.T) {
	base := apitest.OpenStore(t)
	model, err := base.ImportModel(apitest.StochasticModel())
	if err != nil {
		t.Fatal(err)
	}
	slow := &slowDeterministicStore{handlerStore: base}
	h := &handler{store: slow, resourceID: t.Name()}
	settings := &types.ProjectionRuntimeSettings{FallbackProjectionStartDate: "2026-06-01", HorizonYears: 1}
	for i, err := range runConcurrentBuilds(t, h, model, settings, settings) {
		if err != nil {
			t.Fatalf("build %d: %v", i, err)
		}
	}
	if got := slow.writeCount(); got != 1 {
		t.Fatalf("identical builds did not share one flight: writes = %d, want 1", got)
	}
}
