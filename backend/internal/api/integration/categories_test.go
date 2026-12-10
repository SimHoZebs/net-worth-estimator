package integration

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/simhozebs/net-worth-estimator/backend/internal/simplefin"
	"github.com/simhozebs/net-worth-estimator/backend/internal/store"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

func seedCategoryBankTransaction(t *testing.T, scoped store.Store, category string) string {
	t.Helper()
	return seedCategorizeRow(t, scoped, "WHOLE FOODS", "-42.00", category)
}

// seedCategorizeRow seeds one bank transaction. A positive amount is an
// inflow (destination account, no source account); a negative amount is an
// outflow from the checking account.
func seedCategorizeRow(t *testing.T, scoped store.Store, description, amount, category string) string {
	t.Helper()
	account := "checking"
	if _, err := scoped.CreateAccount(types.Account{ID: account, Name: "Checking", Enabled: true}); err != nil {
		t.Fatal(err)
	}
	extra := map[string]json.RawMessage{}
	if category != "" {
		extra["category"] = json.RawMessage(`"` + category + `"`)
	}
	set := &simplefin.AccountSet{Accounts: []simplefin.Account{{
		ID: "bank", ConnID: "test-conn", Currency: "USD", Balance: "100", Transactions: []simplefin.Transaction{{
			ID: "food", Description: description, Amount: amount, Posted: 1785628800, Extra: extra,
		}},
	}}}
	translation, err := simplefin.Translate(set, map[string]string{simplefin.AccountKey("test-conn", "bank"): account}, time.Unix(1785628800, 0))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := scoped.ApplySync(nil, simplefin.Reconcile(translation.Pending, translation.Settled, nil, map[string]bool{account: true})); err != nil {
		t.Fatal(err)
	}
	rows, err := scoped.LoadBankTransactions()
	if err != nil || len(rows) != 1 {
		t.Fatalf("bank=%+v err=%v", rows, err)
	}
	return rows[0].Transaction.ID
}

type categoryTransactionRow struct {
	ID             string `json:"id"`
	Category       string `json:"category"`
	CategorySource string `json:"categorySource"`
}

func TestTransactionCategoryRoundTrip(t *testing.T) {
	scoped := openAPIStore(t)
	transactionID := seedCategoryBankTransaction(t, scoped, "FOOD_AND_DRINK_GROCERIES")
	handler := New(scoped, Config{})

	list := doRowRequest(t, handler, http.MethodGet, "/v1/transactions", "")
	if list.Code != http.StatusOK {
		t.Fatalf("list status=%d body=%s", list.Code, list.Body.String())
	}
	var listBody struct {
		Transactions []categoryTransactionRow `json:"transactions"`
	}
	if err := json.Unmarshal(list.Body.Bytes(), &listBody); err != nil {
		t.Fatal(err)
	}
	if len(listBody.Transactions) != 1 || listBody.Transactions[0].Category != types.CategoryFoodAndDrinkGroceries || listBody.Transactions[0].CategorySource != types.CategorySourceBank {
		t.Fatalf("list=%+v", listBody.Transactions)
	}

	updated := doRowRequest(t, handler, http.MethodPost, "/v1/transactions/"+transactionID+"/categorize", `{"category":"MEDICAL_CARE"}`)
	if updated.Code != http.StatusOK {
		t.Fatalf("update status=%d body=%s", updated.Code, updated.Body.String())
	}
	if got := categoryRow(t, handler, transactionID); got.Category != types.CategoryMedicalCare || got.CategorySource != types.CategorySourceUser {
		t.Fatalf("updated row=%+v", got)
	}

	reset := doRowRequest(t, handler, http.MethodPost, "/v1/transactions/"+transactionID+"/categorize", `{"category":null}`)
	if reset.Code != http.StatusOK {
		t.Fatalf("reset status=%d body=%s", reset.Code, reset.Body.String())
	}
	if got := categoryRow(t, handler, transactionID); got.Category != types.CategoryFoodAndDrinkGroceries || got.CategorySource != types.CategorySourceBank {
		t.Fatalf("reset row=%+v", got)
	}

	invalid := doRowRequest(t, handler, http.MethodPost, "/v1/transactions/"+transactionID+"/categorize", `{"category":"GROCERIES"}`)
	if invalid.Code != http.StatusUnprocessableEntity {
		t.Fatalf("invalid status=%d body=%s", invalid.Code, invalid.Body.String())
	}
	groupKey := doRowRequest(t, handler, http.MethodPost, "/v1/transactions/"+transactionID+"/categorize", `{"category":"FOOD_AND_DRINK"}`)
	if groupKey.Code != http.StatusUnprocessableEntity {
		t.Fatalf("group key status=%d body=%s, want 422 for a non-assignable group", groupKey.Code, groupKey.Body.String())
	}
	empty := doRowRequest(t, handler, http.MethodPost, "/v1/transactions/"+transactionID+"/categorize", `{}`)
	if empty.Code != http.StatusUnprocessableEntity {
		t.Fatalf("empty body status=%d body=%s, want explicit null to clear", empty.Code, empty.Body.String())
	}
	missing := doRowRequest(t, handler, http.MethodPost, "/v1/transactions/missing/categorize", `{"category":"MEDICAL_CARE"}`)
	if missing.Code != http.StatusNotFound {
		t.Fatalf("missing status=%d body=%s", missing.Code, missing.Body.String())
	}
}

func TestCategorizeRejectsBankFeesOnInflowAndAcceptsOnOutflow(t *testing.T) {
	for _, tc := range []struct {
		name   string
		leaf   string
		inflow bool
		amount string
	}{
		{"Interest: $42.00 Late fee: $0.00", types.CategoryBankFeesInterestCharged, true, "42.00"},
		{"LATE FEE", types.CategoryBankFeesCharges, true, "42.00"},
		{"ANNUAL MEMBERSHIP FEE", types.CategoryBankFeesCharges, true, "42.00"},
		{"ANNUAL MEMBERSHIP FEE", types.CategoryBankFeesCharges, false, "-42.00"},
	} {
		name := tc.name
		if tc.inflow {
			name += " inflow"
		} else {
			name += " outflow"
		}
		t.Run(name, func(t *testing.T) {
			scoped := openAPIStore(t)
			transactionID := seedCategorizeRow(t, scoped, tc.name, tc.amount, "")
			handler := New(scoped, Config{})
			response := doRowRequest(t, handler, http.MethodPost, "/v1/transactions/"+transactionID+"/categorize", `{"category":"`+tc.leaf+`"}`)
			if tc.inflow {
				if response.Code != http.StatusUnprocessableEntity {
					t.Fatalf("inflow categorize status=%d body=%s, want 422", response.Code, response.Body.String())
				}
				return
			}
			if response.Code != http.StatusOK {
				t.Fatalf("outflow categorize status=%d body=%s, want 200", response.Code, response.Body.String())
			}
			if got := categoryRow(t, handler, transactionID); got.Category != tc.leaf || got.CategorySource != types.CategorySourceUser {
				t.Fatalf("outflow row=%+v, want %q user", got, tc.leaf)
			}
		})
	}
}

func TestTransactionCategoryWriteHonorsReadOnly(t *testing.T) {
	scoped := openAPIStore(t)
	transactionID := seedCategoryBankTransaction(t, scoped, "")
	handler := New(scoped, Config{ReadOnly: true})
	response := doRowRequest(t, handler, http.MethodPost, "/v1/transactions/"+transactionID+"/categorize", `{"category":"MEDICAL_CARE"}`)
	if response.Code != http.StatusForbidden {
		t.Fatalf("read-only status=%d body=%s", response.Code, response.Body.String())
	}
}

func categoryRow(t *testing.T, handler http.Handler, transactionID string) categoryTransactionRow {
	t.Helper()
	response := doRowRequest(t, handler, http.MethodGet, "/v1/transactions", "")
	if response.Code != http.StatusOK {
		t.Fatalf("list status=%d body=%s", response.Code, response.Body.String())
	}
	var body struct {
		Transactions []categoryTransactionRow `json:"transactions"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	for _, row := range body.Transactions {
		if row.ID == transactionID {
			return row
		}
	}
	t.Fatalf("transaction %s not listed", transactionID)
	return categoryTransactionRow{}
}
