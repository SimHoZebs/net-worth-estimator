package projections

import (
	"encoding/json"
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
	evalJSON, err := canonicalEvalJSON(&settings.Evaluations)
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
	settings := &types.ProjectionRuntimeSettings{FallbackProjectionStartDate: "2026-06-01", HorizonYears: 1, Evaluations: types.EmptyEvaluationTables()}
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
