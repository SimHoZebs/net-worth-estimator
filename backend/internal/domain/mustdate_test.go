package domain

import (
	"testing"

	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

// Test-fixture date helpers. Fixture dates are constants, so a parse failure
// is a programmer error caught here instead of in production expansion.

func mustMidnightUnix(t *testing.T, date string) int64 {
	t.Helper()
	stamp, err := midnightUnix(date)
	if err != nil {
		t.Fatalf("mustMidnightUnix(%q): %v", date, err)
	}
	return stamp
}

func mustDayCloseUnix(t *testing.T, date string) int64 {
	t.Helper()
	cut, err := dayCloseUnix(date)
	if err != nil {
		t.Fatalf("mustDayCloseUnix(%q): %v", date, err)
	}
	return cut
}

func mustResolveOccurrences(t *testing.T, rules []types.Schedule, transactions []types.Transaction, windowStart, windowEnd string, includeStartDate bool) ResolvedOccurrences {
	t.Helper()
	resolved, err := ResolveOccurrences(rules, transactions, windowStart, windowEnd, includeStartDate)
	if err != nil {
		t.Fatalf("mustResolveOccurrences(%q, %q): %v", windowStart, windowEnd, err)
	}
	return resolved
}

func mustRuleScheduleDates(t *testing.T, rule *types.Schedule, endDate string) []string {
	t.Helper()
	dates, err := RuleScheduleDates(rule, endDate)
	if err != nil {
		t.Fatalf("mustRuleScheduleDates(%q): %v", endDate, err)
	}
	return dates
}

func mustDefaultThrough(t *testing.T, today string) string {
	t.Helper()
	through, err := DefaultScheduleOccurrencesThrough(today)
	if err != nil {
		t.Fatalf("mustDefaultThrough(%q): %v", today, err)
	}
	return through
}

func mustAdvanceRuleDate(t *testing.T, date string, recurrence types.Recurrence, periodCount int) string {
	t.Helper()
	advanced, err := AdvanceRuleDate(date, recurrence, periodCount)
	if err != nil {
		t.Fatalf("mustAdvanceRuleDate(%q): %v", date, err)
	}
	return advanced
}

func mustEffectiveInstant(t *testing.T, occurrence DatedTransactionOccurrence, date string) int64 {
	t.Helper()
	instant, err := EffectiveOccurrenceInstant(occurrence, date)
	if err != nil {
		t.Fatalf("mustEffectiveInstant(%q): %v", date, err)
	}
	return instant
}

func mustSampleCounts(t *testing.T, rules []types.Schedule, transactions []types.Transaction, horizonYears int, startDate, endDate string, includeStartDateEvents bool) map[string]int {
	t.Helper()
	counts, err := buildSampleCountsByTransactionId(rules, transactions, horizonYears, startDate, endDate, includeStartDateEvents)
	if err != nil {
		t.Fatalf("mustSampleCounts(%q, %q): %v", startDate, endDate, err)
	}
	return counts
}

func mustNthWeekday(t *testing.T, startDate string) (weekday int, nth int, isLast bool) {
	t.Helper()
	weekdayOfMonth, nthOfMonth, isLastOfMonth, err := recurrenceNthWeekday(startDate)
	if err != nil {
		t.Fatalf("mustNthWeekday(%q): %v", startDate, err)
	}
	return int(weekdayOfMonth), nthOfMonth, isLastOfMonth
}
