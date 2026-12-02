package safespending

import (
	"slices"
	"testing"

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
	s := BuildAtCut(m, withPayday(m, &types.SafeSpendingSettings{CashAccountIDs: []string{"checking", "savings"}}), mustDayClose(t, "2026-11-15"))
	// 1608.05 + 200 observed, minus 13 after the checkpoint, plus 50 external
	// income; the transfer moves 100 between selected accounts.
	assertMoney(t, s.Cash.Available, 1845.05)
	assertMoney(t, s.StillToPayThisPeriod, 0)
}

func TestCashAtStartNeverUsesFutureBaseline(t *testing.T) {
	m := baseModel()
	// The only bill due before the cash cut is also before the received
	// period that funds this cut, so it stays outside the ledger: a missing
	// link says nothing about whether it was paid.
	earlier := bill("current-schedule", "2026-09-29", 2629.91)
	earlier.EndDate = ptr(types.IsoDate("2026-09-29"))
	m.Schedules = []types.Schedule{earlier}
	s := BuildAtCut(m, withPayday(m, nil), mustDayClose(t, "2026-10-19"))
	if statusOf(s) != "missing" || s.Cash.Available != nil || len(s.Bills) != 0 {
		t.Fatalf("historical %+v", s)
	}
	m.Checkpoints = append(m.Checkpoints, types.Checkpoint{AccountID: "checking", Balance: 800, AvailableBalance: ptr(800.0), ObservedAt: stamp("2026-10-18T20:00:00Z")})
	m.Transactions = []types.Transaction{payment("october", 10, "2026-10-19T12:00:00Z")}
	s = BuildAtCut(m, withPayday(m, nil), mustDayClose(t, "2026-10-19"))
	// 800 observed minus the 10 debit after the checkpoint.
	assertMoney(t, s.Cash.Available, 790)
	if len(s.Bills) != 0 {
		t.Fatalf("historical evidence %+v", s.Bills)
	}
}

func TestMissingAvailableBalanceFallsBackToPostedBalance(t *testing.T) {
	m := baseModel()
	m.Checkpoints[0].AvailableBalance = nil
	s := BuildAtCut(m, withPayday(m, nil), mustDayClose(t, "2026-11-15"))
	if statusOf(s) != "available" {
		t.Fatalf("summary %+v", s)
	}
	if slices.Contains(s.Reasons, "available-balance-missing") {
		t.Fatalf("posted fallback wrongly flagged %+v", s)
	}
	assertMoney(t, s.Cash.Available, 1608.05)
	assertMoney(t, s.StillToPayThisPeriod, 0)
	m.Schedules = []types.Schedule{bill("utility", "2026-11-15", 15)}
	settlement := payment("after", 13, "2026-11-15T10:00:00Z")
	settlement.Claim = &types.TransactionClaim{ScheduleID: "utility", OccurrenceDate: "2026-11-15"}
	m.Transactions = []types.Transaction{settlement}
	s = BuildAtCut(m, withPayday(m, nil), mustDayClose(t, "2026-11-15"))
	// 1608.05 posted snapshot minus the 13 settlement after it.
	assertMoney(t, s.Cash.Available, 1595.05)
	assertMoney(t, s.StillToPayThisPeriod, 0)
	assertMoney(t, s.PaidThisPeriod, 13)
	if len(s.Bills) != 1 || s.Bills[0].Status != "paid" {
		t.Fatalf("settlement %+v", s)
	}
	unresolved := baseModel()
	unresolved.Checkpoints[0].AvailableBalance = nil
	dynamic := payment("dynamic", 0, "2026-11-15T09:00:00Z")
	dynamic.Amount = types.TransactionAmountResolution{Resolver: "expression", Config: map[string]any{"expression": "balance * .1"}, Inputs: map[string]types.AmountInputBinding{"balance": {Source: "provider", Provider: "account-balance", Arguments: map[string]any{"id": "checking"}}}}
	unresolved.Transactions = []types.Transaction{dynamic}
	s = BuildAtCut(unresolved, withPayday(unresolved, nil), mustDayClose(t, "2026-11-15"))
	if statusOf(s) != "uncertain" || s.Cash.Available != nil {
		t.Fatalf("unresolved %+v", s)
	}
	m.Checkpoints = nil
	s = BuildAtCut(m, withPayday(m, nil), mustDayClose(t, "2026-11-15"))
	if statusOf(s) != "missing" || s.Cash.Available != nil {
		t.Fatalf("missing %+v", s)
	}
}

func TestPendingAfterBaselineCountsOnceLikeSettledHold(t *testing.T) {
	for _, pending := range []bool{true, false} {
		m := baseModel()
		tx := payment("same-id", 100, "2026-11-15T09:00:00Z")
		tx.Pending = pending
		m.Transactions = []types.Transaction{tx}
		s := BuildAtCut(m, withPayday(m, nil), mustDayClose(t, "2026-11-15"))
		// Pending and posted movements are equivalent once per movement: a
		// movement occurring after the checkpoint replays onto cash. No
		// exactness gate or coverage inference applies.
		if statusOf(s) != "available" {
			t.Fatalf("pending %v %+v", pending, s)
		}
		// 1244.43 available minus the 100 movement after the checkpoint.
		assertMoney(t, s.Cash.Available, 1144.43)
		assertMoney(t, s.StillToPayThisPeriod, 0)
	}
}

func TestOldMultiDestinationFactDoesNotPoisonObservedCash(t *testing.T) {
	m := baseModel()
	tx := payment("old-routing", 100, "2026-11-14T19:00:00Z")
	tx.Destinations = []string{"one", "two"}
	m.Transactions = []types.Transaction{tx}
	s := BuildAtCut(m, withPayday(m, nil), mustDayClose(t, "2026-11-15"))
	if statusOf(s) != "available" || slices.Contains(s.Reasons, ReasonPostedRoutingUnknown) {
		t.Fatalf("old routing %+v", s)
	}
	assertMoney(t, s.Cash.Available, 1244.43)
	// A posted-only snapshot cannot cover a settlement after the snapshot.
	m.Checkpoints[0].AvailableBalance = nil
	m.Transactions[0].PostedTime = stamp("2026-11-14T21:00:00Z")
	s = BuildAtCut(m, withPayday(m, nil), mustDayClose(t, "2026-11-15"))
	if s.Cash.Available != nil || !slices.Contains(s.Reasons, ReasonPostedRoutingUnknown) {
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
	s := BuildAtCut(m, withPayday(m, nil), mustDayClose(t, "2026-11-15"))
	// 1608.05 minus the 30 and 40 movements that occurred after the checkpoint.
	assertMoney(t, s.Cash.Available, 1538.05)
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
	s := BuildAtCut(m, withPayday(m, nil), mustDayClose(t, "2026-11-15"))
	// 1608.05 minus 10, then 20 resolved from that first movement.
	assertMoney(t, s.Cash.Available, 1578.05)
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

	s := BuildAtCut(m, withPayday(m, nil), mustDayClose(t, "2026-11-15"))
	if slices.Contains(s.Reasons, ReasonPostedAmountUnavailable) {
		t.Fatalf("canonical chronology left the recorded amount unavailable: %+v", s)
	}
	// 1244.43 minus 10 and 20 in transaction-time order.
	assertMoney(t, s.Cash.Available, 1214.43)
}

func TestDynamicRecordedAmountsCannotBorrowLaterObservation(t *testing.T) {
	m := baseModel()
	m.Checkpoints[0].AvailableBalance = ptr(1608.05)
	tx := payment("dynamic", 0, "2026-11-15T09:00:00Z")
	tx.Amount = types.TransactionAmountResolution{Resolver: "expression", Config: map[string]any{"expression": "balance * .1"}, Inputs: map[string]types.AmountInputBinding{"balance": {Source: "provider", Provider: "account-balance", Arguments: map[string]any{"id": "checking"}}}}
	m.Transactions = []types.Transaction{tx}
	s := BuildAtCut(m, withPayday(m, nil), mustDayClose(t, "2026-11-15"))
	if s.Cash.Available != nil || !slices.Contains(s.Reasons, ReasonPostedAmountUnavailable) {
		t.Fatalf("dynamic amount guessed %+v", s)
	}
	// Once a later actual observation incorporates that transaction, it no
	// longer requires history application to establish cash, but its amount remains unknown.
	m.Checkpoints[0].ObservedAt = stamp("2026-11-15T10:00:00Z")
	s = BuildAtCut(m, withPayday(m, nil), mustDayClose(t, "2026-11-15"))
	assertMoney(t, s.Cash.Available, 1608.05)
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
	assertMoney(t, s.Cash.Available, 220)
	assertMoney(t, s.StillToPayThisPeriod, 0)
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
			s := BuildAtCut(m, withPayday(m, nil), mustDayClose(t, "2026-11-15"))
			assertMoney(t, s.Cash.Available, 1244.43)
			if statusOf(s) != "uncertain" || s.StillToPayThisPeriod != nil || !slices.Contains(s.Reasons, ReasonObligationAmountUnavailable) || len(s.Bills) != 2 {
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
			s = BuildAtCut(m, withPayday(m, &types.SafeSpendingSettings{BillScheduleIDs: []string{"independent"}}), mustDayClose(t, "2026-11-15"))
			assertMoney(t, s.Cash.Available, 1244.43)
			assertMoney(t, s.StillToPayThisPeriod, 30)
			if statusOf(s) != "available" {
				t.Fatalf("unrelated bill globally poisoned %+v", s)
			}
			// A later observation covers both prior movements and restores the
			// dependent amount without reconstructing the unresolved movement.
			m.Checkpoints = append(m.Checkpoints, types.Checkpoint{AccountID: "debt", Balance: -2500, ObservedAt: stamp("2026-11-15T11:00:00Z")})
			s = BuildAtCut(m, withPayday(m, nil), mustDayClose(t, "2026-11-15"))
			assertMoney(t, s.Cash.Available, 1244.43)
			assertMoney(t, s.StillToPayThisPeriod, 80)
			if statusOf(s) != "available" {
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
			s := BuildAtCut(m, withPayday(m, nil), mustDayClose(t, "2026-11-15"))
			assertMoney(t, s.Cash.Available, 1244.43)
			if statusOf(s) != "uncertain" || s.StillToPayThisPeriod != nil || len(s.Bills) != 1 || s.Bills[0].Amount != nil || !slices.Contains(s.Reasons, ReasonObligationAmountUnavailable) {
				t.Fatalf("stale October amount survived unknown November claim %+v", s)
			}
			// A later independently known claim restores latest amount evidence;
			// restoring only a balance observation above did not do so.
			known := payment("november-later-known", 150, "2026-11-15T11:00:00Z")
			known.SourceAccountID = ptr("debt")
			known.Claim = &types.TransactionClaim{ScheduleID: "S", OccurrenceDate: "2026-12-15"}
			m.Transactions = append(m.Transactions, known)
			s = BuildAtCut(m, withPayday(m, nil), mustDayClose(t, "2026-11-15"))
			assertMoney(t, s.Cash.Available, 1244.43)
			assertMoney(t, s.StillToPayThisPeriod, 150)
			if statusOf(s) != "available" {
				t.Fatalf("known later claim failed to restore latest amount %+v", s)
			}
		})
	}
}

func TestCashCheckpointFollowsEffectiveDisplayBasis(t *testing.T) {
	t.Run("posted preference with both figures", func(t *testing.T) {
		m := baseModel()
		m.Accounts[0].DisplayBasis = types.DisplayBasisPosted
		s := BuildAtCut(m, withPayday(m, nil), mustDayClose(t, "2026-11-15"))
		if statusOf(s) != "available" || len(s.Reasons) != 0 {
			t.Fatalf("posted preference status %q reasons %v", statusOf(s), s.Reasons)
		}
		assertMoney(t, s.Cash.Available, 1608.05)
		assertMoney(t, s.StillToPayThisPeriod, 0)

		// Explicit posted uses the applied posted figure, so a confirmed
		// movement after the checkpoint moves cash without changing the
		// observed evidence row.
		income := payment("confirmed-income", 100, "2026-11-15T10:00:00Z")
		income.SourceAccountID = nil
		income.Destinations = []string{"checking"}
		m.Transactions = []types.Transaction{income}
		s = BuildAtCut(m, withPayday(m, nil), mustDayClose(t, "2026-11-15"))
		assertMoney(t, s.Cash.Available, 1708.05)
	})

	t.Run("available preference and configured default", func(t *testing.T) {
		for _, basis := range []types.DisplayBasis{"", types.DisplayBasisAvailable} {
			m := baseModel()
			m.Accounts[0].DisplayBasis = basis
			s := BuildAtCut(m, withPayday(m, nil), mustDayClose(t, "2026-11-15"))
			assertMoney(t, s.Cash.Available, 1244.43)
		}
	})

	t.Run("no available field falls back to posted", func(t *testing.T) {
		m := baseModel()
		m.Checkpoints[0].AvailableBalance = nil
		s := BuildAtCut(m, withPayday(m, nil), mustDayClose(t, "2026-11-15"))
		assertMoney(t, s.Cash.Available, 1608.05)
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
			settings := &types.SafeSpendingSettings{CashAccountIDs: []string{"checking", "savings"}}
			s := BuildAtCut(m, withPayday(m, settings), mustDayClose(t, "2026-11-15"))
			wantCash := 1244.43 + 480.0
			if posted == "checking" {
				wantCash = 1608.05 + 480.0
			} else {
				wantCash = 1244.43 + 500.0
			}
			assertMoney(t, s.Cash.Available, wantCash)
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

			s := BuildAtCut(m, withPayday(m, nil), mustDayClose(t, "2026-11-15"))
			if statusOf(s) != "available" || len(s.Reasons) != 0 {
				t.Fatalf("priced hold status %q reasons %v", statusOf(s), s.Reasons)
			}
			// 1608.05 posted snapshot minus the 40 pending hold applied once.
			assertMoney(t, s.Cash.Available, 1568.05)
			// The bill is still unsettled, so the full amount is unpaid; the
			// covered hold leaves 60 uncovered in the dated cash timeline,
			// so the guard falls from 1568.05 to 1508.05.
			assertMoney(t, s.StillToPayThisPeriod, 100)
			assertMoney(t, s.ForecastCashRoom, 1508.05)
			if len(s.Bills) != 1 || s.Bills[0].Status != "pending" {
				t.Fatalf("hold bill %+v", s.Bills)
			}
			assertMoney(t, s.Bills[0].Amount, 100)

			// The same debt appears once in the dated cash timing check.
			atCut := BuildAtCut(m, &types.SafeSpendingSettings{CashAccountIDs: []string{"checking"}}, stamp("2026-11-15T12:00:00Z"))
			assertMoney(t, atCut.Cash.Available, 1568.05)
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
	assertMoney(t, s.Cash.Available, 1608.05)
}

func TestCashBasisWithoutBaselineAtHistoricalCutStaysUnknown(t *testing.T) {
	m := baseModel()
	m.Accounts[0].DisplayBasis = types.DisplayBasisPosted
	s := BuildAtCut(m, withPayday(m, nil), mustDayClose(t, "2026-11-13"))
	if statusOf(s) != "missing" || s.Cash.Available != nil {
		t.Fatalf("missing historical baseline %+v", s)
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
	// Null stays automatic: the first enabled cash account is selected.
	settings := &types.SafeSpendingSettings{CashAccountIDs: nil}
	if selected := effectiveAccounts(m, settings, nil); !slices.Equal(selected, []string{"checking"}) {
		t.Fatalf("null selection %v", selected)
	}
	s := BuildAtCut(m, withPayday(m, settings), mustDayClose(t, "2026-11-15"))
	assertMoney(t, s.Cash.Available, 1244.43)
	// An explicit list is authoritative, even when empty or stale: no cash
	// account selected means the summary cannot compute cash.
	for _, tc := range []struct{ stored, want []string }{
		{[]string{}, []string{}},
		{[]string{"deleted"}, []string{}},
		{[]string{"savings", "checking"}, []string{"savings", "checking"}},
		{[]string{"deleted", "investment"}, []string{"investment"}},
		{[]string{"debt"}, []string{}},
		{[]string{"savings", "savings"}, []string{"savings"}},
	} {
		settings := &types.SafeSpendingSettings{CashAccountIDs: tc.stored}
		selected := effectiveAccounts(m, settings, nil)
		if !slices.Equal(selected, tc.want) {
			t.Fatalf("stored %v selected %v want %v", tc.stored, selected, tc.want)
		}
		s := BuildAtCut(m, withPayday(m, settings), mustDayClose(t, "2026-11-15"))
		if len(tc.want) == 0 {
			if s.Cash.Available != nil || !slices.Contains(s.Reasons, ReasonCashAccountsMissing) {
				t.Fatalf("empty cash selection computed cash %+v", s)
			}
			continue
		}
		if slices.Contains(tc.want, "investment") && s.Cash.Available != nil {
			t.Fatal("selected investment without available evidence used as cash")
		}
	}
}

func TestFallbackFirstEnabledThenFirstCash(t *testing.T) {
	// A literal "checking" id no longer wins over an earlier enabled cash
	// account; the first enabled cash account is the fallback.
	m := baseModel()
	m.Accounts = []types.Account{
		{ID: "early", Kind: "cash", Enabled: true},
		{ID: "checking", Kind: "cash", Enabled: true},
		{ID: "disabled", Kind: "cash"},
	}
	if selected := effectiveAccounts(m, &types.SafeSpendingSettings{}, nil); !slices.Equal(selected, []string{"early"}) {
		t.Fatalf("selected %v want [early]", selected)
	}
	// With no enabled cash account, the fallback is the first cash account.
	m.Accounts = []types.Account{{ID: "disabled", Kind: "cash"}, {ID: "checking", Kind: "cash"}}
	if selected := effectiveAccounts(m, &types.SafeSpendingSettings{}, nil); !slices.Equal(selected, []string{"disabled"}) {
		t.Fatalf("selected %v want [disabled]", selected)
	}
	m.Accounts = nil
	selected := effectiveAccounts(m, &types.SafeSpendingSettings{}, nil)
	s := BuildAtCut(m, withPayday(m, nil), mustDayClose(t, "2026-11-15"))
	if len(selected) != 0 || s.Cash.Available != nil || statusOf(s) != "missing" {
		t.Fatalf("no cash %+v", s)
	}
}
