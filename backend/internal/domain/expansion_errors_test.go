package domain

import (
	"testing"

	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

// TestExpansionRejectsMalformedDates asserts recurrence expansion and
// day-close cuts report explicit errors for malformed dates instead of
// panicking.
func TestExpansionRejectsMalformedDates(t *testing.T) {
	rule := types.Schedule{
		ID: "rent", Name: "Rent", Enabled: true, Priority: 1,
		Recurrence: monthlyTestRecurrence(), StartDate: "2026-01-01",
	}
	if _, err := RuleScheduleDates(&rule, "not-a-date"); err == nil {
		t.Error("RuleScheduleDates with malformed end date returned no error")
	}
	badRule := rule
	badRule.StartDate = "2026-13-01"
	if _, err := RuleScheduleDates(&badRule, "2026-06-01"); err == nil {
		t.Error("RuleScheduleDates with malformed rule start returned no error")
	}
	if _, err := ResolveOccurrences([]types.Schedule{rule}, nil, "bogus", "2026-06-01", true); err == nil {
		t.Error("ResolveOccurrences with malformed window start returned no error")
	}
	if _, err := ResolveOccurrences([]types.Schedule{rule}, nil, "2026-01-01", "2026-13-40", true); err == nil {
		t.Error("ResolveOccurrences with malformed window end returned no error")
	}
	if _, err := DefaultScheduleOccurrencesThrough("2026-13-01"); err == nil {
		t.Error("DefaultScheduleOccurrencesThrough with malformed today returned no error")
	}
	if _, err := AdvanceRuleDate("not-a-date", rule.Recurrence, 1); err == nil {
		t.Error("AdvanceRuleDate with malformed date returned no error")
	}
	if _, err := DayCloseUnix("2026-02-30"); err == nil {
		t.Error("DayCloseUnix with impossible day returned no error")
	}
	occurrence := DatedTransactionOccurrence{Transaction: &types.Transaction{ID: "rent", Enabled: true}, Rule: &rule}
	if _, err := EffectiveOccurrenceInstant(occurrence, "bogus"); err == nil {
		t.Error("EffectiveOccurrenceInstant with malformed date returned no error")
	}
	if _, _, err := ParseAsOfCut("not-a-date"); err == nil {
		t.Error("ParseAsOfCut with malformed cut returned no error")
	}
}
