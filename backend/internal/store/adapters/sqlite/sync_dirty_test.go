package sqlite

import (
	"testing"

	"github.com/simhozebs/net-worth-estimator/backend/internal/store"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

func TestApplySyncDirtiesProjectionAtomically(t *testing.T) {
	database := openSQLiteStore(t)
	seedAccount(t, database, "checking")
	state, err := database.GetProjectionState()
	if err != nil {
		t.Fatal(err)
	}
	published, err := database.SaveDeterministicProjection(store.DeterministicProjectionWrite{
		StateID: state.ID, Revision: state.Revision, EvaluationsJSON: `{}`,
	})
	if err != nil || !published {
		t.Fatalf("publish = %v %v", published, err)
	}
	if _, _, served, err := database.ReadDeterministicProjection(state.ID, state.Revision); err != nil || !served {
		t.Fatalf("clean projection not readable before sync: served=%v err=%v", served, err)
	}
	summary, err := database.ApplySync([]SyncCheckpoint{{
		AccountID: "checking", Balance: 500, Source: SourceBankSync, Provider: ProviderSimpleFIN, ObservedAt: 1785628800,
	}}, nil)
	if err != nil || summary.CheckpointsInserted != 1 {
		t.Fatalf("sync = %+v, err %v", summary, err)
	}
	after, err := database.GetProjectionState()
	if err != nil {
		t.Fatal(err)
	}
	if !after.Dirty || after.Revision != state.Revision+1 {
		t.Fatalf("sync did not dirty projection: before %+v after %+v", state, after)
	}
	if _, _, served, err := database.ReadDeterministicProjection(state.ID, state.Revision); err != nil || served {
		t.Fatalf("stale clean projection still readable after sync: served=%v err=%v", served, err)
	}
}

func TestApplySyncObservationOnlyKeepsProjectionClean(t *testing.T) {
	database := openSQLiteStore(t)
	seedAccount(t, database, "checking")
	state, err := database.GetProjectionState()
	if err != nil {
		t.Fatal(err)
	}
	published, err := database.SaveDeterministicProjection(store.DeterministicProjectionWrite{
		StateID: state.ID, Revision: state.Revision, EvaluationsJSON: `{}`,
	})
	if err != nil || !published {
		t.Fatalf("publish = %v %v", published, err)
	}
	summary, err := database.ApplySync(nil, []BankDirective{{Observe: &BankObservation{
		Keys:  bankKeys(ProviderSimpleFIN, "bridge-checking", "unknown"),
		Facts: types.TransactionFacts{Description: "observe", Amount: "1", Currency: "USD"},
	}}})
	if err != nil {
		t.Fatalf("observe sync: %v", err)
	}
	if summary != (SyncApplySummary{}) {
		t.Fatalf("observe sync counted: %+v", summary)
	}
	after, err := database.GetProjectionState()
	if err != nil {
		t.Fatal(err)
	}
	if after.Dirty || after.Revision != state.Revision {
		t.Fatalf("observation-only sync dirtied projection: before %+v after %+v", state, after)
	}
	if _, _, served, err := database.ReadDeterministicProjection(state.ID, state.Revision); err != nil || !served {
		t.Fatalf("clean projection lost after observation-only sync: served=%v err=%v", served, err)
	}
}

func TestDeleteSyncCheckpointsDirtiesProjectionAtomically(t *testing.T) {
	database := openSQLiteStore(t)
	seedAccount(t, database, "checking")
	summary, err := database.ApplySync([]SyncCheckpoint{{
		AccountID: "checking", Balance: 500, Source: SourceBankSync, Provider: ProviderSimpleFIN, ObservedAt: 1785628800,
	}}, nil)
	if err != nil || summary.CheckpointsInserted != 1 {
		t.Fatalf("seed sync = %+v, err %v", summary, err)
	}
	state, err := database.GetProjectionState()
	if err != nil {
		t.Fatal(err)
	}
	// The seed sync dirtied; publish at the current revision to get clean.
	published, err := database.SaveDeterministicProjection(store.DeterministicProjectionWrite{
		StateID: state.ID, Revision: state.Revision, EvaluationsJSON: `{}`,
	})
	if err != nil || !published {
		t.Fatalf("publish = %v %v", published, err)
	}
	cleanRevision := state.Revision
	if _, _, served, err := database.ReadDeterministicProjection(state.ID, cleanRevision); err != nil || !served {
		t.Fatalf("clean projection not readable before delete: served=%v err=%v", served, err)
	}
	deleted, err := database.DeleteSyncCheckpoints([]SyncCheckpointKey{{
		AccountID: "checking", ObservedAt: 1785628800, Provider: ProviderSimpleFIN,
	}})
	if err != nil || deleted != 1 {
		t.Fatalf("delete = %d, err %v", deleted, err)
	}
	after, err := database.GetProjectionState()
	if err != nil {
		t.Fatal(err)
	}
	if !after.Dirty || after.Revision != cleanRevision+1 {
		t.Fatalf("delete did not dirty projection: clean rev %d after %+v", cleanRevision, after)
	}
	if _, _, served, err := database.ReadDeterministicProjection(state.ID, cleanRevision); err != nil || served {
		t.Fatalf("stale clean projection still readable after delete: served=%v err=%v", served, err)
	}
}
