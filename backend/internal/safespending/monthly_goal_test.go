package safespending

import (
	"math"
	"testing"

	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

// incomeOn builds one enabled income schedule paying amount into main on the
// given recurrence from start.
func incomeOn(id string, amount float64, recurrence types.Recurrence, start string) types.Schedule {
	return types.Schedule{
		ID:           id,
		Name:         id,
		Destinations: []string{"main"},
		Amount:       fixed(amount),
		Recurrence:   recurrence,
		StartDate:    types.IsoDate(start),
		Enabled:      true,
	}
}

func monthlyOn(day int) types.Recurrence {
	return types.Recurrence{Unit: types.RecurrenceMonth, Interval: 1, MonthlyMode: types.RecurrenceMonthlyByDate}
}

func biweeklyFriday() types.Recurrence {
	return types.Recurrence{Unit: types.RecurrenceWeek, Interval: 2, Weekdays: []int{5}}
}

func weeklyMonday() types.Recurrence {
	return types.Recurrence{Unit: types.RecurrenceWeek, Interval: 1, Weekdays: []int{1}}
}

// The monthly savings goal splits across the paychecks dated in each
// calendar month, counted over the full month across all selected income
// schedules. Shares are asserted in cents.
// The supported maximum goal splits correctly: a monthly paycheck takes the
// whole maximum, and a shared month still distributes its cents with no
// remainder lost.
func TestMonthlySavingsGoalSupportsMaximumAmount(t *testing.T) {
	maximum := types.MaxFinancialProfileMoney

	monthly := newScenario(t).at(situationCut).cash("main", 1000).
		paycheck("salary", 4000, 30, "main").
		monthlyGoal(maximum).
		build()
	if got := paycheckByDate(t, monthly, "2026-11-30").SavingsGoal; got != maximum {
		t.Fatalf("monthly share at maximum = %v, want %v", got, maximum)
	}

	// Two-paycheck month at the maximum: shares remain exact halves.
	biweekly := newScenario(t).at(situationCut).cash("main", 1000).
		schedule(incomeOn("salary", 2000, biweeklyFriday(), "2026-11-06")).
		monthlyGoal(maximum).
		build()
	first := paycheckByDate(t, biweekly, "2026-11-06").SavingsGoal
	second := paycheckByDate(t, biweekly, "2026-11-20").SavingsGoal
	if first != maximum/2 || second != maximum/2 || first+second != maximum {
		t.Fatalf("biweekly shares at maximum = %v + %v, want %v total", first, second, maximum)
	}
}

func TestMonthlySavingsGoalSplitsPerMonth(t *testing.T) {
	cases := []struct {
		name  string
		goal  float64
		setup func(*scenario)
		wants map[string]int64
	}{
		{
			name: "monthly pay takes the whole goal",
			goal: 500,
			setup: func(sc *scenario) {
				sc.paycheck("salary", 4000, 30, "main")
			},
			wants: map[string]int64{"2026-11-30": 50000, "2026-12-30": 50000},
		},
		{
			name: "biweekly two-paycheck month halves the goal",
			goal: 500,
			setup: func(sc *scenario) {
				sc.schedule(incomeOn("salary", 2000, biweeklyFriday(), "2026-11-06"))
			},
			wants: map[string]int64{
				"2026-11-06": 25000, "2026-11-20": 25000,
				"2026-12-04": 25000, "2026-12-18": 25000,
			},
		},
		{
			name: "biweekly three-paycheck month thirds the goal",
			goal: 500,
			setup: func(sc *scenario) {
				sc.schedule(incomeOn("salary", 2000, biweeklyFriday(), "2026-11-06"))
			},
			// January 2027 Fridays fall on 1, 15, 29: 50000 cents over 3
			// paychecks leaves remainder cents 16666, 16666, 16666 with
			// the first two paychecks taking one extra cent each (anchor
			// serving starts at the latest received paycheck).
			wants: map[string]int64{
				"2027-01-01": 16667, "2027-01-15": 16667, "2027-01-29": 16666,
			},
		},
		{
			name: "semimonthly pay halves the goal",
			goal: 500,
			setup: func(sc *scenario) {
				sc.schedule(incomeOn("semi-first", 2000, monthlyOn(1), "2026-01-01"))
				sc.schedule(incomeOn("semi-fifteenth", 2000, monthlyOn(15), "2026-01-15"))
			},
			// Serving starts at the anchor (Nov 15), so Nov 1 is not
			// published; its half share on Nov 15 still proves the
			// count covers the full month.
			wants: map[string]int64{
				"2026-11-15": 25000,
				"2026-12-01": 25000, "2026-12-15": 25000,
			},
		},
		{
			name: "weekly five-paycheck month fifths the goal",
			goal: 500,
			setup: func(sc *scenario) {
				sc.schedule(incomeOn("salary", 1000, weeklyMonday(), "2026-11-02"))
			},
			// November 2026 Mondays fall on 2, 9, 16, 23, 30. Serving
			// starts at the anchor (Nov 16); the published paychecks
			// still take fifths, proving the full-month count.
			wants: map[string]int64{
				"2026-11-16": 10000,
				"2026-11-23": 10000, "2026-11-30": 10000,
			},
		},
		{
			name: "two income schedules in one month share one count",
			goal: 300,
			setup: func(sc *scenario) {
				sc.schedule(incomeOn("salary", 2000, biweeklyFriday(), "2026-11-06"))
				sc.paycheck("bonus", 500, 30, "main")
			},
			// November paychecks: Nov 6, Nov 20 (biweekly) and Nov 30
			// (monthly) — three paychecks across both schedules.
			wants: map[string]int64{
				"2026-11-06": 10000, "2026-11-20": 10000, "2026-11-30": 10000,
				"2026-12-04": 10000, "2026-12-18": 10000, "2026-12-30": 10000,
			},
		},
		{
			name: "horizon-truncated month counts the full month",
			goal: 500,
			setup: func(sc *scenario) {
				sc.schedule(incomeOn("salary", 1000, weeklyMonday(), "2026-11-02"))
			},
			// The horizon ends 2027-11-17, so only Nov 1, 8, 15 of
			// November 2027’s five Mondays (1, 8, 15, 22, 29) are in the
			// ledger, but each still takes a fifth.
			wants: map[string]int64{
				"2027-11-01": 10000, "2027-11-08": 10000, "2027-11-15": 10000,
			},
		},
		{
			name: "anchor-truncated month keeps full-month ranks",
			goal: 100.01,
			setup: func(sc *scenario) {
				sc.schedule(incomeOn("salary", 1000, weeklyMonday(), "2025-11-03"))
			},
			// Serving starts at the anchor: the latest received
			// paycheck, Nov 16 2026. November 2026 Mondays fall on
			// 2, 9, 16, 23, 30, so the full month has five paychecks
			// and the single remainder cent belongs to the 2nd, the
			// month's earliest (unpublished) paycheck, leaving
			// 20.00 on each published November paycheck.
			wants: map[string]int64{
				"2026-11-16": 2000, "2026-11-23": 2000, "2026-11-30": 2000,
			},
		},
		{
			name: "remainder cents go to the earliest paychecks",
			goal: 100,
			setup: func(sc *scenario) {
				sc.schedule(incomeOn("salary", 2000, biweeklyFriday(), "2026-11-06"))
				sc.paycheck("bonus", 500, 30, "main")
			},
			wants: map[string]int64{
				"2026-11-06": 3334, "2026-11-20": 3333, "2026-11-30": 3333,
			},
		},
		{
			name: "zero goal leaves every share zero",
			goal: 0,
			setup: func(sc *scenario) {
				sc.paycheck("salary", 4000, 30, "main")
			},
			wants: map[string]int64{"2026-11-30": 0, "2026-12-30": 0},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			sc := newScenario(t).at(situationCut).cash("main", 1000)
			tc.setup(sc)
			s := sc.monthlyGoal(tc.goal).build()
			for date, wantCents := range tc.wants {
				paycheck := paycheckByDate(t, s, date)
				if got := int64(math.Round(paycheck.SavingsGoal * 100)); got != wantCents {
					t.Errorf("paycheck %s savings goal = %d cents, want %d", date, got, wantCents)
				}
			}
		})
	}
}

// The split share is what left subtracts: a monthly paycheck with no other
// dues leaves amount minus the full monthly goal.
func TestMonthlySavingsGoalShareReducesLeft(t *testing.T) {
	s := newScenario(t).at(situationCut).cash("main", 1000).
		paycheck("salary", 4000, 30, "main").
		monthlyGoal(500).
		build()
	upcoming := paycheckByDate(t, s, "2026-11-30")
	if upcoming.SavingsGoal != 500 {
		t.Fatalf("savings goal share = %v, want 500", upcoming.SavingsGoal)
	}
	assertMoney(t, upcoming.Left, 3500)
}
