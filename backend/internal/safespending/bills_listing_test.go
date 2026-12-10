package safespending

import (
	"slices"
	"testing"

	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

// The received period starts 2026-10-30 here. An observation from an older
// cycle does not link its unlinked occurrences: a missing link says nothing
// about whether the bill was paid, so the older bill stays outside the
// ledger.
func TestUnlinkedBillBeforeReceivedPeriodStaysOutside(t *testing.T) {
	model, settings := paydayFixture(t)
	model.Schedules[1].StartDate = "2026-10-30"
	model.Checkpoints = append(model.Checkpoints, types.Checkpoint{AccountID: "checking", Balance: 900, ObservedAt: mustDayClose(t, "2026-09-30")})
	older := bill("older", "2026-10-20", 90)
	older.EndDate = ptr(older.StartDate)
	model.Schedules = append(model.Schedules, older)
	settings.BillScheduleIDs = append(settings.BillScheduleIDs, older.ID)

	s := BuildAtCut(model, settings, nil, stamp(paydayCut))
	dates := []string{}
	for _, row := range s.Bills {
		dates = append(dates, row.Date)
	}
	if !slices.Equal(dates, []string{"2026-11-20"}) {
		t.Fatalf("rolled over an unlinked older bill %v", dates)
	}

	// Even a same-amount movement in the window does not link the bill. An
	// exact claim is the only settlement evidence.
	unrelated := payment("same-amount", 90, "2026-11-10T12:00:00Z")
	model.Transactions = []types.Transaction{unrelated}
	s = BuildAtCut(model, settings, nil, stamp(paydayCut))
	dates = dates[:0]
	for _, row := range s.Bills {
		dates = append(dates, row.Date)
	}
	if !slices.Equal(dates, []string{"2026-11-20"}) {
		t.Fatalf("amount match rolled over the older bill %v", dates)
	}
}

// A settlement posted before the received period stays visible as linked
// evidence for its own earlier occurrence, while an unlinked older
// occurrence stays outside. Only a settlement inside the first period bars
// its occurrence as paid.
func TestLinkedOlderSettlementStaysVisibleWhileUnlinkedStaysOutside(t *testing.T) {
	model, settings := paydayFixture(t)
	settled := bill("settled-earlier", "2026-10-20", 90)
	settled.EndDate = ptr(settled.StartDate)
	unlinked := bill("unlinked-earlier", "2026-10-25", 70)
	unlinked.EndDate = ptr(unlinked.StartDate)
	model.Schedules = append(model.Schedules, settled, unlinked)
	settings.BillScheduleIDs = append(settings.BillScheduleIDs, settled.ID, unlinked.ID)

	actual := payment("earlier-actual", 90, "2026-11-10T12:00:00Z")
	actual.Claim = &types.TransactionClaim{ScheduleID: settled.ID, OccurrenceDate: settled.StartDate}
	model.Transactions = []types.Transaction{actual}

	s := BuildAtCut(model, settings, nil, stamp(paydayCut))
	// The linked settlement stays visible as paid for its own earlier
	// occurrence; the pre-cut unlinked occurrence stays outside. The rent
	// between the cut and the first paycheck is in the window, so it joins
	// as unpaid while counting nothing as paid.
	if len(s.Bills) != 2 || s.Bills[0].Date != settled.StartDate || s.Bills[0].Status != "paid" ||
		s.Bills[1].Date != "2026-11-20" || s.Bills[1].Status != "unpaid" {
		t.Fatalf("linked ledger %+v", s.Bills)
	}
}

// A bill that came due after the period boundary is overdue but still inside
// the current payment period. It stays in the ledger and remains reserved.
func TestOverdueBillInReceivedPeriodRemainsReserved(t *testing.T) {
	model, settings := paydayFixture(t)
	model.Schedules[1].StartDate = "2026-10-30"
	overdue := bill("overdue", "2026-11-10", 120)
	overdue.EndDate = ptr(overdue.StartDate)
	model.Schedules = append(model.Schedules, overdue)
	settings.BillScheduleIDs = append(settings.BillScheduleIDs, overdue.ID)

	s := BuildAtCut(model, settings, nil, stamp(paydayCut))
	dates := []string{}
	for _, row := range s.Bills {
		dates = append(dates, row.Date)
	}
	if !slices.Equal(dates, []string{"2026-11-10", "2026-11-20"}) {
		t.Fatalf("overdue in-period bills %v", dates)
	}
	for _, row := range s.Bills {
		if row.Status != "unpaid" || row.Amount == nil {
			t.Fatalf("overdue bill lost its reservation %+v", row)
		}
	}
}

// Served bills are non-card bills only. Card payoffs stay separate in
// the card section even when the production-shaped snapshot carries a large
// statement reserve and a small rent bill.
func TestBillListingExcludesCardPayoff(t *testing.T) {
	model, settings, profile := novemberForecastFixture(t)
	s := BuildAtCut(model, settings, profile, mustDayClose(t, "2026-11-17"))
	if len(s.Bills) != 1 || s.Bills[0].ScheduleID == nil || *s.Bills[0].ScheduleID != "rent" {
		t.Fatalf("card payoff entered the bill detail %+v", s.Bills)
	}
}

// A scheduled repayment owned by exactly one tracked card is a card-section
// row. It stays a dated reservation but leaves the served bill detail.
func TestScheduledSingleCardRepaymentExcludedFromBillDetail(t *testing.T) {
	model, settings := paydayFixture(t)
	model.Schedules[1].StartDate = "2026-10-30"
	minimum := bill("card-minimum", "2026-11-30", 150)
	minimum.Destinations = []string{"card-a"}
	model.Schedules = append(model.Schedules, minimum)
	settings.BillScheduleIDs = append(settings.BillScheduleIDs, minimum.ID)

	s := BuildAtCut(model, settings, nil, stamp(paydayCut))
	if len(s.Bills) != 1 || s.Bills[0].ScheduleID == nil || *s.Bills[0].ScheduleID != "rent" {
		t.Fatalf("single-card repayment entered the bill detail %+v", s.Bills)
	}
}

// A split transfer into two tracked cards is a real cash movement, not a
// card-section repayment. It remains served in the bill detail.
func TestScheduledSplitCardTransferStaysInBillDetail(t *testing.T) {
	model, settings := paydayFixture(t)
	model.Schedules[1].StartDate = "2026-10-30"
	split := bill("split-card-payment", "2026-11-29", 150)
	split.Destinations = []string{"card-a", "card-b"}
	model.Schedules = append(model.Schedules, split)
	settings.BillScheduleIDs = append(settings.BillScheduleIDs, split.ID)

	s := BuildAtCut(model, settings, nil, stamp(paydayCut))
	found := false
	for _, row := range s.Bills {
		if row.ScheduleID != nil && *row.ScheduleID == split.ID {
			found = true
		}
	}
	if !found || len(s.Bills) != 2 {
		t.Fatalf("split transfer missing from bill detail %+v", s.Bills)
	}
}
