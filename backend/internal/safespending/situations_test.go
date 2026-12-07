package safespending

import (
	"slices"
	"testing"

	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

// Situation scenarios: named, user-readable situations built with the scenario
// builder, asserting UI-read amounts. Every expected number is derived in a
// comment; assertions pin CURRENT production behavior. New scenarios use
// non-"checking" account ids.
//
// Shared derivation context (unless a scenario says otherwise):
//   - evidence cut 2026-11-17T12:00:00Z (UTC); cashAsOf 2026-11-17.
//   - monthly paycheck on the 30th into cash: received 2026-10-30, next
//     2026-11-30; first period 2026-10-30..2026-11-29.
//   - payoff day defaults to 30, savings target 0; no cards unless added.
//   - checkpoint observed one day before the cut unless pinned.
//
// Left is the paycheck minus its statements, direct bills in its period and
// savings goal. Spare cash is cash now minus direct bills and card payoffs
// dated before the next paycheck. The two are never added together.
const situationCut = "2026-11-17T12:00:00Z"

// statement kind helper for readable assertions.
func statementOf(statements []types.DerivedStatement, accountID, _kind, closingDate string) *types.DerivedStatement {
	for i := range statements {
		st := &statements[i]
		if st.AccountID == accountID && string(st.ClosingDate) == closingDate {
			return st
		}
	}
	return nil
}

func hasReason(s types.SafeSpendingSummary, reason string) bool {
	for _, r := range s.Reasons {
		if r == reason {
			return true
		}
	}
	return false
}

// paycheckByDate finds one ledger paycheck by its date.
func paycheckByDate(t *testing.T, s types.SafeSpendingSummary, date string) types.SafeSpendingPaycheck {
	t.Helper()
	for _, paycheck := range s.Paychecks {
		if paycheck.Date == date {
			return paycheck
		}
	}
	t.Fatalf("paycheck %s missing in %+v", date, s.Paychecks)
	return types.SafeSpendingPaycheck{}
}

// statementInPaycheck finds one card statement inside a ledger paycheck.
func statementInPaycheck(t *testing.T, paycheck types.SafeSpendingPaycheck, cardID, close string) types.SafeSpendingPaycheckStatement {
	t.Helper()
	for _, statement := range paycheck.Statements {
		if statement.CardAccountID == cardID && statement.Close == close {
			return statement
		}
	}
	t.Fatalf("statement %s@%s missing in paycheck %s: %+v", cardID, close, paycheck.Date, paycheck.Statements)
	return types.SafeSpendingPaycheckStatement{}
}

// TestSituationMidCycleBaseline: a plain mid-cycle situation. $1,000 in cash;
// one $4,000 paycheck scheduled on the 30th into cash; no bills; no cards.
//
// receivedPaycheck = 2026-10-30 ($4,000 scheduled, unclaimed past).
// nextPaycheck = 2026-11-30. periodStart = 2026-10-30. The received paycheck
// is published for browsing even with no live statement feeding it:
// left(10-30) = $4,000 - $0 statements - $0 bills - $0 goal = $4,000 and
// left(11-30) = $4,000 - $0 statements - $0 bills - $0 goal = $4,000.
// cash: available $1,000, due $0, spare $1,000.
// bills = [].
// timeline low = $1,000 (cash only, then only inflows).
func TestSituationMidCycleBaseline(t *testing.T) {
	s := newScenario(t).at(situationCut).cash("main", 1000).paycheck("salary", 4000, 30, "main").build()
	assertMoney(t, s.Cash.Available, 1000)
	assertMoney(t, s.Cash.DueBeforeNextPaycheck, 0)
	assertMoney(t, s.Cash.Spare, 1000)
	if s.Cash.NextPaycheck == nil || *s.Cash.NextPaycheck != "2026-11-30" {
		t.Fatalf("cash nextPaycheck %v", s.Cash.NextPaycheck)
	}
	upcoming := paycheckByDate(t, s, "2026-11-30")
	if upcoming.Received {
		t.Fatalf("upcoming paycheck marked received %+v", upcoming)
	}
	assertMoney(t, upcoming.Left, 4000)
	if s.PeriodStart != "2026-10-30" {
		t.Fatalf("periodStart %s", s.PeriodStart)
	}
	if s.NextPaycheck == nil || *s.NextPaycheck != "2026-11-30" {
		t.Fatalf("nextPaycheck %v", s.NextPaycheck)
	}
	assertMoney(t, s.ForecastCashRoom, 1000)
	if len(s.Bills) != 0 {
		t.Fatalf("bills %+v", s.Bills)
	}
}

// TestSituationPaycheckScheduled: scheduled income is not yet cash but funds
// its period. $1,000 cash; $4,000 paycheck scheduled 2026-11-30.
// cashAvailable stays $1,000; the 11-30 paycheck carries $4,000 scheduled;
// its left is $4,000; spare cash is $1,000.
func TestSituationPaycheckScheduled(t *testing.T) {
	s := newScenario(t).at(situationCut).cash("main", 1000).paycheck("salary", 4000, 30, "main").build()
	assertMoney(t, s.Cash.Available, 1000)
	assertMoney(t, s.Cash.Spare, 1000)
	// The received paycheck carries nothing live, so only the upcoming
	// paycheck publishes: $4,000 scheduled with a $4,000 left.
	upcoming := paycheckByDate(t, s, "2026-11-30")
	assertMoney(t, upcoming.Amount, 4000)
	assertMoney(t, upcoming.Left, 4000)
}

// TestSituationPaycheckPending: a pending paycheck counts once like a posted
// movement for cash but funds its own occurrence once. $1,000 cash + $4,000
// pending paycheck claiming salary@2026-11-30.
//
// cashAvailable = $1,000 + $4,000 (pending replayed once) = $5,000.
// The 11-30 paycheck carries the $4,000 recorded receipt once, so its left is
// $4,000. Spare = $5,000 - $0 due = $5,000. The claimed occurrence drops out
// of the future-only cash timeline, whose low stays $5,000.
func TestSituationPaycheckPending(t *testing.T) {
	s := newScenario(t).at(situationCut).cash("main", 1000).paycheck("salary", 4000, 30, "main").
		pendingPayment("", "main", "2026-11-17T09:00:00Z", 4000, claim("salary", "2026-11-30")).build()
	assertMoney(t, s.Cash.Available, 5000)
	upcoming := paycheckByDate(t, s, "2026-11-30")
	assertMoney(t, upcoming.Amount, 4000)
	assertMoney(t, upcoming.Left, 4000)
	assertMoney(t, s.Cash.Spare, 5000)
	assertMoney(t, s.ForecastCashRoom, 5000)
}

// TestSituationPaycheckPostedEarly: a paycheck posted before its scheduled
// date, claiming salary@2026-11-30. Same as pending for cash once per
// movement, but settled rather than pending.
// cashAvailable = $1,000 + $4,000 = $5,000; the 11-30 paycheck carries the
// $4,000 recorded actual; its left is $4,000; spare is $5,000.
func TestSituationPaycheckPostedEarly(t *testing.T) {
	s := newScenario(t).at(situationCut).cash("main", 1000).paycheck("salary", 4000, 30, "main").
		postedPayment("", "main", "2026-11-17T09:00:00Z", 4000, claim("salary", "2026-11-30")).build()
	assertMoney(t, s.Cash.Available, 5000)
	upcoming := paycheckByDate(t, s, "2026-11-30")
	assertMoney(t, upcoming.Amount, 4000)
	assertMoney(t, upcoming.Left, 4000)
	assertMoney(t, s.Cash.Spare, 5000)
}

// TestSituationNoReceivedPaycheckKeepsPrePaycheckBill: no paycheck on or
// before the cut, so the published ledger still starts at the first upcoming
// paycheck (2026-12-14) while the bills window starts at the cash cut
// (2026-12-01). An unlinked $100 bill due 2026-12-05 therefore stays
// visible. $1,000 cash; $3,000 monthly salary starting 2026-12-14.
//
// periodStart = 2026-12-01; nextPaycheck = 2026-12-14.
// bills = [mid 2026-12-05 $100 unpaid].
// cash due = $100, spare = $1,000 - $100 = $900.
// timeline low = $900 (the bill debits 12-05 before the 12-14 inflow).
func TestSituationNoReceivedPaycheckKeepsPrePaycheckBill(t *testing.T) {
	sc := newScenario(t).at("2026-12-01T12:00:00Z").cash("main", 1000).
		schedule(types.Schedule{
			ID:           "salary",
			Name:         "salary",
			Destinations: []string{"main"},
			Amount:       fixed(3000),
			Recurrence:   types.Recurrence{Unit: types.RecurrenceMonth, Interval: 1, MonthlyMode: types.RecurrenceMonthlyByDate},
			StartDate:    "2026-12-14",
			Enabled:      true,
		}).
		billOnce("mid", "2026-12-05", 100, "main")
	s := sc.build()
	if s.PeriodStart != "2026-12-01" {
		t.Fatalf("periodStart %s", s.PeriodStart)
	}
	if s.NextPaycheck == nil || *s.NextPaycheck != "2026-12-14" {
		t.Fatalf("nextPaycheck %v", s.NextPaycheck)
	}
	first := paycheckByDate(t, s, "2026-12-14")
	if first.Received {
		t.Fatalf("first upcoming paycheck marked received %+v", first)
	}
	if len(s.Paychecks) == 0 || s.Paychecks[0].Date != "2026-12-14" {
		t.Fatalf("ledger starts at %+v", s.Paychecks)
	}
	if len(s.Bills) != 1 || s.Bills[0].Date != "2026-12-05" {
		t.Fatalf("bills %+v", s.Bills)
	}
	assertMoney(t, s.Cash.DueBeforeNextPaycheck, 100)
	assertMoney(t, s.Cash.Spare, 900)
	assertMoney(t, s.ForecastCashRoom, 900)
}

// card scenario shared context: card "visa" closing day 19, currently owed
// $500 (checkpoint -500); cash "main" $1,000; no income configured.
// Card checkpoint observed inside the relevant statement cycle; main observed
// 2026-11-14T20:00 before any recorded payment. Without income the ledger is
// empty: statements price through the derived history read, cash stands, and
// the payment ledger reports unknown with payday-unavailable.

// TestSituationStatementClosed: statement close 2026-11-19 has passed (cut
// 2026-11-20). Card observed inside its cycle at -$500, no activity.
// closed statement @2026-11-19 = $500 (owed at close,
// no post-close payment); cash = $1,000; no paychecks.
func TestSituationStatementClosed(t *testing.T) {
	sc := newScenario(t).at("2026-11-20T12:00:00Z").cash("main", 1000).card("visa", 19, 500).
		observedAt("visa", "2026-11-15T12:00:00Z").observedAt("main", "2026-11-14T20:00:00Z")
	s := sc.build()
	stmts := sc.derivedStatements()
	assertMoney(t, s.Cash.Available, 1000)
	if len(s.Paychecks) != 0 {
		t.Fatalf("paychecks without income %+v", s.Paychecks)
	}
	if !hasReason(s, ReasonPaydayUnavailable) {
		t.Fatalf("missing payday-unavailable %+v", s.Reasons)
	}
	closed := statementOf(stmts, "visa", "closed", "2026-11-19")
	if closed == nil {
		t.Fatalf("closed statement missing %+v", stmts)
	}
	assertMoney(t, closed.Balance, 500)
}

// TestSituationStatementStillOpen: statement close 2026-11-19 not yet reached
// (cut 2026-11-15); previous closed @2026-10-19 = $500; open cycle has no
// charges → estimated @2026-11-19 = $0; cash = $1,000.
func TestSituationStatementStillOpen(t *testing.T) {
	sc := newScenario(t).at("2026-11-15T12:00:00Z").cash("main", 1000).card("visa", 19, 500).
		observedAt("visa", "2026-10-19T23:59:59Z").observedAt("main", "2026-11-14T20:00:00Z")
	s := sc.build()
	stmts := sc.derivedStatements()
	assertMoney(t, s.Cash.Available, 1000)
	if len(s.Paychecks) != 0 {
		t.Fatalf("paychecks without income %+v", s.Paychecks)
	}
	closed := statementOf(stmts, "visa", "closed", "2026-10-19")
	if closed == nil {
		t.Fatalf("closed statement missing %+v", stmts)
	}
	assertMoney(t, closed.Balance, 500)
	estimated := statementOf(stmts, "visa", "estimated", "2026-11-19")
	if estimated == nil {
		t.Fatalf("estimated statement missing %+v", stmts)
	}
	assertMoney(t, estimated.Balance, 0)
}

// TestSituationCardPaymentPosted: posted $500 payment paying the statement in
// full. Cut 2026-11-15; card owed $500; payment 2026-11-14T21:00 from main.
// cash = $1,000 - $500 = $500. closed @2026-10-19 = $500; $500 payment
// applied oldest-first → payoff remainder $0. Payment is a transfer, not a
// cash bill: bills stay empty.
func TestSituationCardPaymentPosted(t *testing.T) {
	sc := newScenario(t).at("2026-11-15T12:00:00Z").cash("main", 1000).card("visa", 19, 500).
		observedAt("visa", "2026-10-19T23:59:59Z").observedAt("main", "2026-11-14T20:00:00Z").
		postedPayment("main", "visa", "2026-11-14T21:00:00Z", 500)
	s := sc.build()
	stmts := sc.derivedStatements()
	assertMoney(t, s.Cash.Available, 500)
	closed := statementOf(stmts, "visa", "closed", "2026-10-19")
	if closed == nil {
		t.Fatalf("closed statement missing %+v", stmts)
	}
	assertMoney(t, closed.Balance, 500)
	if len(s.Bills) != 0 {
		t.Fatalf("card repayment entered cash bills %+v", s.Bills)
	}
}

// TestSituationCardPaymentPending: pending $500 card payment hold.
// Pending counts once for cash: cash = $1,000 - $500 = $500.
// But a pending repayment is not confirmed cash and keeps the conservative
// statement gate: estimated payoff unknown.
func TestSituationCardPaymentPending(t *testing.T) {
	sc := newScenario(t).at("2026-11-15T12:00:00Z").cash("main", 1000).card("visa", 19, 500).
		observedAt("visa", "2026-10-19T23:59:59Z").observedAt("main", "2026-11-14T20:00:00Z").
		pendingPayment("main", "visa", "2026-11-14T21:00:00Z", 500)
	s := sc.build()
	stmts := sc.derivedStatements()
	assertMoney(t, s.Cash.Available, 500)
	closed := statementOf(stmts, "visa", "closed", "2026-10-19")
	if closed == nil {
		t.Fatalf("closed statement missing %+v", stmts)
	}
	assertMoney(t, closed.Balance, 500)
	estimated := statementOf(stmts, "visa", "estimated", "2026-11-19")
	if estimated != nil && estimated.Balance != nil {
		t.Fatalf("pending payment lowered an unconfirmed payoff %+v", estimated)
	}

}

// TestSituationPartialCardPayment: posted $200 payment that does NOT pay the
// $500 statement in full. cash = $1,000 - $200 = $800. closed @2026-10-19
// = $500; payment applies $200 oldest-first → remaining payoff $300.
// Statement not marked paid; not a cash bill.
func TestSituationPartialCardPayment(t *testing.T) {
	sc := newScenario(t).at("2026-11-15T12:00:00Z").cash("main", 1000).card("visa", 19, 500).
		observedAt("visa", "2026-10-19T23:59:59Z").observedAt("main", "2026-11-14T20:00:00Z").
		postedPayment("main", "visa", "2026-11-14T21:00:00Z", 200)
	s := sc.build()
	stmts := sc.derivedStatements()
	assertMoney(t, s.Cash.Available, 800)
	closed := statementOf(stmts, "visa", "closed", "2026-10-19")
	if closed == nil {
		t.Fatalf("closed statement missing %+v", stmts)
	}
	assertMoney(t, closed.Balance, 500)
	if len(s.Bills) != 0 {
		t.Fatalf("card repayment entered cash bills %+v", s.Bills)
	}
}

// bill scenario shared context: $1,000 cash "main"; $4,000 paycheck on the
// 30th; received period 2026-10-30..2026-11-29; single $250 bill "rent".

// TestSituationBillPaid: rent 2026-11-20 $250 + posted $250 payment claiming
// rent@2026-11-20. bill status paid; not deducted twice. cash = $1,000 -
// $250 = $750. The rent falls inside the received period, so the received
// bills total is $250 and left(10-30) = $4,000 - $250 = $3,750.
// The rent settled before the cut, so nothing is due: spare = $750.
func TestSituationBillPaid(t *testing.T) {
	s := newScenario(t).at(situationCut).cash("main", 1000).paycheck("salary", 4000, 30, "main").
		observedAt("main", "2026-11-14T20:00:00Z").
		billOnce("rent", "2026-11-20", 250, "main").
		postedPayment("main", "", "2026-11-17T09:00:00Z", 250, claim("rent", "2026-11-20")).build()
	if len(s.Bills) != 1 || s.Bills[0].Status != "paid" {
		t.Fatalf("bill not paid %+v", s.Bills)
	}
	assertMoney(t, s.Bills[0].Amount, 250)
	assertMoney(t, s.Cash.Available, 750)
	assertMoney(t, s.Cash.Spare, 750)
	// The received paycheck is published for browsing even with no live
	// statement feeding it.
	upcoming := paycheckByDate(t, s, "2026-11-30")
	assertMoney(t, upcoming.BillsTotal, 0)
	assertMoney(t, upcoming.Left, 4000)
}

// TestSituationBillPending: rent 2026-11-20 $250 + pending $250 payment
// claiming rent@2026-11-20. status pending (not paid); pending counts once
// for cash: cash = $1,000 - $250 = $750; reserves only remaining after hold:
// max(0, $250 - $250) = $0. billsTotal = $250; left = $3,750; spare $750.
func TestSituationBillPending(t *testing.T) {
	s := newScenario(t).at(situationCut).cash("main", 1000).paycheck("salary", 4000, 30, "main").
		observedAt("main", "2026-11-14T20:00:00Z").
		billOnce("rent", "2026-11-20", 250, "main").
		pendingPayment("main", "", "2026-11-17T09:00:00Z", 250, claim("rent", "2026-11-20")).build()
	if len(s.Bills) != 1 || s.Bills[0].Status != "pending" {
		t.Fatalf("bill not pending %+v", s.Bills)
	}
	assertMoney(t, s.Bills[0].Amount, 250)
	assertMoney(t, s.Cash.Available, 750)
	assertMoney(t, s.Cash.Spare, 750)
	upcoming := paycheckByDate(t, s, "2026-11-30")
	assertMoney(t, upcoming.BillsTotal, 0)
	assertMoney(t, upcoming.Left, 4000)
}

// TestSituationBillOverdueInReceivedPeriod: rent dated 2026-11-05 (already due
// at cut 2026-11-17), unpaid. The rent falls inside the received period
// 2026-10-30..2026-11-29 and stays reserved. cash = $1,000.
// billsTotal = $250, so left(10-30) =
// $4,000 - $250 = $3,750. Spare = $1,000 - $250 = $750.
func TestSituationBillOverdueInReceivedPeriod(t *testing.T) {
	s := newScenario(t).at(situationCut).cash("main", 1000).paycheck("salary", 4000, 30, "main").
		observedAt("main", "2026-11-14T20:00:00Z").
		billOnce("rent", "2026-11-05", 250, "main").build()
	if len(s.Bills) != 1 || s.Bills[0].Status != "unpaid" {
		t.Fatalf("overdue bill %+v", s.Bills)
	}
	assertMoney(t, s.Bills[0].Amount, 250)
	assertMoney(t, s.Cash.Available, 1000)
	assertMoney(t, s.Cash.Spare, 750)
	upcoming := paycheckByDate(t, s, "2026-11-30")
	assertMoney(t, upcoming.BillsTotal, 0)
	assertMoney(t, upcoming.Left, 4000)
}

// TestSituationBillUnknownAmount: rent 2026-11-20 with unresolvable amount.
// Row stays, status unknown, amount null;
// obligation-amount-unavailable reason. The live October card statement keeps
// the received paycheck published, but its bills total is unknown, so its
// left is null. Known totals survive: cash = $1,000; the upcoming paycheck
// still carries its $4,000 amount and $4,000 left.
func TestSituationBillUnknownAmount(t *testing.T) {
	s := newScenario(t).at(situationCut).cash("main", 1000).paycheck("salary", 4000, 30, "main").
		card("visa", 19, 250).
		observedAt("main", "2026-11-14T20:00:00Z").
		observedAt("visa", "2026-10-19T23:59:59Z").
		billUnknownAmount("rent", "2026-11-20", "main").build()
	if len(s.Bills) != 1 || s.Bills[0].Status != "unknown" {
		t.Fatalf("unknown bill %+v", s.Bills)
	}
	if s.Bills[0].Amount != nil {
		t.Fatalf("unknown amount invented %v", *s.Bills[0].Amount)
	}

	if !hasReason(s, ReasonObligationAmountUnavailable) {
		t.Fatalf("missing obligation-amount-unavailable %+v", s.Reasons)
	}
	assertMoney(t, s.Cash.Available, 1000)
	received := paycheckByDate(t, s, "2026-10-30")
	if received.Left != nil {
		t.Fatalf("unknown bill left a precise left %v", *received.Left)
	}
	if received.BillsTotal != nil || received.BillsPaid != nil || received.BillsScheduled != nil {
		t.Fatalf("unknown bill left a precise split %+v", received)
	}
	upcoming := paycheckByDate(t, s, "2026-11-30")
	assertMoney(t, upcoming.Left, 4000)
	if s.Cash.Spare != nil {
		t.Fatalf("unknown bill left a precise spare %v", *s.Cash.Spare)
	}
}

// TestSituationMissingCashBalance: selected cash account with no checkpoint.
// cashAvailable = null (not zero); cash-baseline-missing; spare and the cash
// timeline stay unknown. Paycheck-funded amounts survive: left(10-30) =
// $4,000. No delta is invented.
func TestSituationMissingCashBalance(t *testing.T) {
	s := newScenario(t).at(situationCut).cashUnknown("main").paycheck("salary", 4000, 30, "main").build()
	if s.Cash.Available != nil {
		t.Fatalf("missing balance became zero %v", *s.Cash.Available)
	}
	if !hasReason(s, ReasonCashBaselineMissing) {
		t.Fatalf("missing cash-baseline-missing %+v", s.Reasons)
	}
	if s.Cash.Spare != nil {
		t.Fatalf("spare invented %v", *s.Cash.Spare)
	}
	if s.ForecastCashRoom != nil {
		t.Fatalf("timeline invented %v", *s.ForecastCashRoom)
	}
	upcoming := paycheckByDate(t, s, "2026-11-30")
	assertMoney(t, upcoming.Left, 4000)
}

// TestSituationNoIncomeConfigured: no income schedule selected and no recorded
// income. $1,000 cash stands; paychecks = []; bills = []; paid/still are
// null; periodStart is empty; nextPaycheck is null; payday-unavailable.
// Known cash survives.
func TestSituationNoIncomeConfigured(t *testing.T) {
	s := newScenario(t).at(situationCut).cash("main", 1000).build()
	assertMoney(t, s.Cash.Available, 1000)
	if len(s.Paychecks) != 0 {
		t.Fatalf("income invented without a schedule %+v", s.Paychecks)
	}
	if len(s.Bills) != 0 {
		t.Fatalf("bills without a payment window %+v", s.Bills)
	}
	if s.NextPaycheck != nil || s.Cash.NextPaycheck != nil {
		t.Fatalf("next paycheck %+v %+v", s.NextPaycheck, s.Cash.NextPaycheck)
	}
	if s.Cash.Spare != nil || s.Cash.DueBeforeNextPaycheck != nil {
		t.Fatalf("cash check without a next paycheck %+v", s.Cash)
	}
	if !hasReason(s, ReasonPaydayUnavailable) {
		t.Fatalf("missing payday-unavailable %+v", s.Reasons)
	}
}

// TestSituationNoIncomeEchoesEffectiveSelections: with no income schedules
// the ledger is empty, but the stored cash, card and bill selections still
// echo exactly so Configure never drops them.
func TestSituationNoIncomeEchoesEffectiveSelections(t *testing.T) {
	s := newScenario(t).at(situationCut).cash("main", 1000).card("visa", 19, 0).
		billOnce("rent", "2026-11-20", 250, "main").build()
	if !slices.Equal(s.EffectiveCashAccountIDs, []string{"main"}) ||
		!slices.Equal(s.EffectiveCardAccountIDs, []string{"visa"}) ||
		!slices.Equal(s.EffectiveBillScheduleIDs, []string{"rent"}) {
		t.Fatalf("selections not echoed %+v", s)
	}
	assertMoney(t, s.Cash.Available, 1000)
	if len(s.Paychecks) != 0 || len(s.Bills) != 0 {
		t.Fatalf("income-less ledger not empty %+v", s)
	}
}

// TestSituationTwoCardsWithDifferentClosingDays: "visa" closes day 5, "amex"
// closes day 25; cut 2026-11-17; both owed nothing. Each card gets its own
// closing schedule. visa closes 2026-11-05 (closed, $0); amex last closes
// 2026-10-25 (closed; unpriced → amount null) and its open statement is
// estimated for 2026-11-25 (after payoff, amount null); cash = $1,000
// untouched. Without income the ledger stays empty. Statements sorted by
// closing date then account.
func TestSituationTwoCardsWithDifferentClosingDays(t *testing.T) {
	sc := newScenario(t).at(situationCut).cash("main", 1000).
		card("visa", 5, 0).card("amex", 25, 0).
		observedAt("visa", "2026-11-01T12:00:00Z").observedAt("amex", "2026-11-10T12:00:00Z").
		observedAt("main", "2026-11-16T12:00:00Z")
	s := sc.build()
	stmts := sc.derivedStatements()
	assertMoney(t, s.Cash.Available, 1000)
	if len(s.Paychecks) != 0 {
		t.Fatalf("paychecks without income %+v", s.Paychecks)
	}
	visaClosed := statementOf(stmts, "visa", "closed", "2026-11-05")
	if visaClosed == nil {
		t.Fatalf("visa 11-05 close missing %+v", stmts)
	}
	assertMoney(t, visaClosed.Balance, 0)
	if statementOf(stmts, "visa", "closed", "2026-11-25") != nil {
		t.Fatal("visa closed on amex's day")
	}
	amexEstimated := statementOf(stmts, "amex", "estimated", "2026-11-25")
	if amexEstimated == nil {
		t.Fatalf("amex 11-25 estimate missing %+v", stmts)
	}
	if statementOf(stmts, "amex", "estimated", "2026-11-05") != nil {
		t.Fatal("amex closed on visa's day")
	}
}

// TestSituationClosingDay31InFebruary: card closing day 31. Monthly days that
// do not exist fall on the last day. Cut 2027-03-01; 2027 not a leap year:
// closing on 2027-02-28 (clamped from 31); closed @2027-02-28 = $0; checkpoint
// inside cycle. Cut 2028-03-01; 2028 leap year: closing on 2028-02-29;
// closed @2028-02-29 = $0.
func TestSituationClosingDay31InFebruary(t *testing.T) {
	nonLeapSc := newScenario(t).at("2027-03-01T12:00:00Z").cash("main", 1000).card("visa", 31, 0).
		observedAt("visa", "2027-02-20T12:00:00Z").observedAt("main", "2027-02-28T12:00:00Z")
	nonLeap := nonLeapSc.build()
	nonLeapStmts := nonLeapSc.derivedStatements()
	assertMoney(t, nonLeap.Cash.Available, 1000)
	nonLeapClosed := statementOf(nonLeapStmts, "visa", "closed", "2027-02-28")
	if nonLeapClosed == nil {
		t.Fatalf("non-leap Feb 28 close missing %+v", nonLeapStmts)
	}
	assertMoney(t, nonLeapClosed.Balance, 0)

	leapSc := newScenario(t).at("2028-03-01T12:00:00Z").cash("main", 1000).card("visa", 31, 0).
		observedAt("visa", "2028-02-20T12:00:00Z").observedAt("main", "2028-02-28T12:00:00Z")
	leap := leapSc.build()
	leapStmts := leapSc.derivedStatements()
	assertMoney(t, leap.Cash.Available, 1000)
	leapClosed := statementOf(leapStmts, "visa", "closed", "2028-02-29")
	if leapClosed == nil {
		t.Fatalf("leap Feb 29 close missing %+v", leapStmts)
	}
	assertMoney(t, leapClosed.Balance, 0)
}

// TestSituationCashFallbackSelectsFirstEnabledCash: no stored spending
// selection falls back to the first enabled cash account. Account "main",
// $1,000, no CashAccountIDs → selected baseline account "main",
// cashAvailable = $1,000; left(10-30) = $4,000; spare = $1,000.
func TestSituationCashFallbackSelectsFirstEnabledCash(t *testing.T) {
	s := newScenario(t).at(situationCut).cash("main", 1000).paycheck("salary", 4000, 30, "main").
		settings(func(s *types.SafeSpendingSettings) { s.CashAccountIDs = nil }).build()
	assertMoney(t, s.Cash.Available, 1000)
	upcoming := paycheckByDate(t, s, "2026-11-30")
	assertMoney(t, upcoming.Amount, 4000)
	assertMoney(t, upcoming.Left, 4000)
	assertMoney(t, s.Cash.Spare, 1000)
}

// TestSituationNovember17Example covers how a received paycheck's bills and an
// upcoming paycheck's card statements affect different totals. Cut 2026-11-17 (day close). Cash
// main $392 (no available → posted basis). Savings goal $500. Card a closing
// 17 owed $275.55 (obs 2026-11-17 end-of-day); card b closing 19 obs
// 2026-10-19 close at $0; card-b purchase $2,615.01 on 2026-11-17 noon.
// Paycheck salary $7,449.65 monthly on 30th. rent $91.08 once 2026-11-21;
// housing $3,963.57 once 2026-12-01; laterPeriod $999 once 2027-01-30.
//
// The received Oct 30 paycheck is published for browsing even though its
// only in-scope statement is the settled Oct 19 close. Its period still
// drives the bills, the cash check and the dated timeline.
//
// Upcoming paycheck 2026-11-30 ($7,449.65 scheduled):
//
//	card-a statement closed 2026-11-17 = $275.55, payoff 2026-11-30.
//	card-b statement open 2026-11-19 = $2,615.01 (the 11-17 purchase),
//	  payoff 2026-11-30.
//	housing 2026-12-01 falls inside its period 2026-11-30..2026-12-29.
//	left(11-30) = $7,449.65 - $2,890.56 - $3,963.57 - $500 = $95.52.
//
// Cash check: next paycheck 2026-11-30. Direct bills before it: rent $91.08.
// Card payoffs before it: card-b 10-19 payoff 10-30 = $0 (the 11-30 payoffs
// are not before the next paycheck). due = $91.08; spare = $392 - $91.08 =
// $300.92.
//
// Bills list covers through the received period end 2026-11-29: rent only.
//
// Timeline low: $392 cash falls to $300.92 at the 11-21 rent, then the 11-30
// paycheck arrives before any later debit, so the low is $300.92.
func TestSituationNovember17Example(t *testing.T) {
	const main = "main"
	s := newScenario(t).
		at("2026-11-17").
		cashPostedOnly(main, 392).
		card("card-a", 17, 275.55).
		card("card-b", 19, 0).
		observedAt(main, "2026-11-14T20:00:00Z").
		observedAt("card-a", "2026-11-17T23:59:59Z").
		observedAt("card-b", "2026-10-19T23:59:59Z").
		paycheck("salary", 7449.65, 30, main).
		billOnce("rent", "2026-11-21", 91.08, main).
		billOnce("housing", "2026-12-01", 3963.57, main).
		billOnce("later-period", "2027-01-30", 999, main).
		transaction(types.Transaction{ID: "card-b-spending", Name: "card-b-spending", SourceAccountID: ptr("card-b"), Amount: fixed(2615.01), PostedTime: stamp("2026-11-17T12:00:00Z"), TransactionTime: stamp("2026-11-17T12:00:00Z"), Enabled: true, Source: "banksync"}).
		settings(func(s *types.SafeSpendingSettings) { s.SavingsTarget = 500 }).
		build()

	assertMoney(t, s.Cash.Available, 392)
	assertMoney(t, s.Cash.DueBeforeNextPaycheck, 91.08)
	assertMoney(t, s.Cash.Spare, 300.92)
	if s.Cash.NextPaycheck == nil || *s.Cash.NextPaycheck != "2026-11-30" {
		t.Fatalf("cash nextPaycheck %v", s.Cash.NextPaycheck)
	}
	if s.PeriodStart != "2026-10-30" {
		t.Fatalf("periodStart %s", s.PeriodStart)
	}
	if s.NextPaycheck == nil || *s.NextPaycheck != "2026-11-30" {
		t.Fatalf("nextPaycheck %v", s.NextPaycheck)
	}

	// Published received paycheck, as derived above.
	upcoming := paycheckByDate(t, s, "2026-11-30")
	if upcoming.Received || upcoming.PeriodEnd != "2026-12-29" {
		t.Fatalf("upcoming paycheck %+v", upcoming)
	}
	assertMoney(t, upcoming.Amount, 7449.65)
	closedA := statementInPaycheck(t, upcoming, "card-a", "2026-11-17")
	if closedA.Kind != "closed" || closedA.PayoffDate != "2026-11-30" || closedA.Start != "2026-10-18" {
		t.Fatalf("card-a statement %+v", closedA)
	}
	assertMoney(t, closedA.Amount, 275.55)
	openB := statementInPaycheck(t, upcoming, "card-b", "2026-11-19")
	if openB.Kind != "open" || openB.PayoffDate != "2026-11-30" || openB.Start != "2026-10-20" {
		t.Fatalf("card-b statement %+v", openB)
	}
	assertMoney(t, openB.Amount, 2615.01)
	assertMoney(t, upcoming.BillsTotal, 3963.57)
	// Every paycheck carries its in-period direct bill rows, not just ids;
	// the rows drive the BillsPaid/BillsScheduled split.
	if len(upcoming.Bills) != 1 {
		t.Fatalf("upcoming bills %+v", upcoming.Bills)
	}
	housing := upcoming.Bills[0]
	if housing.ID != "schedule:housing:2026-12-01" || housing.Name != "housing" || housing.Status != "unpaid" || housing.Date != "2026-12-01" {
		t.Fatalf("housing bill %+v", housing)
	}
	assertMoney(t, housing.Amount, 3963.57)
	assertBillsMatchSplit(t, upcoming)
	// A later, non-received paycheck beyond the served bills window still
	// carries full rows (name, amount, status); top-level bills only cover
	// the received period.
	later := paycheckByDate(t, s, "2027-01-30")
	if later.Received {
		t.Fatalf("later paycheck marked received %+v", later)
	}
	if len(later.Bills) != 1 {
		t.Fatalf("later bills %+v", later.Bills)
	}
	laterPeriod := later.Bills[0]
	if laterPeriod.ID != "schedule:later-period:2027-01-30" || laterPeriod.Name != "later-period" || laterPeriod.Status != "unpaid" || laterPeriod.Date != "2027-01-30" {
		t.Fatalf("later-period bill %+v", laterPeriod)
	}
	assertMoney(t, laterPeriod.Amount, 999)
	assertBillsMatchSplit(t, later)
	if upcoming.SavingsGoal != 500 {
		t.Fatalf("savings goal %+v", upcoming)
	}
	assertMoney(t, upcoming.Left, 95.52)

	if len(s.Bills) != 1 || s.Bills[0].Status != "unpaid" || s.Bills[0].Date != "2026-11-21" {
		t.Fatalf("received-period bills %+v", s.Bills)
	}
	assertMoney(t, s.ForecastCashRoom, 300.92)
}

// assertBillsMatchSplit checks a paycheck's Bills rows against its
// BillsPaid/BillsScheduled totals in cents-preserving dollars: paid and
// pending rows count as paid, every other status counts as scheduled.
func assertBillsMatchSplit(t *testing.T, paycheck types.SafeSpendingPaycheck) {
	t.Helper()
	var paid, scheduled float64
	for _, bill := range paycheck.Bills {
		if bill.Amount == nil {
			t.Fatalf("bill amount unknown in %+v", paycheck.Bills)
		}
		if bill.Status == "paid" || bill.Status == "pending" {
			paid += *bill.Amount
		} else {
			scheduled += *bill.Amount
		}
	}
	assertMoney(t, paycheck.BillsPaid, paid)
	assertMoney(t, paycheck.BillsScheduled, scheduled)
}
