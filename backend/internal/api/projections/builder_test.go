package projections

import (
	"encoding/json"
	"math"
	"testing"

	"github.com/simhozebs/net-worth-estimator/backend/internal/api/apitest"
	"github.com/simhozebs/net-worth-estimator/backend/internal/domain"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

func TestCanonicalEvalJSONStable(t *testing.T) {
	tables := types.EmptyEvaluationTables()
	tables.NetWorthThreshold = []types.EvaluationInstance[types.JsonValue]{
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
	stat := summarizeSamples("state", "2026-06-01", []float64{100, 200, 300})
	if stat.StateID != "state" || stat.AsOfAt != midnightRFC3339("2026-06-01") {
		t.Fatalf("stat identity wrong: %+v", stat)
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
		stat := summarizeSamples("state", "2026-06-01", values)
		want := domain.ComputePercentiles(values)
		got := types.PercentileBands{P10: stat.P10, P25: stat.P25, P50: stat.P50, P75: stat.P75, P90: stat.P90}
		if got != want {
			t.Fatalf("samples %v: bands = %+v, want %+v", values, got, want)
		}
	}
	stat := summarizeSamples("state", "2026-06-01", []float64{-731271.5117751976, 694867.4738744653})
	if stat.P25 != -374736.7653627819 {
		t.Fatalf("rounding-sensitive P25 = %v, want domain helper result", stat.P25)
	}
}

func TestAssembleEvaluationsRoundTrip(t *testing.T) {
	h := &handler{store: apitest.OpenStore(t), resourceID: t.Name()}
	rows := []types.EvaluationOutput{{
		StateID: "s", Kind: "deterministic", InstanceID: "t", Position: 0,
		Name: "T", Status: "satisfied", DiagnosticsJSON: "[]", BuiltRevision: 2,
		DeterministicJSON: `{"firstReachedDate":"2027-01-01","reached":true}`,
		ProbabilisticJSON: `{"medianReachedDate":"2027-01-01","p10ReachedDate":"2027-01-01","p90ReachedDate":"2027-01-01","probability":0.75}`,
	}}
	if err := h.store.SaveEvaluationOutputs("s", "deterministic", rows, 2); err != nil {
		t.Fatal(err)
	}
	tables := types.EmptyEvaluationTables()
	tables.NetWorthThreshold = []types.EvaluationInstance[types.JsonValue]{{InstanceID: "t"}}
	assembled, served, err := h.assembleEvaluations("s", "deterministic", &tables, 2)
	if err != nil || !served {
		t.Fatalf("assemble = %v, %v", served, err)
	}
	if len(assembled.NetWorthThreshold) != 1 {
		t.Fatalf("threshold table wrong: %+v", assembled.NetWorthThreshold)
	}
	got := assembled.NetWorthThreshold[0]
	if got.InstanceID != "t" || got.Name != "T" || got.Status != types.StatusSatisfied {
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
	if len(assembled.PlannedPurchases) != 0 {
		t.Fatalf("empty tables must stay empty, got %+v", assembled.PlannedPurchases)
	}
}

func TestOutputsSatisfy(t *testing.T) {
	h := &handler{store: apitest.OpenStore(t), resourceID: t.Name()}
	tables := types.EmptyEvaluationTables()
	if served, err := h.outputsSatisfy("s", "deterministic", &tables, 3); err != nil || !served {
		t.Fatal("empty tables need no outputs")
	}
	tables.NetWorthThreshold = []types.EvaluationInstance[types.JsonValue]{{InstanceID: "t"}}
	if served, err := h.outputsSatisfy("s", "deterministic", &tables, 3); err != nil || served {
		t.Fatal("configured tables with no outputs must not satisfy")
	}
	save := func(revision int64) error {
		return h.store.SaveEvaluationOutputs("s", "deterministic", []types.EvaluationOutput{{
			StateID: "s", Kind: "deterministic", InstanceID: "t", BuiltRevision: revision,
			DeterministicJSON: `{"reached":true,"firstReachedDate":null}`,
		}}, revision)
	}
	if err := save(2); err != nil {
		t.Fatal(err)
	}
	if served, err := h.outputsSatisfy("s", "deterministic", &tables, 3); err != nil || served {
		t.Fatal("stale revision must not satisfy")
	}
	if err := save(3); err != nil {
		t.Fatal(err)
	}
	if served, err := h.outputsSatisfy("s", "deterministic", &tables, 3); err != nil || !served {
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
	tables := types.EvaluationResultTables{
		NetWorthThreshold: []types.EvaluationResultEnvelope{{
			InstanceID: "invalid", Name: "Invalid", Status: types.StatusWarning,
			Diagnostics:   []types.EvaluationDiagnostic{},
			Deterministic: map[string]any{"target": math.NaN()},
		}},
	}
	if _, err := evaluationRows("state", "stochastic", tables, 7); err == nil {
		t.Fatal("evaluation row serialization failure must propagate")
	}
}

func TestAssembleEvaluationRowsUsesSnapshotOutputsDirectly(t *testing.T) {
	rows := []types.EvaluationOutput{
		{StateID: "state", Kind: "stochastic", InstanceID: "fi", Position: 0, Name: "FI", Status: "satisfied", DiagnosticsJSON: "[]", BuiltRevision: 7, DeterministicJSON: `{"firstCoverageDate":null}`, ProbabilisticJSON: `{"fiCycleSuccessProbability":1}`},
		{StateID: "state", Kind: "stochastic", InstanceID: "threshold", Position: 1, Name: "Threshold", Status: "satisfied", DiagnosticsJSON: "[]", BuiltRevision: 7, DeterministicJSON: `{"reached":true}`, ProbabilisticJSON: `{"probability":0.75}`},
	}
	tables := types.EmptyEvaluationTables()
	tables.FinancialIndependence = []types.FIEvaluation{{InstanceID: "fi"}}
	tables.NetWorthThreshold = []types.ThresholdEvaluation{{InstanceID: "threshold"}}
	assembled, served, err := assembleEvaluationRows(rows, &tables, 7)
	if err != nil || !served {
		t.Fatalf("assemble snapshot: served=%v err=%v", served, err)
	}
	if len(assembled.FinancialIndependence) != 1 || len(assembled.NetWorthThreshold) != 1 {
		t.Fatalf("snapshot rows were lost or duplicated: %+v", assembled)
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
	result.TransactionEvents = []types.TransactionEvent{
		{Date: "2026-06-01", Sequence: 1, RealizedAmount: 10},
	}
	tables := types.EmptyEvaluationTables()
	tables.NetWorthThreshold = []types.ThresholdEvaluation{{InstanceID: "threshold", Name: "Threshold", Enabled: true, Config: map[string]any{"target": 1.0}}}
	result.Evaluations = domain.EvaluateProjectionPath(path, &types.ProjectionRuntimeSettings{Evaluations: tables}, nil)

	write, err := (&handler{}).deterministicWrite(state, path, result, `{"tables":true}`)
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
