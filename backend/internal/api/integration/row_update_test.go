package integration

import (
	"net/http"
	"testing"

	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

// The wire contract allows a zero amount; the detail editor aligns its
// minimum with this rule instead of blocking zero on the client.
func TestCreateTransactionAcceptsZeroAmount(t *testing.T) {
	database := openAPIStore(t)
	handler := New(database, Config{})
	seedPatchAccounts(t, handler)

	created := doRowRequest(t, handler, http.MethodPost, "/v1/transactions",
		`{"name":"Zero","sourceAccountId":"checking","destinations":["savings"],"amount":{"value":0},"date":"2026-08-01","enabled":true}`)
	row := decodeWriteResult[types.Transaction](t, created.Code, created.Body.Bytes())
	if !row.Saved {
		t.Fatalf("zero amount issues = %+v, want saved", row.Issues)
	}
	expression, _ := row.Result.Amount.Config["expression"].(string)
	if expression != "0" {
		t.Fatalf("amount expression = %q, want 0", expression)
	}

	// Amending to zero saves too.
	amended := doRowRequest(t, handler, http.MethodPost, "/v1/transactions/"+row.Result.ID+"/amend", `{"amount":{"value":0}}`)
	amendRow := decodeWriteResult[types.Transaction](t, amended.Code, amended.Body.Bytes())
	if !amendRow.Saved {
		t.Fatalf("zero amend issues = %+v, want saved", amendRow.Issues)
	}
}

// Duplicate weekdays are normalized at the API boundary (resolve dedupes and
// sorts), while the domain validator still rejects them in stored state.
func TestScheduleCreateNormalizesDuplicateWeekdays(t *testing.T) {
	database := openAPIStore(t)
	handler := New(database, Config{})
	seedPatchAccounts(t, handler)

	created := doRowRequest(t, handler, http.MethodPost, "/v1/schedules",
		`{"name":"Gym","sourceAccountId":"checking","destinations":["savings"],"amount":{"value":30},"recurrence":{"unit":"week","interval":1,"weekdays":[4,2,4,2]},"startDate":"2026-01-06","enabled":true}`)
	row := decodeWriteResult[types.Schedule](t, created.Code, created.Body.Bytes())
	if !row.Saved {
		t.Fatalf("duplicate weekday issues = %+v, want saved", row.Issues)
	}
	weekdays := row.Result.Recurrence.Weekdays
	if len(weekdays) != 2 || weekdays[0] != 2 || weekdays[1] != 4 {
		t.Fatalf("weekdays = %v, want [2 4]", weekdays)
	}
}

// Partial row updates: absent members keep their stored value, null clears a
// nullable member, and an explicit change replaces only that member. The
// editor states what changed instead of restating the whole row.

func seedPatchAccounts(t *testing.T, handler http.Handler) {
	t.Helper()
	for _, account := range []string{"checking", "savings"} {
		seeded := doRowRequest(t, handler, http.MethodPost, "/v1/accounts",
			`{"id":"`+account+`","name":"`+account+`","kind":"cash","enabled":true}`)
		if seeded.Code != http.StatusOK {
			t.Fatalf("seed account status = %d, body %s", seeded.Code, seeded.Body.String())
		}
	}
}

func TestTransactionUpdateLeavesAbsentMembersUntouched(t *testing.T) {
	database := openAPIStore(t)
	handler := New(database, Config{})
	seedPatchAccounts(t, handler)

	rule := doRowRequest(t, handler, http.MethodPost, "/v1/schedules",
		`{"id":"salary","name":"Salary","sourceAccountId":null,"destinations":["checking"],"amount":{"value":1200},"recurrence":{"unit":"month","interval":1,"monthlyMode":"byDate"},"startDate":"2026-01-01","enabled":true}`)
	if rule.Code != http.StatusOK {
		t.Fatalf("seed rule status = %d, body %s", rule.Code, rule.Body.String())
	}
	create := doRowRequest(t, handler, http.MethodPost, "/v1/transactions", `{
		"name":"Rent","sourceAccountId":"checking","destinations":["savings"],
		"amount":{"value":1200},"date":"2026-08-01",
		"claim":{"scheduleId":"salary","occurrenceDate":"2026-02-01"},"enabled":true}`)
	created := decodeWriteResult[types.Transaction](t, create.Code, create.Body.Bytes())
	if !created.Saved {
		t.Fatalf("create issues = %+v, want saved", created.Issues)
	}

	// One member changes; every other member keeps the stored value.
	patched := doRowRequest(t, handler, http.MethodPost, "/v1/transactions/"+created.Result.ID+"/amend", `{"enabled":false}`)
	row := decodeWriteResult[types.Transaction](t, patched.Code, patched.Body.Bytes())
	if row.Result.Enabled {
		t.Fatal("enabled = true after patch, want false")
	}
	if row.Result.Name != "Rent" || row.Result.PostedTime != 1785542400 || row.Result.TransactionTime != 1785542400 {
		t.Fatalf("patched row = %+v, want untouched name and times", row.Result)
	}
	if row.Result.Claim == nil || row.Result.Claim.ScheduleID != "salary" {
		t.Fatalf("claim = %+v, want stored claim kept", row.Result.Claim)
	}
	if row.Result.SourceAccountID == nil || *row.Result.SourceAccountID != "checking" {
		t.Fatalf("source = %+v, want checking kept", row.Result.SourceAccountID)
	}

	// Null clears a nullable member.
	cleared := doRowRequest(t, handler, http.MethodPost, "/v1/transactions/"+created.Result.ID+"/release", `{}`)
	sourceCleared := doRowRequest(t, handler, http.MethodPost, "/v1/transactions/"+created.Result.ID+"/amend", `{"sourceAccountId":null}`)
	clean := decodeWriteResult[types.Transaction](t, cleared.Code, cleared.Body.Bytes())
	if clean.Result.Claim != nil {
		t.Fatalf("claim = %+v, want cleared", clean.Result.Claim)
	}
	sourceRow := decodeWriteResult[types.Transaction](t, sourceCleared.Code, sourceCleared.Body.Bytes())
	if sourceRow.Result.SourceAccountID != nil {
		t.Fatalf("source = %+v, want cleared", sourceRow.Result.SourceAccountID)
	}

	// A semantic amount replaces only the amount descriptor.
	repriced := doRowRequest(t, handler, http.MethodPost, "/v1/transactions/"+created.Result.ID+"/amend", `{"amount":{"value":25.5}}`)
	priced := decodeWriteResult[types.Transaction](t, repriced.Code, repriced.Body.Bytes())
	expression, _ := priced.Result.Amount.Config["expression"].(string)
	if expression != "25.5" {
		t.Fatalf("amount expression = %q, want 25.5", expression)
	}
	if priced.Result.PostedTime != 1785542400 {
		t.Fatalf("postedTime = %d, want untouched", priced.Result.PostedTime)
	}

	// An empty patch is a valid no-op.
	noop := doRowRequest(t, handler, http.MethodPost, "/v1/transactions/"+created.Result.ID+"/amend", `{}`)
	if noop.Code != http.StatusOK {
		t.Fatalf("empty patch status = %d, body %s", noop.Code, noop.Body.String())
	}
}

func TestRuleUpdateClearsNullableMembersAndKeepsOthers(t *testing.T) {
	database := openAPIStore(t)
	handler := New(database, Config{})
	seedPatchAccounts(t, handler)

	create := doRowRequest(t, handler, http.MethodPost, "/v1/schedules", `{
		"name":"Invest","sourceAccountId":"checking","destinations":["savings"],
		"amount":{"value":900,"annualIncrease":2},"recurrence":{"unit":"month","interval":1,"monthlyMode":"byDate"},
		"startDate":"2026-01-05","endDate":"2027-01-05","annualCap":12000,"priority":4,"enabled":true}`)
	created := decodeWriteResult[types.Schedule](t, create.Code, create.Body.Bytes())

	// Clear both nullable optionals in one patch.
	cleared := doRowRequest(t, handler, http.MethodPost, "/v1/schedules/"+created.Result.ID+"/reschedule", `{"endDate":null}`)
	capCleared := doRowRequest(t, handler, http.MethodPost, "/v1/schedules/"+created.Result.ID+"/amend", `{"annualCap":null}`)
	clearedRow := decodeWriteResult[types.Schedule](t, cleared.Code, cleared.Body.Bytes())
	capRow := decodeWriteResult[types.Schedule](t, capCleared.Code, capCleared.Body.Bytes())
	if clearedRow.Result.EndDate != nil || capRow.Result.AnnualCap != nil {
		t.Fatalf("row = %+v / %+v, want end date and cap cleared", clearedRow.Result, capRow.Result)
	}
	if clearedRow.Result.Recurrence.Unit != "month" || clearedRow.Result.Recurrence.Interval != 1 || clearedRow.Result.Recurrence.MonthlyMode != "byDate" || clearedRow.Result.StartDate != "2026-01-05" || clearedRow.Result.Priority != 4 {
		t.Fatalf("row = %+v, want untouched recurrence and priority", clearedRow.Result)
	}

	// A cadence-only patch leaves the amount descriptor untouched.
	cadence := doRowRequest(t, handler, http.MethodPost, "/v1/schedules/"+created.Result.ID+"/reschedule", `{"recurrence":{"unit":"year","interval":1}}`)
	cadenceRow := decodeWriteResult[types.Schedule](t, cadence.Code, cadence.Body.Bytes())
	if cadenceRow.Result.Recurrence.Unit != "year" {
		t.Fatalf("recurrence unit = %q, want year", cadenceRow.Result.Recurrence.Unit)
	}
	expression, _ := cadenceRow.Result.Amount.Config["expression"].(string)
	if expression != "(900) * growth" {
		t.Fatalf("amount expression = %q, want stored growth descriptor", expression)
	}

	// A semantic amount with growth compiles to the stored descriptor.
	repriced := doRowRequest(t, handler, http.MethodPost, "/v1/schedules/"+created.Result.ID+"/amend", `{"amount":{"value":950,"annualIncrease":3}}`)
	priced := decodeWriteResult[types.Schedule](t, repriced.Code, repriced.Body.Bytes())
	expression, _ = priced.Result.Amount.Config["expression"].(string)
	if expression != "(950) * growth" {
		t.Fatalf("amount expression = %q, want (950) * growth", expression)
	}
	growth := priced.Result.Amount.Inputs["growth"]
	rate, _ := growth.Arguments["annualGrowthRate"].(float64)
	if growth.Provider != "growth-factor" || rate != 0.03 {
		t.Fatalf("growth input = %+v, want growth-factor at 0.03", growth)
	}
}

func TestCreateBodiesAcceptSemanticAmounts(t *testing.T) {
	database := openAPIStore(t)
	handler := New(database, Config{})
	seedPatchAccounts(t, handler)

	transaction := doRowRequest(t, handler, http.MethodPost, "/v1/transactions",
		`{"name":"Groceries","sourceAccountId":"checking","destinations":["savings"],"amount":{"value":42.5},"date":"2026-08-01","enabled":true}`)
	created := decodeWriteResult[types.Transaction](t, transaction.Code, transaction.Body.Bytes())
	if !created.Saved {
		t.Fatalf("transaction issues = %+v, want saved", created.Issues)
	}
	expression, _ := created.Result.Amount.Config["expression"].(string)
	if expression != "42.5" || created.Result.Amount.Resolver != "expression" {
		t.Fatalf("transaction amount = %+v, want expression 42.5", created.Result.Amount)
	}

	rule := doRowRequest(t, handler, http.MethodPost, "/v1/schedules",
		`{"name":"Salary","sourceAccountId":null,"destinations":["checking"],"amount":{"value":1200,"annualIncrease":2.5},"recurrence":{"unit":"month","interval":1,"monthlyMode":"byDate"},"startDate":"2026-02-01","enabled":true}`)
	createdRule := decodeWriteResult[types.Schedule](t, rule.Code, rule.Body.Bytes())
	expression, _ = createdRule.Result.Amount.Config["expression"].(string)
	if expression != "(1200) * growth" {
		t.Fatalf("rule amount expression = %q, want (1200) * growth", expression)
	}
	rate, _ := createdRule.Result.Amount.Inputs["growth"].Arguments["annualGrowthRate"].(float64)
	if rate != 0.025 {
		t.Fatalf("growth rate = %v, want 0.025", rate)
	}

	// A stored descriptor is copied verbatim during model import.
	imported := doRowRequest(t, handler, http.MethodPost, "/v1/schedules",
		`{"name":"Imported","sourceAccountId":null,"destinations":["checking"],"amount":{"resolver":"expression","config":{"expression":"1+1"},"inputs":{}},"recurrence":{"unit":"month","interval":1,"monthlyMode":"byDate"},"startDate":"2026-03-01","enabled":true}`)
	importedRow := decodeWriteResult[types.Schedule](t, imported.Code, imported.Body.Bytes())
	expression, _ = importedRow.Result.Amount.Config["expression"].(string)
	if expression != "1+1" {
		t.Fatalf("imported expression = %q, want stored 1+1", expression)
	}

	// Growth on a one-time transaction is rejected rather than stored.
	growthTransaction := doRowRequest(t, handler, http.MethodPost, "/v1/transactions",
		`{"name":"Grows","sourceAccountId":"checking","destinations":["savings"],"amount":{"value":10,"annualIncrease":1},"date":"2026-08-01","enabled":true}`)
	if growthTransaction.Code != http.StatusUnprocessableEntity {
		t.Fatalf("growth transaction status = %d, want 422, body %s", growthTransaction.Code, growthTransaction.Body.String())
	}
}
