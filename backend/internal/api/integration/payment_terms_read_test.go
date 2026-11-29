package integration

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

func TestNarrowPaymentTermsRead(t *testing.T) {
	st := openAPIStore(t)
	if _, err := st.CreateAccount(types.Account{ID: "loan", Name: "Loan", Kind: types.AccountKindDebt, Enabled: true}); err != nil {
		t.Fatalf("create account: %v", err)
	}
	if _, err := st.SavePaymentTerms(types.PaymentTerms{
		AccountID: "loan", MinimumFixed: 25, DueDay: 15,
	}); err != nil {
		t.Fatalf("save terms: %v", err)
	}
	handler := New(st, Config{})
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/v1/payment-terms", nil))
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, body %s", response.Code, response.Body.String())
	}
	var payload struct {
		PaymentTerms []types.PaymentTerms `json:"paymentTerms"`
		Revision     string               `json:"revision"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(payload.PaymentTerms) != 1 || payload.PaymentTerms[0].AccountID != "loan" {
		t.Fatalf("payment terms = %+v", payload.PaymentTerms)
	}
	if payload.Revision == "" {
		t.Fatal("narrow terms read must carry the model revision")
	}
}
