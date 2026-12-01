package safespending

import (
	"slices"
	"testing"

	"github.com/simhozebs/net-worth-estimator/backend/internal/domain"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

func TestNovemberCashFundingAndNextCycleAreSeparate(t *testing.T) {
	model, settings := novemberForecastFixture()
	cut := domain.DayCloseUnix("2026-11-17")
	s := BuildAtCut(model, settings, cut)
	if s.CycleReset != "2026-11-20" || s.NextCycleEnd != "2026-12-19" || s.DaysUntilReset != 3 ||
		s.CycleStart != "2026-10-20" || s.CycleEnd != "2026-11-19" {
		t.Fatalf("unexpected global cycle %s → %s, active %s → %s (%d days)", s.CycleReset, s.NextCycleEnd, s.CycleStart, s.CycleEnd, s.DaysUntilReset)
	}
	assertMoney(t, statementAmount(t, deriveStatements(model, settings, cut), "card-a", "closed", "2026-11-17"), 275.55)
	assertMoney(t, statementAmount(t, deriveStatements(model, settings, cut), "card-b", "estimated", "2026-11-19"), 2615.01)
	assertMoney(t, s.NextCycleIncome, 3395)
	if s.CycleFundingPayday == nil || *s.CycleFundingPayday != "2026-11-30" {
		t.Fatalf("cycle funding payday = %v, want 2026-11-30", s.CycleFundingPayday)
	}
	assertMoney(t, s.IncomeFunded, 4559.09)
	assertMoney(t, s.SavingsAllowance, 4059.09)
	assertMoney(t, s.FundingRoom, 4951.09)
	assertMoney(t, s.NextCycleCarryover, 4951.09)
	assertMoney(t, s.NextCycleDiscretionary, 8346.09)
}

func TestSavingsTargetOnlyChangesTheAfterGoalAmount(t *testing.T) {
	model, settings := novemberForecastFixture()
	before := BuildAtCut(model, settings, domain.DayCloseUnix("2026-11-17"))
	settings.SavingsTarget = 900
	after := BuildAtCut(model, settings, domain.DayCloseUnix("2026-11-17"))

	for _, field := range []struct {
		name string
		get  func(*types.SafeSpendingSummary) *float64
	}{
		{"with cash cushion", func(s *types.SafeSpendingSummary) *float64 { return s.FundingRoom }},
		{"without cash cushion", func(s *types.SafeSpendingSummary) *float64 { return s.IncomeFunded }},
		{"next cycle carryover", func(s *types.SafeSpendingSummary) *float64 { return s.NextCycleCarryover }},
		{"next cycle budget", func(s *types.SafeSpendingSummary) *float64 { return s.NextCycleDiscretionary }},
	} {
		was, is := field.get(&before), field.get(&after)
		if was == nil || is == nil || *was != *is {
			t.Fatalf("savings goal changed %s: %v → %v", field.name, was, is)
		}
	}
	assertMoney(t, before.SavingsAllowance, 4059.09)
	assertMoney(t, after.SavingsAllowance, 3659.09)
	assertMoney(t, before.FundingRoom, 4951.09)
}

func novemberForecastFixture() (*types.FinancialModel, *types.SafeSpendingSettings) {
	model, settings := paydayFixture()
	settings.SavingsTarget = 500
	model.Checkpoints[0].Balance = 392
	model.Checkpoints[0].AvailableBalance = nil
	model.Accounts[1].StatementClosingDay = 17
	model.Checkpoints[1].ObservedAt = domain.DayCloseUnix("2026-11-17")
	model.Checkpoints[1].Balance = -275.55
	model.Checkpoints[2].Balance = 0
	charge := payment("card-b-spending", 2615.01, "2026-11-17T12:00:00Z")
	charge.SourceAccountID = ptr("card-b")
	model.Transactions = []types.Transaction{charge}
	model.Schedules[0].StartDate = "2026-11-21"
	model.Schedules[0].Amount = fixed(91.08)
	model.Schedules[0].EndDate = ptr("2026-11-21")
	model.Schedules[1].Amount = fixed(7449.65)
	housing := bill("housing", "2026-12-01", 3963.57)
	laterPeriod := bill("later-period", "2027-01-30", 999)
	model.Schedules = append(model.Schedules, housing, laterPeriod)
	settings.BillScheduleIDs = append(settings.BillScheduleIDs, housing.ID, laterPeriod.ID)
	return model, settings
}

func TestCurrentCycleCardPurchaseAfterItsCloseConsumesCarryoverOnce(t *testing.T) {
	model, settings := novemberForecastFixture()
	charge := payment("card-a-new-purchase", 100, "2026-11-18T12:00:00Z")
	charge.SourceAccountID = ptr("card-a")
	model.Transactions = append(model.Transactions, charge)
	s := BuildAtCut(model, settings, domain.DayCloseUnix("2026-11-18"))
	assertMoney(t, s.NextCycleCarryover, 4851.09)
	assertMoney(t, s.NextCycleIncome, 3395)
	assertMoney(t, s.NextCycleDiscretionary, 8246.09)

	// Reduce the first paycheck until the outstanding card purchase binds
	// today's cash spending, even though the bill is paid next month.
	model.Schedules[1].Amount = fixed(6883.21)
	s = BuildAtCut(model, settings, domain.DayCloseUnix("2026-11-18"))
	assertMoney(t, s.NextCycleCarryover, 4284.65)
	assertMoney(t, s.IncomeFunded, 3892.65)
}

func TestConfiguredPayoffDoesNotMoveScheduledIncome(t *testing.T) {
	model, settings := paydayFixture()
	settings.CardPayoffDay = 18
	model.Checkpoints[0].Balance = 500
	model.Checkpoints[0].AvailableBalance = nil
	s := BuildAtCut(model, settings, stamp(paydayCut))
	if s.PayoffDate != "2026-11-18" {
		t.Fatalf("payoff %q, want 2026-11-18", s.PayoffDate)
	}
	assertMoney(t, s.IncomeFunded, 400)
	assertMoney(t, s.FundingRoom, 900)
}

func TestLaterCashShortfallLimitsTodayEvenWhenNextIncomeIsPositive(t *testing.T) {
	model, settings := paydayFixture()
	model.Schedules[1].Amount = fixed(1200)
	model.Schedules[1].EndDate = ptr("2026-11-30")
	later := model.Schedules[1]
	later.ID, later.StartDate, later.EndDate, later.Amount = "later-pay", "2026-12-31", nil, fixed(5000)
	nextCard := bill("dec-card", "2026-12-17", 1500)
	nextCard.SourceAccountID = ptr("card-a")
	nextCard.EndDate = ptr(nextCard.StartDate)
	model.Schedules = append(model.Schedules, later, nextCard)
	settings.IncomeScheduleIDs = append(settings.IncomeScheduleIDs, later.ID)

	s := BuildAtCut(model, settings, stamp(paydayCut))
	// The Dec 30 payoff precedes Dec 31 income. It leaves the first
	// funding bucket short; the later paycheck cannot fix that checkpoint.
	// The cycle budget follows the active cycle's funding paycheck; the later
	// paycheck cannot erase the established shortfall in the cash timeline.
	assertMoney(t, s.NextCycleCarryover, 1450)
	assertMoney(t, s.NextCycleIncome, 3250)
	assertMoney(t, s.ForecastCashRoom, -300)
}

func TestUnpricedFutureBillLeavesExactSafeToSpendUnknown(t *testing.T) {
	model, settings := novemberForecastFixture()
	unknown := bill("unpriced-next-period-bill", "2026-12-15", 100)
	unknown.Amount.Resolver = "unavailable"
	model.Schedules = append(model.Schedules, unknown)
	settings.BillScheduleIDs = append(settings.BillScheduleIDs, unknown.ID)

	s := BuildAtCut(model, settings, domain.DayCloseUnix("2026-11-17"))
	if s.ForecastCashRoom != nil {
		t.Fatal("a low cash checkpoint is not a proven shortfall for payments")
	}
	if s.NextCycleDiscretionary != nil {
		t.Fatal("unpriced bill should still prevent an exact next-cycle total")
	}
}

func TestFallbackAndGlobalCycleClampIndependently(t *testing.T) {
	model, settings := paydayFixture()
	settings.CycleStartDay = 31
	settings.IncomeScheduleIDs = nil
	s := BuildAtCut(model, settings, stamp("2028-02-29T12:00:00Z"))
	if s.CycleReset != "2028-03-31" || s.NextCycleEnd != "2028-04-29" || s.DaysUntilReset != 31 ||
		s.CycleStart != "2028-02-29" || s.CycleEnd != "2028-03-30" ||
		s.PayoffDate != "2028-02-29" {
		t.Fatalf("unexpected dates and income forecast: %+v", s)
	}
}

func TestStatementClosingOnPayoffAndLatePostingBelongToFollowingPayoff(t *testing.T) {
	model, settings := paydayFixture()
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
	s := BuildAtCut(model, settings, cut)
	assertMoney(t, s.NextCycleCarryover, 1000)
	assertMoney(t, s.NextCycleIncome, 150)
	stmts := deriveStatements(model, settings, cut)
	if slices.ContainsFunc(stmts, func(row types.DerivedStatement) bool {
		return row.Kind == "closed" && string(row.ClosingDate) == s.PayoffDate
	}) {
		t.Fatalf("same-day close appeared in upcoming payoff: %+v", stmts)
	}
}

func TestPaidAndUnpaidByPayoffKeepOccurrenceAndActualDates(t *testing.T) {
	model, settings := paydayFixture()
	model.Checkpoints = append(model.Checkpoints, types.Checkpoint{AccountID: "checking", Balance: 900, ObservedAt: domain.DayCloseUnix("2026-09-30")})
	lateBill := bill("arrears", "2026-10-20", 80)
	lateBill.EndDate = ptr(lateBill.StartDate)
	model.Schedules = append(model.Schedules, lateBill)
	settings.BillScheduleIDs = append(settings.BillScheduleIDs, lateBill.ID)

	// The older observation must not roll the unlinked earlier occurrence into
	// the forecast. Being unlinked says nothing about whether it was paid.
	before := BuildAtCut(model, settings, stamp(paydayCut))
	assertMoney(t, before.UnpaidByPayday, 250)
	if len(before.Bills) != 1 || before.Bills[0].Date != "2026-11-20" {
		t.Fatalf("unlinked earlier occurrence entered the ledger %+v", before.Bills)
	}

	actual := payment("actual", 80, "2026-11-14T12:00:00Z")
	actual.Claim = &types.TransactionClaim{ScheduleID: lateBill.ID, OccurrenceDate: lateBill.StartDate}
	hold := payment("hold", 250, "2026-11-14T18:00:00Z")
	hold.Pending = true
	hold.Claim = &types.TransactionClaim{ScheduleID: "rent", OccurrenceDate: "2026-11-20"}
	model.Transactions = []types.Transaction{actual, hold}
	after := BuildAtCut(model, settings, stamp(paydayCut))
	assertMoney(t, after.PaidByPayday, 80)
	assertMoney(t, after.UnpaidByPayday, 250)
	if len(after.Bills) != 2 || after.Bills[0].Date != lateBill.StartDate ||
		after.Bills[0].ActualDate == nil || *after.Bills[0].ActualDate != "2026-11-14" ||
		after.Bills[1].Status != "pending" || after.Bills[1].ActualDate != nil {
		t.Fatalf("payment detail: %+v", after.Bills)
	}
}
