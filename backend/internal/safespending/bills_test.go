package safespending

import (
	"fmt"
	"slices"
	"testing"

	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

func TestProductionArithmeticUsesCashObservationAndRequestedBills(t *testing.T) {
	m := baseModel()
	m.Accounts = append(m.Accounts, types.Account{ID: "investment", Kind: "investment", Enabled: true})
	m.Checkpoints = append(m.Checkpoints, types.Checkpoint{AccountID: "investment", Balance: 100000, ObservedAt: stamp("2026-11-15T10:00:00Z")})
	m.Schedules = []types.Schedule{bill("sofi", "2026-11-15", 711.12), bill("utilities", "2026-11-15", 98.92), bill("car", "2026-11-16", 400), bill("insurance", "2026-11-16", 159.89), bill("sallie", "2026-11-19", 91.08)}
	m.Schedules = append(m.Schedules, types.Schedule{ID: "salary", Name: "salary", Destinations: []string{"checking"}, Amount: fixed(7458.34), Recurrence: types.Recurrence{Unit: types.RecurrenceMonth, Interval: 1, MonthlyMode: types.RecurrenceMonthlyByDate}, StartDate: "2026-11-30", Enabled: true})
	s := BuildAtCut(m, withPayday(m, nil), mustDayClose(t, "2026-11-15"))
	if statusOf(s) != "available" || len(s.Bills) != 5 {
		t.Fatalf("summary %+v", s)
	}
	assertMoney(t, s.Cash.Available, 1244.43)
	// 711.12 + 98.92 + 400 + 159.89 + 91.08 across the five due bills.
	assertMoney(t, s.StillToPayThisPeriod, 1461.01)
	assertMoney(t, s.PaidThisPeriod, 0)
}

func TestExactClaimReplacesOccurrenceForPostedAndRealPending(t *testing.T) {
	for _, pending := range []bool{true, false} {
		t.Run(fmt.Sprint(pending), func(t *testing.T) {
			m := baseModel()
			m.Checkpoints[0].Balance = 1844.43
			m.Schedules = []types.Schedule{bill("bill", "2026-11-15", 700)}
			tx := payment("stable-bank-id", 600, "2026-11-14T12:00:00Z")
			tx.Pending = pending
			tx.Claim = &types.TransactionClaim{ScheduleID: "bill", OccurrenceDate: "2026-11-15"}
			m.Transactions = []types.Transaction{tx, payment("distinct", 10, "2026-11-16T12:00:00Z")}
			s := BuildAtCut(m, withPayday(m, nil), mustDayClose(t, "2026-11-15"))
			wantStatus := "paid"
			if pending {
				wantStatus = "pending"
			}
			if len(s.Bills) != 1 || s.Bills[0].Status != wantStatus || s.Bills[0].ID != "schedule:bill:2026-11-15" {
				t.Fatalf("claimed occurrence %+v", s.Bills)
			}
			if pending {
				assertMoney(t, s.Bills[0].Amount, 700)
				// The bill stays unpaid until its exact movement settles; the
				// covered hold is already inside the observed balance, so only
				// its uncovered remainder is still reserved against cash.
				// 700 scheduled minus the 600 held before the checkpoint, so
				// the dated guard falls from 1244.43 to 1144.43.
				assertMoney(t, s.ForecastCashRoom, 1144.43)
				assertMoney(t, s.StillToPayThisPeriod, 700)
			} else {
				assertMoney(t, s.Bills[0].Amount, 600)
				assertMoney(t, s.StillToPayThisPeriod, 0)
				assertMoney(t, s.PaidThisPeriod, 600)
			}
			assertMoney(t, s.Cash.Available, 1244.43)
			if statusOf(s) != "available" {
				t.Fatalf("real pending hold changed the gate %+v", s)
			}
		})
	}
}

func TestSelectionVoidsAndProjectedRows(t *testing.T) {
	m := baseModel()
	past := bill("past-unpaid", "2026-10-30", 100)
	past.EndDate = ptr(types.IsoDate("2026-10-30"))
	m.Schedules = []types.Schedule{past, bill("chosen", "2026-11-15", 20)}
	void := payment("void", 999, "2026-11-15T09:00:00Z")
	void.Void = true
	void.Claim = &types.TransactionClaim{ScheduleID: "chosen", OccurrenceDate: "2026-11-15"}
	projected := void
	projected.ID = "projected"
	projected.Void = false
	projected.Source = "projected"
	m.Transactions = []types.Transaction{void, projected}
	s := BuildAtCut(m, withPayday(m, nil), mustDayClose(t, "2026-11-15"))
	// The received period starts 2026-10-30, so the 10-30 bill belongs to it
	// alongside the chosen 11-15 bill. Void and projected rows never settle.
	assertMoney(t, s.StillToPayThisPeriod, 120)
	s = BuildAtCut(m, withPayday(m, &types.SafeSpendingSettings{BillScheduleIDs: []string{"chosen"}}), mustDayClose(t, "2026-11-15"))
	assertMoney(t, s.StillToPayThisPeriod, 20)
	// An explicit empty bill list means no bills, not every bill.
	s = BuildAtCut(m, withPayday(m, &types.SafeSpendingSettings{BillScheduleIDs: []string{}}), mustDayClose(t, "2026-11-15"))
	if len(s.Bills) != 0 {
		t.Fatalf("empty bill selection kept bills %+v", s.Bills)
	}
	assertMoney(t, s.StillToPayThisPeriod, 0)
	// An explicit empty cash list means the summary cannot compute cash.
	s = BuildAtCut(m, withPayday(m, &types.SafeSpendingSettings{CashAccountIDs: []string{}}), mustDayClose(t, "2026-11-15"))
	if s.Cash.Available != nil || !slices.Contains(s.Reasons, ReasonCashAccountsMissing) {
		t.Fatalf("empty cash selection computed cash %+v", s)
	}
}

func TestCanonicalProviderAndMissingDependency(t *testing.T) {
	m := baseModel()
	m.Accounts = append(m.Accounts, types.Account{ID: "debt", Kind: "debt", Enabled: true})
	m.Checkpoints = append(m.Checkpoints, types.Checkpoint{AccountID: "debt", Balance: -2000, ObservedAt: stamp("2026-11-14T20:00:00Z")})
	m.PaymentTerms = []types.PaymentTerms{{AccountID: "debt", MinimumFixed: 25, MinimumPercent: ptr(.02)}}
	b := bill("minimum", "2026-11-16", 0)
	b.Amount = types.TransactionAmountResolution{Resolver: "expression", Config: map[string]any{"expression": "minimum"}, Inputs: map[string]types.AmountInputBinding{"minimum": {Source: "provider", Provider: "terms-minimum", Arguments: map[string]any{"id": "debt"}}}}
	m.Schedules = []types.Schedule{b}
	s := BuildAtCut(m, withPayday(m, nil), mustDayClose(t, "2026-11-15"))
	// 2% of the 2000 debt, above the 25 fixed minimum.
	assertMoney(t, s.StillToPayThisPeriod, 40)
	m.Checkpoints = m.Checkpoints[:1]
	s = BuildAtCut(m, withPayday(m, nil), mustDayClose(t, "2026-11-15"))
	if s.StillToPayThisPeriod != nil || s.Bills[0].Amount != nil {
		t.Fatalf("missing dependency %+v", s)
	}
}

func TestDisabledPendingRemainsEvidenceAndClaimsWithoutMutatingSnapshot(t *testing.T) {
	for _, claimed := range []bool{false, true} {
		for _, at := range []string{"2026-10-31T12:00:00Z", "2026-11-14T12:00:00Z", "2026-11-15T12:00:00Z"} {
			t.Run(at+map[bool]string{false: "unclaimed", true: "claimed"}[claimed], func(t *testing.T) {
				m := baseModel()
				m.Checkpoints[0].Balance = 1844.43
				m.Schedules = []types.Schedule{bill("bill", "2026-11-15", 700)}
				tx := payment("stable-id", 600, at)
				tx.Enabled = false
				tx.Pending = true
				if claimed {
					tx.Claim = &types.TransactionClaim{ScheduleID: "bill", OccurrenceDate: "2026-11-15"}
				}
				m.Transactions = []types.Transaction{tx}
				s := BuildAtCut(m, withPayday(m, nil), mustDayClose(t, "2026-11-15"))
				// Pending counts like posted, once per movement. A movement
				// dated after the checkpoint replays onto the bank snapshot;
				// one at or before it is already covered. No exactness gate.
				afterObservation := at > "2026-11-14T20:00:00Z"
				if len(s.Bills) != 1 || statusOf(s) != "available" {
					t.Fatalf("summary %+v", s)
				}
				checking := 1244.43
				if afterObservation {
					checking -= 600
				}
				checking = *money(checking)
				assertMoney(t, s.Cash.Available, checking)
				// An unclaimed bill is fully unpaid. A claimed pending movement
				// leaves the bill unsettled but reserves only its uncovered
				// remainder because the covered hold already sits in cash.
				assertMoney(t, s.StillToPayThisPeriod, 700)
				// The dated guard reserves the full bill without a claimed
				// hold and only the 100 remainder with one: 1244.43 cash
				// falls to 544.43 or 1144.43, and replayed 644.43 cash falls
				// to -55.57 or 544.43.
				wantForecast := 544.43
				switch {
				case claimed && !afterObservation:
					wantForecast = 1144.43
				case claimed && afterObservation:
					wantForecast = 544.43
				case !claimed && afterObservation:
					wantForecast = -55.57
				}
				assertMoney(t, s.ForecastCashRoom, wantForecast)
				if m.Transactions[0].Enabled {
					t.Fatal("mutated simulation eligibility")
				}
				if (s.Bills[0].Status == "pending") != claimed {
					t.Fatalf("claimed occurrence evidence %+v", s.Bills)
				}
				// The bank settles the same identity and its claim remains exact.
				m.Transactions[0].Pending = false
				m.Transactions[0].Enabled = true
				settled := BuildAtCut(m, withPayday(m, nil), mustDayClose(t, "2026-11-15"))
				if len(settled.Bills) != 1 || (settled.Bills[0].Status == "paid") != claimed {
					t.Fatalf("settlement %+v", settled)
				}
			})
		}
	}
}

func TestClaimedBankSettlementWaitsForPostedTime(t *testing.T) {
	m := baseModel()
	m.Checkpoints[0].AvailableBalance = ptr(1608.05)
	m.Schedules = []types.Schedule{bill("bill", "2026-11-15", 100)}
	settlement := payment("settlement", 80, "2026-11-15T08:00:00Z")
	settlement.PostedTime = stamp("2026-11-15T11:00:00Z")
	settlement.Claim = &types.TransactionClaim{ScheduleID: "bill", OccurrenceDate: "2026-11-15"}
	m.Transactions = []types.Transaction{settlement}

	before := BuildAtCut(m, withPayday(m, nil), settlement.PostedTime-1)
	if len(before.Bills) != 1 || before.Bills[0].Status != "unpaid" || before.Bills[0].ActualDate != nil {
		t.Fatalf("settlement became evidence before posted time: %+v", before.Bills)
	}
	assertMoney(t, before.Cash.Available, 1608.05)
	assertMoney(t, before.StillToPayThisPeriod, 100)

	after := BuildAtCut(m, withPayday(m, nil), settlement.PostedTime)
	if len(after.Bills) != 1 || after.Bills[0].Status != "paid" || after.Bills[0].ActualDate == nil || *after.Bills[0].ActualDate != "2026-11-15" {
		t.Fatalf("settlement missing at posted time: %+v", after.Bills)
	}
	assertMoney(t, after.Bills[0].Amount, 80)
	// 1608.05 posted snapshot minus the 80 settlement at its posted time.
	assertMoney(t, after.Cash.Available, 1528.05)
	assertMoney(t, after.StillToPayThisPeriod, 0)
	assertMoney(t, after.PaidThisPeriod, 80)
}

func TestRequestedBillSurvivesSimulatedPartialRealizationAndExactClaimReplacesWholeOccurrence(t *testing.T) {
	m := baseModel()
	m.Checkpoints[0].Balance = 100
	m.Checkpoints[0].AvailableBalance = ptr(100.0)
	m.Schedules = []types.Schedule{bill("bill", "2026-11-15", 700)}
	// A simulator can only realize 100, but its claim is not actual evidence.
	projected := payment("simulated-partial", 100, "2026-11-15T09:00:00Z")
	projected.Source = "projected"
	projected.Claim = &types.TransactionClaim{ScheduleID: "bill", OccurrenceDate: "2026-11-15"}
	m.Transactions = []types.Transaction{projected}
	s := BuildAtCut(m, withPayday(m, nil), mustDayClose(t, "2026-11-15"))
	assertMoney(t, s.StillToPayThisPeriod, 700)
	assertMoney(t, s.Cash.Available, 100)
	// Canonical claims replace an occurrence, not a guessed unpaid remainder.
	actual := projected
	actual.ID = "confirmed-partial"
	actual.Source = "banksync"
	actual.TransactionTime = stamp("2026-11-14T12:00:00Z")
	actual.PostedTime = actual.TransactionTime
	m.Transactions = append(m.Transactions, actual)
	s = BuildAtCut(m, withPayday(m, nil), mustDayClose(t, "2026-11-15"))
	assertMoney(t, s.StillToPayThisPeriod, 0)
	assertMoney(t, s.Cash.Available, 100)
	assertMoney(t, s.PaidThisPeriod, 100)
	if len(s.Bills) != 1 || s.Bills[0].Status != "paid" {
		t.Fatalf("invented residual %+v", s)
	}
}

func TestBillWindowCoversReceivedPeriodAndSameDayObservationStaysExpected(t *testing.T) {
	for _, due := range []string{"2026-10-30", "2026-11-14", "2026-11-15"} {
		t.Run(due, func(t *testing.T) {
			m := baseModel()
			rule := bill("unclaimed", due, 100)
			if due == "2026-10-30" {
				// One occurrence on the received paycheck date itself.
				rule.EndDate = ptr(types.IsoDate(due))
			}
			m.Schedules = []types.Schedule{rule}
			// This actual may have paid the bill, or be unrelated. Matching
			// its amount is not evidence; an exact claim is the only link.
			m.Transactions = []types.Transaction{payment("unclaimed-bank-actual", 100, "2026-11-01T12:00:00Z")}
			s := BuildAtCut(m, withPayday(m, nil), mustDayClose(t, "2026-11-15"))
			assertMoney(t, s.Cash.Available, 1244.43)
			// Every due date falls inside the received period starting
			// 2026-10-30, so each stays expected, priced and deducted once.
			assertMoney(t, s.StillToPayThisPeriod, 100)
			if len(s.Bills) != 1 || s.Bills[0].Status != "unpaid" {
				t.Fatalf("in-window bill %+v", s.Bills)
			}
			if due == "2026-11-15" {
				// An observation on the bill's own date neither confirms nor
				// denies payment. The bill stays expected, priced and deducted
				// once, so the subtotal and remainder stay available.
				m.Checkpoints[0].ObservedAt = stamp("2026-11-15T08:00:00Z")
				s = BuildAtCut(m, withPayday(m, nil), mustDayClose(t, "2026-11-15"))
				assertMoney(t, s.Cash.Available, 1244.43)
				if statusOf(s) != "available" || len(s.Reasons) != 0 || s.Bills[0].Status != "unpaid" {
					t.Fatalf("same-day observation changed an expected bill %+v", s)
				}
				assertMoney(t, s.StillToPayThisPeriod, 100)
			}
			m.Transactions[0].Claim = &types.TransactionClaim{ScheduleID: "unclaimed", OccurrenceDate: due}
			s = BuildAtCut(m, withPayday(m, nil), mustDayClose(t, "2026-11-15"))
			assertMoney(t, s.Cash.Available, 1244.43)
			assertMoney(t, s.StillToPayThisPeriod, 0)
			// A posted settlement inside the received period keeps its row as
			// paid evidence instead of resurfacing.
			if len(s.Bills) != 1 || s.Bills[0].Status != "paid" {
				t.Fatalf("confirmed occurrence ledger %+v", s.Bills)
			}
		})
	}
}

func TestReceivedWindowAndCashCutStayIndependent(t *testing.T) {
	m := baseModel()
	before := bill("before", "2026-10-30", 10)
	before.EndDate = ptr(types.IsoDate("2026-10-30"))
	start := bill("start", "2026-10-31", 20)
	start.EndDate = ptr(types.IsoDate("2026-10-31"))
	end := bill("end", "2026-11-30", 30)
	end.EndDate = ptr(types.IsoDate("2026-11-30"))
	after := bill("after", "2026-12-01", 40)
	after.EndDate = ptr(types.IsoDate("2026-12-01"))
	m.Schedules = []types.Schedule{before, start, end, after}
	// An observation inside the bill window but after the cash cut must never
	// replace the per-account cash evidence selected at the cut.
	m.Checkpoints = append(m.Checkpoints, types.Checkpoint{AccountID: "checking", Balance: 9999, AvailableBalance: ptr(9999.0), ObservedAt: stamp("2026-11-18T12:00:00Z")})
	m.Transactions = []types.Transaction{payment("future-window-payment", 50, "2026-11-16T12:00:00Z")}
	income := payment("future-window-income", 999, "2026-11-16T12:00:00Z")
	income.SourceAccountID = nil
	income.Destinations = []string{"checking"}
	m.Transactions = append(m.Transactions, income)
	s := BuildAtCut(m, withPayday(m, nil), mustDayClose(t, "2026-11-15"))
	assertMoney(t, s.Cash.Available, 1244.43)
	// The test salary recurs monthly from January, so the ledger's received
	// period starts 2026-10-30: the two October bills belong to it, the 11-30
	// bill funds the next period, and the 12-01 bill the one after.
	assertMoney(t, s.StillToPayThisPeriod, 30)
	if s.PeriodStart != "2026-10-30" || s.NextPaycheck == nil || *s.NextPaycheck != "2026-11-30" ||
		len(s.Bills) != 2 || s.Bills[0].Date != "2026-10-30" || s.Bills[1].Date != "2026-10-31" {
		t.Fatalf("window %+v", s)
	}
}

func TestIneligibleBillSelectionSelectsNothing(t *testing.T) {
	m := baseModel()
	gym := bill("gym", "2026-11-16", 25)
	gym.Enabled = false
	m.Schedules = []types.Schedule{gym, bill("rent", "2026-11-16", 500)}
	s := BuildAtCut(m, withPayday(m, &types.SafeSpendingSettings{BillScheduleIDs: []string{"gym"}}), mustDayClose(t, "2026-11-15"))
	if len(s.Bills) != 0 {
		t.Fatalf("stale bill selection kept bills %+v", s.Bills)
	}
	assertMoney(t, s.StillToPayThisPeriod, 0)
}

func TestPendingClaimCannotBorrowLaterRecordedAmount(t *testing.T) {
	m := baseModel()
	m.Schedules = []types.Schedule{bill("utility", "2026-11-16", 50)}
	hold := payment("hold", 0, "2026-11-14T09:00:00Z")
	hold.Pending = true
	hold.Claim = &types.TransactionClaim{ScheduleID: "utility", OccurrenceDate: "2026-11-16"}
	hold.Amount = types.TransactionAmountResolution{Resolver: "expression", Config: map[string]any{"expression": "previous"}, Inputs: map[string]types.AmountInputBinding{"previous": {Source: "provider", Provider: "model-value", Arguments: map[string]any{"id": "later"}}}}
	m.Transactions = []types.Transaction{hold, payment("later", 80, "2026-11-14T11:00:00Z")}
	s := BuildAtCut(m, withPayday(m, nil), mustDayClose(t, "2026-11-15"))
	// The hold cannot borrow a price from a later recorded row. Unknown
	// coverage leaves the uncovered portion unknown; the bill itself stays
	// unpaid at its scheduled price.
	if len(s.Bills) != 1 || s.Bills[0].Status != "pending" {
		t.Fatalf("claimed hold evidence %+v", s.Bills)
	}
	assertMoney(t, s.Bills[0].Amount, 50)
	assertMoney(t, s.StillToPayThisPeriod, 50)
	// An unpriced hold reserves nothing precise: the dated guard stays
	// without a proven figure instead of inventing one.
	if s.ForecastCashRoom != nil {
		t.Fatalf("unpriced authorization produced a precise cash guard %v", *s.ForecastCashRoom)
	}
}

func TestPendingOutsideBillWindowRespectsObservationCut(t *testing.T) {
	for _, claimedOutside := range []bool{false, true} {
		m := baseModel()
		tx := payment("earlier-hold", 363.62, "2026-11-14T12:00:00Z")
		tx.Enabled = false
		tx.Pending = true
		// A pending bank authorization has no settlement instant.
		tx.PostedTime = 0
		if claimedOutside {
			// Even a transaction dated inside the window is not a bill in it
			// when its exact claim names an earlier occurrence.
			tx.TransactionTime = stamp("2026-11-15T09:00:00Z")
			tx.Claim = &types.TransactionClaim{ScheduleID: "earlier-bill", OccurrenceDate: "2026-10-30"}
		}
		m.Transactions = []types.Transaction{tx}
		s := BuildAtCut(m, withPayday(m, nil), mustDayClose(t, "2026-11-15"))
		if len(s.Bills) != 0 {
			t.Fatalf("outside hold became bill %+v", s)
		}
		assertMoney(t, s.StillToPayThisPeriod, 0)
		if claimedOutside {
			// The pending movement occurred after the checkpoint, so it
			// replays once like a posted one; its claim on an earlier
			// occurrence keeps it out of the bill window.
			if statusOf(s) != "available" {
				t.Fatalf("post-observation pending not treated as posted %+v", s)
			}
			// 1244.43 minus the 363.62 hold that occurred after the checkpoint.
			assertMoney(t, s.Cash.Available, 880.81)
		} else {
			if statusOf(s) != "available" {
				t.Fatalf("old pending row invalidated bank observation %+v", s)
			}
			assertMoney(t, s.Cash.Available, 1244.43)
		}
	}
}

func TestEarlierOutgoingHoldNeedsBankAvailableToKnowCash(t *testing.T) {
	for _, at := range []string{"2026-11-14T12:00:00Z", "2026-11-14T20:00:00Z"} {
		t.Run(at, func(t *testing.T) {
			m := baseModel()
			m.Checkpoints[0].Source = "banksync"
			hold := payment("earlier-bank-hold", 363.62, at)
			hold.Pending = true
			hold.Enabled = false
			hold.PostedTime = 0
			m.Transactions = []types.Transaction{hold}
			m.Schedules = []types.Schedule{bill("due-one", "2026-11-15", 711.12), bill("due-two", "2026-11-15", 98.92), bill("future", "2026-11-16", 650.97)}
			s := BuildAtCut(m, withPayday(m, nil), mustDayClose(t, "2026-11-15"))
			if statusOf(s) != "available" || len(s.Reasons) != 0 || len(s.Bills) != 3 {
				t.Fatalf("observed cash invalidated or old hold deducted twice %+v", s)
			}
			assertMoney(t, s.Cash.Available, 1244.43)
			// 711.12 + 98.92 + 650.97 across the three due bills.
			assertMoney(t, s.StillToPayThisPeriod, 1461.01)

			// A posted-only checkpoint starts from posted cash and applies the
			// separate pending movement once.
			m.Checkpoints[0].AvailableBalance = nil
			s = BuildAtCut(m, withPayday(m, nil), mustDayClose(t, "2026-11-15"))
			if statusOf(s) != "available" || len(s.Reasons) != 0 || len(s.Bills) != 3 {
				t.Fatalf("posted-only checkpoint invalidated the numeric cash basis %+v", s)
			}
			assertMoney(t, s.Cash.Available, 1244.43)
			assertMoney(t, s.StillToPayThisPeriod, 1461.01)
		})
	}
}

func TestStaleBillSelectionSelectsNothing(t *testing.T) {
	m := baseModel()
	m.Schedules = []types.Schedule{bill("rent", "2026-11-20", 250)}
	cut := mustDayClose(t, "2026-11-15")
	nilSummary := BuildAtCut(m, withPayday(m, &types.SafeSpendingSettings{BillScheduleIDs: nil}), cut)
	if len(nilSummary.Bills) != 1 {
		t.Fatalf("null selection hid bills: %+v", nilSummary.Bills)
	}
	// An explicit list is authoritative, even when empty or stale: no bill
	// selection means no bills.
	for _, stored := range [][]string{{}, {"deleted-rule"}} {
		s := BuildAtCut(m, withPayday(m, &types.SafeSpendingSettings{BillScheduleIDs: stored}), cut)
		if len(s.Bills) != 0 {
			t.Fatalf("stored %v kept bills: %+v", stored, s.Bills)
		}
		assertMoney(t, s.StillToPayThisPeriod, 0)
	}
}
