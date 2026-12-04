package integration

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

func TestPatternToExistingScheduleHTTPContract(t *testing.T) {
	scoped := openAPIStore(t)
	findings := seedAPIPattern(t, scoped, "recurring", "monthly", "GROCER 123", "-30", "grocer", "outflow")
	handler := New(scoped, Config{Actor: func(context.Context) string { return "verified-subject" }})
	// Create an existing monthly rule that matches the pattern routing.
	ruleBody, _ := json.Marshal(map[string]any{
		"name": "Grocer", "sourceAccountId": "checking",
		"amount":     map[string]any{"resolver": "expression", "config": map[string]any{"expression": "30.00"}, "inputs": map[string]any{}},
		"recurrence": map[string]any{"unit": "month", "interval": 1, "monthlyMode": "byDate"}, "startDate": "2026-01-15", "enabled": true,
	})
	res := callAPI(t, handler, "POST", "/v1/schedules", string(ruleBody))
	if res.Code != 200 {
		t.Fatalf("create rule=%d %s", res.Code, res.Body.String())
	}
	var created struct {
		Result types.Schedule `json:"value"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	ruleID := created.Result.ID
	previewPath := "/v1/analysis-findings/" + findings[0].ID + "/pattern-to-existing-schedule-preview?scheduleId=" + ruleID
	addPath := "/v1/analysis-findings/" + findings[0].ID + "/pattern-to-existing-schedule"

	var preview struct {
		Preview types.PatternToExistingSchedulePreview `json:"preview"`
	}
	res = callAPI(t, handler, "GET", previewPath, "")
	if res.Code != 200 {
		t.Fatalf("preview=%d %s", res.Code, res.Body.String())
	}
	if err := json.Unmarshal(res.Body.Bytes(), &preview); err != nil {
		t.Fatal(err)
	}
	feedbackBefore, err := scoped.ListAnalysisFeedback(types.AnalysisFeedbackFilter{})
	if err != nil || len(feedbackBefore) != 0 {
		t.Fatalf("preview wrote feedback: %+v %v", feedbackBefore, err)
	}
	res = callAPI(t, handler, "GET", previewPath, "")
	if err := json.Unmarshal(res.Body.Bytes(), &preview); err != nil {
		t.Fatal(err)
	}
	if !preview.Preview.Claimable || len(preview.Preview.Assignments) != 3 {
		t.Fatalf("preview=%+v", preview.Preview)
	}
	addBody, _ := json.Marshal(map[string]any{"scheduleId": ruleID})
	res = callAPI(t, handler, "POST", addPath, string(addBody))
	if res.Code != 200 {
		t.Fatalf("add=%d %s", res.Code, res.Body.String())
	}
	var added struct {
		Matches    []types.Transaction          `json:"matches"`
		Saved      bool                         `json:"saved"`
		PatternKey string                       `json:"patternKey"`
		ScheduleID string                       `json:"scheduleId"`
		Revision   string                       `json:"revision"`
		Issues     []types.ModelValidationIssue `json:"issues"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &added); err != nil {
		t.Fatal(err)
	}
	if !added.Saved || len(added.Matches) != 3 || added.ScheduleID != ruleID {
		t.Fatalf("added=%+v", added)
	}
	model, err := scoped.LoadModel()
	if err != nil {
		t.Fatal(err)
	}
	claimed := 0
	for _, transaction := range model.Transactions {
		if transaction.Claim != nil && transaction.Claim.ScheduleID == ruleID {
			claimed++
		}
	}
	if claimed != 3 {
		t.Fatalf("claimed=%d model=%+v", claimed, model.Transactions)
	}
	feedback, err := scoped.ListAnalysisFeedback(types.AnalysisFeedbackFilter{})
	if err != nil || len(feedback) != 1 || feedback[0].Review.Decision != "confirmed" || feedback[0].Actor != "verified-subject" {
		t.Fatalf("acceptance=%+v err=%v", feedback, err)
	}
	// Idempotent retry keeps the same claims.
	res = callAPI(t, handler, "POST", addPath, string(addBody))
	if res.Code != 200 {
		t.Fatalf("readd=%d %s", res.Code, res.Body.String())
	}
	// Unknown rule is invalid.
	badBody, _ := json.Marshal(map[string]any{"scheduleId": "missing-rule"})
	if res := callAPI(t, handler, "POST", addPath, string(badBody)); res.Code != 422 {
		t.Fatalf("bad rule=%d %s", res.Code, res.Body.String())
	}
	// A disabled rule refuses new additions.
	if res := callAPI(t, handler, "POST", "/v1/schedules/"+ruleID+"/amend", `{"enabled":false}`); res.Code != 200 {
		t.Fatalf("disable=%d %s", res.Code, res.Body.String())
	}
	if res := callAPI(t, handler, "POST", addPath, string(addBody)); res.Code != 422 {
		t.Fatalf("disabled add=%d %s", res.Code, res.Body.String())
	}
	// Read-only and write-denied callers cannot add but can preview.
	for _, config := range []Config{{ReadOnly: true}, {CanWrite: func(context.Context) bool { return false }}} {
		if res := callAPI(t, New(scoped, config), "POST", addPath, string(addBody)); res.Code != 403 {
			t.Fatalf("guard=%d %s", res.Code, res.Body.String())
		}
		if res := callAPI(t, New(scoped, config), "GET", previewPath, ""); res.Code != 200 {
			t.Fatalf("read-only preview=%d %s", res.Code, res.Body.String())
		}
	}
}

func TestPatternToExistingScheduleMovesRuleStartWithClaims(t *testing.T) {
	scoped := openAPIStore(t)
	findings := seedAPIPattern(t, scoped, "recurring", "monthly", "GROCER 123", "-30", "grocer", "outflow")
	handler := New(scoped, Config{Actor: func(context.Context) string { return "verified-subject" }})
	// Existing monthly rule starts after the earliest recorded payment.
	ruleBody, _ := json.Marshal(map[string]any{
		"name": "Grocer", "sourceAccountId": "checking",
		"amount":     map[string]any{"resolver": "expression", "config": map[string]any{"expression": "30.00"}, "inputs": map[string]any{}},
		"recurrence": map[string]any{"unit": "month", "interval": 1, "monthlyMode": "byDate"}, "startDate": "2026-02-15", "enabled": true,
	})
	res := callAPI(t, handler, "POST", "/v1/schedules", string(ruleBody))
	if res.Code != 200 {
		t.Fatalf("create rule=%d %s", res.Code, res.Body.String())
	}
	var created struct {
		Result types.Schedule `json:"value"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	ruleID := created.Result.ID

	// Preview exposes the moved start before linking.
	previewPath := "/v1/analysis-findings/" + findings[0].ID + "/pattern-to-existing-schedule-preview?scheduleId=" + ruleID
	res = callAPI(t, handler, "GET", previewPath, "")
	if res.Code != 200 {
		t.Fatalf("preview=%d %s", res.Code, res.Body.String())
	}
	var preview struct {
		Preview types.PatternToExistingSchedulePreview `json:"preview"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &preview); err != nil {
		t.Fatal(err)
	}
	if !preview.Preview.Claimable || len(preview.Preview.Assignments) != 3 {
		t.Fatalf("preview=%+v", preview.Preview)
	}
	if !preview.Preview.ScheduleStartDateMoved || preview.Preview.ScheduleStartDate != "2026-01-15" {
		t.Fatalf("preview start=%q moved=%v", preview.Preview.ScheduleStartDate, preview.Preview.ScheduleStartDateMoved)
	}

	addBody, _ := json.Marshal(map[string]any{"scheduleId": ruleID})
	res = callAPI(t, handler, "POST", "/v1/analysis-findings/"+findings[0].ID+"/pattern-to-existing-schedule", string(addBody))
	if res.Code != 200 {
		t.Fatalf("add=%d %s", res.Code, res.Body.String())
	}

	// Persisted rule start moved in the same write as the claims.
	model, err := scoped.LoadModel()
	if err != nil {
		t.Fatal(err)
	}
	var rule *types.Schedule
	for i := range model.Schedules {
		if model.Schedules[i].ID == ruleID {
			rule = &model.Schedules[i]
		}
	}
	if rule == nil || rule.StartDate != "2026-01-15" {
		t.Fatalf("rule=%+v, want start 2026-01-15", rule)
	}
	claimed := map[string]string{}
	for _, transaction := range model.Transactions {
		if transaction.Claim != nil && transaction.Claim.ScheduleID == ruleID {
			claimed[transaction.ID] = transaction.Claim.OccurrenceDate
		}
	}
	if len(claimed) != 3 {
		t.Fatalf("claims=%+v", claimed)
	}
	for _, occurrence := range preview.Preview.Assignments {
		if claimed[occurrence.TransactionID] != occurrence.Date {
			t.Fatalf("claims=%+v assignments=%+v", claimed, preview.Preview.Assignments)
		}
	}
}

func TestPatternToExistingScheduleConflictRejectsAdd(t *testing.T) {
	scoped := openAPIStore(t)
	findings := seedAPIPattern(t, scoped, "recurring", "monthly", "GROCER 123", "-30", "grocer", "outflow")
	handler := New(scoped, Config{Actor: func(context.Context) string { return "verified-subject" }})
	ruleBody, _ := json.Marshal(map[string]any{
		"name": "Grocer", "sourceAccountId": "checking",
		"amount":     map[string]any{"resolver": "expression", "config": map[string]any{"expression": "30.00"}, "inputs": map[string]any{}},
		"recurrence": map[string]any{"unit": "month", "interval": 1, "monthlyMode": "byDate"}, "startDate": "2026-01-15", "enabled": true,
	})
	res := callAPI(t, handler, "POST", "/v1/schedules", string(ruleBody))
	if res.Code != 200 {
		t.Fatalf("create rule=%d %s", res.Code, res.Body.String())
	}
	var created struct {
		Result types.Schedule `json:"value"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	ruleID := created.Result.ID
	// Another enabled transaction outside the pattern already claims this rule.
	account := "checking"
	other, err := scoped.CreateTransaction(types.Transaction{ID: uuid.NewString(), Name: "Other", SourceAccountID: &account, Amount: types.TransactionAmountResolution{Resolver: "expression", Config: map[string]any{"expression": "30.00"}, Inputs: map[string]types.AmountInputBinding{}}, TransactionTime: time.Date(2026, 4, 15, 12, 0, 0, 0, time.UTC).Unix(), Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := scoped.SetTransactionClaims([]types.TransactionClaimUpdate{{TransactionID: other.ID, Claim: types.TransactionClaim{ScheduleID: ruleID, OccurrenceDate: "2026-04-15"}}}); err != nil {
		t.Fatal(err)
	}

	previewPath := "/v1/analysis-findings/" + findings[0].ID + "/pattern-to-existing-schedule-preview?scheduleId=" + ruleID
	res = callAPI(t, handler, "GET", previewPath, "")
	if res.Code != 200 {
		t.Fatalf("preview=%d %s", res.Code, res.Body.String())
	}
	var preview struct {
		Preview types.PatternToExistingSchedulePreview `json:"preview"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &preview); err != nil {
		t.Fatal(err)
	}
	if preview.Preview.Claimable || !preview.Preview.Conflict || preview.Preview.Reason != "That schedule already has payments linked from another source. Pick a different schedule or unlink those payments first." {
		t.Fatalf("preview=%+v", preview.Preview)
	}
	addBody, _ := json.Marshal(map[string]any{"scheduleId": ruleID})
	res = callAPI(t, handler, "POST", "/v1/analysis-findings/"+findings[0].ID+"/pattern-to-existing-schedule", string(addBody))
	if res.Code != 409 {
		t.Fatalf("add=%d %s, want 409", res.Code, res.Body.String())
	}
}
