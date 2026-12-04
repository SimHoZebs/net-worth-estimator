package analysis

import (
	"errors"
	"testing"

	"github.com/simhozebs/net-worth-estimator/backend/internal/domain"
	"time"

	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

func existingRuleTestRule() types.Schedule {
	account := "checking"
	return types.Schedule{
		ID:              "rent",
		Name:            "Rent",
		SourceAccountID: &account,
		Destinations:    []string{},
		Amount:          types.TransactionAmountResolution{Resolver: "expression", Config: map[string]any{"expression": "1200.00"}, Inputs: map[string]types.AmountInputBinding{}},
		Recurrence:      types.Recurrence{Unit: types.RecurrenceMonth, Interval: 1, MonthlyMode: types.RecurrenceMonthlyByDate},
		StartDate:       "2026-01-01",
		Enabled:         true,
	}
}

func existingRuleTestTransactions() []types.Transaction {
	account := "checking"
	amount := func(value string) types.TransactionAmountResolution {
		return types.TransactionAmountResolution{Resolver: "expression", Config: map[string]any{"expression": value}, Inputs: map[string]types.AmountInputBinding{}}
	}
	return []types.Transaction{
		{ID: "p1", Name: "Rent", SourceAccountID: &account, Amount: amount("1200.00"), TransactionTime: time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC).Unix(), Enabled: true},
		{ID: "p2", Name: "Rent", SourceAccountID: &account, Amount: amount("1200.00"), TransactionTime: time.Date(2026, 2, 1, 12, 0, 0, 0, time.UTC).Unix(), Enabled: true},
		{ID: "p3", Name: "Rent", SourceAccountID: &account, Amount: amount("1200.00"), TransactionTime: time.Date(2026, 4, 2, 12, 0, 0, 0, time.UTC).Unix(), Enabled: true},
	}
}

func existingRuleTestFinding() types.AnalysisFinding {
	return types.AnalysisFinding{
		AnalysisDetection: types.AnalysisDetection{
			TransactionID: "p1", Kind: "recurring", Provider: "rent", Product: "monthly",
			Role: "outflow", Strength: "moderate",
			Evidence: []types.AnalysisEvidence{{Code: "recurring.cadence", Reason: "test", TransactionIDs: []string{"p1", "p2", "p3"}}},
		},
		ID:     "finding-1",
		Status: "active",
		Review: &types.AnalysisReview{Decision: "confirmed", Provider: "rent", AnsweredAt: 1},
	}
}

func TestBuildPatternToExistingScheduleMapsToSchedule(t *testing.T) {
	result, err := BuildPatternToExistingSchedule(PatternToExistingScheduleInput{
		Anchor: existingRuleTestFinding(), Transactions: existingRuleTestTransactions(), Facts: map[string]types.TransactionFacts{
			"p1": {Amount: "-1200.00", Currency: "USD"},
			"p2": {Amount: "-1200.00", Currency: "USD"},
			"p3": {Amount: "-1200.00", Currency: "USD"},
		}, Rule: existingRuleTestRule(), OccurrenceIDs: []string{"p1", "p2", "p3"},
	})
	if err != nil {
		t.Fatal(err)
	}
	assignments := result.Assignments
	if len(assignments) != 3 {
		t.Fatalf("assignments=%+v", assignments)
	}
	want := map[string]string{"p1": "2026-01-01", "p2": "2026-02-01", "p3": "2026-04-01"}
	for _, item := range assignments {
		if want[item.TransactionID] != item.Date {
			t.Fatalf("assignment=%+v want %v", item, want)
		}
	}
}

func TestBuildPatternToExistingScheduleAcceptsRentKind(t *testing.T) {
	finding := existingRuleTestFinding()
	finding.Kind = "rent"
	finding.Pattern = &types.AnalysisPaymentPattern{PatternID: "rent-pattern", Currency: "USD", TypicalAmount: "1200.00"}
	result, err := BuildPatternToExistingSchedule(PatternToExistingScheduleInput{
		Anchor: finding, Transactions: existingRuleTestTransactions(), Facts: map[string]types.TransactionFacts{
			"p1": {Amount: "-1200.00", Currency: "USD"},
			"p2": {Amount: "-1200.00", Currency: "USD"},
			"p3": {Amount: "-1200.00", Currency: "USD"},
		}, Rule: existingRuleTestRule(), OccurrenceIDs: []string{"p1", "p2", "p3"},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"p1": "2026-01-01", "p2": "2026-02-01", "p3": "2026-04-01"}
	assignments := result.Assignments
	if len(assignments) != len(want) {
		t.Fatalf("assignments=%+v", assignments)
	}
	for _, item := range assignments {
		if want[item.TransactionID] != item.Date {
			t.Fatalf("assignment=%+v want %v", item, want)
		}
	}
}

func TestBuildPatternToExistingScheduleRejectsRoutingMismatch(t *testing.T) {
	rule := existingRuleTestRule()
	other := "savings"
	rule.SourceAccountID = &other
	if _, err := BuildPatternToExistingSchedule(PatternToExistingScheduleInput{
		Anchor: existingRuleTestFinding(), Transactions: existingRuleTestTransactions(), Rule: rule, OccurrenceIDs: []string{"p1", "p2", "p3"},
	}); err == nil {
		t.Fatal("expected routing mismatch")
	}
}

func TestBuildPatternToExistingScheduleRejectsDisabledRule(t *testing.T) {
	rule := existingRuleTestRule()
	rule.Enabled = false
	if _, err := BuildPatternToExistingSchedule(PatternToExistingScheduleInput{
		Anchor: existingRuleTestFinding(), Transactions: existingRuleTestTransactions(), Rule: rule, OccurrenceIDs: []string{"p1", "p2", "p3"},
	}); err == nil {
		t.Fatal("expected disabled rule")
	}
}

func TestBuildPatternToExistingScheduleIgnoresDisabledTakers(t *testing.T) {
	transactions := existingRuleTestTransactions()
	// A disabled outsider claims 2026-02-01, but projections ignore disabled
	// claims, so the pattern may still take that date.
	outsider := transactions[0]
	outsider.ID = "other"
	outsider.Enabled = false
	outsider.Claim = &types.TransactionClaim{ScheduleID: "rent", OccurrenceDate: "2026-02-01"}
	transactions = append(transactions, outsider)
	result, err := BuildPatternToExistingSchedule(PatternToExistingScheduleInput{
		Anchor: existingRuleTestFinding(), Transactions: transactions, Facts: map[string]types.TransactionFacts{
			"p1": {Amount: "-1200.00", Currency: "USD"},
			"p2": {Amount: "-1200.00", Currency: "USD"},
			"p3": {Amount: "-1200.00", Currency: "USD"},
		}, Rule: existingRuleTestRule(), OccurrenceIDs: []string{"p1", "p2", "p3"},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range result.Assignments {
		if item.TransactionID == "p2" && item.Date != "2026-02-01" {
			t.Fatalf("p2=%+v, want 2026-02-01", item)
		}
	}
}

func TestBuildPatternToExistingScheduleKeepsCorrectClaims(t *testing.T) {
	transactions := existingRuleTestTransactions()
	transactions[0].Claim = &types.TransactionClaim{ScheduleID: "rent", OccurrenceDate: "2026-01-01"}
	result, err := BuildPatternToExistingSchedule(PatternToExistingScheduleInput{
		Anchor: existingRuleTestFinding(), Transactions: transactions, Rule: existingRuleTestRule(), OccurrenceIDs: []string{"p1", "p2", "p3"},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range result.Assignments {
		if item.TransactionID == "p1" && item.Date != "2026-01-01" {
			t.Fatalf("p1=%+v, want kept 2026-01-01", item)
		}
	}
}

func phonePaymentsRule() types.Schedule {
	account := "checking"
	return types.Schedule{
		ID:              "phone",
		Name:            "Phone Payments",
		SourceAccountID: &account,
		Destinations:    []string{},
		Amount:          types.TransactionAmountResolution{Resolver: "expression", Config: map[string]any{"expression": "60.00"}, Inputs: map[string]types.AmountInputBinding{}},
		Recurrence:      types.Recurrence{Unit: types.RecurrenceMonth, Interval: 1, MonthlyMode: types.RecurrenceMonthlyByDate},
		StartDate:       "2026-10-02",
		Enabled:         true,
	}
}

func phonePaymentsTransactions() []types.Transaction {
	account := "checking"
	amount := types.TransactionAmountResolution{Resolver: "expression", Config: map[string]any{"expression": "60.00"}, Inputs: map[string]types.AmountInputBinding{}}
	return []types.Transaction{
		{ID: "z1", Name: "Zelle", SourceAccountID: &account, Amount: amount, TransactionTime: time.Date(2026, 9, 1, 12, 0, 0, 0, time.UTC).Unix(), Enabled: true},
		{ID: "z2", Name: "Zelle", SourceAccountID: &account, Amount: amount, TransactionTime: time.Date(2026, 10, 1, 12, 0, 0, 0, time.UTC).Unix(), Enabled: true},
		{ID: "z3", Name: "Zelle", SourceAccountID: &account, Amount: amount, TransactionTime: time.Date(2026, 11, 1, 12, 0, 0, 0, time.UTC).Unix(), Enabled: true, Claim: &types.TransactionClaim{ScheduleID: "phone", OccurrenceDate: "2026-11-02"}},
	}
}

func phonePaymentsFinding() types.AnalysisFinding {
	return types.AnalysisFinding{
		AnalysisDetection: types.AnalysisDetection{
			TransactionID: "z1", Kind: "recurring", Provider: "zelle", Product: "monthly",
			Role: "outflow", Strength: "moderate",
			Evidence: []types.AnalysisEvidence{{Code: "recurring.cadence", Reason: "test", TransactionIDs: []string{"z1", "z2", "z3"}}},
		},
		ID:     "finding-phone",
		Status: "active",
		Review: &types.AnalysisReview{Decision: "confirmed", Provider: "zelle", AnsweredAt: 1},
	}
}

func TestBuildPatternToExistingSchedulePhonePaymentsRewindsStart(t *testing.T) {
	result, err := BuildPatternToExistingSchedule(PatternToExistingScheduleInput{
		Anchor: phonePaymentsFinding(), Transactions: phonePaymentsTransactions(), Rule: phonePaymentsRule(), OccurrenceIDs: []string{"z1", "z2", "z3"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.StartDate != "2026-09-02" {
		t.Fatalf("start=%s, want rewound 2026-09-02", result.StartDate)
	}
	want := map[string]string{"z1": "2026-09-02", "z2": "2026-10-02", "z3": "2026-11-02"}
	if len(result.Assignments) != len(want) {
		t.Fatalf("assignments=%+v", result.Assignments)
	}
	for _, item := range result.Assignments {
		if want[item.TransactionID] != item.Date {
			t.Fatalf("assignment=%+v want %v", item, want)
		}
	}
}

func TestBuildPatternToExistingScheduleLargeDriftAccepted(t *testing.T) {
	// A movement far from any scheduled occurrence still takes its nearest
	// unused occurrence; no drift tolerance remains.
	transactions := existingRuleTestTransactions()
	transactions[1].TransactionTime = time.Date(2026, 2, 12, 12, 0, 0, 0, time.UTC).Unix() // 11 days off
	result, err := BuildPatternToExistingSchedule(PatternToExistingScheduleInput{
		Anchor: existingRuleTestFinding(), Transactions: transactions, Rule: existingRuleTestRule(), OccurrenceIDs: []string{"p1", "p2", "p3"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Assignments) != 3 {
		t.Fatalf("assignments=%+v", result.Assignments)
	}
}

func TestBuildPatternToExistingScheduleConflictWithOtherEnabledClaimer(t *testing.T) {
	transactions := phonePaymentsTransactions()
	account := "checking"
	other := types.Transaction{ID: "other", Name: "Other", SourceAccountID: &account, Amount: types.TransactionAmountResolution{Resolver: "expression", Config: map[string]any{"expression": "60.00"}, Inputs: map[string]types.AmountInputBinding{}}, TransactionTime: time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC).Unix(), Enabled: true, Claim: &types.TransactionClaim{ScheduleID: "phone", OccurrenceDate: "2026-12-02"}}
	transactions = append(transactions, other)
	_, err := BuildPatternToExistingSchedule(PatternToExistingScheduleInput{
		Anchor: phonePaymentsFinding(), Transactions: transactions, Rule: phonePaymentsRule(), OccurrenceIDs: []string{"z1", "z2", "z3"},
	})
	if err == nil {
		t.Fatal("expected schedule-claimed conflict")
	}
	if !errors.Is(err, ErrScheduleClaimed) {
		t.Fatalf("err=%v, want ErrScheduleClaimed", err)
	}
}

func TestBuildPatternToExistingScheduleStartRewindMonthlyExample(t *testing.T) {
	// start 2026-10-02 monthly, earliest 2026-09-01 -> 10-02 (31d) -> 09-02 (1d) -> 08-02 (30d) stop: 2026-09-02
	rule := phonePaymentsRule()
	account := "checking"
	transactions := []types.Transaction{
		{ID: "a", Name: "Zelle", SourceAccountID: &account, Amount: types.TransactionAmountResolution{Resolver: "expression", Config: map[string]any{"expression": "60.00"}, Inputs: map[string]types.AmountInputBinding{}}, TransactionTime: time.Date(2026, 9, 1, 12, 0, 0, 0, time.UTC).Unix(), Enabled: true},
		{ID: "b", Name: "Zelle", SourceAccountID: &account, Amount: types.TransactionAmountResolution{Resolver: "expression", Config: map[string]any{"expression": "60.00"}, Inputs: map[string]types.AmountInputBinding{}}, TransactionTime: time.Date(2026, 11, 1, 12, 0, 0, 0, time.UTC).Unix(), Enabled: true},
	}
	finding := phonePaymentsFinding()
	finding.Evidence = []types.AnalysisEvidence{{Code: "recurring.cadence", Reason: "test", TransactionIDs: []string{"a", "b"}}}
	result, err := BuildPatternToExistingSchedule(PatternToExistingScheduleInput{
		Anchor: finding, Transactions: transactions, Rule: rule, OccurrenceIDs: []string{"a", "b"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.StartDate != "2026-09-02" {
		t.Fatalf("start=%s, want 2026-09-02", result.StartDate)
	}
}

func TestBuildPatternToExistingScheduleExtendsEndDate(t *testing.T) {
	rule := existingRuleTestRule()
	end := "2026-02-15"
	rule.EndDate = &end
	result, err := BuildPatternToExistingSchedule(PatternToExistingScheduleInput{
		Anchor: existingRuleTestFinding(), Transactions: existingRuleTestTransactions(), Rule: rule, OccurrenceIDs: []string{"p1", "p2", "p3"},
	})
	if err != nil {
		t.Fatal(err)
	}
	// Latest movement 2026-04-02 predates... end 2026-02-15 before it; extend whole monthly periods to cover.
	if result.EndDate == nil || *result.EndDate < "2026-04-01" {
		t.Fatalf("end=%v, want extended to cover latest movement", result.EndDate)
	}
	for _, item := range result.Assignments {
		if result.EndDate == nil || item.Date > *result.EndDate {
			t.Fatalf("assignment %+v past end %v", item, result.EndDate)
		}
	}
}

func rewindRule(start string, rec types.Recurrence) types.Schedule {
	return types.Schedule{ID: "r", StartDate: start, Enabled: true, Recurrence: rec}
}

func originalOccurrences(rule types.Schedule, through string) []string {
	probe := rule
	probe.EndDate = nil
	return scheduleOccurrences(probe, probe.StartDate, through)
}

func assertSuperset(t *testing.T, name string, rule types.Schedule, adjustedStart, through string) {
	t.Helper()
	orig := originalOccurrences(rule, through)
	adj := scheduleOccurrences(rule, adjustedStart, through)
	if !occurrencesSuperset(orig, adj) {
		t.Fatalf("%s: original occurrences %v not subset of adjusted %v", name, orig, adj)
	}
}

func TestRewindPreservesAnchorMonthlyDay29_30_31(t *testing.T) {
	for _, day := range []string{"29", "30", "31"} {
		start := "2026-03-" + day
		rec := types.Recurrence{Unit: types.RecurrenceMonth, Interval: 1, MonthlyMode: types.RecurrenceMonthlyByDate}
		rule := rewindRule(start, rec)
		// earliest in a short month earlier in the year.
		earliestMonth := "2026-02-" + day
		if day == "31" || day == "30" {
			earliestMonth = "2026-01-" + day // Feb has no 30/31
		}
		through := "2027-12-31"
		got := rewindStart(rule, earliestMonth, through)
		// no drift to day-28/29; anchor day kept.
		if dayOfMonth(got) != dayOfMonth(start) {
			t.Fatalf("day %s: rewound %s drifts anchor", day, got)
		}
		assertSuperset(t, "monthly-"+day, rule, got, through)
	}
}

func TestRewindPreservesAnchorYearlyFeb29(t *testing.T) {
	rec := types.Recurrence{Unit: types.RecurrenceYear, Interval: 1}
	rule := rewindRule("2024-02-29", rec)
	through := "2032-12-31"
	got := rewindStart(rule, "2021-02-28", through)
	if dayOfMonth(got) != 29 || monthOf(got) != 2 {
		t.Fatalf("yearly Feb29 rewound %s, want Feb-29", got)
	}
	assertSuperset(t, "yearly-feb29", rule, got, through)
}

func TestRewindPreservesAnchorWeeklyMultiWeekday(t *testing.T) {
	rec := types.Recurrence{Unit: types.RecurrenceWeek, Interval: 1, Weekdays: []int{1, 5}}
	rule := rewindRule("2026-10-02", rec) // Friday; weekday set includes start weekday
	through := "2027-12-31"
	got := rewindStart(rule, "2026-09-25", through)
	assertSuperset(t, "weekly-multi", rule, got, through)
}

func TestRewindPreservesAnchorBiweekly(t *testing.T) {
	rec := types.Recurrence{Unit: types.RecurrenceWeek, Interval: 2, Weekdays: []int{5}}
	rule := rewindRule("2026-10-02", rec)
	through := "2027-12-31"
	got := rewindStart(rule, "2026-09-25", through)
	// biweekly alignment preserved (even week spacing from original).
	if days := domain.DaysBetween(got, "2026-10-02"); days%14 != 0 {
		t.Fatalf("biweekly rewound %s breaks alignment (%d days)", got, days)
	}
	assertSuperset(t, "biweekly", rule, got, through)
}

func TestRewindByNthWeekdayIncludingFifth(t *testing.T) {
	rec := types.Recurrence{Unit: types.RecurrenceMonth, Interval: 1, MonthlyMode: types.RecurrenceMonthlyByNthWeekday}
	rule := rewindRule("2026-10-30", rec) // fifth/last Friday
	through := "2027-12-31"
	got := rewindStart(rule, "2026-09-30", through)
	assertSuperset(t, "nth5", rule, got, through)
	// weekday preserved (Friday).
	parsed, _ := domain.ParseIsoDate(got)
	if parsed.Weekday().String() != "Friday" {
		t.Fatalf("nth rewound %s not Friday", got)
	}
}

func TestRewindByNthWeekdayInterval(t *testing.T) {
	rec := types.Recurrence{Unit: types.RecurrenceMonth, Interval: 3, MonthlyMode: types.RecurrenceMonthlyByNthWeekday}
	rule := rewindRule("2026-03-29", rec) // last Sunday, quarterly
	through := "2028-12-31"
	got := rewindStart(rule, "2025-12-15", through)
	assertSuperset(t, "nth-q", rule, got, through)
}

func TestExtendEndMinimalKNonIterative(t *testing.T) {
	// End 2026-01-31 (day-31 anchor), latest payment 2026-03-31: extend whole
	// monthly periods with minimal k; no short-month drift to day-28.
	rec := types.Recurrence{Unit: types.RecurrenceMonth, Interval: 1, MonthlyMode: types.RecurrenceMonthlyByDate}
	got := extendEnd("2026-01-31", rec, func(candidate string) bool { return domain.CompareIsoDates(candidate, "2026-03-31") >= 0 })
	if got != "2026-03-31" {
		t.Fatalf("end extension=%s, want minimal 2026-03-31", got)
	}
}
