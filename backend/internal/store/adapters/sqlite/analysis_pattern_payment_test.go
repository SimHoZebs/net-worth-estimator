package sqlite

import (
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/simhozebs/net-worth-estimator/backend/internal/store"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

func TestPatternToNewSchedulePreviewAcceptsIncomeKind(t *testing.T) {
	s := openSQLiteStore(t)
	findings := seedPatternFindings(t, s, "income", "monthly", "ACME PAYROLL", "3000.00", "ACME PAYROLL", "inflow")
	anchor := confirmFinding(t, s, findings[0])
	preview, err := s.PreviewPatternToNewSchedule(anchor.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !preview.Creatable || preview.Schedule == nil {
		t.Fatalf("preview=%+v", preview)
	}
	rule := preview.Schedule
	created, err := s.CreatePatternSchedule(anchor.ID, preview.PatternKey, preview.Merchant, "verified-subject", types.Schedule{
		ID: uuid.NewString(), Name: rule.Name, SourceAccountID: rule.SourceAccountID, Destinations: rule.Destinations,
		Amount:     types.TransactionAmountResolution{Resolver: "expression", Config: map[string]any{"expression": rule.Amount}, Inputs: map[string]types.AmountInputBinding{}},
		Recurrence: rule.Recurrence, StartDate: rule.StartDate, Enabled: true,
	})
	if err != nil || created.ID == "" {
		t.Fatalf("create=%+v err=%v", created, err)
	}
	if string(created.StartDate) != "2026-01-15" {
		t.Fatalf("start=%s", created.StartDate)
	}
	promotions, err := s.ListPatternToNewSchedules()
	if err != nil || len(promotions) != 1 || promotions[0].MerchantKey != preview.Merchant || promotions[0].ScheduleID != created.ID {
		t.Fatalf("promotions=%+v err=%v", promotions, err)
	}
	model, err := s.LoadModel()
	if err != nil || len(model.Schedules) != 1 {
		t.Fatalf("model=%+v err=%v", model, err)
	}
	claimed := map[string]string{}
	for _, transaction := range model.Transactions {
		if transaction.Claim != nil && transaction.Claim.ScheduleID == created.ID {
			claimed[transaction.ID] = transaction.Claim.OccurrenceDate
		}
	}
	if len(claimed) != 3 {
		t.Fatalf("claims=%+v", claimed)
	}
	for _, occurrence := range preview.Occurrences {
		if claimed[occurrence.TransactionID] != occurrence.Date {
			t.Fatalf("claims=%+v occurrences=%+v", claimed, preview.Occurrences)
		}
	}
	feedback, err := s.ListAnalysisFeedback(types.AnalysisFeedbackFilter{})
	if err != nil || len(feedback) != 1 || feedback[0].Review == nil || feedback[0].Review.Decision != "confirmed" {
		t.Fatalf("feedback=%+v err=%v", feedback, err)
	}
}

func TestPatternToExistingScheduleAcceptsRentKind(t *testing.T) {
	s := openSQLiteStore(t)
	findings := seedPatternFindings(t, s, "rent", "monthly", "RENT PAYMENT", "-1200.00", "Rent", "outflow")
	anchor := confirmFinding(t, s, findings[0])
	account := "checking"
	rule, err := s.CreateSchedule(types.Schedule{Name: "Rent", SourceAccountID: &account, Amount: types.TransactionAmountResolution{Resolver: "expression", Config: map[string]any{"expression": "1200.00"}, Inputs: map[string]types.AmountInputBinding{}}, Recurrence: types.Recurrence{Unit: types.RecurrenceMonth, Interval: 1, MonthlyMode: types.RecurrenceMonthlyByDate}, StartDate: "2026-01-15", Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	preview, err := s.PreviewPatternToExistingSchedule(anchor.ID, rule.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !preview.Claimable || len(preview.Assignments) != 3 {
		t.Fatalf("preview=%+v", preview)
	}
	claims := make([]types.TransactionClaimUpdate, 0, len(preview.Assignments))
	for _, item := range preview.Assignments {
		claims = append(claims, types.TransactionClaimUpdate{TransactionID: item.TransactionID, Claim: types.TransactionClaim{ScheduleID: rule.ID, OccurrenceDate: item.Date}})
	}
	occurrenceIDs := make([]string, 0, len(claims))
	for _, item := range claims {
		occurrenceIDs = append(occurrenceIDs, item.TransactionID)
	}
	rows, err := s.SetPatternTransactionClaimsAndSchedule(anchor.ID, "verified-subject", claims, types.PatternScheduleAdjustment{RuleID: rule.ID, ExpectStart: string(rule.StartDate), OccurrenceIDs: occurrenceIDs})
	if err != nil || len(rows) != 3 {
		t.Fatalf("claims=%+v err=%v", rows, err)
	}
	model, err := s.LoadModel()
	if err != nil {
		t.Fatal(err)
	}
	claimed := 0
	for _, transaction := range model.Transactions {
		if transaction.Claim != nil && transaction.Claim.ScheduleID == rule.ID {
			claimed++
		}
	}
	if claimed != 3 {
		t.Fatalf("claimed=%d model=%+v", claimed, model.Transactions)
	}
	feedback, err := s.ListAnalysisFeedback(types.AnalysisFeedbackFilter{})
	if err != nil || len(feedback) != 1 || feedback[0].Review == nil || feedback[0].Review.Decision != "confirmed" {
		t.Fatalf("feedback=%+v err=%v", feedback, err)
	}
}

func TestPatternToExistingScheduleConflictWithOtherEnabledClaimer(t *testing.T) {
	s := openSQLiteStore(t)
	findings := seedPatternFindings(t, s, "rent", "monthly", "RENT PAYMENT", "-1200.00", "Rent", "outflow")
	anchor := confirmFinding(t, s, findings[0])
	account := "checking"
	rule, err := s.CreateSchedule(types.Schedule{Name: "Rent", SourceAccountID: &account, Amount: types.TransactionAmountResolution{Resolver: "expression", Config: map[string]any{"expression": "1200.00"}, Inputs: map[string]types.AmountInputBinding{}}, Recurrence: types.Recurrence{Unit: types.RecurrenceMonth, Interval: 1, MonthlyMode: types.RecurrenceMonthlyByDate}, StartDate: "2026-01-15", Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	// Another enabled transaction outside the pattern already claims this rule.
	other, err := s.CreateTransaction(types.Transaction{ID: uuid.NewString(), Name: "Other rent", SourceAccountID: &account, Amount: types.TransactionAmountResolution{Resolver: "expression", Config: map[string]any{"expression": "1200.00"}, Inputs: map[string]types.AmountInputBinding{}}, TransactionTime: time.Date(2026, 4, 15, 12, 0, 0, 0, time.UTC).Unix(), Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetTransactionClaims([]types.TransactionClaimUpdate{{TransactionID: other.ID, Claim: types.TransactionClaim{ScheduleID: rule.ID, OccurrenceDate: "2026-04-15"}}}); err != nil {
		t.Fatal(err)
	}
	preview, err := s.PreviewPatternToExistingSchedule(anchor.ID, rule.ID)
	if err != nil {
		t.Fatal(err)
	}
	if preview.Claimable || !preview.Conflict {
		t.Fatalf("preview=%+v, want claimable=false conflict=true", preview)
	}
	if preview.Reason != "That schedule already has payments linked from another source. Pick a different schedule or unlink those payments first." {
		t.Fatalf("reason=%q", preview.Reason)
	}
}

func TestPatternToExistingScheduleDisabledClaimerIgnored(t *testing.T) {
	s := openSQLiteStore(t)
	findings := seedPatternFindings(t, s, "rent", "monthly", "RENT PAYMENT", "-1200.00", "Rent", "outflow")
	anchor := confirmFinding(t, s, findings[0])
	account := "checking"
	rule, err := s.CreateSchedule(types.Schedule{Name: "Rent", SourceAccountID: &account, Amount: types.TransactionAmountResolution{Resolver: "expression", Config: map[string]any{"expression": "1200.00"}, Inputs: map[string]types.AmountInputBinding{}}, Recurrence: types.Recurrence{Unit: types.RecurrenceMonth, Interval: 1, MonthlyMode: types.RecurrenceMonthlyByDate}, StartDate: "2026-01-15", Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	other, err := s.CreateTransaction(types.Transaction{ID: uuid.NewString(), Name: "Other rent", SourceAccountID: &account, Amount: types.TransactionAmountResolution{Resolver: "expression", Config: map[string]any{"expression": "1200.00"}, Inputs: map[string]types.AmountInputBinding{}}, TransactionTime: time.Date(2026, 4, 15, 12, 0, 0, 0, time.UTC).Unix(), Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetTransactionClaims([]types.TransactionClaimUpdate{{TransactionID: other.ID, Claim: types.TransactionClaim{ScheduleID: rule.ID, OccurrenceDate: "2026-04-15"}}}); err != nil {
		t.Fatal(err)
	}
	// Disabling the other transaction releases its claim.
	other.Enabled = false
	if _, err := s.UpdateTransaction(other); err != nil {
		t.Fatal(err)
	}
	preview, err := s.PreviewPatternToExistingSchedule(anchor.ID, rule.ID)
	if err != nil {
		t.Fatal(err)
	}
	if preview.Conflict {
		t.Fatalf("preview=%+v, disabled claimer must not count", preview)
	}
}

func TestSetPatternTransactionClaimsAndScheduleMovesRuleStartWithClaims(t *testing.T) {
	s := openSQLiteStore(t)
	findings := seedPatternFindings(t, s, "rent", "monthly", "RENT PAYMENT", "-1200.00", "Rent", "outflow")
	anchor := confirmFinding(t, s, findings[0])
	account := "checking"
	rule, err := s.CreateSchedule(types.Schedule{Name: "Rent", SourceAccountID: &account, Amount: types.TransactionAmountResolution{Resolver: "expression", Config: map[string]any{"expression": "1200.00"}, Inputs: map[string]types.AmountInputBinding{}}, Recurrence: types.Recurrence{Unit: types.RecurrenceMonth, Interval: 1, MonthlyMode: types.RecurrenceMonthlyByDate}, StartDate: "2026-02-15", Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	preview, err := s.PreviewPatternToExistingSchedule(anchor.ID, rule.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !preview.Claimable || len(preview.Assignments) != 3 {
		t.Fatalf("preview=%+v", preview)
	}
	if !preview.ScheduleStartDateMoved || preview.ScheduleStartDate != "2026-01-15" {
		t.Fatalf("preview start=%q moved=%v", preview.ScheduleStartDate, preview.ScheduleStartDateMoved)
	}
	claims := make([]types.TransactionClaimUpdate, 0, len(preview.Assignments))
	for _, item := range preview.Assignments {
		claims = append(claims, types.TransactionClaimUpdate{TransactionID: item.TransactionID, Claim: types.TransactionClaim{ScheduleID: rule.ID, OccurrenceDate: item.Date}})
	}
	occurrenceIDs := make([]string, 0, len(claims))
	for _, item := range claims {
		occurrenceIDs = append(occurrenceIDs, item.TransactionID)
	}
	var start *string
	if preview.ScheduleStartDateMoved {
		v := preview.ScheduleStartDate
		start = &v
	}
	rows, err := s.SetPatternTransactionClaimsAndSchedule(anchor.ID, "verified-subject", claims, types.PatternScheduleAdjustment{RuleID: rule.ID, StartDate: start, ExpectStart: string(rule.StartDate), OccurrenceIDs: occurrenceIDs})
	if err != nil || len(rows) != 3 {
		t.Fatalf("rows=%+v err=%v", rows, err)
	}
	model, err := s.LoadModel()
	if err != nil {
		t.Fatal(err)
	}
	var persisted *types.Schedule
	for i := range model.Schedules {
		if model.Schedules[i].ID == rule.ID {
			persisted = &model.Schedules[i]
		}
	}
	if persisted == nil || string(persisted.StartDate) != "2026-01-15" {
		t.Fatalf("persisted=%+v, want start 2026-01-15", persisted)
	}
	claimed := 0
	for _, transaction := range model.Transactions {
		if transaction.Claim != nil && transaction.Claim.ScheduleID == rule.ID {
			claimed++
		}
	}
	if claimed != 3 {
		t.Fatalf("claimed=%d", claimed)
	}
}

func TestSetPatternTransactionClaimsAndScheduleRejectsStaleSchedule(t *testing.T) {
	s := openSQLiteStore(t)
	findings := seedPatternFindings(t, s, "rent", "monthly", "RENT PAYMENT", "-1200.00", "Rent", "outflow")
	anchor := confirmFinding(t, s, findings[0])
	account := "checking"
	rule, err := s.CreateSchedule(types.Schedule{Name: "Rent", SourceAccountID: &account, Amount: types.TransactionAmountResolution{Resolver: "expression", Config: map[string]any{"expression": "1200.00"}, Inputs: map[string]types.AmountInputBinding{}}, Recurrence: types.Recurrence{Unit: types.RecurrenceMonth, Interval: 1, MonthlyMode: types.RecurrenceMonthlyByDate}, StartDate: "2026-01-15", Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	preview, err := s.PreviewPatternToExistingSchedule(anchor.ID, rule.ID)
	if err != nil {
		t.Fatal(err)
	}
	claims := make([]types.TransactionClaimUpdate, 0, len(preview.Assignments))
	for _, item := range preview.Assignments {
		claims = append(claims, types.TransactionClaimUpdate{TransactionID: item.TransactionID, Claim: types.TransactionClaim{ScheduleID: rule.ID, OccurrenceDate: item.Date}})
	}
	occurrenceIDs := make([]string, 0, len(claims))
	for _, item := range claims {
		occurrenceIDs = append(occurrenceIDs, item.TransactionID)
	}
	// Expect basis no longer matches DB start date -> conflict, nothing written.
	_, err = s.SetPatternTransactionClaimsAndSchedule(anchor.ID, "verified-subject", claims, types.PatternScheduleAdjustment{RuleID: rule.ID, ExpectStart: "1999-01-01", OccurrenceIDs: occurrenceIDs})
	if err == nil || !strings.Contains(err.Error(), "The schedule changed. Review the link again.") {
		t.Fatalf("err=%v, want schedule-changed conflict", err)
	}
	model, err := s.LoadModel()
	if err != nil {
		t.Fatal(err)
	}
	for _, transaction := range model.Transactions {
		if transaction.Claim != nil && transaction.Claim.ScheduleID == rule.ID {
			t.Fatalf("claim written despite conflict: %+v", transaction)
		}
	}
}

func TestSetPatternTransactionClaimsAndScheduleWritesOnlyMovedColumns(t *testing.T) {
	s := openSQLiteStore(t)
	findings := seedPatternFindings(t, s, "rent", "monthly", "RENT PAYMENT", "-1200.00", "Rent", "outflow")
	anchor := confirmFinding(t, s, findings[0])
	account := "checking"
	rule, err := s.CreateSchedule(types.Schedule{Name: "Rent", SourceAccountID: &account, Amount: types.TransactionAmountResolution{Resolver: "expression", Config: map[string]any{"expression": "1200.00"}, Inputs: map[string]types.AmountInputBinding{}}, Recurrence: types.Recurrence{Unit: types.RecurrenceMonth, Interval: 1, MonthlyMode: types.RecurrenceMonthlyByDate}, StartDate: "2026-02-15", Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	preview, err := s.PreviewPatternToExistingSchedule(anchor.ID, rule.ID)
	if err != nil {
		t.Fatal(err)
	}
	claims := make([]types.TransactionClaimUpdate, 0, len(preview.Assignments))
	for _, item := range preview.Assignments {
		claims = append(claims, types.TransactionClaimUpdate{TransactionID: item.TransactionID, Claim: types.TransactionClaim{ScheduleID: rule.ID, OccurrenceDate: item.Date}})
	}
	occurrenceIDs := make([]string, 0, len(claims))
	for _, item := range claims {
		occurrenceIDs = append(occurrenceIDs, item.TransactionID)
	}
	// Concurrent rename + amount edit must survive; only start_date written.
	if _, err := s.db.Exec(`UPDATE recurrence_rules SET name = 'Rent Concurrent' WHERE id = ?`, rule.ID); err != nil {
		t.Fatal(err)
	}
	movedStart := preview.ScheduleStartDate
	_, err = s.SetPatternTransactionClaimsAndSchedule(anchor.ID, "verified-subject", claims, types.PatternScheduleAdjustment{RuleID: rule.ID, StartDate: &movedStart, ExpectStart: string(rule.StartDate), OccurrenceIDs: occurrenceIDs})
	if err != nil {
		// Expect basis captured before concurrent rename; start unchanged by rename, so this should pass.
		t.Fatal(err)
	}
	model, err := s.LoadModel()
	if err != nil {
		t.Fatal(err)
	}
	for _, schedule := range model.Schedules {
		if schedule.ID != rule.ID {
			continue
		}
		if schedule.Name != "Rent Concurrent" {
			t.Fatalf("concurrent name edit clobbered: %q", schedule.Name)
		}
		if string(schedule.StartDate) != movedStart {
			t.Fatalf("start=%s want %s", schedule.StartDate, movedStart)
		}
		if schedule.Recurrence.Interval != 1 {
			t.Fatalf("recurrence changed: %+v", schedule.Recurrence)
		}
	}
}

func rentRuleForClaimTest(t *testing.T, s *sqliteStore) types.Schedule {
	t.Helper()
	account := "checking"
	rule, err := s.CreateSchedule(types.Schedule{Name: "Rent", SourceAccountID: &account, Amount: types.TransactionAmountResolution{Resolver: "expression", Config: map[string]any{"expression": "1200.00"}, Inputs: map[string]types.AmountInputBinding{}}, Recurrence: types.Recurrence{Unit: types.RecurrenceMonth, Interval: 1, MonthlyMode: types.RecurrenceMonthlyByDate}, StartDate: "2026-01-15", Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	return rule
}

func TestSetPatternTransactionClaimsAndScheduleInTxConflictEnabledOutsider(t *testing.T) {
	s := openSQLiteStore(t)
	findings := seedPatternFindings(t, s, "rent", "monthly", "RENT PAYMENT", "-1200.00", "Rent", "outflow")
	anchor := findings[0] // NOT pre-confirmed: verify acceptance rolls back on conflict
	rule := rentRuleForClaimTest(t, s)
	account := "checking"
	outsider, err := s.CreateTransaction(types.Transaction{ID: uuid.NewString(), Name: "Outsider", SourceAccountID: &account, Amount: types.TransactionAmountResolution{Resolver: "expression", Config: map[string]any{"expression": "1200.00"}, Inputs: map[string]types.AmountInputBinding{}}, TransactionTime: time.Date(2026, 4, 15, 12, 0, 0, 0, time.UTC).Unix(), Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetTransactionClaims([]types.TransactionClaimUpdate{{TransactionID: outsider.ID, Claim: types.TransactionClaim{ScheduleID: rule.ID, OccurrenceDate: "2026-04-15"}}}); err != nil {
		t.Fatal(err)
	}
	movedStart := "2026-01-01"
	_, err = s.SetPatternTransactionClaimsAndSchedule(anchor.ID, "verified-subject", nil, types.PatternScheduleAdjustment{RuleID: rule.ID, StartDate: &movedStart, ExpectStart: string(rule.StartDate), OccurrenceIDs: []string{anchor.TransactionID}})
	if err == nil || !strings.Contains(err.Error(), store.ErrPatternToExistingScheduleConflict.Error()) {
		t.Fatalf("err=%v, want ErrPatternToExistingScheduleConflict", err)
	}
	// No acceptance written.
	feedback, err := s.ListAnalysisFeedback(types.AnalysisFeedbackFilter{})
	if err != nil || len(feedback) != 0 {
		t.Fatalf("acceptance written despite conflict: %+v %v", feedback, err)
	}
	// No pattern claims written.
	model, err := s.LoadModel()
	if err != nil {
		t.Fatal(err)
	}
	claimed := 0
	for _, transaction := range model.Transactions {
		if transaction.Claim != nil && transaction.Claim.ScheduleID == rule.ID {
			claimed++
		}
	}
	if claimed != 1 { // only the seeded outsider
		t.Fatalf("claimed=%d, want only outsider", claimed)
	}
	// No start/end write.
	for _, schedule := range model.Schedules {
		if schedule.ID == rule.ID && string(schedule.StartDate) != string(rule.StartDate) {
			t.Fatalf("start written despite conflict: %s", schedule.StartDate)
		}
	}
}

func TestSetPatternTransactionClaimsAndScheduleInTxDisabledOutsiderDoesNotBlock(t *testing.T) {
	s := openSQLiteStore(t)
	findings := seedPatternFindings(t, s, "rent", "monthly", "RENT PAYMENT", "-1200.00", "Rent", "outflow")
	anchor := confirmFinding(t, s, findings[0])
	rule := rentRuleForClaimTest(t, s)
	account := "checking"
	outsider, err := s.CreateTransaction(types.Transaction{ID: uuid.NewString(), Name: "Outsider", SourceAccountID: &account, Amount: types.TransactionAmountResolution{Resolver: "expression", Config: map[string]any{"expression": "1200.00"}, Inputs: map[string]types.AmountInputBinding{}}, TransactionTime: time.Date(2026, 4, 15, 12, 0, 0, 0, time.UTC).Unix(), Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetTransactionClaims([]types.TransactionClaimUpdate{{TransactionID: outsider.ID, Claim: types.TransactionClaim{ScheduleID: rule.ID, OccurrenceDate: "2026-04-15"}}}); err != nil {
		t.Fatal(err)
	}
	outsider.Enabled = false
	if _, err := s.UpdateTransaction(outsider); err != nil {
		t.Fatal(err)
	}
	// Disabled outsider does not count; claims need not be inserted here.
	if _, err := s.SetPatternTransactionClaimsAndSchedule(anchor.ID, "verified-subject", nil, types.PatternScheduleAdjustment{RuleID: rule.ID, ExpectStart: string(rule.StartDate), OccurrenceIDs: []string{anchor.TransactionID}}); err != nil {
		t.Fatalf("disabled outsider must not block: %v", err)
	}
}

func TestSetPatternTransactionClaimsAndScheduleInTxInPatternClaimerDoesNotBlock(t *testing.T) {
	s := openSQLiteStore(t)
	findings := seedPatternFindings(t, s, "rent", "monthly", "RENT PAYMENT", "-1200.00", "Rent", "outflow")
	anchor := confirmFinding(t, s, findings[0])
	rule := rentRuleForClaimTest(t, s)
	// Collect all pattern occurrence ids.
	model, err := s.LoadModel()
	if err != nil {
		t.Fatal(err)
	}
	occurrenceIDs := []string{}
	for _, transaction := range model.Transactions {
		occurrenceIDs = append(occurrenceIDs, transaction.ID)
	}
	// One pattern transaction already claims the rule (in-pattern).
	patternClaimer := occurrenceIDs[0]
	if _, err := s.SetTransactionClaims([]types.TransactionClaimUpdate{{TransactionID: patternClaimer, Claim: types.TransactionClaim{ScheduleID: rule.ID, OccurrenceDate: "2026-01-15"}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetPatternTransactionClaimsAndSchedule(anchor.ID, "verified-subject", nil, types.PatternScheduleAdjustment{RuleID: rule.ID, ExpectStart: string(rule.StartDate), OccurrenceIDs: occurrenceIDs}); err != nil {
		t.Fatalf("in-pattern claimer must not block: %v", err)
	}
}

func TestSetPatternTransactionClaimsAndScheduleInTxEmptyOccurrenceIDs(t *testing.T) {
	s := openSQLiteStore(t)
	findings := seedPatternFindings(t, s, "rent", "monthly", "RENT PAYMENT", "-1200.00", "Rent", "outflow")
	anchor := confirmFinding(t, s, findings[0])
	rule := rentRuleForClaimTest(t, s)
	// Empty OccurrenceIDs branch: no NOT IN clause; nothing claims the rule.
	if _, err := s.SetPatternTransactionClaimsAndSchedule(anchor.ID, "verified-subject", nil, types.PatternScheduleAdjustment{RuleID: rule.ID, ExpectStart: string(rule.StartDate), OccurrenceIDs: []string{}}); err != nil {
		t.Fatalf("empty occurrence ids must not error: %v", err)
	}
}
