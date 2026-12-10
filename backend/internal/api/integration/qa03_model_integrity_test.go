package integration

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/simhozebs/net-worth-estimator/backend/internal/simplefin"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

// QA-03 journey 5: model integrity across the other journeys' operations.
//
// A genuine model edit — a new forecast rule — moves the forecast, and
// deleting the rule restores the pre-rule forecast byte-for-byte: the
// simulation depends on current model inputs alone.
func qa03CountRows(model *types.FinancialModel) (accounts, transactions, rules int) {
	return len(model.Accounts), len(model.Transactions), len(model.Schedules)
}

func TestQA03RuleCreateDeleteRestoresForecast(t *testing.T) {
	scoped := openAPIStore(t)
	if _, err := scoped.CreateAccount(types.Account{ID: "checking", Name: "Checking", Kind: types.AccountKindCash, Enabled: true}); err != nil {
		t.Fatal(err)
	}
	stamp := time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC).Unix()
	qa03BankSync(t, scoped, []simplefin.Transaction{
		qa03BankTxn("bank-a", "GROCER 123", "-12.50", stamp),
		qa03BankTxn("bank-b", "FUEL STOP", "-30.00", stamp+60),
	})
	handler := New(scoped, Config{})

	// A genuine model edit — a new forecast rule — moves the forecast, and
	// only by the rule's own occurrences.
	preRule, _ := json.Marshal(qa03StoredProjection(t, handler))
	ruleID := qa03CreateRow(t, handler, "/v1/schedules",
		`{"name":"Dues","sourceAccountId":"checking","destinations":null,"amount":{"resolver":"expression","config":{"expression":"5"},"inputs":{}},"recurrence":{"unit":"month","interval":1,"monthlyMode":"byDate"},"startDate":"2026-07-15","enabled":true,"priority":1}`)
	changed, _ := json.Marshal(qa03StoredProjection(t, handler))
	if string(changed) == string(preRule) {
		t.Fatal("new rule left the forecast unchanged")
	}
	model, err := scoped.LoadModel()
	if err != nil {
		t.Fatal(err)
	}
	if accounts, transactions, rules := qa03CountRows(model); accounts != 1 || transactions != 2 || rules != 1 {
		t.Fatalf("rows = %d/%d/%d, want 1/2/1", accounts, transactions, rules)
	}

	// Deleting the rule restores the pre-rule forecast byte-for-byte: the
	// simulation depends on current model inputs alone.
	if response := doRowRequest(t, handler, http.MethodDelete, "/v1/schedules/"+ruleID, ""); response.Code != http.StatusOK {
		t.Fatalf("delete rule = %d %s", response.Code, response.Body.String())
	}
	restored, _ := json.Marshal(qa03StoredProjection(t, handler))
	if string(restored) != string(preRule) {
		t.Fatal("forecast did not restore after the rule deletion")
	}
}
