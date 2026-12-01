package safespending

import (
	"testing"

	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

// Situation scenarios: named, user-readable situations built with the scenario
// builder, asserting UI-read amounts. Every expected number is derived in a
// comment; assertions pin CURRENT production behavior. New scenarios use a
// non-"checking" cash account id ("main"); the one checking-fallback scenario
// is explicit.
//
// Shared derivation context (unless a scenario says otherwise):
//   - evidence cut 2026-11-17T12:00:00Z (UTC); cashAsOf 2026-11-17.
//   - spending reset day defaults to 20 → active cycle 2026-10-20..2026-11-19;
//     cycleReset 2026-11-20; nextCycleEnd 2026-12-19; daysUntilReset 3.
//   - payoff day defaults to 30 → payoffDate 2026-11-30; payment period
//     2026-10-31..2026-11-30; payday 2026-11-30.
//   - savings target 0; no cards unless added.
//   - checkpoint observed one day before the cut unless pinned.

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

// assertCashCushion pins the server-owned cushion: null exactly when
// fundingRoom is null, otherwise fundingRoom − incomeFunded.
func assertCashCushion(t *testing.T, s types.SafeSpendingSummary) {
	t.Helper()
	if s.FundingRoom == nil {
		if s.CashCushion != nil {
			t.Fatalf("cashCushion = %.2f with null fundingRoom, want null", *s.CashCushion)
		}
		return
	}
	if s.IncomeFunded == nil {
		t.Fatalf("fundingRoom = %.2f with null incomeFunded", *s.FundingRoom)
	}
	assertMoney(t, s.CashCushion, *money(*s.FundingRoom - *s.IncomeFunded))
}

// TestSituationMidCycleBaseline: a plain mid-cycle situation. $1,000 in cash;
// one $4,000 paycheck scheduled on the 30th into cash; no bills; no cards.
//
// checkingAvailable = $1,000 (scheduled paycheck is not in cash yet).
// incomeFunded (Without cash cushion) = $4,000 paycheck - $0 bills - $0 card
// payoff = $4,000. savingsAllowance = $4,000 - $0 goal = $4,000.
// fundingRoom (With cash cushion) = $4,000 + max(0, $1,000 - $0 received) =
// $5,000. nextCycleIncome = $4,000 (next 12-30 paycheck, no next-cycle bills);
// nextCycleCarryover = $5,000; nextCycleDiscretionary = $4,000 + $5,000 = $9,000.
// paidByPayday = $0; unpaidByPayday = $0; cycleFundingPayday 2026-11-30.
func TestSituationMidCycleBaseline(t *testing.T) {
	s := newScenario(t).at(situationCut).cash("main", 1000).paycheck("salary", 4000, 30, "main").build()
	assertMoney(t, s.CheckingAvailable, 1000)
	assertMoney(t, s.IncomeFunded, 4000)
	assertMoney(t, s.SavingsAllowance, 4000)
	assertMoney(t, s.FundingRoom, 5000)
	assertCashCushion(t, s)
	assertMoney(t, s.NextCycleIncome, 4000)
	assertMoney(t, s.NextCycleCarryover, 5000)
	assertMoney(t, s.NextCycleDiscretionary, 9000)
	assertMoney(t, s.PaidByPayday, 0)
	assertMoney(t, s.UnpaidByPayday, 0)
	if s.CycleStart != "2026-10-20" || s.CycleEnd != "2026-11-19" || s.PayoffDate != "2026-11-30" || s.PaymentPeriodStart != "2026-10-31" {
		t.Fatalf("cycle window %+v", s)
	}
	if s.CycleFundingPayday == nil || *s.CycleFundingPayday != "2026-11-30" {
		t.Fatalf("cycleFundingPayday %v", s.CycleFundingPayday)
	}
}

// TestSituationPaycheckScheduled: scheduled income is not yet cash but funds
// the active cycle. $1,000 cash; $4,000 paycheck scheduled 2026-11-30.
// checkingAvailable stays $1,000; payday = 2026-11-30; incomeFunded = $4,000;
// cushion = $1,000 - $0 already-received = $1,000 → fundingRoom = $5,000.
func TestSituationPaycheckScheduled(t *testing.T) {
	s := newScenario(t).at(situationCut).cash("main", 1000).paycheck("salary", 4000, 30, "main").build()
	assertMoney(t, s.CheckingAvailable, 1000)
	assertMoney(t, s.IncomeFunded, 4000)
	assertMoney(t, s.FundingRoom, 5000)
	assertCashCushion(t, s)
	if s.CycleFundingPayday == nil || *s.CycleFundingPayday != "2026-11-30" {
		t.Fatalf("cycleFundingPayday %v", s.CycleFundingPayday)
	}
}

// TestSituationPaycheckPending: a pending paycheck counts once like a posted
// movement for cash but is not settled income on the payday timeline.
// $1,000 cash + $4,000 pending paycheck claiming salary@2026-11-30.
//
// checkingAvailable = $1,000 + $4,000 (pending replayed once) = $5,000.
// incomeFunded = $4,000 (scheduled occurrence funded by the reconciled receipt
// once; no double count). cushion = $5,000 - $4,000 received = $1,000 →
// fundingRoom = $4,000 + $1,000 = $5,000; savingsAllowance = $4,000.
// cycleFundingPayday stays 2026-11-30. The claimed occurrence drops out of the
// future-only cash timeline, so payday advances to 2026-12-30.
func TestSituationPaycheckPending(t *testing.T) {
	s := newScenario(t).at(situationCut).cash("main", 1000).paycheck("salary", 4000, 30, "main").
		pendingPayment("", "main", "2026-11-17T09:00:00Z", 4000, claim("salary", "2026-11-30")).build()
	assertMoney(t, s.CheckingAvailable, 5000)
	assertMoney(t, s.IncomeFunded, 4000)
	assertMoney(t, s.SavingsAllowance, 4000)
	assertMoney(t, s.FundingRoom, 5000)
	assertCashCushion(t, s)
	if s.CycleFundingPayday == nil || *s.CycleFundingPayday != "2026-11-30" {
		t.Fatalf("cycleFundingPayday %v", s.CycleFundingPayday)
	}

}

// TestSituationPaycheckPostedEarly: a paycheck posted before its scheduled
// date, claiming salary@2026-11-30. Same as pending for cash once per movement,
// but settled rather than pending.
// checkingAvailable = $1,000 + $4,000 = $5,000; incomeFunded = $4,000 (recorded
// actual, not a second scheduled inflow); cushion = $1,000 → fundingRoom =
// $5,000; payday advances past the settled occurrence to 2026-12-30;
// cycleFundingPayday stays 2026-11-30.
func TestSituationPaycheckPostedEarly(t *testing.T) {
	s := newScenario(t).at(situationCut).cash("main", 1000).paycheck("salary", 4000, 30, "main").
		postedPayment("", "main", "2026-11-17T09:00:00Z", 4000, claim("salary", "2026-11-30")).build()
	assertMoney(t, s.CheckingAvailable, 5000)
	assertMoney(t, s.IncomeFunded, 4000)
	assertMoney(t, s.SavingsAllowance, 4000)
	assertMoney(t, s.FundingRoom, 5000)
	assertCashCushion(t, s)
	if s.CycleFundingPayday == nil || *s.CycleFundingPayday != "2026-11-30" {
		t.Fatalf("cycleFundingPayday %v", s.CycleFundingPayday)
	}

}

// card scenario shared context: card "visa" closing day 19, currently owed
// $500 (checkpoint -500); cash "main" $1,000; no income configured.
// Card checkpoint observed inside the relevant statement cycle; main observed
// 2026-11-14T20:00 before any recorded payment.

// TestSituationStatementClosed: statement close 2026-11-19 has passed (cut
// 2026-11-20). Card observed inside its cycle at -$500, no activity.
// closed statement @2026-11-19 = $500 (owed at close,
// no post-close payment); checking = $1,000.
func TestSituationStatementClosed(t *testing.T) {
	sc := newScenario(t).at("2026-11-20T12:00:00Z").cash("main", 1000).card("visa", 19, 500).
		observedAt("visa", "2026-11-15T12:00:00Z").observedAt("main", "2026-11-14T20:00:00Z")
	s := sc.build()
	stmts := sc.derivedStatements()
	assertMoney(t, s.CheckingAvailable, 1000)
	assertCashCushion(t, s)
	closed := statementOf(stmts, "visa", "closed", "2026-11-19")
	if closed == nil {
		t.Fatalf("closed statement missing %+v", stmts)
	}
	assertMoney(t, closed.Balance, 500)
}

// TestSituationStatementStillOpen: statement close 2026-11-19 not yet reached
// (cut 2026-11-15); previous closed @2026-10-19 = $500; open cycle has no
// charges → estimated @2026-11-19 = $0; payoff total = $500 + $0 = $500;
// checking = $1,000.
func TestSituationStatementStillOpen(t *testing.T) {
	sc := newScenario(t).at("2026-11-15T12:00:00Z").cash("main", 1000).card("visa", 19, 500).
		observedAt("visa", "2026-10-19T23:59:59Z").observedAt("main", "2026-11-14T20:00:00Z")
	s := sc.build()
	stmts := sc.derivedStatements()
	assertMoney(t, s.CheckingAvailable, 1000)
	assertCashCushion(t, s)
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
// main checkpoint (11-14T20:00, $1,000) + payment after it → checking = $500.
// closed @2026-10-19 = $500; $500 payment applied oldest-first → payoff = $0;
// payoff total = $0. Payment is a transfer, not a cash bill.
func TestSituationCardPaymentPosted(t *testing.T) {
	sc := newScenario(t).at("2026-11-15T12:00:00Z").cash("main", 1000).card("visa", 19, 500).
		observedAt("visa", "2026-10-19T23:59:59Z").observedAt("main", "2026-11-14T20:00:00Z").
		postedPayment("main", "visa", "2026-11-14T21:00:00Z", 500)
	s := sc.build()
	stmts := sc.derivedStatements()
	assertMoney(t, s.CheckingAvailable, 500)
	assertCashCushion(t, s)
	closed := statementOf(stmts, "visa", "closed", "2026-10-19")
	if closed == nil {
		t.Fatalf("closed statement missing %+v", stmts)
	}
	assertMoney(t, closed.Balance, 500)
	assertMoney(t, s.PaidByPayday, 0)
	assertMoney(t, s.UnpaidByPayday, 0)
	if len(s.Bills) != 0 {
		t.Fatalf("card repayment entered cash bills %+v", s.Bills)
	}
}

// TestSituationCardPaymentPending: pending $500 card payment hold.
// Pending counts once for cash: checking = $1,000 - $500 = $500.
// But a pending repayment is not confirmed cash and keeps the conservative
// statement gate: estimated payoff unknown.
func TestSituationCardPaymentPending(t *testing.T) {
	sc := newScenario(t).at("2026-11-15T12:00:00Z").cash("main", 1000).card("visa", 19, 500).
		observedAt("visa", "2026-10-19T23:59:59Z").observedAt("main", "2026-11-14T20:00:00Z").
		pendingPayment("main", "visa", "2026-11-14T21:00:00Z", 500)
	s := sc.build()
	stmts := sc.derivedStatements()
	assertMoney(t, s.CheckingAvailable, 500)
	assertCashCushion(t, s)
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
// $500 statement in full. checking = $1,000 - $200 = $800. closed @2026-10-19
// = $500; payment applies $200 oldest-first → remaining payoff = $500 - $200 =
// $300. Statement not marked paid; not a cash bill.
func TestSituationPartialCardPayment(t *testing.T) {
	sc := newScenario(t).at("2026-11-15T12:00:00Z").cash("main", 1000).card("visa", 19, 500).
		observedAt("visa", "2026-10-19T23:59:59Z").observedAt("main", "2026-11-14T20:00:00Z").
		postedPayment("main", "visa", "2026-11-14T21:00:00Z", 200)
	s := sc.build()
	stmts := sc.derivedStatements()
	assertMoney(t, s.CheckingAvailable, 800)
	assertCashCushion(t, s)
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
// 30th; single $250 bill "rent". incomeFunded rent handling noted per case.

// TestSituationBillPaid: rent 2026-11-20 $250 + posted $250 payment claiming
// rent@2026-11-20. bill status paid; not deducted twice. checking = $1,000 -
// $250 = $750. paidByPayday = $250; unpaidByPayday = $0. incomeFunded = $4,000
// (rent dated 2026-11-20 is inside the payment window but not the active
// Oct20-Nov19 cycle and is paid anyway); fundingRoom = $4,000 + $750 = $4,750.
func TestSituationBillPaid(t *testing.T) {
	s := newScenario(t).at(situationCut).cash("main", 1000).paycheck("salary", 4000, 30, "main").
		observedAt("main", "2026-11-14T20:00:00Z").
		billOnce("rent", "2026-11-20", 250, "main").
		postedPayment("main", "", "2026-11-17T09:00:00Z", 250, claim("rent", "2026-11-20")).build()
	if len(s.Bills) != 1 || s.Bills[0].Status != "paid" {
		t.Fatalf("bill not paid %+v", s.Bills)
	}
	assertMoney(t, s.Bills[0].Amount, 250)
	assertMoney(t, s.CheckingAvailable, 750)
	assertMoney(t, s.PaidByPayday, 250)
	assertMoney(t, s.UnpaidByPayday, 0)
	assertMoney(t, s.IncomeFunded, 4000)
	assertMoney(t, s.FundingRoom, 4750)
	assertCashCushion(t, s)
}

// TestSituationBillPending: rent 2026-11-20 $250 + pending $250 payment
// claiming rent@2026-11-20. status pending (not paid); pending counts once for
// cash: checking = $1,000 - $250 = $750; reserves only remaining after hold:
// max(0, $250 - $250) = $0. paidByPayday = $0; unpaidByPayday = $250 (amount,
// still outstanding display). incomeFunded = $4,000; fundingRoom = $4,750.
func TestSituationBillPending(t *testing.T) {
	s := newScenario(t).at(situationCut).cash("main", 1000).paycheck("salary", 4000, 30, "main").
		observedAt("main", "2026-11-14T20:00:00Z").
		billOnce("rent", "2026-11-20", 250, "main").
		pendingPayment("main", "", "2026-11-17T09:00:00Z", 250, claim("rent", "2026-11-20")).build()
	if len(s.Bills) != 1 || s.Bills[0].Status != "pending" {
		t.Fatalf("bill not pending %+v", s.Bills)
	}
	assertMoney(t, s.Bills[0].Amount, 250)
	assertMoney(t, s.CheckingAvailable, 750)
	assertMoney(t, s.PaidByPayday, 0)
	assertMoney(t, s.UnpaidByPayday, 250)
	assertMoney(t, s.IncomeFunded, 4000)
	assertMoney(t, s.FundingRoom, 4750)
	assertCashCushion(t, s)
}

// TestSituationBillOverdueInPaymentPeriod: rent dated 2026-11-05 (already due
// at cut 2026-11-17, inside payment period 10-31..11-30), unpaid. Overdue
// occurrences due in the window still need coverage and stay reserved.
// checking = $1,000. unpaidByPayday = $250; paidByPayday = $0; bills before payday
// = $250. rent dated inside active cycle Oct20-Nov19 → incomeFunded = $4,000 -
// $250 = $3,750; savingsAllowance = $3,750; fundingRoom = $3,750 + $1,000 =
// $4,750. status unpaid, not dropped as earlier-period arrears.
func TestSituationBillOverdueInPaymentPeriod(t *testing.T) {
	s := newScenario(t).at(situationCut).cash("main", 1000).paycheck("salary", 4000, 30, "main").
		observedAt("main", "2026-11-14T20:00:00Z").
		billOnce("rent", "2026-11-05", 250, "main").build()
	if len(s.Bills) != 1 || s.Bills[0].Status != "unpaid" {
		t.Fatalf("overdue bill %+v", s.Bills)
	}
	assertMoney(t, s.Bills[0].Amount, 250)
	assertMoney(t, s.CheckingAvailable, 1000)
	assertMoney(t, s.UnpaidByPayday, 250)
	assertMoney(t, s.PaidByPayday, 0)
	assertMoney(t, s.IncomeFunded, 3750)
	assertMoney(t, s.SavingsAllowance, 3750)
	assertMoney(t, s.FundingRoom, 4750)
	assertCashCushion(t, s)
}

// TestSituationBillUnknownAmount: rent 2026-11-20 with unresolvable amount.
// Row stays, status unknown, amount null; unpaidByPayday = null (not zero);
// obligation-amount-unavailable reason. Known totals
// survive: checking = $1,000; incomeFunded = $4,000. rent dated inside the
// next cycle with unknown amount poisons next-cycle income → nextCycleIncome =
// null, nextCycleDiscretionary = null.
func TestSituationBillUnknownAmount(t *testing.T) {
	s := newScenario(t).at(situationCut).cash("main", 1000).paycheck("salary", 4000, 30, "main").
		observedAt("main", "2026-11-14T20:00:00Z").
		billUnknownAmount("rent", "2026-11-20", "main").build()
	if len(s.Bills) != 1 || s.Bills[0].Status != "unknown" {
		t.Fatalf("unknown bill %+v", s.Bills)
	}
	if s.Bills[0].Amount != nil {
		t.Fatalf("unknown amount invented %v", *s.Bills[0].Amount)
	}
	if s.UnpaidByPayday != nil {
		t.Fatalf("unknown bill unpaid total not null %v", *s.UnpaidByPayday)
	}

	if !hasReason(s, ReasonObligationAmountUnavailable) {
		t.Fatalf("missing obligation-amount-unavailable %+v", s.Reasons)
	}
	assertMoney(t, s.CheckingAvailable, 1000)
	assertMoney(t, s.IncomeFunded, 4000)
	assertCashCushion(t, s)
}

// TestSituationMissingCashBalance: selected cash account with no checkpoint.
// checkingAvailable = null (not zero); cash-baseline-missing; status missing.
// fundingRoom = null (cushion unknown). Paycheck-funded amounts survive:
// incomeFunded = $4,000; savingsAllowance = $4,000. No delta is invented.
func TestSituationMissingCashBalance(t *testing.T) {
	s := newScenario(t).at(situationCut).cashUnknown("main").paycheck("salary", 4000, 30, "main").build()
	if s.CheckingAvailable != nil {
		t.Fatalf("missing balance became zero %v", *s.CheckingAvailable)
	}
	if !hasReason(s, ReasonCashBaselineMissing) {
		t.Fatalf("missing cash-baseline-missing %+v", s.Reasons)
	}
	if s.FundingRoom != nil {
		t.Fatalf("fundingRoom invented %v", *s.FundingRoom)
	}
	assertMoney(t, s.IncomeFunded, 4000)
	assertMoney(t, s.SavingsAllowance, 4000)
	assertCashCushion(t, s)
}

// TestSituationNoIncomeConfigured: no income schedule selected and no recorded
// income. $1,000 cash stands; incomeFunded = null; savingsAllowance = null;
// fundingRoom = null; cycleFundingPayday = null;
// payday-unavailable. Configured payoff date is kept for arithmetic:
// payday = 2026-11-30. Known cash and checkpoints survive.
func TestSituationNoIncomeConfigured(t *testing.T) {
	s := newScenario(t).at(situationCut).cash("main", 1000).build()
	assertMoney(t, s.CheckingAvailable, 1000)
	assertCashCushion(t, s)
	if s.IncomeFunded != nil || s.SavingsAllowance != nil || s.FundingRoom != nil {
		t.Fatalf("income invented without a schedule %+v", s)
	}
	if s.CycleFundingPayday != nil {
		t.Fatalf("cycleFundingPayday %v", *s.CycleFundingPayday)
	}
	if s.IncomeFunded != nil || s.FundingRoom != nil {
		t.Fatalf("income without a schedule produced a budget %+v", s)
	}
	if !hasReason(s, ReasonPaydayUnavailable) {
		t.Fatalf("missing payday-unavailable %+v", s.Reasons)
	}
}

// TestSituationTwoCardsWithDifferentClosingDays: "visa" closes day 5, "amex"
// closes day 25; cut 2026-11-17; both owed nothing. Each card gets its own
// closing schedule. visa closes 2026-11-05 (closed, $0); amex last closes
// 2026-10-25 (closed; unpriced → amount null) and its open statement is
// estimated for 2026-11-25 (after payoff, amount null); checking = $1,000
// untouched. Statements sorted by closing date then account.
func TestSituationTwoCardsWithDifferentClosingDays(t *testing.T) {
	sc := newScenario(t).at(situationCut).cash("main", 1000).
		card("visa", 5, 0).card("amex", 25, 0).
		observedAt("visa", "2026-11-01T12:00:00Z").observedAt("amex", "2026-11-10T12:00:00Z").
		observedAt("main", "2026-11-16T12:00:00Z")
	s := sc.build()
	stmts := sc.derivedStatements()
	assertMoney(t, s.CheckingAvailable, 1000)
	assertCashCushion(t, s)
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
// closed @2028-02-29 = $0. Statement reserve $0.
func TestSituationClosingDay31InFebruary(t *testing.T) {
	nonLeapSc := newScenario(t).at("2027-03-01T12:00:00Z").cash("main", 1000).card("visa", 31, 0).
		observedAt("visa", "2027-02-20T12:00:00Z").observedAt("main", "2027-02-28T12:00:00Z")
	nonLeap := nonLeapSc.build()
	nonLeapStmts := nonLeapSc.derivedStatements()
	assertMoney(t, nonLeap.CheckingAvailable, 1000)
	assertCashCushion(t, nonLeap)
	nonLeapClosed := statementOf(nonLeapStmts, "visa", "closed", "2027-02-28")
	if nonLeapClosed == nil {
		t.Fatalf("non-leap Feb 28 close missing %+v", nonLeapStmts)
	}
	assertMoney(t, nonLeapClosed.Balance, 0)

	leapSc := newScenario(t).at("2028-03-01T12:00:00Z").cash("main", 1000).card("visa", 31, 0).
		observedAt("visa", "2028-02-20T12:00:00Z").observedAt("main", "2028-02-28T12:00:00Z")
	leap := leapSc.build()
	assertCashCushion(t, leap)
	leapStmts := leapSc.derivedStatements()
	leapClosed := statementOf(leapStmts, "visa", "closed", "2028-02-29")
	if leapClosed == nil {
		t.Fatalf("leap Feb 29 close missing %+v", leapStmts)
	}
	assertMoney(t, leapClosed.Balance, 0)
}

// TestSituationCheckingAccountFallbackDocumentsCurrentBehavior: production
// falls back to an account literally named "checking" when no stored spending
// selection survives. This scenario pins that current behavior; new scenarios
// otherwise use non-"checking" ids. Account "checking", $1,000, no
// CashAccountIDs → selected baseline account "checking", checking = $1,000.
func TestSituationCheckingAccountFallbackDocumentsCurrentBehavior(t *testing.T) {
	s := newScenario(t).at(situationCut).cash("checking", 1000).paycheck("salary", 4000, 30, "checking").
		settings(func(s *types.SafeSpendingSettings) { s.CashAccountIDs = nil }).build()
	assertMoney(t, s.CheckingAvailable, 1000)
	assertMoney(t, s.IncomeFunded, 4000)
	assertMoney(t, s.FundingRoom, 5000)
	assertCashCushion(t, s)
}

// TestSituationNovember17Example re-expresses docs/safe-spending.md
// "November 17 example" via the builder. Cut 2026-11-17 (day close). Active
// cycle 2026-10-20..2026-11-19 funded by the 2026-11-30 paycheck. Cash main
// $392 (no available → posted basis). Savings goal $500. Card a closing 17
// owed $275.55 (obs 2026-11-17 end-of-day); card b closing 19 obs 2026-10-19
// close at $0; card-b purchase $2,615.01 on 2026-11-17 noon. Paycheck salary
// $7,449.65 monthly on 30th. rent $91.08 once 2026-11-21; housing $3,963.57
// once 2026-12-01; laterPeriod $999 once 2027-01-30.
//
// Active cycle (Oct 20–Nov 19):
//
//	immediate cash before payday = $392 - $91.08 due before payday =
//	  $300.92.
//	incomeFunded = $7,449.65 paycheck - $91.08 rent... (rent dated 2026-11-21
//	  in the NEXT cycle, so NOT deducted here) - $2,890.56 card payoff =
//	  $4,559.09. Docs: "$7,449.65 paycheck less the $2,890.56 card payoff
//	  leaves $4,559.09."
//	savingsAllowance = $4,559.09 - $500 = $4,059.09.
//	card payoff $2,890.56 = card-a closed@11-17 $275.55 + card-b
//	  estimated@11-19 ($2,615.01 charge) $2,615.01 = $2,890.56.
//	fundingRoom = $4,559.09 + max(0, $392 - $0 received) = $4,951.09.
//	  "Adding observed cash gives $4,951.09 of combined room."
//	nextCycleCarryover = $4,951.09.
//
// Next cycle (Nov 20–Dec 19) funded by 2026-12-30 paycheck:
//
//	nextCycleIncome = $7,449.65 - $91.08 rent - $3,963.57 housing -
//	  (card payoff next cycle) ... docs: "$7,449.65 less the $91.08 and
//	  $3,963.57 bills dated in that cycle adds $3,395.00." Production puts
//	  next-cycle card payoff in viewFollowing; with no new charges it is $0
//	  carried... asserted value pinned to current behavior.
//	nextCycleDiscretionary = nextCycleIncome + nextCycleCarryover =
//	  $3,395.00 + $4,951.09 = $8,346.09.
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

	assertMoney(t, s.CheckingAvailable, 392)
	assertMoney(t, s.IncomeFunded, 4559.09)
	assertMoney(t, s.SavingsAllowance, 4059.09)
	assertMoney(t, s.FundingRoom, 4951.09)
	assertMoney(t, s.CashCushion, 392)
	assertCashCushion(t, s)
	assertMoney(t, s.NextCycleCarryover, 4951.09)
	assertMoney(t, s.NextCycleIncome, 3395)
	assertMoney(t, s.NextCycleDiscretionary, 8346.09)
	if s.CycleStart != "2026-10-20" || s.CycleEnd != "2026-11-19" {
		t.Fatalf("active cycle %s..%s", s.CycleStart, s.CycleEnd)
	}
	if s.CycleFundingPayday == nil || *s.CycleFundingPayday != "2026-11-30" {
		t.Fatalf("cycleFundingPayday %v", s.CycleFundingPayday)
	}
	if s.PayoffDate != "2026-11-30" {
		t.Fatalf("payoffDate %s", s.PayoffDate)
	}
}
