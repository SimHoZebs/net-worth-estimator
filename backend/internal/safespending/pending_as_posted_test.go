package safespending

import (
	"testing"

	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

// Production shape: a bank checkpoint reports posted cash below available
// cash, and real pending credit and debit authorizations occurred before the
// checkpoint instant. Pending is treated as posted once per movement relative
// to the checkpoint, nothing is reconstructed from the posted-versus-available
// gap, no exactness gate applies, and the bank snapshot is preserved. Stored
// pending status and financial data are not rewritten.
func TestProductionPendingBeforeCheckpointPublishesAvailableSnapshot(t *testing.T) {
	checkpointAt := stamp("2026-11-28T15:49:00Z")
	m := &types.FinancialModel{
		Accounts: []types.Account{{ID: "checking", Name: "Checking", Kind: types.AccountKindCash, Enabled: true}},
		Checkpoints: []types.Checkpoint{{
			AccountID: "checking", Balance: 345.33, AvailableBalance: ptr(4765.88), ObservedAt: checkpointAt,
		}},
	}
	pendingCredit := types.Transaction{
		ID: "pending-credit", Name: "pending credit", Source: "banksync",
		Destinations: []string{"checking"}, Amount: fixed(100),
		TransactionTime: stamp("2026-11-28T12:00:00Z"), Pending: true,
	}
	pendingDebit := types.Transaction{
		ID: "pending-debit", Name: "pending debit", Source: "banksync",
		SourceAccountID: ptr("checking"), Amount: fixed(50),
		TransactionTime: stamp("2026-11-28T13:00:00Z"), Pending: true,
	}
	pendingDebitSecond := types.Transaction{
		ID: "pending-debit-second", Name: "pending debit second", Source: "banksync",
		SourceAccountID: ptr("checking"), Amount: fixed(25),
		TransactionTime: stamp("2026-11-28T14:00:00Z"), Pending: true,
	}
	original := []types.Transaction{pendingCredit, pendingDebit, pendingDebitSecond}
	m.Transactions = append([]types.Transaction{}, original...)

	s := BuildAtCut(m, &types.SafeSpendingSettings{SpendingAccountIDs: []string{"checking"}}, stamp("2026-11-28T16:00:00Z"))

	// Current cash publishes regardless of payday evidence; no gap or
	// exactness reason applies to it.
	assertMoney(t, s.CheckingAvailable, 4765.88)
	for _, r := range s.Reasons {
		if r == ReasonPostedAmountUnavailable || r == ReasonPostedRoutingUnknown || r == ReasonIncomeUnavailable {
			t.Fatalf("cash evidence reason %v", s.Reasons)
		}
	}
	if len(s.Baselines) != 1 || s.Baselines[0].Basis != "available" || s.Baselines[0].Status != "available" {
		t.Fatalf("baseline %+v", s.Baselines)
	}
	assertMoney(t, s.Baselines[0].PostedBalance, 345.33)
	assertMoney(t, s.Baselines[0].AvailableBalance, 4765.88)
	// No gap inference: the posted-versus-available difference is not consumed.
	if len(m.Transactions) != 3 || !m.Transactions[0].Pending || !m.Transactions[1].Pending || !m.Transactions[2].Pending {
		t.Fatalf("stored pending status mutated: %+v", m.Transactions)
	}
	if m.Transactions[0].Amount.Config["expression"] != "100" {
		t.Fatalf("stored amount mutated: %+v", m.Transactions[0].Amount)
	}
}

// Settle once across canonical chronology. domain.TransactionInstant applies a
// bank row at posted time, but checkpoint coverage uses stable occurred time.
// A movement occurring at or before the checkpoint is already in the bank
// snapshot; its later posted record must not replay onto it, even when the
// checkpoint sits between the occurred and posted timestamps. The pending
// record of the same movement counts no differently from a posted one, and
// visibility at the cut still requires posted time.
func TestSettleOnceCheckpointCoverageUsesStableOccurredTime(t *testing.T) {
	occurred := stamp("2026-11-28T12:00:00Z")
	checkpointAt := stamp("2026-11-28T15:49:00Z")
	postedAt := stamp("2026-11-28T16:30:00Z")
	cut := stamp("2026-11-28T17:00:00Z")
	checkpoint := types.Checkpoint{AccountID: "checking", Balance: 345.33, AvailableBalance: ptr(4765.88), ObservedAt: checkpointAt}

	newModel := func(pending bool) *types.FinancialModel {
		tx := types.Transaction{
			ID: "credit", Name: "credit", Source: "banksync",
			Destinations: []string{"checking"}, Amount: fixed(100),
			TransactionTime: occurred, PostedTime: postedAt, Enabled: !pending, Pending: pending,
		}
		return &types.FinancialModel{
			Accounts:     []types.Account{{ID: "checking", Name: "Checking", Kind: types.AccountKindCash, Enabled: true}},
			Checkpoints:  []types.Checkpoint{checkpoint},
			Transactions: []types.Transaction{tx},
		}
	}
	settings := &types.SafeSpendingSettings{SpendingAccountIDs: []string{"checking"}}

	// Crossing checkpoint: occurred before, posted after. Snapshot is preserved.
	posted := BuildAtCut(newModel(false), settings, cut)
	assertMoney(t, posted.CheckingAvailable, 4765.88)
	// Same movement recorded pending at the same occurred instant counts no
	// differently and still not twice.
	pending := BuildAtCut(newModel(true), settings, cut)
	assertMoney(t, pending.CheckingAvailable, 4765.88)
	// At the historical cut before the posted time, the posted record is not
	// yet visible; the pending record at that instant would be.
	beforePosted := BuildAtCut(newModel(false), settings, postedAt-1)
	assertMoney(t, beforePosted.CheckingAvailable, 4765.88)
}

// Pending and posted movements occurring after the checkpoint replay onto the
// snapshot exactly once each. Source and destination legs net once.
func TestPendingAndPostedAfterCheckpointReplayOnce(t *testing.T) {
	checkpointAt := stamp("2026-11-28T15:49:00Z")
	occurred := stamp("2026-11-28T16:00:00Z")
	m := &types.FinancialModel{
		Accounts:    []types.Account{{ID: "checking", Name: "Checking", Kind: types.AccountKindCash, Enabled: true}},
		Checkpoints: []types.Checkpoint{{AccountID: "checking", Balance: 345.33, AvailableBalance: ptr(4765.88), ObservedAt: checkpointAt}},
	}
	debit := types.Transaction{ID: "d", Name: "d", Source: "banksync", SourceAccountID: ptr("checking"), Amount: fixed(50), TransactionTime: occurred, Pending: true}
	credit := types.Transaction{ID: "c", Name: "c", Source: "banksync", Destinations: []string{"checking"}, Amount: fixed(100), TransactionTime: occurred, PostedTime: occurred, Enabled: true}
	m.Transactions = []types.Transaction{debit, credit}

	s := BuildAtCut(m, &types.SafeSpendingSettings{SpendingAccountIDs: []string{"checking"}}, occurred+3600)
	assertMoney(t, s.CheckingAvailable, 4765.88-50+100)
	if !m.Transactions[0].Pending {
		t.Fatalf("stored pending status mutated: %+v", m.Transactions[0])
	}
}

// A pending claim superseded by its posted winner counts once.
func TestPendingSupersededByPostedWinnerCountsOnce(t *testing.T) {
	checkpointAt := stamp("2026-11-28T15:49:00Z")
	occurred := stamp("2026-11-28T16:00:00Z")
	claim := types.TransactionClaim{ScheduleID: "salary", OccurrenceDate: "2026-11-30"}
	m := &types.FinancialModel{
		Accounts:    []types.Account{{ID: "checking", Name: "Checking", Kind: types.AccountKindCash, Enabled: true}},
		Checkpoints: []types.Checkpoint{{AccountID: "checking", Balance: 345.33, AvailableBalance: ptr(4765.88), ObservedAt: checkpointAt}},
		Schedules: []types.Schedule{{
			ID: "salary", Name: "salary", Destinations: []string{"checking"}, Amount: fixed(100),
			Recurrence: types.Recurrence{Unit: types.RecurrenceMonth, Interval: 1, MonthlyMode: types.RecurrenceMonthlyByDate},
			StartDate:  "2026-11-30", Enabled: true,
		}},
	}
	pending := types.Transaction{ID: "p", Name: "p", Source: "banksync", Destinations: []string{"checking"}, Amount: fixed(100), TransactionTime: occurred, Pending: true, Claim: &claim}
	posted := types.Transaction{ID: "q", Name: "q", Source: "banksync", Destinations: []string{"checking"}, Amount: fixed(100), TransactionTime: occurred, PostedTime: occurred + 60, Enabled: true, Claim: &claim}
	m.Transactions = []types.Transaction{pending, posted}

	s := BuildAtCut(m, &types.SafeSpendingSettings{SpendingAccountIDs: []string{"checking"}}, occurred+3600)
	// The posted winner replays +100 once; the pending duplicate is dropped.
	assertMoney(t, s.CheckingAvailable, 4765.88+100)
	if len(m.Transactions) != 2 || !m.Transactions[0].Pending {
		t.Fatalf("stored lifecycle mutated: %+v", m.Transactions)
	}
}

// Genuine unknown amount or routing evidence is preserved: no delta is
// invented, cash stays unknown, and stored data is unchanged.
func TestUnknownPendingAmountOrRoutingLeavesCashUnknown(t *testing.T) {
	checkpointAt := stamp("2026-11-28T15:49:00Z")
	occurred := stamp("2026-11-28T16:00:00Z")
	settings := &types.SafeSpendingSettings{SpendingAccountIDs: []string{"checking"}}

	unknownAmount := types.Transaction{
		ID: "u", Name: "u", Source: "banksync", SourceAccountID: ptr("checking"),
		Amount: types.TransactionAmountResolution{Resolver: "unavailable"}, TransactionTime: occurred, Pending: true,
	}
	m := &types.FinancialModel{
		Accounts:     []types.Account{{ID: "checking", Name: "Checking", Kind: types.AccountKindCash, Enabled: true}},
		Checkpoints:  []types.Checkpoint{{AccountID: "checking", Balance: 345.33, AvailableBalance: ptr(4765.88), ObservedAt: checkpointAt}},
		Transactions: []types.Transaction{unknownAmount},
	}
	s := BuildAtCut(m, settings, occurred+3600)
	if s.CheckingAvailable != nil || !containsReason(s.Reasons, ReasonPostedAmountUnavailable) {
		t.Fatalf("unknown pending amount invented a delta: %+v", s)
	}
	if s.Baselines[0].Status != "available" || len(s.Baselines[0].Reasons) != 0 {
		t.Fatalf("baseline evidence rewritten: %+v", s.Baselines)
	}

	unknownRouting := types.Transaction{
		ID: "r", Name: "r", Source: "banksync", SourceAccountID: ptr("checking"),
		Destinations: []string{"checking", "elsewhere"}, Amount: fixed(100), TransactionTime: occurred, Pending: true,
	}
	m.Transactions = []types.Transaction{unknownRouting}
	s = BuildAtCut(m, settings, occurred+3600)
	if s.CheckingAvailable != nil || !containsReason(s.Reasons, ReasonPostedRoutingUnknown) {
		t.Fatalf("unknown pending routing invented a delta: %+v", s)
	}
}

func containsReason(reasons []string, want string) bool {
	for _, r := range reasons {
		if r == want {
			return true
		}
	}
	return false
}

// A pending claim after a posted-only checkpoint with a 100 hold against a
// 100 bill debits exactly once: the pending movement replays into cash once
// and the uncovered remaining portion of the bill is zero. Full 100 is
// forecast once only when the pending movement is not in starting cash.
func TestPendingClaimAfterPostedOnlyCheckpointDebitsOnce(t *testing.T) {
	account := "checking"
	cpAt := stamp("2026-11-14T20:00:00Z")
	occurred := stamp("2026-11-15T09:00:00Z")
	cut := stamp("2026-11-15T12:00:00Z")
	m := &types.FinancialModel{
		Accounts: []types.Account{{ID: account, Name: "Checking", Kind: types.AccountKindCash, Enabled: true, DisplayBasis: types.DisplayBasisPosted}},
		Checkpoints: []types.Checkpoint{{
			AccountID: account, Balance: 1000, AvailableBalance: nil, ObservedAt: cpAt,
		}},
		Schedules: []types.Schedule{bill("x", "2026-11-15", 100)},
	}
	claim := types.TransactionClaim{ScheduleID: "x", OccurrenceDate: "2026-11-15"}
	hold := types.Transaction{
		ID: "hold", Name: "hold", Source: "banksync",
		SourceAccountID: ptr(account), Amount: fixed(100),
		TransactionTime: occurred, Pending: true, Claim: &claim,
	}
	m.Transactions = []types.Transaction{hold}
	settings := &types.SafeSpendingSettings{SpendingAccountIDs: []string{account}, TransactionIDs: []string{"x"}}

	s := BuildAtCut(m, settings, cut)

	// Posted-only snapshot 1000, pending -100 replayed once, no reserved
	// remainder: exactly one 100 debit.
	// Posted-only snapshot 1000, pending -100 replayed once, no reserved
	// remainder; a single 100 debit total.
	assertMoney(t, s.CheckingAvailable, 900)
	assertMoney(t, s.PrePaydayBills, 0)
	assertMoney(t, s.PaidByPayday, 0)
	if len(s.Bills) != 1 || s.Bills[0].Status != "pending" {
		t.Fatalf("bill %+v", s.Bills)
	}
	if got := safeMoneyValue(s.Bills[0].UncoveredHold); got != 0 {
		t.Fatalf("uncovered hold %v", got)
	}
	if !m.Transactions[0].Pending {
		t.Fatalf("stored pending status mutated: %+v", m.Transactions[0])
	}
}

func safeMoneyValue(v *float64) float64 {
	if v == nil {
		return 0
	}
	return *v
}
