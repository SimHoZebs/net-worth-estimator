package projections

import (
	"encoding/json"
	"testing"

	"github.com/simhozebs/net-worth-estimator/backend/internal/api/apitest"
	"github.com/simhozebs/net-worth-estimator/backend/internal/domain"
	"github.com/simhozebs/net-worth-estimator/backend/internal/store"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

func TestYearlyBounds(t *testing.T) {
	bounds := yearlyBounds("2026-06-01", "2028-06-01")
	if len(bounds) != 2 || bounds[0] != [2]string{"2026-06-01", "2027-06-01"} || bounds[1] != [2]string{"2027-06-01", "2028-06-01"} {
		t.Fatalf("bounds = %v", bounds)
	}
	if bounds := yearlyBounds("2026-06-01", "2026-06-01"); len(bounds) != 0 {
		t.Fatalf("empty window must yield no slices, got %v", bounds)
	}
}

func TestSliceForDate(t *testing.T) {
	slices := []types.ProjectionSlice{
		{ID: "a", FromAt: midnightUnix("2026-01-01"), ToAt: midnightUnix("2027-01-01")},
		{ID: "b", FromAt: midnightUnix("2027-01-01"), ToAt: midnightUnix("2028-01-01")},
	}
	if got := sliceForDate(slices, "2026-06-01"); got != "a" {
		t.Fatalf("got %q, want a", got)
	}
	if got := sliceForDate(slices, "2027-01-01"); got != "b" {
		t.Fatalf("boundary belongs to the next slice, got %q", got)
	}
	if got := sliceForDate(slices, "2025-01-01"); got != "" {
		t.Fatalf("pre-start date must match no slice, got %q", got)
	}
}

func TestSlicesCover(t *testing.T) {
	slices := []types.ProjectionSlice{
		{FromAt: midnightUnix("2026-01-01"), ToAt: midnightUnix("2027-01-01")},
		{FromAt: midnightUnix("2027-01-01"), ToAt: midnightUnix("2028-01-01")},
	}
	if !slicesCover(slices, "2026-01-01", "2028-01-01") {
		t.Fatal("contiguous slices must cover")
	}
	if slicesCover(slices[:1], "2026-01-01", "2028-01-01") {
		t.Fatal("partial coverage must not cover")
	}
	if slicesCover(nil, "2026-01-01", "2028-01-01") {
		t.Fatal("no slices must not cover")
	}
}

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
	stat := summarizeSamples("s", "2026-06-01", []float64{100, 200, 300})
	if stat.ProjectionSliceID != "s" || stat.AsOfAt != midnightRFC3339("2026-06-01") {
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
		stat := summarizeSamples("s", "2026-06-01", values)
		want := domain.ComputePercentiles(values)
		got := types.PercentileBands{P10: stat.P10, P25: stat.P25, P50: stat.P50, P75: stat.P75, P90: stat.P90}
		if got != want {
			t.Fatalf("samples %v: bands = %+v, want %+v", values, got, want)
		}
	}
	stat := summarizeSamples("s", "2026-06-01", []float64{-731271.5117751976, 694867.4738744653})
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

func TestFulfillmentOutcome(t *testing.T) {
	if fulfillmentOutcome(nil) != "fulfilled" {
		t.Fatal("nil fulfillment reads as fulfilled")
	}
	if fulfillmentOutcome(&types.TransactionFulfillment{UnfulfilledAmount: 10}) != "unfulfilled" {
		t.Fatal("positive unfulfilled must report unfulfilled")
	}
}

func TestSnapshotEvaluationReaderServesEachInstanceOnce(t *testing.T) {
	fi := types.EvaluationOutputBase{StateID: "state", Kind: "stochastic", InstanceID: "fi", Position: 0, BuiltRevision: 7}
	threshold := types.EvaluationOutputBase{StateID: "state", Kind: "stochastic", InstanceID: "threshold", Position: 1, BuiltRevision: 7}
	reader := snapshotEvaluationReader{outputs: store.StochasticEvaluationOutputs{
		NetWorthThreshold:     []types.NetWorthThresholdOutput{{EvaluationOutputBase: threshold}},
		FinancialIndependence: []types.FinancialIndependenceOutput{{EvaluationOutputBase: fi}},
		WhatIf:                []types.WhatIfOutput{{EvaluationOutputBase: fi}},
	}}
	rows, err := reader.ListEvaluationOutputs("state", "stochastic")
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 {
		t.Fatalf("served %d rows, want each configured instance once", len(rows))
	}
	seen := map[string]bool{}
	for _, row := range rows {
		if seen[row.InstanceID] {
			t.Fatalf("instance %s served twice", row.InstanceID)
		}
		seen[row.InstanceID] = true
	}
	if !seen["fi"] || !seen["threshold"] {
		t.Fatalf("missing configured instance: %v", seen)
	}
}
