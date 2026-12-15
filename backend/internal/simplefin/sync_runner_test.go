package simplefin

import (
	"context"
	"testing"
	"time"

	"github.com/simhozebs/net-worth-estimator/backend/internal/store"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

// Representative sync scenarios through the production entry point:
// runner.Sync with a stubbed fetch, so provisioning, stale filtering, the
// adapter's checkpoint re-resolution, no-op checkpoint pruning, and the
// lookback window all run exactly as in production. The matcher-level
// cases stay in reconcile_test.go.

func newFeedRunner(t *testing.T, database store.Store, feed **AccountSet) *Runner {
	t.Helper()
	runner := NewRunner(database, Config{}, nil)
	runner.now = func() time.Time { return time.Unix(1773144000, 0).UTC() }
	runner.fetch = func(context.Context, time.Time, time.Time) (*AccountSet, error) {
		return *feed, nil
	}
	return runner
}

func mustSync(t *testing.T, runner *Runner) {
	t.Helper()
	if err := runner.Sync(context.Background()); err != nil {
		t.Fatalf("sync: %v", err)
	}
}

func onlyBankRow(t *testing.T, database store.Store) store.BankRow {
	t.Helper()
	bank, err := database.LoadBankTransactions()
	if err != nil || len(bank) != 1 {
		t.Fatalf("bank rows = %+v, err %v, want exactly one", bank, err)
	}
	return bank[0]
}

func TestRunnerSyncSameKeySettlement(t *testing.T) {
	const occurred = int64(1773129600)
	const posted = int64(1773140400)
	database := openRunnerStore(t)
	seedFlowChecking(t, database)
	feed := pendingFlowFeed("auth1", occurred)
	runner := newFeedRunner(t, database, &feed)
	mustSync(t, runner)
	hold := onlyBankRow(t, database)
	if !hold.Transaction.Pending || hold.Transaction.PostedTime != 0 {
		t.Fatalf("pending seed = %+v, want a pending hold with no posted date", hold.Transaction)
	}

	feed = settledFlowFeedWithoutTransactedAt("auth1", posted)
	mustSync(t, runner)
	row := onlyBankRow(t, database)
	if row.Transaction.ID != hold.Transaction.ID || row.Transaction.Pending || row.Transaction.Void || !row.Transaction.Enabled {
		t.Fatalf("same-key settlement = %+v, want the hold settled in place under its id", row.Transaction)
	}
	if row.Transaction.TransactionTime != occurred || row.Transaction.PostedTime != posted {
		t.Fatalf("settled dates = %d/%d, want occurred %d posted %d", row.Transaction.TransactionTime, row.Transaction.PostedTime, occurred, posted)
	}
	if len(row.Keys) != 1 || row.Keys[0].TransactionID != "auth1" {
		t.Fatalf("settled keys = %+v, want the posted key auth1", row.Keys)
	}
}

func TestRunnerSyncVanishedHoldConversion(t *testing.T) {
	const occurred = int64(1773129600)
	const posted = int64(1773140400)
	database := openRunnerStore(t)
	seedFlowChecking(t, database)
	feed := pendingFlowFeed("auth1", occurred)
	runner := newFeedRunner(t, database, &feed)
	mustSync(t, runner)
	hold := onlyBankRow(t, database)

	// The posted charge arrives under a new id after the hold vanished:
	// the hold itself becomes the posted charge, keeping its UUID.
	feed = settledFlowFeedWithoutTransactedAt("post1", posted)
	mustSync(t, runner)
	row := onlyBankRow(t, database)
	if row.Transaction.ID != hold.Transaction.ID || row.Transaction.Pending || row.Transaction.Void || !row.Transaction.Enabled {
		t.Fatalf("conversion = %+v, want the hold converted in place under its id", row.Transaction)
	}
	if row.Transaction.TransactionTime != occurred || row.Transaction.PostedTime != posted {
		t.Fatalf("converted dates = %d/%d, want occurred %d posted %d", row.Transaction.TransactionTime, row.Transaction.PostedTime, occurred, posted)
	}
	if len(row.Keys) != 1 || row.Keys[0].TransactionID != "post1" {
		t.Fatalf("converted keys = %+v, want the posted key post1", row.Keys)
	}
}

func TestRunnerSyncSettledCorrection(t *testing.T) {
	const occurred = int64(1773129600)
	database := openRunnerStore(t)
	seedFlowChecking(t, database)
	feed := settledFlowFeedWithoutTransactedAt("post1", occurred)
	runner := newFeedRunner(t, database, &feed)
	mustSync(t, runner)
	seeded := onlyBankRow(t, database)

	if _, err := database.CreateSchedule(types.Schedule{
		ID: "groceries", Name: "Groceries", Recurrence: types.Recurrence{Unit: types.RecurrenceMonth, Interval: 1, MonthlyMode: types.RecurrenceMonthlyByDate},
		StartDate: "2026-03-01", Enabled: true,
		Amount: types.TransactionAmountResolution{Resolver: "expression", Config: map[string]any{"expression": "100.00"}, Inputs: map[string]types.AmountInputBinding{}},
	}); err != nil {
		t.Fatalf("rule = %v", err)
	}
	claimed, err := database.SetTransactionClaims([]types.TransactionClaimUpdate{{
		TransactionID: seeded.Transaction.ID,
		Claim:         types.TransactionClaim{ScheduleID: "groceries", OccurrenceDate: "2026-03-01"},
	}})
	if err != nil || len(claimed) != 1 {
		t.Fatalf("claim = %+v, err %v", claimed, err)
	}
	edited := claimed[0]
	edited.Name = "Owner edited grocer"
	edited, err = database.UpdateTransaction(edited)
	if err != nil {
		t.Fatalf("owner edit = %v", err)
	}

	later := settledFlowFeedWithoutTransactedAt("post1", occurred+3600)
	later.Accounts[0].Transactions[0].Amount = "-110.00"
	feed = later
	mustSync(t, runner)
	row := onlyBankRow(t, database)
	if row.Transaction.Name != "Owner edited grocer" {
		t.Fatalf("correction overwrote the owner name: %+v", row.Transaction)
	}
	if expression, _ := row.Transaction.Amount.Config["expression"].(string); expression != "110.00" {
		t.Fatalf("correction amount = %q, want the bank's 110.00", expression)
	}
	if row.Transaction.PostedTime != occurred+3600 {
		t.Fatalf("correction posted = %d, want %d", row.Transaction.PostedTime, occurred+3600)
	}
	if row.Transaction.Claim == nil || row.Transaction.Claim.ScheduleID != "groceries" {
		t.Fatalf("correction dropped the claim: %+v", row.Transaction.Claim)
	}
}

func TestRunnerSyncClaimedHoldRefresh(t *testing.T) {
	const occurred = int64(1773129600)
	database := openRunnerStore(t)
	seedFlowChecking(t, database)
	feed := pendingFlowFeed("auth1", occurred)
	runner := newFeedRunner(t, database, &feed)
	mustSync(t, runner)
	hold := onlyBankRow(t, database)

	if _, err := database.CreateSchedule(types.Schedule{
		ID: "groceries", Name: "Groceries", Recurrence: types.Recurrence{Unit: types.RecurrenceMonth, Interval: 1, MonthlyMode: types.RecurrenceMonthlyByDate},
		StartDate: "2026-03-01", Enabled: true,
		Amount: types.TransactionAmountResolution{Resolver: "expression", Config: map[string]any{"expression": "100.00"}, Inputs: map[string]types.AmountInputBinding{}},
	}); err != nil {
		t.Fatalf("rule = %v", err)
	}
	claimed, err := database.SetTransactionClaims([]types.TransactionClaimUpdate{{
		TransactionID: hold.Transaction.ID,
		Claim:         types.TransactionClaim{ScheduleID: "groceries", OccurrenceDate: "2026-03-01"},
	}})
	if err != nil || len(claimed) != 1 {
		t.Fatalf("claim = %+v, err %v", claimed, err)
	}
	edited := claimed[0]
	edited.Name = "Owner renamed hold"
	if _, err := database.UpdateTransaction(edited); err != nil {
		t.Fatalf("owner rename = %v", err)
	}

	// The same pending authorization refreshes through a full sync: the
	// claimed hold stays pending and enabled, keeps its occurred date and
	// claim, and the owner rename survives the bank re-delivery.
	feed = pendingFlowFeed("auth1", occurred)
	mustSync(t, runner)
	row := onlyBankRow(t, database)
	if !row.Transaction.Pending || row.Transaction.Void || row.Transaction.PostedTime != 0 {
		t.Fatalf("claimed refresh = %+v, want still pending with no posted date", row.Transaction)
	}
	if !row.Transaction.Enabled {
		t.Fatalf("claimed refresh disabled the hold: %+v", row.Transaction)
	}
	if row.Transaction.Name != "Owner renamed hold" {
		t.Fatalf("claimed refresh overwrote the owner name: %+v", row.Transaction)
	}
	if row.Transaction.TransactionTime != occurred {
		t.Fatalf("claimed refresh occurred = %d, want %d", row.Transaction.TransactionTime, occurred)
	}
	if row.Transaction.Claim == nil || row.Transaction.Claim.ScheduleID != "groceries" {
		t.Fatalf("claimed refresh dropped the claim: %+v", row.Transaction.Claim)
	}
}

// The adapter re-resolves every emitted checkpoint against the resolved
// links: an account the resolved map does not name (a stale link whose
// model account is gone) contributes no checkpoint, and no checkpoint
// ever reaches apply with an empty account.
func TestBridgeAdapterTranslateDropsUnresolvedCheckpoints(t *testing.T) {
	database := openRunnerStore(t)
	seedFlowChecking(t, database)
	set := &AccountSet{Accounts: []Account{
		{ID: "bridge-checking", ConnID: testConnID, Name: "Checking", Currency: "USD", Balance: "1000.00", BalanceDate: 1773133200},
		{ID: "bridge-other", ConnID: testConnID, Name: "Other", Currency: "USD", Balance: "50.00", BalanceDate: 1773133200},
	}}
	adapter := bridgeAdapter{runner: NewRunner(database, Config{}, nil)}
	resolved := map[string]string{testAccountKey("bridge-checking"): "checking"}
	checkpoints, _, _, err := adapter.Translate(context.Background(), database, set, resolved, time.Unix(1773144000, 0).UTC())
	if err != nil {
		t.Fatalf("translate: %v", err)
	}
	if len(checkpoints) != 1 || checkpoints[0].AccountID != "checking" {
		t.Fatalf("checkpoints = %+v, want only the resolved checking checkpoint", checkpoints)
	}
}

// A provisioned account is a projection input even when translation skips
// everything for it: a non-USD bridge account contributes no checkpoint
// and no transactions, yet provisioning it must dirty the projection
// exactly once, folded into the sync's single dirty decision.
func TestRunnerSyncNonUSDProvisionedAccountDirtiesOnce(t *testing.T) {
	database := openRunnerStore(t)
	if err := database.InitializeModel(); err != nil {
		t.Fatal(err)
	}
	feed := &AccountSet{Accounts: []Account{{
		ID: "bridge-eur", ConnID: testConnID, Name: "Euro Account", Currency: "EUR",
		Balance: "10.00", BalanceDate: 1773133200,
	}}}
	runner := newFeedRunner(t, database, &feed)
	before, err := database.GetProjectionState()
	if err != nil {
		t.Fatal(err)
	}
	mustSync(t, runner)
	after, err := database.GetProjectionState()
	if err != nil {
		t.Fatal(err)
	}
	if !after.Dirty || after.Revision != before.Revision+1 {
		t.Fatalf("non-USD provisioning must dirty exactly once: before %+v after %+v", before, after)
	}
	model, err := database.LoadModel()
	if err != nil {
		t.Fatal(err)
	}
	if len(model.Accounts) != 1 || len(model.Checkpoints) != 0 || len(model.Transactions) != 0 {
		t.Fatalf("model = %+v, want one provisioned account and nothing else", model)
	}
	// A repeat sync provisions nothing new and applies nothing: no bump.
	mustSync(t, runner)
	again, err := database.GetProjectionState()
	if err != nil {
		t.Fatal(err)
	}
	if again.Revision != after.Revision {
		t.Fatalf("repeat non-USD sync bumped the projection: %+v -> %+v", after, again)
	}
}

// USD provisioning plus its checkpoint and transactions are one sync, so
// they share a single dirty bump rather than one for provisioning and one
// for apply.
func TestRunnerSyncUSDProvisioningDirtiesExactlyOnce(t *testing.T) {
	database := openRunnerStore(t)
	if err := database.InitializeModel(); err != nil {
		t.Fatal(err)
	}
	feed := &AccountSet{Accounts: []Account{{
		ID: "bridge-checking", ConnID: testConnID, Name: "Checking", Currency: "USD",
		Balance: "1000.00", BalanceDate: 1773133200,
	}}}
	runner := newFeedRunner(t, database, &feed)
	before, err := database.GetProjectionState()
	if err != nil {
		t.Fatal(err)
	}
	mustSync(t, runner)
	after, err := database.GetProjectionState()
	if err != nil {
		t.Fatal(err)
	}
	if !after.Dirty || after.Revision != before.Revision+1 {
		t.Fatalf("USD provisioning plus checkpoint must dirty exactly once: before %+v after %+v", before, after)
	}
	model, err := database.LoadModel()
	if err != nil {
		t.Fatal(err)
	}
	if len(model.Accounts) != 1 || len(model.Checkpoints) != 1 {
		t.Fatalf("model = %+v, want one provisioned account with its checkpoint", model)
	}
}
