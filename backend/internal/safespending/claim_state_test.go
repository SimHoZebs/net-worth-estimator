package safespending

import (
	"slices"
	"testing"

	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

func TestClaimStateIndexPostedBeatsPendingRegardlessOfOrder(t *testing.T) {
	for _, postedFirst := range []bool{false, true} {
		t.Run(map[bool]string{false: "pending first", true: "posted first"}[postedFirst], func(t *testing.T) {
			model, settings := paydayFixture(t)
			// Start the income in October so the 11-14 settlement lands
			// inside the first ledger period.
			model.Schedules[1].StartDate = "2026-10-30"
			claim := types.TransactionClaim{ScheduleID: "rent", OccurrenceDate: "2026-11-20"}
			pending := payment("pending-rent", 250, "2026-11-14T18:00:00Z")
			pending.Pending, pending.PostedTime, pending.Enabled = true, 0, false
			pending.Claim = &claim
			posted := payment("posted-rent", 250, "2026-11-14T19:00:00Z")
			posted.Claim = &claim
			if postedFirst {
				model.Transactions = []types.Transaction{posted, pending}
			} else {
				model.Transactions = []types.Transaction{pending, posted}
			}

			summary := BuildAtCut(model, settings, nil, stamp(paydayCut))
			if len(summary.Bills) != 1 || summary.Bills[0].Status != "paid" || summary.Bills[0].TransactionID == nil || *summary.Bills[0].TransactionID != posted.ID {
				t.Fatalf("winning claim = %+v, want posted transaction", summary.Bills)
			}
		})
	}
}

func TestSharedClaimStateDrivesObligationsPaydaysAndStatements(t *testing.T) {
	t.Run("obligations use posted winner", func(t *testing.T) {
		model, settings := paydayFixture(t)
		// Start the income in October so the 11-14 settlement lands
		// inside the first ledger period.
		model.Schedules[1].StartDate = "2026-10-30"
		claim := types.TransactionClaim{ScheduleID: "rent", OccurrenceDate: "2026-11-20"}
		pending := payment("pending-rent", 250, "2026-11-14T18:00:00Z")
		pending.Pending, pending.PostedTime, pending.Enabled = true, 0, false
		pending.Claim = &claim
		posted := payment("posted-rent", 250, "2026-11-14T19:00:00Z")
		posted.Claim = &claim
		model.Transactions = []types.Transaction{pending, posted}

		summary := BuildAtCut(model, settings, nil, stamp(paydayCut))
		if len(summary.Bills) != 1 || summary.Bills[0].Status != "paid" || summary.Bills[0].TransactionID == nil || *summary.Bills[0].TransactionID != posted.ID {
			t.Fatalf("obligation did not use posted claim winner: %+v", summary.Bills)
		}
	})

	t.Run("paydays use posted winner", func(t *testing.T) {
		model, settings := paydayFixture(t)
		claim := types.TransactionClaim{ScheduleID: "salary", OccurrenceDate: "2026-11-30"}
		pending := payment("pending-salary", 400, "2026-11-30T08:00:00Z")
		pending.SourceAccountID, pending.Destinations = nil, []string{"checking"}
		pending.Pending, pending.PostedTime, pending.Enabled = true, 0, false
		pending.Claim = &claim
		posted := payment("posted-salary", 400, "2026-11-30T09:00:00Z")
		posted.SourceAccountID, posted.Destinations = nil, []string{"checking"}
		posted.Claim = &claim
		model.Transactions = []types.Transaction{pending, posted}

		st := cashEvidence(model, settings, mustDayClose(t, "2026-11-30"))
		all, _ := forecastLedgerPaydays(st, "2026-11-30", "2027-11-30")
		forecasts := forecastTimelinePaydays(all, "2026-11-30", "2026-12-30")
		if len(forecasts) == 0 {
			t.Fatalf("payday forecast unavailable: %+v", forecasts)
		}
		if slices.ContainsFunc(all, func(row paydayForecast) bool { return row.date == "2026-11-30" && !row.claimed }) {
			t.Fatalf("posted payday remained forecast: %+v", all)
		}
		if forecasts[0].date != "2026-12-30" {
			t.Fatalf("next payday = %q, want 2026-12-30", forecasts[0].date)
		}
		assertMoney(t, forecasts[0].income, 400)
	})

	t.Run("statements use posted winner", func(t *testing.T) {
		model, settings := paydayFixture(t)
		settings.CardAccountIDs = []string{"card-a"}
		scheduled := bill("scheduled-card-charge", "2026-11-16", 50)
		scheduled.SourceAccountID = ptr("card-a")
		claim := types.TransactionClaim{ScheduleID: scheduled.ID, OccurrenceDate: "2026-11-16"}
		pending := pricedPendingCharge("pending-card-charge", 35, "2026-11-16T12:00:00Z")
		pending.Claim = &claim
		posted := payment("posted-card-charge", 50, "2026-11-16T13:00:00Z")
		posted.SourceAccountID, posted.Destinations = ptr("card-a"), nil
		posted.Claim = &claim
		model.Schedules = append(model.Schedules, scheduled)
		model.Transactions = []types.Transaction{pending, posted}

		_ = BuildAtCut(model, settings, nil, stamp(paydayCut))
		assertMoney(t, statementAmount(t, deriveStatements(model, settings, stamp(paydayCut)), "card-a", "estimated", "2026-11-19"), 50)
	})
}

// TestClaimedPendingParticipatesInSafeSpending proves a claimed pending hold
// (enabled, no posted time) counts as claim evidence in Safe Spending while
// its posted time stays unset.
func TestClaimedPendingParticipatesInSafeSpending(t *testing.T) {
	model, settings := paydayFixture(t)
	claim := types.TransactionClaim{ScheduleID: "rent", OccurrenceDate: "2026-11-20"}
	pending := payment("pending-rent", 250, "2026-11-14T18:00:00Z")
	pending.Pending = true
	pending.PostedTime = 0
	pending.Enabled = true
	pending.Claim = &claim
	model.Transactions = []types.Transaction{pending}

	summary := BuildAtCut(model, settings, nil, stamp(paydayCut))
	if len(summary.Bills) != 1 || summary.Bills[0].Status != "pending" {
		t.Fatalf("claimed pending occurrence = %+v, want pending claim evidence", summary.Bills)
	}
	if pending.PostedTime != 0 {
		t.Fatalf("claimed pending hold carries posted time %d, want none", pending.PostedTime)
	}
	if model.Transactions[0].PostedTime != 0 {
		t.Fatal("Safe Spending mutated the claimed pending hold's posted time")
	}
}
