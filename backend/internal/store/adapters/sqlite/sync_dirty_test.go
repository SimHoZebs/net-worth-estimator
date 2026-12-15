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
	summary, err := database.ApplySync([]store.SyncCheckpoint{{
		AccountID: "checking", Balance: 500, Source: store.SourceBankSync, Provider: store.ProviderSimpleFIN, ObservedAt: 1785628800,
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
	summary, err := database.ApplySync(nil, []store.BankDirective{{Observe: &store.BankObservation{
		Keys:  bankKeys(store.ProviderSimpleFIN, "bridge-checking", "unknown"),
		Facts: types.TransactionFacts{Description: "observe", Amount: "1", Currency: "USD"},
	}}})
	if err != nil {
		t.Fatalf("observe sync: %v", err)
	}
	if summary != (store.SyncApplySummary{}) {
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
	summary, err := database.ApplySync([]store.SyncCheckpoint{{
		AccountID: "checking", Balance: 500, Source: store.SourceBankSync, Provider: store.ProviderSimpleFIN, ObservedAt: 1785628800,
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
	deleted, err := database.DeleteSyncCheckpoints([]store.SyncCheckpointKey{{
		AccountID: "checking", ObservedAt: 1785628800, Provider: store.ProviderSimpleFIN,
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

func TestApplySyncUnchangedLeavesProjectionCurrent(t *testing.T) {
	database := openSQLiteStore(t)
	seedAccount(t, database, "checking")
	checkpoint := store.SyncCheckpoint{
		AccountID: "checking", Balance: 500, Source: store.SourceBankSync, Provider: store.ProviderSimpleFIN, ObservedAt: 1785628800,
	}
	if summary, err := database.ApplySync([]store.SyncCheckpoint{checkpoint}, nil); err != nil || summary.CheckpointsInserted != 1 {
		t.Fatalf("seed sync = %+v, err %v", summary, err)
	}
	_, cleanRevision := publishCleanProjection(t, database)

	summary, err := database.ApplySync([]store.SyncCheckpoint{checkpoint}, nil)
	if err != nil {
		t.Fatalf("repeat sync: %v", err)
	}
	if summary.CheckpointsUpdated != 0 || summary.CheckpointsSkipped != 1 || summary.CheckpointsInserted != 0 {
		t.Fatalf("unchanged checkpoint must count as skipped, not updated: %+v", summary)
	}
	after, err := database.GetProjectionState()
	if err != nil {
		t.Fatal(err)
	}
	if after.Dirty || after.Revision != cleanRevision {
		t.Fatalf("unchanged sync moved the projection: clean rev %d after %+v", cleanRevision, after)
	}
	if _, _, served, err := database.ReadDeterministicProjection(after.ID, cleanRevision); err != nil || !served {
		t.Fatalf("clean projection must stay readable after unchanged sync: served=%v err=%v", served, err)
	}
}

func TestApplySyncVoidOnlyDirtiesProjection(t *testing.T) {
	database := openSQLiteStore(t)
	seedAccount(t, database, "prime_card")
	upsert := bankUpsertDirective(bankSeedTransaction("Corner Store", "prime_card", "42.10", true), store.ProviderSimpleFIN, "bridge-prime", "pend1")
	if first := applyDirectives(t, database, []store.BankDirective{upsert}); first.PendingInserted != 1 {
		t.Fatalf("seed hold = %+v", first)
	}
	loaded, err := database.LoadModel()
	if err != nil || len(loaded.Transactions) != 1 {
		t.Fatalf("rows = %+v, err %v", loaded, err)
	}
	holdID := loaded.Transactions[0].ID
	if _, err := database.CreateSchedule(types.Schedule{
		ID: "corner", Name: "Corner Store", Recurrence: types.Recurrence{Unit: types.RecurrenceMonth, Interval: 1, MonthlyMode: types.RecurrenceMonthlyByDate},
		StartDate: "2026-08-01", Enabled: true,
		Amount: types.TransactionAmountResolution{Resolver: "expression", Config: map[string]any{"expression": "42.10"}, Inputs: map[string]types.AmountInputBinding{}},
	}); err != nil {
		t.Fatalf("rule = %v", err)
	}
	if _, err := database.SetTransactionClaims([]types.TransactionClaimUpdate{{
		TransactionID: holdID,
		Claim:         types.TransactionClaim{ScheduleID: "corner", OccurrenceDate: "2026-08-01"},
	}}); err != nil {
		t.Fatalf("claim = %v", err)
	}
	_, cleanRevision := publishCleanProjection(t, database)

	summary, err := database.ApplySync(nil, []store.BankDirective{{Void: holdID}})
	if err != nil {
		t.Fatalf("void sync: %v", err)
	}
	if summary.PendingVoided != 1 {
		t.Fatalf("void-only summary = %+v", summary)
	}
	after, err := database.GetProjectionState()
	if err != nil {
		t.Fatal(err)
	}
	if !after.Dirty || after.Revision != cleanRevision+1 {
		t.Fatalf("void-only sync must dirty exactly once: clean rev %d after %+v", cleanRevision, after)
	}
}

func TestApplySyncAutoClaimSweepDirtiesExactlyOnce(t *testing.T) {
	database := openSQLiteStore(t)
	seedAccount(t, database, "checking")
	checking := "checking"
	settled := types.Transaction{
		Name:            "Rent",
		Source:          store.SourceBankSync,
		SourceAccountID: &checking,
		Amount:          autoClaimAmount("1000"),
		PostedTime:      autoClaimNoon("2026-03-01"),
		TransactionTime: autoClaimNoon("2026-03-01"),
		Enabled:         true,
	}
	if summary, err := database.ApplySync(nil, []store.BankDirective{bankUpsertDirective(settled, store.ProviderSimpleFIN, "bridge-checking", "post-mar")}); err != nil || summary.SettledInserted != 1 {
		t.Fatalf("seed settled = %+v, err %v", summary, err)
	}
	if _, err := database.CreateSchedule(autoClaimSchedule("rent", "checking")); err != nil {
		t.Fatalf("schedule = %v", err)
	}
	_, cleanRevision := publishCleanProjection(t, database)

	// A write-free sync whose sweep claims the seeded row bumps once.
	if summary, err := database.ApplySync(nil, nil); err != nil || summary != (store.SyncApplySummary{}) {
		t.Fatalf("sweep-only sync = %+v, err %v", summary, err)
	}
	afterSweep, err := database.GetProjectionState()
	if err != nil {
		t.Fatal(err)
	}
	if !afterSweep.Dirty || afterSweep.Revision != cleanRevision+1 {
		t.Fatalf("sweep-only sync must dirty exactly once: clean rev %d after %+v", cleanRevision, afterSweep)
	}
	loaded, err := database.LoadModel()
	if err != nil || len(loaded.Transactions) != 1 {
		t.Fatalf("rows = %+v, err %v", loaded, err)
	}
	if loaded.Transactions[0].Claim == nil {
		t.Fatalf("sweep did not claim the seeded row: %+v", loaded.Transactions[0])
	}

	// A sync that inserts a claimable row and sweeps it also bumps once.
	_, cleanRevision = publishCleanProjection(t, database)
	next := settled
	next.PostedTime = autoClaimNoon("2026-04-01")
	next.TransactionTime = autoClaimNoon("2026-04-01")
	if summary, err := database.ApplySync(nil, []store.BankDirective{bankUpsertDirective(next, store.ProviderSimpleFIN, "bridge-checking", "post-apr")}); err != nil || summary.SettledInserted != 1 {
		t.Fatalf("insert sync = %+v, err %v", summary, err)
	}
	afterInsert, err := database.GetProjectionState()
	if err != nil {
		t.Fatal(err)
	}
	if !afterInsert.Dirty || afterInsert.Revision != cleanRevision+1 {
		t.Fatalf("insert plus sweep must dirty exactly once: clean rev %d after %+v", cleanRevision, afterInsert)
	}
	loaded, err = database.LoadModel()
	if err != nil {
		t.Fatal(err)
	}
	claimed := 0
	for _, transaction := range loaded.Transactions {
		if transaction.Claim != nil {
			claimed++
		}
	}
	if claimed != 2 {
		t.Fatalf("claimed rows = %d, want both settled rows claimed: %+v", claimed, loaded.Transactions)
	}
}
