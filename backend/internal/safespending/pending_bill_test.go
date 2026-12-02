package safespending

import (
	"testing"

	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

func TestPendingClaimWithDifferentRouteDoesNotEraseCashBill(t *testing.T) {
	model, settings := paydayFixture(t)
	model.Accounts = append(model.Accounts, types.Account{ID: "other-checking", Kind: types.AccountKindCash, Enabled: true})

	hold := payment("unselected-hold", 250, "2026-11-14T12:00:00Z")
	hold.Pending = true
	hold.SourceAccountID = ptr("other-checking")
	hold.Claim = &types.TransactionClaim{ScheduleID: "rent", OccurrenceDate: "2026-11-20"}
	model.Transactions = append(model.Transactions, hold)

	s := BuildAtCut(model, settings, stamp(paydayCut))
	assertMoney(t, s.Cash.Available, 900)
	if len(s.Bills) != 1 || s.Bills[0].Status != "unpaid" {
		t.Fatalf("unfunded claim replaced the cash bill: %+v", s.Bills)
	}
}

func TestUnclaimedCoveredHoldDoesNotClearBill(t *testing.T) {
	model, settings := paydayFixture(t)
	model.Schedules[1].StartDate = "2026-10-30"
	model.Checkpoints[0].Balance = 1150
	model.Checkpoints[0].AvailableBalance = ptr(900.0)
	hold := payment("unclaimed-hold", 250, "2026-11-14T12:00:00Z")
	hold.Pending = true
	model.Transactions = append(model.Transactions, hold)

	s := BuildAtCut(model, settings, stamp(paydayCut))
	// The pending movement is already covered by the checkpoint; no gap
	// inference links it to the scheduled bill, so the bill stays reserved.
	assertMoney(t, s.Cash.Available, 900)
	assertMoney(t, s.PaidThisPeriod, 0)
	if len(s.Bills) != 1 || s.Bills[0].Status != "unpaid" {
		t.Fatalf("covered hold cleared the bill %+v", s.Bills)
	}
}

func TestPartiallyCoveredPendingBillReservesRemainingEstimate(t *testing.T) {
	model, settings := paydayFixture(t)
	model.Checkpoints[0].Balance = 950
	model.Checkpoints[0].AvailableBalance = ptr(900.0)
	hold := payment("partial-hold", 50, "2026-11-14T12:00:00Z")
	hold.Pending = true
	hold.Claim = &types.TransactionClaim{ScheduleID: "rent", OccurrenceDate: "2026-11-20"}
	model.Transactions = append(model.Transactions, hold)

	s := BuildAtCut(model, settings, stamp(paydayCut))
	assertMoney(t, s.Cash.Available, 900)
	assertMoney(t, s.Bills[0].Amount, 250)
	assertMoney(t, s.StillToPayThisPeriod, 250)
}
