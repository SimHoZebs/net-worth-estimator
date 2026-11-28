package safespending

import (
	"testing"

	"github.com/simhozebs/net-worth-estimator/backend/internal/domain"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

// pricedPendingCharge is a bank-reported authorization on card-a. The hold
// amount resolves from the transaction itself rather than a schedule.
func pricedPendingCharge(id string, amount float64, at string) types.Transaction {
	hold := payment(id, amount, at)
	hold.SourceAccountID = ptr("card-a")
	hold.Pending = true
	hold.PostedTime = 0
	return hold
}

func unpriced(hold types.Transaction) types.Transaction {
	hold.Amount.Inputs["dynamic"] = types.AmountInputBinding{
		Source:    "provider",
		Provider:  "model-value",
		Arguments: map[string]any{"id": "unknown-hold-amount"},
	}
	return hold
}

func TestKnownPendingCardChargePricesOpenStatement(t *testing.T) {
	model, settings := paydayFixture()
	model.Transactions = append(model.Transactions,
		pricedPendingCharge("unposted-card-purchase", 35, "2026-11-14T12:00:00Z"))

	s := BuildAtCut(model, settings, stamp(paydayCut))
	assertMoney(t, statementAmount(t, s, "card-a", "closed", "2026-10-19"), 500)
	assertMoney(t, statementAmount(t, s, "card-b", "closed", "2026-10-19"), 150)
	assertMoney(t, statementAmount(t, s, "card-a", "estimated", "2026-11-19"), 35)
	assertMoney(t, statementAmount(t, s, "card-b", "estimated", "2026-11-19"), 0)
	for _, bill := range s.Bills {
		if bill.TransactionID != nil && *bill.TransactionID == "unposted-card-purchase" {
			t.Fatalf("card charge entered the cash bill ledger %+v", bill)
		}
	}
}

func buildBeyondHorizon(t *testing.T, hold *types.Transaction) types.SafeSpendingSummary {
	t.Helper()
	model, settings := paydayFixture()
	model.Accounts[1].StatementClosingDay = 30
	model.Checkpoints = append(model.Checkpoints, types.Checkpoint{AccountID: "card-b", Balance: -150, ObservedAt: domain.DayCloseUnix("2026-11-19")})
	if hold != nil {
		model.Transactions = append(model.Transactions, *hold)
	}
	return BuildAtCut(model, settings, domain.DayCloseUnix("2026-11-30"))
}

func TestLatePricedPendingChargeKeepsClosedStatement(t *testing.T) {
	hold := pricedPendingCharge("unposted-card-purchase", 35, "2026-11-30T12:00:00Z")
	s := buildBeyondHorizon(t, &hold)
	assertMoney(t, statementAmount(t, s, "card-a", "closed", "2026-10-30"), 500)
}

func TestExactLinkedScheduleReplacesPendingEstimate(t *testing.T) {
	model, settings := paydayFixture()
	scheduled := bill("scheduled-card-charge", "2026-11-16", 50)
	scheduled.SourceAccountID = ptr("card-a")
	hold := unpriced(pricedPendingCharge("pending-card-charge", 0, "2026-11-16T12:00:00Z"))
	hold.Claim = &types.TransactionClaim{ScheduleID: "scheduled-card-charge", OccurrenceDate: "2026-11-16"}
	model.Transactions = append(model.Transactions, hold)
	model.Schedules = append(model.Schedules, scheduled)

	s := BuildAtCut(model, settings, stamp(paydayCut))
	assertMoney(t, statementAmount(t, s, "card-a", "estimated", "2026-11-19"), 50)
}

func TestPendingCardChargePostsAsOneExpense(t *testing.T) {
	model, settings := paydayFixture()
	hold := pricedPendingCharge("card-purchase", 35, "2026-11-14T12:00:00Z")
	model.Transactions = append(model.Transactions, hold)
	before := BuildAtCut(model, settings, stamp(paydayCut))
	assertMoney(t, statementAmount(t, before, "card-a", "estimated", "2026-11-19"), 35)

	model.Transactions[0].Pending = false
	model.Transactions[0].PostedTime = stamp("2026-11-14T13:00:00Z")
	after := BuildAtCut(model, settings, stamp(paydayCut))
	assertMoney(t, statementAmount(t, after, "card-a", "estimated", "2026-11-19"), 35)
}

func TestPendingClaimAndPostedReplacementCountOnce(t *testing.T) {
	model, settings := paydayFixture()
	scheduled := bill("scheduled-card-charge", "2026-11-16", 50)
	scheduled.SourceAccountID = ptr("card-a")
	hold := pricedPendingCharge("pending-card-charge", 35, "2026-11-16T12:00:00Z")
	hold.Claim = &types.TransactionClaim{ScheduleID: "scheduled-card-charge", OccurrenceDate: "2026-11-16"}
	posted := payment("posted-card-charge", 50, "2026-11-16T12:00:00Z")
	posted.SourceAccountID = ptr("card-a")
	posted.Claim = &types.TransactionClaim{ScheduleID: "scheduled-card-charge", OccurrenceDate: "2026-11-16"}
	model.Transactions = append(model.Transactions, hold, posted)
	model.Schedules = append(model.Schedules, scheduled)

	s := BuildAtCut(model, settings, stamp(paydayCut))
	assertMoney(t, statementAmount(t, s, "card-a", "estimated", "2026-11-19"), 50)
}

func TestUnknownPendingAmountOnlyBlanksAffectedEstimate(t *testing.T) {
	model, settings := paydayFixture()
	model.Transactions = append(model.Transactions,
		unpriced(pricedPendingCharge("unposted-card-purchase", 35, "2026-11-14T12:00:00Z")))

	s := BuildAtCut(model, settings, stamp(paydayCut))
	assertMoney(t, statementAmount(t, s, "card-a", "closed", "2026-10-19"), 500)
	assertMoney(t, statementAmount(t, s, "card-b", "closed", "2026-10-19"), 150)
	assertMoney(t, statementAmount(t, s, "card-b", "estimated", "2026-11-19"), 0)
	if statementAmount(t, s, "card-a", "estimated", "2026-11-19") != nil {
		t.Fatalf("unknown amount priced its own estimate: %+v", s.Statements)
	}
}

func TestPendingCardRepaymentIsNotConfirmedCash(t *testing.T) {
	model, settings := paydayFixture()
	repayment := payment("pending-card-repayment", 100, "2026-11-14T12:00:00Z")
	repayment.Destinations = []string{"card-a"}
	repayment.Pending = true
	repayment.PostedTime = 0
	model.Transactions = append(model.Transactions, repayment)

	s := BuildAtCut(model, settings, stamp(paydayCut))
	assertMoney(t, statementAmount(t, s, "card-a", "closed", "2026-10-19"), 500)
	if statementAmount(t, s, "card-a", "estimated", "2026-11-19") != nil {
		t.Fatalf("unconfirmed repayment reduced the estimate %+v", s.Statements)
	}
}
