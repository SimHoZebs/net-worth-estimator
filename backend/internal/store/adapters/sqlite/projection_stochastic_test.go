package sqlite

import (
	"fmt"
	"reflect"
	"testing"
	"time"

	"github.com/simhozebs/net-worth-estimator/backend/internal/store"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

func stochasticEvaluationTestOutputs(stateID string, revision int64, value float64) []types.EvaluationOutput {
	outputs := make([]types.EvaluationOutput, 0, len(types.EvaluationTypeOrder))
	for position, evaluationType := range types.EvaluationTypeOrder {
		outputs = append(outputs, types.EvaluationOutput{
			StateID: stateID, Kind: "stochastic", InstanceID: evaluationType,
			Position: position, Name: evaluationType, Status: "satisfied", DiagnosticsJSON: "[]",
			BuiltRevision:     revision,
			DeterministicJSON: fmt.Sprintf(`{"evaluationType":%q,"position":%d,"reached":true}`, evaluationType, position),
			ProbabilisticJSON: fmt.Sprintf(`{"evaluationType":%q,"probability":%g}`, evaluationType, value/400),
		})
	}
	return outputs
}

func stochasticProjectionTestWrite(stateID string, revision int64, value float64, fingerprint string) store.StochasticProjectionWrite {
	seed := int64(42)
	return store.StochasticProjectionWrite{
		StateID: stateID, Revision: revision, TrialCount: 400, Seed: &seed,
		EvaluationsJSON: fingerprint,
		Statistics: []types.MonteCarloStatistic{
			{StateID: stateID, AsOfAt: "2026-06-01T00:00:00Z", P10: value - 2, P25: value - 1, P50: value, P75: value + 1, P90: value + 2},
			{StateID: stateID, AsOfAt: "2027-06-01T00:00:00Z", P10: value - 2, P25: value - 1, P50: value, P75: value + 1, P90: value + 2},
		},
		Outputs: stochasticEvaluationTestOutputs(stateID, revision, value),
	}
}

func seedStochasticProjectionTest(t *testing.T) (*sqliteStore, store.StochasticProjectionWrite) {
	t.Helper()
	s := privateTestPlan(t, openSharedTestDatabase(t), "stochastic-atomic")
	if _, err := s.SaveProjectionState(types.ProjectionState{
		ID: "default", Revision: 1, PublishedRevision: 1,
		ProjectionStart: "2026-01-01", HorizonEnd: "2028-01-01", TrialCount: 1000,
	}); err != nil {
		t.Fatal(err)
	}
	// Statistics coverage is verified against the assembled deterministic
	// payload for the same state and revision.
	if ok, err := s.SaveDeterministicProjection(store.DeterministicProjectionWrite{
		StateID: "default", Revision: 1, EvaluationsJSON: `{"det":true}`,
		Rows: []types.ProjectionRow{{Date: "2026-06-01"}, {Date: "2027-06-01"}},
	}); err != nil || !ok {
		t.Fatalf("seed deterministic payload: %v %v", ok, err)
	}
	write := stochasticProjectionTestWrite("default", 1, 100, `{"range":"original"}`)
	if published, err := s.SaveStochasticProjection(write); err != nil || !published {
		stored, _ := s.GetProjectionState()
		t.Fatalf("seed stochastic projection: published=%v err=%v state=%+v write=%+v", published, err, stored, write)
	}
	return s, write
}

func TestSaveStochasticProjectionRollsBackPartialWrite(t *testing.T) {
	s, original := seedStochasticProjectionTest(t)
	if _, err := s.db.DB.Exec(`CREATE TRIGGER fail_second_statistic
		BEFORE INSERT ON monte_carlo_statistics
		WHEN NEW.as_of_at = '2027-06-01T00:00:00Z'
		BEGIN SELECT RAISE(ABORT, 'forced statistic failure'); END`); err != nil {
		t.Fatal(err)
	}
	defer s.db.DB.Exec(`DROP TRIGGER IF EXISTS fail_second_statistic`)

	replacement := stochasticProjectionTestWrite("default", 1, 200, `{"range":"replacement"}`)
	if published, err := s.SaveStochasticProjection(replacement); err == nil || published {
		t.Fatalf("partial replacement: published=%v err=%v", published, err)
	}
	snapshot, served, err := s.ReadStochasticProjection("default", "stochastic", 1, original.EvaluationsJSON)
	if err != nil || !served {
		t.Fatalf("read original range: served=%v err=%v", served, err)
	}
	if len(snapshot.Statistics) != 2 || snapshot.Statistics[0].P50 != 100 || snapshot.Statistics[1].P50 != 100 {
		t.Fatalf("partial write changed original statistics: %+v", snapshot.Statistics)
	}
	if !reflect.DeepEqual(snapshot.Outputs, original.Outputs) {
		t.Fatalf("partial write changed original evaluations: %+v", snapshot.Outputs)
	}
	if snapshot.State.TrialCount != 400 || snapshot.State.StochasticSeed == nil || *snapshot.State.StochasticSeed != 42 || snapshot.State.StochEvaluationsJSON != original.EvaluationsJSON {
		t.Fatalf("partial write changed completion state: %+v", snapshot.State)
	}

	stale := replacement
	stale.Revision++
	if published, err := s.SaveStochasticProjection(stale); err != nil || published {
		t.Fatalf("stale revision: published=%v err=%v", published, err)
	}
	// The forced failure trigger has served its rollback check; drop it
	// before verifying that new parameters replace the stored range.
	if _, err := s.db.DB.Exec(`DROP TRIGGER IF EXISTS fail_second_statistic`); err != nil {
		t.Fatal(err)
	}
	otherCount := replacement
	otherCount.TrialCount = 3
	if published, err := s.SaveStochasticProjection(otherCount); err != nil || !published {
		t.Fatalf("replacement count rejected: published=%v err=%v", published, err)
	}
	otherSeed := int64(7)
	otherCount.Seed = &otherSeed
	if published, err := s.SaveStochasticProjection(otherCount); err != nil || !published {
		t.Fatalf("replacement seed rejected: published=%v err=%v", published, err)
	}
	stored, err := s.GetProjectionState()
	if err != nil {
		t.Fatal(err)
	}
	if stored.TrialCount != 3 || stored.StochasticSeed == nil || *stored.StochasticSeed != 7 || stored.StochEvaluationsJSON != `{"range":"replacement"}` {
		t.Fatalf("stored range does not record the last build: %+v", stored)
	}
}

func TestReadStochasticProjectionConcurrentPublicationIsConsistent(t *testing.T) {
	s, original := seedStochasticProjectionTest(t)
	done := make(chan struct{})
	type observation struct {
		count int
		err   error
	}
	readDone := make(chan observation, 1)
	go func() {
		count := 0
		for {
			select {
			case <-done:
				readDone <- observation{count: count}
				return
			default:
			}
			snapshot, served, err := s.ReadStochasticProjection("default", "stochastic", 1, original.EvaluationsJSON)
			if err != nil {
				readDone <- observation{err: err}
				return
			}
			if !served {
				readDone <- observation{err: fmt.Errorf("published range disappeared")}
				return
			}
			if snapshot.State.Revision != 1 || len(snapshot.Statistics) != 2 || len(snapshot.ProjectionDates) != 2 {
				readDone <- observation{err: fmt.Errorf("incomplete snapshot: %+v", snapshot)}
				return
			}
			want := snapshot.Statistics[0].P50
			if want != 100 && want != 200 {
				readDone <- observation{err: fmt.Errorf("unexpected statistic %v", want)}
				return
			}
			if !reflect.DeepEqual(snapshot.Outputs, stochasticEvaluationTestOutputs("default", 1, want)) {
				readDone <- observation{err: fmt.Errorf("mixed evaluation snapshot: %+v", snapshot.Outputs)}
				return
			}
			for _, stat := range snapshot.Statistics {
				if stat.P50 != want {
					readDone <- observation{err: fmt.Errorf("mixed range: evaluation=%v statistic=%v", want, stat.P50)}
					return
				}
			}
			count++
		}
	}()

	for iteration := 0; iteration < 100; iteration++ {
		value := 100.0
		if iteration%2 == 0 {
			value = 200
		}
		write := stochasticProjectionTestWrite("default", 1, value, original.EvaluationsJSON)
		if published, err := s.SaveStochasticProjection(write); err != nil || !published {
			close(done)
			t.Fatalf("publish iteration %d: published=%v err=%v", iteration, published, err)
		}
	}
	close(done)
	select {
	case result := <-readDone:
		if result.err != nil {
			t.Fatal(result.err)
		}
		if result.count == 0 {
			t.Fatal("concurrent reader observed no complete range")
		}
	case <-time.After(10 * time.Second):
		t.Fatal("concurrent range reader did not finish")
	}
}
