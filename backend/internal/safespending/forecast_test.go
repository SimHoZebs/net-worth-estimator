package safespending

import (
	"slices"
	"testing"

	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

// The November ledger separates the received period from the next one. The
// worked numbers live in TestSituationNovember17Example; this pins the same
// fixture through the shared novemberForecastFixture shape.
func TestNovemberLedgerSeparatesPeriods(t *testing.T) {
	model, settings, profile := novemberForecastFixture(t)
	cut := mustDayClose(t, "2026-11-17")
	s := BuildAtCut(model, settings, profile, cut)
	if s.PeriodStart != "2026-10-30" || s.NextPaycheck == nil || *s.NextPaycheck != "2026-11-30" {
		t.Fatalf("unexpected ledger window %s → %v", s.PeriodStart, s.NextPaycheck)
	}
	// The received paycheck is published for browsing even with no live
	// statement feeding it — card-b's October close is settled.
	upcoming := paycheckByDate(t, s, "2026-11-30")
	assertMoney(t, upcoming.Amount, 7449.65)
	assertMoney(t, upcoming.Left, 95.52)
	assertMoney(t, s.Cash.Spare, 300.92)
	assertMoney(t, s.ForecastCashRoom, 300.92)
}

func TestMonthlySavingsGoalOnlyChangesLeft(t *testing.T) {
	model, settings, profile := novemberForecastFixture(t)
	before := BuildAtCut(model, settings, profile, mustDayClose(t, "2026-11-17"))
	profile.MonthlySavingsGoal = 900
	after := BuildAtCut(model, settings, profile, mustDayClose(t, "2026-11-17"))

	// The monthly goal applies once per month: with one paycheck a month,
	// each published left falls by exactly the added goal, while cash,
	// spare and the timeline low stay put.
	for _, date := range []string{"2026-11-30", "2026-12-30"} {
		was, is := paycheckByDate(t, before, date), paycheckByDate(t, after, date)
		if was.Left == nil || is.Left == nil || *was.Left-*is.Left != 400 {
			t.Fatalf("savings goal changed %s left by %v → %v, want 400", date, was.Left, is.Left)
		}
	}
	assertMoney(t, before.Cash.Spare, *after.Cash.Spare)
	assertMoney(t, before.ForecastCashRoom, *after.ForecastCashRoom)
	beforeDecember := paycheckByDate(t, before, "2026-12-30")
	assertMoney(t, beforeDecember.Left, 6949.65)
	afterDecember := paycheckByDate(t, after, "2026-12-30")
	assertMoney(t, afterDecember.Left, 6549.65)
}

func novemberForecastFixture(t *testing.T) (*types.FinancialModel, *types.SafeSpendingSettings, *types.FinancialProfile) {
	model, settings := paydayFixture(t)
	profile := &types.FinancialProfile{MonthlySavingsGoal: 500}
	model.Checkpoints[0].Balance = 392
	model.Checkpoints[0].AvailableBalance = nil
	model.Accounts[1].StatementClosingDay = intDay(17)
	model.Checkpoints[1].ObservedAt = mustDayClose(t, "2026-11-17")
	model.Checkpoints[1].Balance = -275.55
	model.Checkpoints[2].Balance = 0
	// The salary recurs monthly from October, so the ledger has a received
	// October paycheck that maps the billed October closes.
	model.Schedules[1].StartDate = "2026-10-30"
	charge := payment("card-b-spending", 2615.01, "2026-11-17T12:00:00Z")
	charge.SourceAccountID = ptr("card-b")
	model.Transactions = []types.Transaction{charge}
	model.Schedules[0].StartDate = "2026-11-21"
	model.Schedules[0].Amount = fixed(91.08)
	model.Schedules[0].EndDate = ptr("2026-11-21")
	model.Schedules[1].Amount = fixed(7449.65)
	housing := bill("housing", "2026-12-01", 3963.57)
	housing.EndDate = ptr("2026-12-01")
	laterPeriod := bill("later-period", "2027-01-30", 999)
	laterPeriod.EndDate = ptr("2027-01-30")
	model.Schedules = append(model.Schedules, housing, laterPeriod)
	settings.BillScheduleIDs = append(settings.BillScheduleIDs, housing.ID, laterPeriod.ID)
	return model, settings, profile
}

// A purchase dated after its statement's close lands in the next statement
// and reduces that paycheck's left once. The 11-18 card-a purchase falls in
// the 12-17 statement (payoff 12-30), so the 12-30 left falls by exactly 100
// while the 11-30 left is unchanged.
func TestPostCloseCardPurchaseReducesNextPaycheckLeftOnce(t *testing.T) {
	model, settings, profile := novemberForecastFixture(t)
	charge := payment("card-a-new-purchase", 100, "2026-11-18T12:00:00Z")
	charge.SourceAccountID = ptr("card-a")
	model.Transactions = append(model.Transactions, charge)
	s := BuildAtCut(model, settings, profile, mustDayClose(t, "2026-11-18"))
	upcoming := paycheckByDate(t, s, "2026-11-30")
	assertMoney(t, upcoming.Left, 95.52)
	december := paycheckByDate(t, s, "2026-12-30")
	assertMoney(t, december.Left, 6849.65)
}

// The configured payoff day does not move scheduled income. Payoff on the
// 18th remaps the open statements to the 12-18 payoff (funded by 11-30), but
// the paycheck dates and amounts stay on the 30th.
func TestConfiguredPayoffDoesNotMoveScheduledIncome(t *testing.T) {
	model, settings := paydayFixture(t)
	settings.CardPayoffDay = 18
	model.Checkpoints[0].Balance = 500
	model.Checkpoints[0].AvailableBalance = nil
	s := BuildAtCut(model, settings, nil, stamp(paydayCut))
	if s.NextPaycheck == nil || *s.NextPaycheck != "2026-11-30" {
		t.Fatalf("nextPaycheck %v, want 2026-11-30", s.NextPaycheck)
	}
	first := paycheckByDate(t, s, "2026-11-30")
	assertMoney(t, first.Amount, 400)
}

// A later shortfall still limits the cash timeline even when later income is
// positive: the Dec 30 payoff precedes Dec 31 income, so the guard reports the
// checkpoint before that income can repair it.
func TestLaterCashShortfallLimitsTodayEvenWhenNextIncomeIsPositive(t *testing.T) {
	model, settings := paydayFixture(t)
	model.Schedules[1].Amount = fixed(1200)
	model.Schedules[1].EndDate = ptr("2026-11-30")
	later := model.Schedules[1]
	later.ID, later.StartDate, later.EndDate, later.Amount = "later-pay", "2026-12-31", nil, fixed(5000)
	nextCard := bill("dec-card", "2026-12-17", 1500)
	nextCard.SourceAccountID = ptr("card-a")
	nextCard.EndDate = ptr(nextCard.StartDate)
	model.Schedules = append(model.Schedules, later, nextCard)
	settings.IncomeScheduleIDs = append(settings.IncomeScheduleIDs, later.ID)

	s := BuildAtCut(model, settings, nil, stamp(paydayCut))
	first := paycheckByDate(t, s, "2026-11-30")
	// The Dec 19 statement pays off Dec 30, before the Dec 31 income arrives,
	// so the Nov 30 paycheck funds it: 1200 minus 1500. The billed October
	// closes predate the ledger and stay out of the left. The rent between
	// the cut and the first paycheck joins the timeline: 900 cash minus the
	// 650 October payoffs and the 250 rent bottoms at 0 before the 1200
	// inflow, and the 1500 December payoff drives the low to -300.
	assertMoney(t, first.Left, -300)
	assertMoney(t, s.ForecastCashRoom, -300)
}

// An unpriced next-period bill leaves the dependent left and the cash guard
// unknown instead of inventing a zero.
func TestSituationUnpricedNextPeriodBillLeavesLeftAndGuardUnknown(t *testing.T) {
	model, settings, profile := novemberForecastFixture(t)
	unknown := bill("unpriced-next-period-bill", "2026-12-15", 100)
	unknown.Amount.Resolver = "unavailable"
	model.Schedules = append(model.Schedules, unknown)
	settings.BillScheduleIDs = append(settings.BillScheduleIDs, unknown.ID)

	s := BuildAtCut(model, settings, profile, mustDayClose(t, "2026-11-17"))
	if s.ForecastCashRoom != nil {
		t.Fatal("a low cash checkpoint is not a proven shortfall for payments")
	}
	december := paycheckByDate(t, s, "2026-12-30")
	if december.Left != nil {
		t.Fatal("unpriced bill should still prevent an exact period total")
	}
	if december.BillsTotal != nil || december.BillsPaid != nil || december.BillsScheduled != nil {
		t.Fatal("unpriced bill should null the total and both splits")
	}
}

// A statement closing on the payoff day belongs to the following payoff: the
// close is not yet billed when its date equals the payoff, so only strictly
// earlier closes count.
func TestStatementClosingOnPayoffBelongsToFollowingPayoff(t *testing.T) {
	model, settings := paydayFixture(t)
	settings.CardPayoffDay = 19
	for i := range model.Schedules {
		model.Schedules[i].StartDate = "2026-11-19"
	}
	model.Schedules[0].EndDate = nil
	charge := payment("late-card-charge", 50, "2026-11-12T12:00:00Z")
	charge.SourceAccountID = ptr("card-a")
	charge.TransactionTime = stamp("2026-10-18T12:00:00Z")
	model.Transactions = []types.Transaction{charge}

	cut := stamp(paydayCut)
	s := BuildAtCut(model, settings, nil, cut)
	stmts := deriveStatements(model, settings, cut)
	if slices.ContainsFunc(stmts, func(row types.DerivedStatement) bool {
		return row.Kind == "closed" && string(row.ClosingDate) == "2026-11-19"
	}) {
		t.Fatalf("same-day close appeared as billed: %+v", stmts)
	}
	// The 19th closes pay off on the 19th: the billed October closes fund
	// the 11-19 paycheck, and the 50 charge lands in the open November
	// statement funded by the 12-19 paycheck.
	assertMoney(t, s.Cash.Available, 900)
	first := paycheckByDate(t, s, "2026-11-19")
	assertMoney(t, first.Amount, 400)
	assertMoney(t, first.Left, -500)
	open := statementInPaycheck(t, paycheckByDate(t, s, "2026-12-19"), "card-a", "2026-11-19")
	assertMoney(t, open.Amount, 50)
}

// A posted settlement inside the first period keeps its own earlier
// occurrence as paid, with occurrence and actual dates intact. An unlinked
// older occurrence without a claim is still overdue and unpaid: it belongs
// to the received period rather than vanishing.
func TestPaidAndUnpaidKeepOccurrenceAndActualDates(t *testing.T) {
	model, settings := paydayFixture(t)
	model.Checkpoints = append(model.Checkpoints, types.Checkpoint{AccountID: "checking", Balance: 900, ObservedAt: mustDayClose(t, "2026-09-30")})
	lateBill := bill("arrears", "2026-10-20", 80)
	lateBill.EndDate = ptr(lateBill.StartDate)
	model.Schedules = append(model.Schedules, lateBill)
	settings.BillScheduleIDs = append(settings.BillScheduleIDs, lateBill.ID)

	// No income before 2026-11-30, so the ledger starts there, but the
	// bills window starts at the cut: the in-window rent stays inside while
	// the pre-cut arrears with no claim stays outside.
	before := BuildAtCut(model, settings, nil, stamp(paydayCut))
	if len(before.Bills) != 1 || before.Bills[0].Date != "2026-11-20" {
		t.Fatalf("overdue ledger %+v", before.Bills)
	}

	// The settlement posts 12-05, inside the first period [11-30, 12-29], so
	// it bars its own earlier occurrence and counts as paid this period.
	actual := payment("actual", 80, "2026-12-05T12:00:00Z")
	actual.Claim = &types.TransactionClaim{ScheduleID: lateBill.ID, OccurrenceDate: lateBill.StartDate}
	hold := payment("hold", 250, "2026-11-14T18:00:00Z")
	hold.Pending = true
	hold.Claim = &types.TransactionClaim{ScheduleID: "rent", OccurrenceDate: "2026-11-20"}
	model.Transactions = []types.Transaction{actual, hold}
	after := BuildAtCut(model, settings, nil, mustDayClose(t, "2026-12-05"))
	if len(after.Bills) != 2 || after.Bills[0].Date != lateBill.StartDate ||
		after.Bills[0].ActualDate == nil || *after.Bills[0].ActualDate != "2026-12-05" ||
		after.Bills[1].Status != "pending" || after.Bills[1].ActualDate != nil {
		t.Fatalf("payment detail: %+v", after.Bills)
	}
}
