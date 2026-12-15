package spending

import (
	"testing"

	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

func amountPtr(t *testing.T, got *float64, want float64) {
	t.Helper()
	if got == nil {
		t.Fatalf("amount = nil, want %v", want)
	}
	if *got != want {
		t.Fatalf("amount = %v, want %v", *got, want)
	}
}

func groupByName(t *testing.T, review types.SpendingReview, group string) types.SpendingGroup {
	t.Helper()
	for _, candidate := range review.Groups {
		if candidate.Group == group {
			return candidate
		}
	}
	t.Fatalf("groups %v lack %s", review.Groups, group)
	return types.SpendingGroup{}
}

func categoryByName(t *testing.T, group types.SpendingGroup, category string) types.SpendingCategory {
	t.Helper()
	for _, candidate := range group.Categories {
		if candidate.Category == category {
			return candidate
		}
	}
	t.Fatalf("group %+v lacks category %s", group, category)
	return types.SpendingCategory{}
}

func calendarSummary(cashAsOf string) types.SafeSpendingSummary {
	return types.SafeSpendingSummary{
		PeriodStart:             cashAsOf[:8] + "01",
		CashAsOf:                cashAsOf,
		EffectiveCashAccountIDs: []string{checkingID},
		EffectiveCardAccountIDs: []string{cardID},
	}
}

func TestCalendarReviewGroupsCategoriesMerchantsRecurring(t *testing.T) {
	rows := []Row{
		baseRow(t, "groceries-1", "2026-06-02").amt(30).named("Whole Foods Market").
			cat(types.CategoryFoodAndDrinkGroceries, types.CategorySourceUser).
			claimed("whole-sched", "2026-06-01"),
		baseRow(t, "groceries-2", "2026-06-03").from(checkingID).amt(20).named("WHOLE FOODS #123").
			cat(types.CategoryFoodAndDrinkGroceries, types.CategorySourceUser),
		baseRow(t, "coffee", "2026-06-04").amt(10).named("Blue Bottle Coffee").
			cat(types.CategoryFoodAndDrinkCoffee, types.CategorySourceInferred),
		baseRow(t, "refund", "2026-06-05").fromNil().to(cardID).amt(5).named("Whole Foods Market").
			cat(types.CategoryFoodAndDrinkGroceries, types.CategorySourceUser),
		baseRow(t, "hint", "2026-06-06").amt(7).named("Corner Store").
			cat(types.CategoryFoodAndDrink, types.CategorySourceInferred),
		baseRow(t, "transit", "2026-06-07").amt(3).named("Metro Transit").
			cat(types.CategoryTransportationPublicTransit, types.CategorySourceUser),
		baseRow(t, "uncat", "2026-06-08").amt(4).named("Mystery Shop").
			claimed("old-sched", "2026-06-01"),
		baseRow(t, "people", "2026-06-09").from(checkingID).amt(12).named("Zelle payment").
			cat(types.CategoryTransferOutPaymentsToPeople, types.CategorySourceUser),
		baseRow(t, "own-transfer", "2026-06-10").from(checkingID).to(cardID).amt(100).
			cat(types.CategoryTransferOutAccountTransfer, types.CategorySourceUser),
	}
	input := Input{
		Rows:    rows,
		Summary: calendarSummary("2026-06-15"),
		Schedules: []types.Schedule{
			{ID: "whole-sched", Name: "Whole Foods schedule", Enabled: true},
			{ID: "old-sched", Name: "Old schedule", Enabled: false},
		},
	}
	review := buildReview(t, input)

	if review.PeriodKind != "calendarMonth" || review.PeriodStart != "2026-06-01" ||
		review.PeriodEnd != "2026-06-30" || review.Through != "2026-06-15" {
		t.Fatalf("period = %+v", review)
	}
	amountPtr(t, review.Total, 81)
	if review.Count != 8 {
		t.Fatalf("count = %d, want 8", review.Count)
	}

	food := groupByName(t, review, types.CategoryFoodAndDrink)
	amountPtr(t, food.Total, 62)
	amountPtr(t, food.Average, 12.4)
	amountPtr(t, food.Typical, 0)
	if food.Count != 5 {
		t.Fatalf("food count = %d, want 5", food.Count)
	}
	amountPtr(t, food.NeedsCategoryTotal, 7)
	if food.NeedsCategoryCount != 1 {
		t.Fatalf("needs count = %d, want 1", food.NeedsCategoryCount)
	}
	equalIDs(t, food.NeedsCategoryTransactionIDs, "hint")

	groceries := categoryByName(t, food, types.CategoryFoodAndDrinkGroceries)
	amountPtr(t, groceries.Total, 45)
	amountPtr(t, groceries.Average, 15)
	if groceries.Count != 3 {
		t.Fatalf("groceries count = %d, want 3", groceries.Count)
	}
	equalIDs(t, groceries.TransactionIDs, "refund", "groceries-2", "groceries-1")

	coffee := categoryByName(t, food, types.CategoryFoodAndDrinkCoffee)
	amountPtr(t, coffee.Total, 10)

	transport := groupByName(t, review, types.CategoryTransportation)
	amountPtr(t, transport.Total, 3)

	people := groupByName(t, review, types.CategoryTransferOut)
	amountPtr(t, people.Total, 12)
	amountPtr(t, categoryByName(t, people, types.CategoryTransferOutPaymentsToPeople).Total, 12)

	amountPtr(t, review.Uncategorized.Total, 4)
	amountPtr(t, review.Uncategorized.Average, 4)
	amountPtr(t, review.Uncategorized.Typical, 0)
	equalIDs(t, review.Uncategorized.TransactionIDs, "uncat")

	if len(review.Merchants) == 0 || review.Merchants[0].MerchantKey != "whole" ||
		review.Merchants[0].Name != "Whole Foods Market" {
		t.Fatalf("merchants = %+v, want whole exemplar first", review.Merchants)
	}
	amountPtr(t, review.Merchants[0].Total, 45)
	if review.Merchants[0].Count != 3 {
		t.Fatalf("merchant count = %d, want 3", review.Merchants[0].Count)
	}

	if len(review.Recurring) != 1 || review.Recurring[0].ScheduleID != "whole-sched" ||
		review.Recurring[0].ScheduleName != "Whole Foods schedule" ||
		review.Recurring[0].TransactionID != "groceries-1" {
		t.Fatalf("recurring = %+v, want only the enabled whole-sched claim", review.Recurring)
	}
	amountPtr(t, review.Recurring[0].SpendingAmount, 30)

	// The structural own-account transfer is activity only, never spending.
	equalIDs(t, idsOf(review.Activity.CashPayments), "own-transfer")
	if containsID(idsOf(review.Activity.Spending), "own-transfer") {
		t.Fatalf("own transfer leaked into spending: %v", idsOf(review.Activity.Spending))
	}
}

func TestReviewUnknownAmountNullsDependentTotalsOnly(t *testing.T) {
	input := Input{
		Rows: []Row{
			baseRow(t, "known", "2026-06-02").amt(10).cat(types.CategoryFoodAndDrinkGroceries, types.CategorySourceUser),
			baseRow(t, "unknown", "2026-06-03").amt(0).unknownAmt().cat(types.CategoryFoodAndDrinkGroceries, types.CategorySourceUser),
			baseRow(t, "uncat-known", "2026-06-04").amt(4),
		},
		Summary: calendarSummary("2026-06-15"),
	}
	review := buildReview(t, input)
	if review.Total != nil {
		t.Fatalf("total = %v, want null", *review.Total)
	}
	food := groupByName(t, review, types.CategoryFoodAndDrink)
	if food.Total != nil || food.Average != nil {
		t.Fatalf("food total/average = %v/%v, want null", food.Total, food.Average)
	}
	groceries := categoryByName(t, food, types.CategoryFoodAndDrinkGroceries)
	if groceries.Total != nil || groceries.Average != nil {
		t.Fatalf("groceries total/average = %v/%v, want null", groceries.Total, groceries.Average)
	}
	amountPtr(t, review.Uncategorized.Total, 4)
}

func TestCalendarTypicalMedianCountsZeroPeriods(t *testing.T) {
	rows := []Row{
		baseRow(t, "dec", "2025-12-10").amt(50).cat(types.CategoryFoodAndDrinkGroceries, types.CategorySourceUser),
		// January 2026 has no groceries row: a $0 period still counts.
		baseRow(t, "feb", "2026-02-10").amt(10).cat(types.CategoryFoodAndDrinkGroceries, types.CategorySourceUser),
		baseRow(t, "mar", "2026-03-10").amt(20).cat(types.CategoryFoodAndDrinkGroceries, types.CategorySourceUser),
		baseRow(t, "apr", "2026-04-10").amt(40).cat(types.CategoryFoodAndDrinkGroceries, types.CategorySourceUser),
		baseRow(t, "may", "2026-05-10").amt(30).cat(types.CategoryFoodAndDrinkGroceries, types.CategorySourceUser),
		baseRow(t, "jun", "2026-06-10").amt(5).cat(types.CategoryFoodAndDrinkGroceries, types.CategorySourceUser),
	}
	review := buildReview(t, Input{Rows: rows, Summary: calendarSummary("2026-06-15")})
	food := groupByName(t, review, types.CategoryFoodAndDrink)
	// Preceding totals [50, 0, 10, 20, 40, 30] sort to [0,10,20,30,40,50].
	amountPtr(t, food.Typical, 25)
	groceries := categoryByName(t, food, types.CategoryFoodAndDrinkGroceries)
	amountPtr(t, groceries.Typical, 25)
}

func TestTypicalNullWhenPrecedingPeriodUnknown(t *testing.T) {
	rows := []Row{
		baseRow(t, "may-unknown", "2026-05-10").amt(0).unknownAmt().cat(types.CategoryFoodAndDrinkGroceries, types.CategorySourceUser),
		baseRow(t, "jun", "2026-06-10").amt(5).cat(types.CategoryFoodAndDrinkGroceries, types.CategorySourceUser),
	}
	review := buildReview(t, Input{Rows: rows, Summary: calendarSummary("2026-06-15")})
	food := groupByName(t, review, types.CategoryFoodAndDrink)
	if food.Typical != nil {
		t.Fatalf("typical = %v, want null when a preceding total is unknown", *food.Typical)
	}
}

func biweeklySummary() types.SafeSpendingSummary {
	return types.SafeSpendingSummary{
		PeriodStart:                "2026-03-16",
		CashAsOf:                   "2026-03-20",
		EffectiveCashAccountIDs:    []string{checkingID},
		EffectiveCardAccountIDs:    []string{cardID},
		EffectiveIncomeScheduleIDs: []string{"income"},
	}
}

func biweeklyInput(t *testing.T, start string, rows []Row) Input {
	t.Helper()
	return Input{
		Rows:    rows,
		Summary: biweeklySummary(),
		Schedules: []types.Schedule{{
			ID: "income", Name: "Paycheck", Destinations: []string{checkingID}, Enabled: true,
			Recurrence: types.Recurrence{Unit: types.RecurrenceWeek, Interval: 2, Weekdays: []int{1}},
			StartDate:  start,
		}},
	}
}

func TestPaycheckTypicalExpandsBackwardIrregularPeriods(t *testing.T) {
	groceries := func(id, day string, amount float64) Row {
		return baseRow(t, id, day).amt(amount).cat(types.CategoryFoodAndDrinkGroceries, types.CategorySourceUser)
	}
	review := buildReview(t, biweeklyInput(t, "2026-01-05", []Row{
		groceries("jan5", "2026-01-10", 100),
		groceries("feb2", "2026-02-10", 10),
		groceries("feb16", "2026-02-20", 20),
		groceries("mar2", "2026-03-10", 30),
		groceries("mar16", "2026-03-18", 7),
	}))
	if review.PeriodKind != "paycheck" || review.PeriodStart != "2026-03-16" || review.PeriodEnd != "2026-03-29" {
		t.Fatalf("period = kind %q %s..%s, want paycheck 2026-03-16..2026-03-29", review.PeriodKind, review.PeriodStart, review.PeriodEnd)
	}
	food := groupByName(t, review, types.CategoryFoodAndDrink)
	amountPtr(t, food.Total, 7)
	// Five preceding biweekly periods: [100, 0, 10, 20, 30] -> median 20.
	amountPtr(t, food.Typical, 20)
}

func TestPaycheckTypicalNullBelowThreePrecedingPeriods(t *testing.T) {
	rows := []Row{
		baseRow(t, "mar2", "2026-03-10").amt(30).cat(types.CategoryFoodAndDrinkGroceries, types.CategorySourceUser),
		baseRow(t, "mar16", "2026-03-18").amt(7).cat(types.CategoryFoodAndDrinkGroceries, types.CategorySourceUser),
	}
	review := buildReview(t, biweeklyInput(t, "2026-03-02", rows))
	food := groupByName(t, review, types.CategoryFoodAndDrink)
	if food.Typical != nil {
		t.Fatalf("typical = %v, want null with one preceding period", *food.Typical)
	}
}

func TestPaycheckCurrentPeriodUsesOpenStatementCardWindow(t *testing.T) {
	summary := types.SafeSpendingSummary{
		PeriodStart:                "2026-03-01",
		CashAsOf:                   "2026-03-15",
		EffectiveCashAccountIDs:    []string{checkingID},
		EffectiveCardAccountIDs:    []string{cardID},
		EffectiveIncomeScheduleIDs: []string{"salary"},
		Paychecks: []types.SafeSpendingPaycheck{{
			Date: "2026-04-01",
			Statements: []types.SafeSpendingPaycheckStatement{
				{CardAccountID: cardID, Start: "2026-02-15", Kind: "open"},
			},
		}},
	}
	rows := []Row{
		baseRow(t, "before-open", "2026-02-10").amt(99).cat(types.CategoryFoodAndDrinkGroceries, types.CategorySourceUser),
		baseRow(t, "in-open-before-period", "2026-02-20").amt(9).cat(types.CategoryFoodAndDrinkGroceries, types.CategorySourceUser),
		baseRow(t, "cash-in-period", "2026-03-02").from(checkingID).amt(1).cat(types.CategoryFoodAndDrinkGroceries, types.CategorySourceUser),
	}
	review := buildReview(t, Input{
		Rows:    rows,
		Summary: summary,
		Schedules: []types.Schedule{{
			ID: "salary", Name: "Salary", Destinations: []string{checkingID}, Enabled: true,
			Recurrence: types.Recurrence{Unit: types.RecurrenceMonth, Interval: 1, MonthlyMode: types.RecurrenceMonthlyByDate},
			StartDate:  "2026-01-01",
		}},
	})
	if review.PeriodStart != "2026-03-01" {
		t.Fatalf("periodStart = %s, want 2026-03-01", review.PeriodStart)
	}
	food := groupByName(t, review, types.CategoryFoodAndDrink)
	amountPtr(t, food.Total, 10)
	if !containsID(idsOf(review.Activity.Spending), "in-open-before-period") {
		t.Fatalf("activity %v should contain the open-statement row", idsOf(review.Activity.Spending))
	}
}

func TestCalendarAnchorSelectsPastMonth(t *testing.T) {
	rows := []Row{
		baseRow(t, "may", "2026-05-10").amt(11).cat(types.CategoryFoodAndDrinkGroceries, types.CategorySourceUser),
		baseRow(t, "jun", "2026-06-10").amt(22).cat(types.CategoryFoodAndDrinkGroceries, types.CategorySourceUser),
	}
	input := Input{Rows: rows, Summary: calendarSummary("2026-06-15"), Anchor: "2026-05-20"}
	review := buildReview(t, input)
	if review.PeriodStart != "2026-05-01" || review.PeriodEnd != "2026-05-31" || review.Through != "2026-05-31" {
		t.Fatalf("period = %+v", review)
	}
	food := groupByName(t, review, types.CategoryFoodAndDrink)
	amountPtr(t, food.Total, 11)
}

func TestInvalidAnchorRejected(t *testing.T) {
	if _, err := Build(Input{Summary: calendarSummary("2026-06-15"), Anchor: "2026-13-01"}); err == nil {
		t.Fatal("expected an invalid-anchor error")
	}
}

func TestAnchorBeforeFirstPaycheckFallsBackToCalendarMonth(t *testing.T) {
	summary := types.SafeSpendingSummary{
		PeriodStart:                "2026-06-15",
		CashAsOf:                   "2026-06-15",
		EffectiveCashAccountIDs:    []string{checkingID},
		EffectiveCardAccountIDs:    []string{cardID},
		EffectiveIncomeScheduleIDs: []string{"salary"},
	}
	rows := []Row{
		baseRow(t, "jun", "2026-06-10").amt(5).cat(types.CategoryFoodAndDrinkGroceries, types.CategorySourceUser),
	}
	review := buildReview(t, Input{
		Rows:    rows,
		Summary: summary,
		Schedules: []types.Schedule{{
			ID: "salary", Name: "Salary", Destinations: []string{checkingID}, Enabled: true,
			Recurrence: types.Recurrence{Unit: types.RecurrenceMonth, Interval: 1, MonthlyMode: types.RecurrenceMonthlyByDate},
			StartDate:  "2026-07-01",
		}},
	})
	if review.PeriodKind != "calendarMonth" || review.PeriodStart != "2026-06-01" || review.PeriodEnd != "2026-06-30" {
		t.Fatalf("period = %+v, want the June calendar month before the first paycheck", review)
	}
	amountPtr(t, groupByName(t, review, types.CategoryFoodAndDrink).Total, 5)
}

func TestInvalidIncomeStartSkipped(t *testing.T) {
	groceries := func(id, day string, amount float64) Row {
		return baseRow(t, id, day).amt(amount).cat(types.CategoryFoodAndDrinkGroceries, types.CategorySourceUser)
	}
	monthly := func(id, start string) types.Schedule {
		return types.Schedule{
			ID: id, Name: id, Destinations: []string{checkingID}, Enabled: true,
			Recurrence: types.Recurrence{Unit: types.RecurrenceMonth, Interval: 1, MonthlyMode: types.RecurrenceMonthlyByDate},
			StartDate:  start,
		}
	}
	summary := func(ids ...string) types.SafeSpendingSummary {
		return types.SafeSpendingSummary{
			PeriodStart:                "2026-03-01",
			CashAsOf:                   "2026-03-15",
			EffectiveCashAccountIDs:    []string{checkingID},
			EffectiveCardAccountIDs:    []string{cardID},
			EffectiveIncomeScheduleIDs: ids,
		}
	}
	rows := []Row{groceries("mar", "2026-03-10", 9)}

	// One valid rule remains: paycheck periods still apply.
	review := buildReview(t, Input{
		Rows:    rows,
		Summary: summary("bad", "salary"),
		Schedules: []types.Schedule{
			monthly("bad", "2026-02-30"),
			monthly("salary", "2026-01-01"),
		},
	})
	if review.PeriodKind != "paycheck" || review.PeriodStart != "2026-03-01" || review.PeriodEnd != "2026-03-31" {
		t.Fatalf("period = %+v, want the March paycheck period from the valid rule", review)
	}

	// No valid rule remains: the calendar month applies instead of an error.
	review = buildReview(t, Input{
		Rows:    rows,
		Summary: summary("bad"),
		Schedules: []types.Schedule{
			monthly("bad", "2026-02-30"),
		},
	})
	if review.PeriodKind != "calendarMonth" || review.PeriodStart != "2026-03-01" {
		t.Fatalf("period = %+v, want the March calendar month", review)
	}
	amountPtr(t, groupByName(t, review, types.CategoryFoodAndDrink).Total, 9)
}

func TestNoNextPaycheckCapsPeriodEndAtHorizon(t *testing.T) {
	end := "2026-03-01"
	summary := types.SafeSpendingSummary{
		PeriodStart:                "2026-03-01",
		CashAsOf:                   "2026-03-15",
		EffectiveCashAccountIDs:    []string{checkingID},
		EffectiveCardAccountIDs:    []string{cardID},
		EffectiveIncomeScheduleIDs: []string{"salary"},
	}
	review := buildReview(t, Input{
		Summary: summary,
		Schedules: []types.Schedule{{
			ID: "salary", Name: "Salary", Destinations: []string{checkingID}, Enabled: true,
			Recurrence: types.Recurrence{Unit: types.RecurrenceMonth, Interval: 1, MonthlyMode: types.RecurrenceMonthlyByDate},
			StartDate:  "2026-01-01", EndDate: &end,
		}},
	})
	if review.PeriodKind != "paycheck" || review.PeriodStart != "2026-03-01" || review.PeriodEnd != "2027-03-15" {
		t.Fatalf("period = %+v, want the last paycheck period capped at the 12-month horizon", review)
	}
}

func TestFutureAnchorPrecedingPeriodsAfterCashAsOfAreAbsent(t *testing.T) {
	// December anchor: only June among the six preceding months starts on
	// or before the cash cut, so the series has one period and the
	// typical is null instead of a median of invented $0 months.
	review := buildReview(t, Input{
		Summary: calendarSummary("2026-06-15"),
		Anchor:  "2026-12-15",
		Rows: []Row{
			baseRow(t, "dec", "2026-12-10").amt(5).cat(types.CategoryFoodAndDrinkGroceries, types.CategorySourceUser),
		},
	})
	if review.Uncategorized.Typical != nil {
		t.Fatalf("uncategorized typical = %v, want null for a far-future anchor", *review.Uncategorized.Typical)
	}

	// September anchor: March through June precede it within evidence,
	// four known $0 periods, so the typical is a real zero.
	review = buildReview(t, Input{
		Summary: calendarSummary("2026-06-15"),
		Anchor:  "2026-09-15",
	})
	amountPtr(t, review.Uncategorized.Typical, 0)
}

func TestNeedsCategoryBucketRegardlessOfSource(t *testing.T) {
	rows := []Row{
		baseRow(t, "hint-user", "2026-06-02").amt(7).cat(types.CategoryFoodAndDrink, types.CategorySourceUser),
		baseRow(t, "hint-bank", "2026-06-03").amt(3).cat(types.CategoryFoodAndDrink, types.CategorySourceBank),
		baseRow(t, "leaf", "2026-06-04").amt(10).cat(types.CategoryFoodAndDrinkGroceries, types.CategorySourceUser),
	}
	review := buildReview(t, Input{Rows: rows, Summary: calendarSummary("2026-06-15")})
	food := groupByName(t, review, types.CategoryFoodAndDrink)
	amountPtr(t, food.Total, 20)
	amountPtr(t, food.NeedsCategoryTotal, 10)
	if food.NeedsCategoryCount != 2 || len(food.Categories) != 1 {
		t.Fatalf("food = %+v, want two needs rows and one leaf category", food)
	}
	equalIDs(t, food.NeedsCategoryTransactionIDs, "hint-bank", "hint-user")
}

func TestClaimedCardAutopayIsNotRecurring(t *testing.T) {
	rows := []Row{
		baseRow(t, "autopay", "2026-06-10").from(checkingID).to(cardID).amt(100).
			cat(types.CategoryTransferOutAccountTransfer, types.CategorySourceUser).
			claimed("autopay-sched", "2026-06-10"),
		baseRow(t, "groceries", "2026-06-09").amt(10).cat(types.CategoryFoodAndDrinkGroceries, types.CategorySourceUser),
	}
	review := buildReview(t, Input{
		Rows:    rows,
		Summary: calendarSummary("2026-06-15"),
		Schedules: []types.Schedule{
			{ID: "autopay-sched", Name: "Card autopay", Enabled: true},
		},
	})
	if len(review.Recurring) != 0 {
		t.Fatalf("recurring = %+v, want none: an autopay is a structural transfer", review.Recurring)
	}
	equalIDs(t, idsOf(review.Activity.CashPayments), "autopay")
	amountPtr(t, groupByName(t, review, types.CategoryFoodAndDrink).Total, 10)
}

func TestInterleavedIncomeSchedulesDefinePeriods(t *testing.T) {
	groceries := func(id, day string, amount float64) Row {
		return baseRow(t, id, day).amt(amount).cat(types.CategoryFoodAndDrinkGroceries, types.CategorySourceUser)
	}
	monthly := func(id, start string) types.Schedule {
		return types.Schedule{
			ID: id, Name: id, Destinations: []string{checkingID}, Enabled: true,
			Recurrence: types.Recurrence{Unit: types.RecurrenceMonth, Interval: 1, MonthlyMode: types.RecurrenceMonthlyByDate},
			StartDate:  start,
		}
	}
	summary := types.SafeSpendingSummary{
		PeriodStart:                "2026-02-15",
		CashAsOf:                   "2026-02-20",
		EffectiveCashAccountIDs:    []string{checkingID},
		EffectiveCardAccountIDs:    []string{cardID},
		EffectiveIncomeScheduleIDs: []string{"first", "fifteenth"},
	}
	review := buildReview(t, Input{
		Rows:    rowsInterleaved(t, groceries),
		Summary: summary,
		Schedules: []types.Schedule{
			monthly("first", "2026-01-01"),
			monthly("fifteenth", "2026-01-15"),
		},
	})
	if review.PeriodKind != "paycheck" || review.PeriodStart != "2026-02-15" || review.PeriodEnd != "2026-02-28" {
		t.Fatalf("period = %+v, want the Feb 15 period bounded by both schedules", review)
	}
	food := groupByName(t, review, types.CategoryFoodAndDrink)
	amountPtr(t, food.Total, 5)
	// Interleaved preceding totals are [30, 10, 20]; one monthly schedule
	// alone would merge the first two into 40.
	amountPtr(t, food.Typical, 20)
}

func rowsInterleaved(t *testing.T, groceries func(string, string, float64) Row) []Row {
	t.Helper()
	return []Row{
		groceries("jan1-period", "2026-01-10", 30),
		groceries("jan15-period", "2026-01-20", 10),
		groceries("feb1-period", "2026-02-10", 20),
		groceries("feb15-period", "2026-02-18", 5),
	}
}

func TestMonthEndPaycheckCadenceClamps(t *testing.T) {
	groceries := func(id, day string, amount float64) Row {
		return baseRow(t, id, day).amt(amount).cat(types.CategoryFoodAndDrinkGroceries, types.CategorySourceUser)
	}
	summary := types.SafeSpendingSummary{
		PeriodStart:                "2026-04-30",
		CashAsOf:                   "2026-05-15",
		EffectiveCashAccountIDs:    []string{checkingID},
		EffectiveCardAccountIDs:    []string{cardID},
		EffectiveIncomeScheduleIDs: []string{"salary"},
	}
	review := buildReview(t, Input{
		Rows:    rowsMonthEnd(t, groceries),
		Summary: summary,
		Schedules: []types.Schedule{{
			ID: "salary", Name: "Salary", Destinations: []string{checkingID}, Enabled: true,
			Recurrence: types.Recurrence{Unit: types.RecurrenceMonth, Interval: 1, MonthlyMode: types.RecurrenceMonthlyByDate},
			StartDate:  "2026-01-31",
		}},
	})
	// Occurrences clamp to Jan 31, Feb 28, Mar 31, Apr 30, May 31.
	if review.PeriodKind != "paycheck" || review.PeriodStart != "2026-04-30" || review.PeriodEnd != "2026-05-30" {
		t.Fatalf("period = %+v, want the Apr 30 period ending the day before May 31", review)
	}
	food := groupByName(t, review, types.CategoryFoodAndDrink)
	amountPtr(t, food.Total, 5)
	// Preceding totals by clamped periods: [30, 10, 20] -> median 20.
	amountPtr(t, food.Typical, 20)
}

func rowsMonthEnd(t *testing.T, groceries func(string, string, float64) Row) []Row {
	t.Helper()
	return []Row{
		groceries("jan31-period", "2026-02-10", 30),
		groceries("feb28-period", "2026-03-10", 10),
		groceries("mar31-period", "2026-04-10", 20),
		groceries("apr30-period", "2026-05-05", 5),
	}
}

func TestAnchoredActivityServesPastPeriodRowsFromServer(t *testing.T) {
	// Anchored in a past calendar month, outside the received window: the
	// anchored rows carry the server's signed amounts, a linked transfer
	// leg counts as a transfer (never spending), and an unknown amount
	// stays unknown instead of being recomputed from the saved row.
	rows := []Row{
		baseRow(t, "past-charge", "2026-05-03").amt(30).
			cat(types.CategoryFoodAndDrinkGroceries, types.CategorySourceUser),
		baseRow(t, "past-refund", "2026-05-04").fromNil().to(cardID).amt(5).
			cat(types.CategoryFoodAndDrinkGroceries, types.CategorySourceUser),
		baseRow(t, "linked-out", "2026-05-05").from(checkingID).amt(40).
			cat(types.CategoryTransferOutAccountTransfer, types.CategorySourceUser),
		baseRow(t, "linked-in", "2026-05-05").fromNil().to(checkingID).amt(40).
			cat(types.CategoryTransferInAccountTransfer, types.CategorySourceUser),
		baseRow(t, "past-unknown", "2026-05-06").amt(0).unknownAmt().
			cat(types.CategoryFoodAndDrinkGroceries, types.CategorySourceUser),
	}
	review := buildReview(t, Input{
		Rows:          rows,
		Summary:       calendarSummary("2026-06-15"),
		TransferLinks: []types.TransferLink{transferLink("linked-out", "linked-in")},
		Anchor:        "2026-05-10",
	})
	byID := map[string]types.SpendingActivityRow{}
	for _, row := range review.AnchoredActivity {
		byID[row.TransactionID] = row
	}
	charge, ok := byID["past-charge"]
	if !ok || charge.SpendingAmount != 30 || charge.SpendingAmountUnknown || charge.Direction != "out" {
		t.Fatalf("anchored charge = %+v (present %v), want out $30 known", charge, ok)
	}
	refund, ok := byID["past-refund"]
	if !ok || refund.SpendingAmount != -5 || refund.Direction != "in" {
		t.Fatalf("anchored refund = %+v (present %v), want in -$5", refund, ok)
	}
	if _, present := byID["linked-out"]; present {
		t.Fatalf("linked transfer leg must not appear as anchored spending: %+v", byID["linked-out"])
	}
	if _, present := byID["linked-in"]; present {
		t.Fatalf("linked transfer leg must not appear as anchored spending: %+v", byID["linked-in"])
	}
	unknown, ok := byID["past-unknown"]
	if !ok || !unknown.SpendingAmountUnknown {
		t.Fatalf("anchored unknown = %+v (present %v), want spendingAmountUnknown", unknown, ok)
	}
}

func TestMerchantExemplarTieUsesEarliestName(t *testing.T) {
	rows := []Row{
		baseRow(t, "later", "2026-06-03").amt(1).named("WHOLE FOODS #123"),
		baseRow(t, "earlier", "2026-06-02").amt(1).named("Whole Foods Market"),
	}
	review := buildReview(t, Input{Rows: rows, Summary: calendarSummary("2026-06-15")})
	if len(review.Merchants) != 1 || review.Merchants[0].Name != "Whole Foods Market" {
		t.Fatalf("merchants = %+v, want earliest exemplar", review.Merchants)
	}
}
