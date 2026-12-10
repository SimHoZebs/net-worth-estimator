package safespending

import (
	"slices"
	"testing"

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

func TestKnownPendingCardChargeForecastsIntoOpenStatement(t *testing.T) {
	model, settings := paydayFixture(t)
	model.Transactions = append(model.Transactions,
		pricedPendingCharge("unposted-card-purchase", 35, "2026-11-14T12:00:00Z"))

	s := BuildAtCut(model, settings, nil, stamp(paydayCut))
	assertMoney(t, statementAmount(t, deriveStatements(model, settings, stamp(paydayCut)), "card-a", "closed", "2026-10-19"), 500)
	assertMoney(t, statementAmount(t, deriveStatements(model, settings, stamp(paydayCut)), "card-b", "closed", "2026-10-19"), 150)
	assertMoney(t, statementAmount(t, deriveStatements(model, settings, stamp(paydayCut)), "card-a", "estimated", "2026-11-19"), 35)
	assertMoney(t, statementAmount(t, deriveStatements(model, settings, stamp(paydayCut)), "card-b", "estimated", "2026-11-19"), 0)
	if slices.Contains(s.Reasons, ReasonStatementEstimateUnavailable) ||
		slices.Contains(s.Reasons, ReasonStatementBalanceUnavailable) {
		t.Fatalf("priced hold still blanked the payoff: %v", s.Reasons)
	}
	for _, bill := range s.Bills {
		if bill.TransactionID != nil && *bill.TransactionID == "unposted-card-purchase" {
			t.Fatalf("card charge entered the cash bill ledger %+v", bill)
		}
	}
}

func buildBeyondHorizon(t *testing.T, hold *types.Transaction) (types.SafeSpendingSummary, []types.DerivedStatement) {
	t.Helper()
	model, settings := paydayFixture(t)
	model.Accounts[1].StatementClosingDay = intDay(30)
	model.Checkpoints = append(model.Checkpoints,
		types.Checkpoint{AccountID: "card-a", Balance: -500, ObservedAt: mustDayClose(t, "2026-11-30")},
		types.Checkpoint{AccountID: "card-b", Balance: -150, ObservedAt: mustDayClose(t, "2026-11-19")})
	if hold != nil {
		model.Transactions = append(model.Transactions, *hold)
	}
	cut := mustDayClose(t, "2026-11-30")
	return BuildAtCut(model, settings, nil, cut), deriveStatements(model, settings, cut)
}

func TestLatePricedPendingChargeLandsInLaterStatement(t *testing.T) {
	base, baseStmts := buildBeyondHorizon(t, nil)
	hold := pricedPendingCharge("unposted-card-purchase", 35, "2026-11-30T12:00:00Z")
	s, _ := buildBeyondHorizon(t, &hold)

	assertMoney(t, statementAmount(t, baseStmts, "card-a", "closed", "2026-10-30"), 500)
	// The priced hold lands in the 12-30 statement, so only the 01-30 left
	// moves: 11-30 carries the billed October close plus the open November
	// estimate, the billed November 500 lands on 12-30, and the 35 hold lands
	// on 01-30.
	for _, tc := range []struct {
		date string
		left float64
	}{
		{"2026-11-30", -250},
		{"2026-12-30", -100},
	} {
		assertMoney(t, paycheckByDate(t, base, tc.date).Left, tc.left)
		assertMoney(t, paycheckByDate(t, s, tc.date).Left, tc.left)
	}
	assertMoney(t, paycheckByDate(t, base, "2027-01-30").Left, 400)
	assertMoney(t, paycheckByDate(t, s, "2027-01-30").Left, 365)
	if slices.Contains(s.Reasons, ReasonStatementEstimateUnavailable) {
		t.Fatalf("priced beyond-horizon charge blanked the forecast: %v", s.Reasons)
	}
}

func TestUnknownPendingBeyondHorizonNullsItsPaycheckLeft(t *testing.T) {
	hold := unpriced(pricedPendingCharge("unposted-card-purchase", 35, "2026-11-30T12:00:00Z"))
	s, stmts := buildBeyondHorizon(t, &hold)

	assertMoney(t, statementAmount(t, stmts, "card-a", "closed", "2026-10-30"), 500)
	if got := paycheckByDate(t, s, "2027-01-30").Left; got != nil ||
		!slices.Contains(s.Reasons, ReasonStatementEstimateUnavailable) {
		t.Fatalf("unpriced beyond-horizon charge lost its gate: %+v", s)
	}
}

func TestExactLinkedScheduleReplacesPendingEstimate(t *testing.T) {
	model, settings := paydayFixture(t)
	scheduled := bill("scheduled-card-charge", "2026-11-16", 50)
	scheduled.SourceAccountID = ptr("card-a")
	hold := unpriced(pricedPendingCharge("pending-card-charge", 0, "2026-11-16T12:00:00Z"))
	hold.Claim = &types.TransactionClaim{ScheduleID: "scheduled-card-charge", OccurrenceDate: "2026-11-16"}
	model.Transactions = append(model.Transactions, hold)
	model.Schedules = append(model.Schedules, scheduled)

	s := BuildAtCut(model, settings, nil, stamp(paydayCut))
	assertMoney(t, statementAmount(t, deriveStatements(model, settings, stamp(paydayCut)), "card-a", "estimated", "2026-11-19"), 50)
	if slices.Contains(s.Reasons, ReasonStatementEstimateUnavailable) {
		t.Fatalf("exact claimed occurrence left the payoff unknown: %v", s.Reasons)
	}
}

func TestPendingCardChargePostsAsOneExpense(t *testing.T) {
	model, settings := paydayFixture(t)
	hold := pricedPendingCharge("card-purchase", 35, "2026-11-14T12:00:00Z")
	model.Transactions = append(model.Transactions, hold)
	cut := stamp(paydayCut)
	_ = BuildAtCut(model, settings, nil, cut)
	assertMoney(t, statementAmount(t, deriveStatements(model, settings, cut), "card-a", "estimated", "2026-11-19"), 35)

	model.Transactions[0].Pending = false
	model.Transactions[0].PostedTime = stamp("2026-11-14T13:00:00Z")
	_ = BuildAtCut(model, settings, nil, cut)
	assertMoney(t, statementAmount(t, deriveStatements(model, settings, cut), "card-a", "estimated", "2026-11-19"), 35)
}

func TestPendingClaimAndPostedReplacementCountOnce(t *testing.T) {
	model, settings := paydayFixture(t)
	scheduled := bill("scheduled-card-charge", "2026-11-16", 50)
	scheduled.SourceAccountID = ptr("card-a")
	hold := pricedPendingCharge("pending-card-charge", 35, "2026-11-16T12:00:00Z")
	hold.Claim = &types.TransactionClaim{ScheduleID: "scheduled-card-charge", OccurrenceDate: "2026-11-16"}
	posted := payment("posted-card-charge", 50, "2026-11-16T12:00:00Z")
	posted.SourceAccountID = ptr("card-a")
	posted.Claim = &types.TransactionClaim{ScheduleID: "scheduled-card-charge", OccurrenceDate: "2026-11-16"}
	model.Transactions = append(model.Transactions, hold, posted)
	model.Schedules = append(model.Schedules, scheduled)

	cut := stamp(paydayCut)
	_ = BuildAtCut(model, settings, nil, cut)
	assertMoney(t, statementAmount(t, deriveStatements(model, settings, cut), "card-a", "estimated", "2026-11-19"), 50)
}

func TestUnknownPendingAmountOnlyBlanksAffectedEstimate(t *testing.T) {
	model, settings := paydayFixture(t)
	model.Transactions = append(model.Transactions,
		unpriced(pricedPendingCharge("unposted-card-purchase", 35, "2026-11-14T12:00:00Z")))

	s := BuildAtCut(model, settings, nil, stamp(paydayCut))
	assertMoney(t, statementAmount(t, deriveStatements(model, settings, stamp(paydayCut)), "card-a", "closed", "2026-10-19"), 500)
	assertMoney(t, statementAmount(t, deriveStatements(model, settings, stamp(paydayCut)), "card-b", "closed", "2026-10-19"), 150)
	assertMoney(t, statementAmount(t, deriveStatements(model, settings, stamp(paydayCut)), "card-b", "estimated", "2026-11-19"), 0)
	if statementAmount(t, deriveStatements(model, settings, stamp(paydayCut)), "card-a", "estimated", "2026-11-19") != nil ||
		!slices.Contains(s.Reasons, ReasonStatementEstimateUnavailable) {
		t.Fatalf("unknown amount affected more than its own estimate: %+v", s)
	}
}

func TestPendingCardRepaymentIsNotConfirmedCash(t *testing.T) {
	model, settings := paydayFixture(t)
	repayment := payment("pending-card-repayment", 100, "2026-11-14T12:00:00Z")
	repayment.Destinations = []string{"card-a"}
	repayment.Pending = true
	repayment.PostedTime = 0
	model.Transactions = append(model.Transactions, repayment)

	s := BuildAtCut(model, settings, nil, stamp(paydayCut))
	assertMoney(t, statementAmount(t, deriveStatements(model, settings, stamp(paydayCut)), "card-a", "closed", "2026-10-19"), 500)
	if statementAmount(t, deriveStatements(model, settings, stamp(paydayCut)), "card-a", "estimated", "2026-11-19") != nil {
		t.Fatalf("unconfirmed repayment reduced the payoff or invented cash: %+v", s)
	}
}
