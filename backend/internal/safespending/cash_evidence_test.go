package safespending

import (
	"slices"
	"testing"

	"github.com/simhozebs/net-worth-estimator/backend/internal/domain"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

func TestExactObservationCut(t *testing.T) {
	m := baseModel()
	m.Checkpoints[0].AvailableBalance = ptr(1608.05)
	m.Accounts = append(m.Accounts, types.Account{ID: "savings", Kind: "cash", Enabled: true})
	m.Checkpoints = append(m.Checkpoints, types.Checkpoint{AccountID: "savings", Balance: 200, AvailableBalance: ptr(200.0), ObservedAt: m.Checkpoints[0].ObservedAt})
	before := payment("before", 11, "2026-11-14T19:59:59Z")
	equal := payment("equal", 12, "2026-11-14T20:00:00Z")
	after := payment("after", 13, "2026-11-14T20:00:01Z")
	income := payment("income", 50, "2026-11-15T10:00:00Z")
	income.SourceAccountID = nil
	income.Destinations = []string{"checking"}
	transfer := payment("internal", 100, "2026-11-15T11:00:00Z")
	transfer.Destinations = []string{"savings"}
	m.Transactions = []types.Transaction{before, equal, after, income, transfer}
	s := BuildAtCut(m, withPayday(m, &types.SafeSpendingSettings{SpendingAccountIDs: []string{"checking", "savings"}}), domain.DayCloseUnix("2026-11-15"))
	// 1608.05 + 200 observed, minus 13 after the checkpoint, plus 50 external
	// income; the transfer moves 100 between selected accounts.
	assertMoney(t, s.CheckingAvailable, 1845.05)
	assertMoney(t, s.UnpaidByPayday, 0)
}

func TestCashAtStartNeverUsesFutureBaselineAndDoesNotReconstructEarlierBills(t *testing.T) {
	m := baseModel()
	// The only bill due before the cash cut is also before the payment period
	// that funds this cut, so it is not reconstructed into the ledger.
	earlier := bill("current-schedule", "2026-09-29", 2629.91)
	earlier.EndDate = ptr(types.IsoDate("2026-09-29"))
	m.Schedules = []types.Schedule{earlier}
	s := BuildAtCut(m, withPayday(m, nil), domain.DayCloseUnix("2026-10-19"))
	if s.Status != "missing" || s.CheckingAvailable != nil || len(s.Bills) != 0 || s.Baselines[0].ObservedAt != nil {
		t.Fatalf("historical %+v", s)
	}
	m.Checkpoints = append(m.Checkpoints, types.Checkpoint{AccountID: "checking", Balance: 800, AvailableBalance: ptr(800.0), ObservedAt: stamp("2026-10-18T20:00:00Z")})
	m.Transactions = []types.Transaction{payment("october", 10, "2026-10-19T12:00:00Z")}
	s = BuildAtCut(m, withPayday(m, nil), domain.DayCloseUnix("2026-10-19"))
	// 800 observed minus the 10 debit after the checkpoint.
	assertMoney(t, s.CheckingAvailable, 790)
	if len(s.Bills) != 0 {
		t.Fatalf("historical evidence %+v", s)
	}
}

func TestMissingAvailableBalanceFallsBackToPostedBalance(t *testing.T) {
	m := baseModel()
	m.Checkpoints[0].AvailableBalance = nil
	s := BuildAtCut(m, withPayday(m, nil), domain.DayCloseUnix("2026-11-15"))
	if s.Status != "available" || s.Baselines[0].Basis != "posted" {
		t.Fatalf("summary %+v", s)
	}
	if slices.Contains(s.Reasons, "available-balance-missing") {
		t.Fatalf("posted fallback wrongly flagged %+v", s)
	}
	assertMoney(t, s.CheckingAvailable, 1608.05)
	assertMoney(t, s.UnpaidByPayday, 0)
	m.Schedules = []types.Schedule{bill("utility", "2026-11-15", 15)}
	settlement := payment("after", 13, "2026-11-15T10:00:00Z")
	settlement.Claim = &types.TransactionClaim{ScheduleID: "utility", OccurrenceDate: "2026-11-15"}
	m.Transactions = []types.Transaction{settlement}
	s = BuildAtCut(m, withPayday(m, nil), domain.DayCloseUnix("2026-11-15"))
	// 1608.05 posted snapshot minus the 13 settlement after it.
	assertMoney(t, s.CheckingAvailable, 1595.05)
	assertMoney(t, s.UnpaidByPayday, 0)
	assertMoney(t, s.PaidByPayday, 13)
	if len(s.Bills) != 1 || s.Bills[0].Status != "paid" {
		t.Fatalf("settlement %+v", s)
	}
	unresolved := baseModel()
	unresolved.Checkpoints[0].AvailableBalance = nil
	dynamic := payment("dynamic", 0, "2026-11-15T09:00:00Z")
	dynamic.Amount = types.TransactionAmountResolution{Resolver: "expression", Config: map[string]any{"expression": "balance * .1"}, Inputs: map[string]types.AmountInputBinding{"balance": {Source: "provider", Provider: "account-balance", Arguments: map[string]any{"id": "checking"}}}}
	unresolved.Transactions = []types.Transaction{dynamic}
	s = BuildAtCut(unresolved, withPayday(unresolved, nil), domain.DayCloseUnix("2026-11-15"))
	if s.Status != "uncertain" || s.CheckingAvailable != nil {
		t.Fatalf("unresolved %+v", s)
	}
	m.Checkpoints = nil
	s = BuildAtCut(m, withPayday(m, nil), domain.DayCloseUnix("2026-11-15"))
	if s.Status != "missing" || s.CheckingAvailable != nil {
		t.Fatalf("missing %+v", s)
	}
}

func TestPendingAfterBaselineCountsOnceLikeSettledHold(t *testing.T) {
	for _, pending := range []bool{true, false} {
		m := baseModel()
		tx := payment("same-id", 100, "2026-11-15T09:00:00Z")
		tx.Pending = pending
		m.Transactions = []types.Transaction{tx}
		s := BuildAtCut(m, withPayday(m, nil), domain.DayCloseUnix("2026-11-15"))
		// Pending and posted movements are equivalent once per movement: a
		// movement occurring after the checkpoint replays onto cash. No
		// exactness gate or coverage inference applies.
		if s.Status != "available" {
			t.Fatalf("pending %v %+v", pending, s)
		}
		// 1244.43 available minus the 100 movement after the checkpoint.
		assertMoney(t, s.CheckingAvailable, 1144.43)
		assertMoney(t, s.UnpaidByPayday, 0)
	}
}

func TestOldMultiDestinationFactDoesNotPoisonObservedCash(t *testing.T) {
	m := baseModel()
	tx := payment("old-routing", 100, "2026-11-14T19:00:00Z")
	tx.Destinations = []string{"one", "two"}
	m.Transactions = []types.Transaction{tx}
	s := BuildAtCut(m, withPayday(m, nil), domain.DayCloseUnix("2026-11-15"))
	if s.Status != "available" || slices.Contains(s.Reasons, ReasonPostedRoutingUnknown) {
		t.Fatalf("old routing %+v", s)
	}
	assertMoney(t, s.CheckingAvailable, 1244.43)
	// A posted-only snapshot cannot cover a settlement after the snapshot.
	m.Checkpoints[0].AvailableBalance = nil
	m.Transactions[0].PostedTime = stamp("2026-11-14T21:00:00Z")
	s = BuildAtCut(m, withPayday(m, nil), domain.DayCloseUnix("2026-11-15"))
	if s.CheckingAvailable != nil || !slices.Contains(s.Reasons, ReasonPostedRoutingUnknown) {
		t.Fatalf("new routing %+v", s)
	}
}

func TestCashCutUsesCanonicalTransactionInstantNotPostedMetadata(t *testing.T) {
	m := baseModel()
	m.Checkpoints[0].AvailableBalance = ptr(1608.05)
	before := payment("before", 10, "2026-11-15T10:00:00Z")
	before.Source = "user"
	before.TransactionTime = stamp("2026-11-14T19:59:59Z")
	at := payment("at", 20, "2026-11-15T10:00:01Z")
	at.Source = "user"
	at.TransactionTime = stamp("2026-11-14T20:00:00Z")
	after := payment("after", 30, "2026-11-14T12:00:00Z")
	after.Source = "user"
	after.TransactionTime = stamp("2026-11-14T20:00:01Z")
	fallback := payment("fallback", 40, "2026-11-14T20:00:02Z")
	fallback.Source = "user"
	fallback.TransactionTime = 0
	m.Transactions = []types.Transaction{before, at, after, fallback}
	s := BuildAtCut(m, withPayday(m, nil), domain.DayCloseUnix("2026-11-15"))
	// 1608.05 minus the 30 and 40 movements that occurred after the checkpoint.
	assertMoney(t, s.CheckingAvailable, 1538.05)
}

func TestSameInstantExecutionOrderForKnownRecordedAmountDependencies(t *testing.T) {
	m := baseModel()
	m.Checkpoints[0].AvailableBalance = ptr(1608.05)
	first := payment("first", 10, "2026-11-15T09:00:00Z")
	first.ExecutionOrder = 1
	second := payment("second", 0, "2026-11-15T09:00:00Z")
	second.ExecutionOrder = 2
	second.Amount = types.TransactionAmountResolution{Resolver: "expression", Config: map[string]any{"expression": "previous * 2"}, Inputs: map[string]types.AmountInputBinding{"previous": {Source: "provider", Provider: "model-value", Arguments: map[string]any{"id": "first"}}}}
	m.Transactions = []types.Transaction{second, first}
	s := BuildAtCut(m, withPayday(m, nil), domain.DayCloseUnix("2026-11-15"))
	// 1608.05 minus 10, then 20 resolved from that first movement.
	assertMoney(t, s.CheckingAvailable, 1578.05)
}

func TestSamePostedInstantUsesTransactionTimeBeforeExecutionOrder(t *testing.T) {
	m := baseModel()
	// Equal posted and available cash isolates chronology from aggregate hold coverage.
	m.Checkpoints[0].Balance = 1244.43
	postedAt := "2026-11-15T09:00:00Z"
	first := payment("first", 10, postedAt)
	first.TransactionTime = stamp("2026-11-15T08:00:00Z")
	first.ExecutionOrder = 2
	second := payment("second", 0, postedAt)
	second.TransactionTime = stamp("2026-11-15T08:30:00Z")
	second.ExecutionOrder = 1
	second.Amount = types.TransactionAmountResolution{Resolver: "expression", Config: map[string]any{"expression": "previous * 2"}, Inputs: map[string]types.AmountInputBinding{"previous": {Source: "provider", Provider: "model-value", Arguments: map[string]any{"id": "first"}}}}
	m.Transactions = []types.Transaction{second, first}

	s := BuildAtCut(m, withPayday(m, nil), domain.DayCloseUnix("2026-11-15"))
	if slices.Contains(s.Reasons, ReasonPostedAmountUnavailable) {
		t.Fatalf("canonical chronology left the recorded amount unavailable: %+v", s)
	}
	// 1244.43 minus 10 and 20 in transaction-time order.
	assertMoney(t, s.CheckingAvailable, 1214.43)
}

func TestDynamicRecordedAmountsCannotBorrowLaterObservation(t *testing.T) {
	m := baseModel()
	m.Checkpoints[0].AvailableBalance = ptr(1608.05)
	tx := payment("dynamic", 0, "2026-11-15T09:00:00Z")
	tx.Amount = types.TransactionAmountResolution{Resolver: "expression", Config: map[string]any{"expression": "balance * .1"}, Inputs: map[string]types.AmountInputBinding{"balance": {Source: "provider", Provider: "account-balance", Arguments: map[string]any{"id": "checking"}}}}
	m.Transactions = []types.Transaction{tx}
	s := BuildAtCut(m, withPayday(m, nil), domain.DayCloseUnix("2026-11-15"))
	if s.CheckingAvailable != nil || !slices.Contains(s.Reasons, ReasonPostedAmountUnavailable) {
		t.Fatalf("dynamic amount guessed %+v", s)
	}
	// Once a later actual observation incorporates that transaction, it no
	// longer requires history application to establish cash, but its amount remains unknown.
	m.Checkpoints[0].ObservedAt = stamp("2026-11-15T10:00:00Z")
	s = BuildAtCut(m, withPayday(m, nil), domain.DayCloseUnix("2026-11-15"))
	assertMoney(t, s.CheckingAvailable, 1608.05)
}

func TestExplicitFactualCutExcludesPreauthoredFutureTodayObservationsAndMovements(t *testing.T) {
	m := baseModel()
	m.Checkpoints = append(m.Checkpoints,
		types.Checkpoint{AccountID: "checking", Balance: 200, AvailableBalance: ptr(200.0), ObservedAt: stamp("2026-11-15T09:00:00Z")},
		types.Checkpoint{AccountID: "checking", Balance: 9999, AvailableBalance: ptr(9999.0), ObservedAt: stamp("2026-11-15T13:00:00Z")},
	)
	confirmed := payment("confirmed-income", 20, "2026-11-15T10:00:00Z")
	confirmed.SourceAccountID = nil
	confirmed.Destinations = []string{"checking"}
	future := payment("future-today-income", 500, "2026-11-15T13:00:00Z")
	future.SourceAccountID = nil
	future.Destinations = []string{"checking"}
	m.Transactions = []types.Transaction{confirmed, future, payment("conditional-future-today-bill", 30, "2026-11-15T14:00:00Z")}
	s := BuildAtCut(m, withPayday(m, nil), stamp("2026-11-15T12:00:00Z"))
	// 200 observed at 09:00 plus 20 confirmed income at 10:00; the 500 at
	// 13:00 and the movement at 14:00 are after this cut.
	assertMoney(t, s.CheckingAvailable, 220)
	assertMoney(t, s.UnpaidByPayday, 0)
	if len(s.Baselines) != 1 || *s.Baselines[0].ObservedAt != stamp("2026-11-15T09:00:00Z") {
		t.Fatalf("future authored fact leaked %+v", s)
	}
}

func TestUnknownPostedMovementInvalidatesOnlyAffectedBalanceDependencies(t *testing.T) {
	for _, routingUnknown := range []bool{false, true} {
		t.Run(map[bool]string{false: "amount", true: "routing"}[routingUnknown], func(t *testing.T) {
			m := baseModel()
			m.Accounts = append(m.Accounts, types.Account{ID: "debt", Kind: "debt", Enabled: true}, types.Account{ID: "other-one", Kind: "debt", Enabled: true}, types.Account{ID: "other-two", Kind: "investment", Enabled: true})
			m.Checkpoints = append(m.Checkpoints, types.Checkpoint{AccountID: "debt", Balance: -2000, ObservedAt: stamp("2026-11-14T20:00:00Z")}, types.Checkpoint{AccountID: "other-one", ObservedAt: stamp("2026-11-14T20:00:00Z")}, types.Checkpoint{AccountID: "other-two", ObservedAt: stamp("2026-11-14T20:00:00Z")})
			m.PaymentTerms = []types.PaymentTerms{{AccountID: "debt", MinimumPercent: ptr(.02)}}
			minimum := bill("dependent-minimum", "2026-11-16", 0)
			minimum.Amount = types.TransactionAmountResolution{Resolver: "expression", Config: map[string]any{"expression": "minimum"}, Inputs: map[string]types.AmountInputBinding{"minimum": {Source: "provider", Provider: "terms-minimum", Arguments: map[string]any{"id": "debt"}}}}
			m.Schedules = []types.Schedule{minimum, bill("independent", "2026-11-16", 30)}
			unknown := payment("unknown-debt-movement", 100, "2026-11-15T09:00:00Z")
			unknown.SourceAccountID = ptr("debt")
			if routingUnknown {
				unknown.Destinations = []string{"other-one", "other-two"}
			} else {
				unknown.Amount = types.TransactionAmountResolution{Resolver: "expression", Config: map[string]any{"expression": "balance * .1"}, Inputs: map[string]types.AmountInputBinding{"balance": {Source: "provider", Provider: "account-balance", Arguments: map[string]any{"id": "debt"}}}}
			}
			laterKnown := payment("later-known-debt-debit", 5, "2026-11-15T10:00:00Z")
			laterKnown.SourceAccountID = ptr("debt")
			m.Transactions = []types.Transaction{unknown, laterKnown}
			s := BuildAtCut(m, withPayday(m, nil), domain.DayCloseUnix("2026-11-15"))
			assertMoney(t, s.CheckingAvailable, 1244.43)
			if s.Status != "uncertain" || s.UnpaidByPayday != nil || !slices.Contains(s.Reasons, ReasonObligationAmountUnavailable) || len(s.Bills) != 2 {
				t.Fatalf("stale provider evidence presented as known %+v", s)
			}
			for _, row := range s.Bills {
				if row.ScheduleID != nil && *row.ScheduleID == "dependent-minimum" && row.Amount != nil {
					t.Fatal("dependent minimum used stale debt balance")
				}
				if row.ScheduleID != nil && *row.ScheduleID == "independent" {
					assertMoney(t, row.Amount, 30)
				}
			}
			// An unrelated conditional bill still has precise checking evidence.
			s = BuildAtCut(m, withPayday(m, &types.SafeSpendingSettings{TransactionIDs: []string{"independent"}}), domain.DayCloseUnix("2026-11-15"))
			assertMoney(t, s.CheckingAvailable, 1244.43)
			assertMoney(t, s.UnpaidByPayday, 30)
			if s.Status != "available" {
				t.Fatalf("unrelated bill globally poisoned %+v", s)
			}
			// A later observation covers both prior movements and restores the
			// dependent amount without reconstructing the unresolved movement.
			m.Checkpoints = append(m.Checkpoints, types.Checkpoint{AccountID: "debt", Balance: -2500, ObservedAt: stamp("2026-11-15T11:00:00Z")})
			s = BuildAtCut(m, withPayday(m, nil), domain.DayCloseUnix("2026-11-15"))
			assertMoney(t, s.CheckingAvailable, 1244.43)
			assertMoney(t, s.UnpaidByPayday, 80)
			if s.Status != "available" {
				t.Fatalf("later observation did not restore dependency %+v", s)
			}
		})
	}
}

func TestUnknownNewerClaimInvalidatesLatestAmountEvenWhenBalanceObservationCoversIt(t *testing.T) {
	for _, laterObservation := range []bool{false, true} {
		t.Run(map[bool]string{false: "movement-after-observation", true: "movement-covered-by-later-observation"}[laterObservation], func(t *testing.T) {
			m := baseModel()
			m.Accounts = append(m.Accounts, types.Account{ID: "debt", Kind: "debt", Enabled: true})
			m.Checkpoints = append(m.Checkpoints, types.Checkpoint{AccountID: "debt", Balance: -2000, ObservedAt: stamp("2026-11-14T20:00:00Z")})
			older := payment("october-known", 100, "2026-10-15T09:00:00Z")
			older.SourceAccountID = ptr("debt")
			older.Claim = &types.TransactionClaim{ScheduleID: "S", OccurrenceDate: "2026-10-15"}
			newer := payment("november-unknown", 0, "2026-11-15T09:00:00Z")
			newer.SourceAccountID = ptr("debt")
			newer.Claim = &types.TransactionClaim{ScheduleID: "S", OccurrenceDate: "2026-11-15"}
			newer.Amount = types.TransactionAmountResolution{Resolver: "expression", Config: map[string]any{"expression": "balance * .1"}, Inputs: map[string]types.AmountInputBinding{"balance": {Source: "provider", Provider: "account-balance", Arguments: map[string]any{"id": "debt"}}}}
			m.Transactions = []types.Transaction{older, newer}
			dependent := bill("checking-future-bill", "2026-11-16", 0)
			dependent.Amount = types.TransactionAmountResolution{Resolver: "expression", Config: map[string]any{"expression": "previous"}, Inputs: map[string]types.AmountInputBinding{"previous": {Source: "provider", Provider: "model-value", Arguments: map[string]any{"id": "S"}}}}
			series := bill("S", "2026-10-15", 100)
			series.SourceAccountID = ptr("debt")
			m.Schedules = []types.Schedule{series, dependent}
			if laterObservation {
				m.Checkpoints = append(m.Checkpoints, types.Checkpoint{AccountID: "debt", Balance: -2500, ObservedAt: stamp("2026-11-15T10:00:00Z")})
			}
			s := BuildAtCut(m, withPayday(m, nil), domain.DayCloseUnix("2026-11-15"))
			assertMoney(t, s.CheckingAvailable, 1244.43)
			if s.Status != "uncertain" || s.UnpaidByPayday != nil || len(s.Bills) != 1 || s.Bills[0].Amount != nil || !slices.Contains(s.Reasons, ReasonObligationAmountUnavailable) {
				t.Fatalf("stale October amount survived unknown November claim %+v", s)
			}
			// A later independently known claim restores latest amount evidence;
			// restoring only a balance observation above did not do so.
			known := payment("november-later-known", 150, "2026-11-15T11:00:00Z")
			known.SourceAccountID = ptr("debt")
			known.Claim = &types.TransactionClaim{ScheduleID: "S", OccurrenceDate: "2026-12-15"}
			m.Transactions = append(m.Transactions, known)
			s = BuildAtCut(m, withPayday(m, nil), domain.DayCloseUnix("2026-11-15"))
			assertMoney(t, s.CheckingAvailable, 1244.43)
			assertMoney(t, s.UnpaidByPayday, 150)
			if s.Status != "available" {
				t.Fatalf("known later claim failed to restore latest amount %+v", s)
			}
		})
	}
}

func TestCashCheckpointFollowsEffectiveDisplayBasis(t *testing.T) {
	t.Run("posted preference with both figures", func(t *testing.T) {
		m := baseModel()
		m.Accounts[0].DisplayBasis = types.DisplayBasisPosted
		s := BuildAtCut(m, withPayday(m, nil), domain.DayCloseUnix("2026-11-15"))
		if s.Status != "available" || len(s.Reasons) != 0 {
			t.Fatalf("posted preference status %q reasons %v", s.Status, s.Reasons)
		}
		if len(s.Baselines) != 1 {
			t.Fatalf("baselines %+v", s.Baselines)
		}
		b := s.Baselines[0]
		if b.Basis != "posted" || b.Status != "available" {
			t.Fatalf("posted preference basis %+v", b)
		}
		assertMoney(t, b.PostedBalance, 1608.05)
		assertMoney(t, b.AvailableBalance, 1244.43)
		assertMoney(t, s.CheckingAvailable, 1608.05)
		assertMoney(t, s.UnpaidByPayday, 0)

		// Explicit posted uses the applied posted figure, so a confirmed
		// movement after the checkpoint moves cash without changing the
		// observed evidence row.
		income := payment("confirmed-income", 100, "2026-11-15T10:00:00Z")
		income.SourceAccountID = nil
		income.Destinations = []string{"checking"}
		m.Transactions = []types.Transaction{income}
		s = BuildAtCut(m, withPayday(m, nil), domain.DayCloseUnix("2026-11-15"))
		assertMoney(t, s.CheckingAvailable, 1708.05)
		assertMoney(t, s.Baselines[0].PostedBalance, 1608.05)
		assertMoney(t, s.Baselines[0].AvailableBalance, 1244.43)
	})

	t.Run("available preference and configured default", func(t *testing.T) {
		for _, basis := range []types.DisplayBasis{"", types.DisplayBasisAvailable} {
			m := baseModel()
			m.Accounts[0].DisplayBasis = basis
			s := BuildAtCut(m, withPayday(m, nil), domain.DayCloseUnix("2026-11-15"))
			if s.Baselines[0].Basis != "available" {
				t.Fatalf("basis %q produced %+v", basis, s.Baselines)
			}
			assertMoney(t, s.Baselines[0].AvailableBalance, 1244.43)
			assertMoney(t, s.CheckingAvailable, 1244.43)
		}
	})

	t.Run("no available field falls back to posted", func(t *testing.T) {
		m := baseModel()
		m.Checkpoints[0].AvailableBalance = nil
		s := BuildAtCut(m, withPayday(m, nil), domain.DayCloseUnix("2026-11-15"))
		if s.Baselines[0].Basis != "posted" || s.Baselines[0].AvailableBalance != nil {
			t.Fatalf("posted fallback basis %+v", s.Baselines)
		}
		assertMoney(t, s.CheckingAvailable, 1608.05)
	})

	t.Run("mixed cash accounts use each account's basis", func(t *testing.T) {
		for _, posted := range []string{"checking", "savings"} {
			m := baseModel()
			m.Accounts = append(m.Accounts, types.Account{ID: "savings", Name: "Savings", Kind: types.AccountKindCash, Enabled: true})
			m.Checkpoints = append(m.Checkpoints, types.Checkpoint{AccountID: "savings", Balance: 500, AvailableBalance: ptr(480.0), ObservedAt: stamp("2026-11-14T20:00:00Z")})
			for i := range m.Accounts {
				if (m.Accounts[i].ID == "checking") == (posted == "checking") {
					m.Accounts[i].DisplayBasis = types.DisplayBasisPosted
				}
			}
			settings := &types.SafeSpendingSettings{SpendingAccountIDs: []string{"checking", "savings"}}
			s := BuildAtCut(m, withPayday(m, settings), domain.DayCloseUnix("2026-11-15"))
			if len(s.Baselines) != 2 {
				t.Fatalf("baselines %+v", s.Baselines)
			}
			want := map[string]string{"checking": "available", "savings": "available"}
			want[posted] = "posted"
			for _, b := range s.Baselines {
				if b.Basis != want[b.AccountID] {
					t.Fatalf("%s basis = %q want %q", b.AccountID, b.Basis, want[b.AccountID])
				}
			}
			wantCash := 1244.43 + 480.0
			if posted == "checking" {
				wantCash = 1608.05 + 480.0
			} else {
				wantCash = 1244.43 + 500.0
			}
			assertMoney(t, s.CheckingAvailable, wantCash)
		}
	})
}

func TestPostedBasisPricedHoldStaysNumericAndCountsOnce(t *testing.T) {
	for _, tc := range []struct {
		name      string
		available *float64
	}{
		{name: "posted only"},
		{name: "both figures with posted preference", available: ptr(1244.43)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := baseModel()
			m.Accounts[0].DisplayBasis = types.DisplayBasisPosted
			m.Checkpoints[0].AvailableBalance = tc.available
			m.Schedules = []types.Schedule{bill("utility", "2026-11-15", 100)}
			hold := payment("utility-hold", 40, "2026-11-14T12:00:00Z")
			hold.Pending = true
			hold.Claim = &types.TransactionClaim{ScheduleID: "utility", OccurrenceDate: "2026-11-15"}
			m.Transactions = []types.Transaction{hold}

			s := BuildAtCut(m, withPayday(m, nil), domain.DayCloseUnix("2026-11-15"))
			if s.Status != "available" || len(s.Reasons) != 0 {
				t.Fatalf("priced hold status %q reasons %v", s.Status, s.Reasons)
			}
			// 1608.05 posted snapshot minus the 40 pending hold applied once.
			assertMoney(t, s.CheckingAvailable, 1568.05)
			// The bill is still unsettled, so the full amount is unpaid; the
			// covered hold leaves 60 uncovered in the dated cash timeline.
			assertMoney(t, s.UnpaidByPayday, 100)
			assertMoney(t, s.Bills[0].UncoveredHold, 60)
			if len(s.Baselines) != 1 || s.Baselines[0].Basis != "posted" || s.Baselines[0].Status != "available" {
				t.Fatalf("posted hold baseline %+v", s.Baselines)
			}
			if s.Baselines[0].AvailableBalance == nil {
				if tc.available != nil {
					t.Fatal("reported available evidence was dropped")
				}
			} else {
				assertMoney(t, s.Baselines[0].AvailableBalance, *tc.available)
			}
			assertMoney(t, s.Baselines[0].PostedBalance, 1608.05)
			if len(s.Bills) != 1 || s.Bills[0].Status != "pending" {
				t.Fatalf("hold bill %+v", s.Bills)
			}
			assertMoney(t, s.Bills[0].Amount, 100)

			// The same debt appears once in the dated cash timing check.
			atCut := BuildAtCut(m, &types.SafeSpendingSettings{SpendingAccountIDs: []string{"checking"}}, stamp("2026-11-15T12:00:00Z"))
			assertMoney(t, atCut.CheckingAvailable, 1568.05)
		})
	}
}

func TestCashBasisHistoricalCutUsesOnlyEarlierEvidence(t *testing.T) {
	m := baseModel()
	m.Accounts[0].DisplayBasis = types.DisplayBasisPosted
	m.Checkpoints = append(m.Checkpoints,
		types.Checkpoint{AccountID: "checking", Balance: 9999, AvailableBalance: ptr(9999.0), ObservedAt: stamp("2026-11-16T20:00:00Z")},
		types.Checkpoint{AccountID: "checking", Balance: 1111, AvailableBalance: ptr(1111.0), ObservedAt: stamp("2026-11-15T13:00:00Z")},
	)
	cut := stamp("2026-11-15T12:00:00Z")
	s := BuildAtCut(m, withPayday(m, nil), cut)
	assertMoney(t, s.CheckingAvailable, 1608.05)
	if len(s.Baselines) != 1 || *s.Baselines[0].ObservedAt != stamp("2026-11-14T20:00:00Z") || s.Baselines[0].Basis != "posted" {
		t.Fatalf("later checkpoint used at historical cut %+v", s.Baselines)
	}
}

func TestCashBasisWithoutBaselineAtHistoricalCutStaysUnknown(t *testing.T) {
	m := baseModel()
	m.Accounts[0].DisplayBasis = types.DisplayBasisPosted
	s := BuildAtCut(m, withPayday(m, nil), domain.DayCloseUnix("2026-11-13"))
	if s.Status != "missing" || s.CheckingAvailable != nil {
		t.Fatalf("missing historical baseline %+v", s)
	}
	if len(s.Baselines) != 1 || s.Baselines[0].Basis != "missing" || s.Baselines[0].Status != "missing" || s.Baselines[0].AvailableBalance != nil {
		t.Fatalf("missing historical evidence %+v", s)
	}
}

func TestEffectiveAccountsPreservesConfigureScope(t *testing.T) {
	m := baseModel()
	m.Accounts = append(m.Accounts,
		types.Account{ID: "savings", Kind: "cash", Enabled: true},
		types.Account{ID: "card-kind-cash", Kind: "cash", Enabled: true},
		types.Account{ID: "investment", Kind: "investment", Enabled: true},
		types.Account{ID: "debt", Kind: "debt", Enabled: true},
	)
	for _, stored := range [][]string{nil, {}, {"deleted"}} {
		settings := &types.SafeSpendingSettings{SpendingAccountIDs: stored}
		selected := effectiveAccounts(m, settings, nil)
		if !slices.Equal(selected, []string{"checking"}) {
			t.Fatalf("stored %v selected %v", stored, selected)
		}
		s := BuildAtCut(m, withPayday(m, settings), domain.DayCloseUnix("2026-11-15"))
		assertMoney(t, s.CheckingAvailable, 1244.43)
	}
	for _, tc := range []struct{ stored, want []string }{
		{[]string{"savings", "checking"}, []string{"savings", "checking"}},
		{[]string{"deleted", "investment"}, []string{"investment"}},
		{[]string{"debt"}, []string{"checking"}},
		{[]string{"savings", "savings"}, []string{"savings"}},
	} {
		settings := &types.SafeSpendingSettings{SpendingAccountIDs: tc.stored}
		selected := effectiveAccounts(m, settings, nil)
		if !slices.Equal(selected, tc.want) {
			t.Fatalf("stored %v selected %v want %v", tc.stored, selected, tc.want)
		}
		s := BuildAtCut(m, withPayday(m, settings), domain.DayCloseUnix("2026-11-15"))
		if slices.Contains(tc.want, "investment") && s.CheckingAvailable != nil {
			t.Fatal("selected investment without available evidence used as cash")
		}
	}
}

func TestCheckingFallbackLiteralThenEnabledThenAnyCash(t *testing.T) {
	m := baseModel()
	m.Accounts = []types.Account{{ID: "disabled", Kind: "cash"}, {ID: "enabled", Kind: "cash", Enabled: true}, {ID: "checking", Kind: "cash"}}
	for _, want := range []string{"checking", "enabled", "disabled"} {
		selected := effectiveAccounts(m, &types.SafeSpendingSettings{}, nil)
		if !slices.Equal(selected, []string{want}) {
			t.Fatalf("selected %v want %s", selected, want)
		}
		m.Accounts = m.Accounts[:len(m.Accounts)-1]
	}
	m.Accounts = nil
	selected := effectiveAccounts(m, &types.SafeSpendingSettings{}, nil)
	s := BuildAtCut(m, withPayday(m, nil), domain.DayCloseUnix("2026-11-15"))
	if len(selected) != 0 || s.CheckingAvailable != nil || s.Status != "missing" {
		t.Fatalf("no cash %+v", s)
	}
}
