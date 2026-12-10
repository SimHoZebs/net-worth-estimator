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
		Outputs:         stochasticEvaluationTestOutputs(stateID, revision, value),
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
	write := stochasticProjectionTestWrite("default", 1, 100, `{"range":"original"}`)
	if published, err := s.SaveStochasticProjection(write); err != nil || !published {
		stored, _ := s.GetProjectionState()
		t.Fatalf("seed stochastic projection: published=%v err=%v state=%+v write=%+v", published, err, stored, write)
	}
	return s, write
}

func TestSaveStochasticProjectionRollsBackPartialWrite(t *testing.T) {
	s, original := seedStochasticProjectionTest(t)
	if _, err := s.db.DB.Exec(`CREATE TRIGGER fail_second_output
		BEFORE INSERT ON evaluation_outputs
		WHEN NEW.instance_id = 'netWorthThreshold'
		BEGIN SELECT RAISE(ABORT, 'forced output failure'); END`); err != nil {
		t.Fatal(err)
	}
	defer s.db.DB.Exec(`DROP TRIGGER IF EXISTS fail_second_output`)

	replacement := stochasticProjectionTestWrite("default", 1, 200, `{"range":"replacement"}`)
	if published, err := s.SaveStochasticProjection(replacement); err == nil || published {
		t.Fatalf("partial replacement: published=%v err=%v", published, err)
	}
	snapshot, served, err := s.ReadStochasticProjection("default", "stochastic", 1, original.EvaluationsJSON)
	if err != nil || !served {
		t.Fatalf("read original range: served=%v err=%v", served, err)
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
	if _, err := s.db.DB.Exec(`DROP TRIGGER IF EXISTS fail_second_output`); err != nil {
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
			if snapshot.State.Revision != 1 || len(snapshot.Outputs) != len(types.EvaluationTypeOrder) {
				readDone <- observation{err: fmt.Errorf("incomplete snapshot: %+v", snapshot)}
				return
			}
			consistent := reflect.DeepEqual(snapshot.Outputs, stochasticEvaluationTestOutputs("default", 1, 100)) ||
				reflect.DeepEqual(snapshot.Outputs, stochasticEvaluationTestOutputs("default", 1, 200))
			if !consistent {
				readDone <- observation{err: fmt.Errorf("mixed evaluation snapshot: %+v", snapshot.Outputs)}
				return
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
