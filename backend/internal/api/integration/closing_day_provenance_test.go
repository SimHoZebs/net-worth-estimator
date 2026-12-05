package integration

import (
	"net/http"
	"testing"
	"time"

	"github.com/simhozebs/net-worth-estimator/backend/internal/simplefin"
	"github.com/simhozebs/net-worth-estimator/backend/internal/store"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

// seedAPIClosingDayFinding publishes one strong closing-day finding for one
// model account through the real claim/complete path, anchored at one real
// bank transaction. It returns the anchor transaction ID.
func seedAPIClosingDayFinding(t *testing.T, scoped store.Store, accountID string, day int) string {
	t.Helper()
	stamp := time.Date(2026, 3, 15, 12, 0, 0, 0, time.UTC).Unix()
	set := &simplefin.AccountSet{Accounts: []simplefin.Account{{
		ID: "bank", ConnID: "test-conn", Currency: "USD", Balance: "100",
		Transactions: []simplefin.Transaction{{ID: "closing-tx", Description: "PAYMENT RECEIVED", Amount: "100.00", Posted: stamp}},
	}}}
	translation, err := simplefin.Translate(set, map[string]string{simplefin.AccountKey("test-conn", "bank"): accountID}, time.Unix(stamp, 0))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := scoped.ApplySync(nil, simplefin.Reconcile(translation.Pending, translation.Settled, nil, map[string]bool{accountID: true})); err != nil {
		t.Fatal(err)
	}
	run, input, claimed, err := scoped.ClaimAnalysis("closing-day", "closing-day-test-v1")
	if err != nil || !claimed || len(input.Transactions) != 1 {
		t.Fatalf("claim=%v %v %+v", claimed, err, input)
	}
	anchor := input.Transactions[0].TransactionID
	if err := scoped.CompleteAnalysis(run, []types.AnalysisDetection{{
		TransactionID: anchor,
		AccountID:     accountID,
		Kind:          "closing-day",
		Strength:      "strong",
		Evidence:      []types.AnalysisEvidence{{Code: "closing-day.payment-match", Reason: "test payment", TransactionIDs: []string{anchor}}},
		ClosingDay:    &day,
	}}, ""); err != nil {
		t.Fatal(err)
	}
	return anchor
}

func closingDaySourceOf(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

func TestClosingDayKindConfirmFillsFromStrongFinding(t *testing.T) {
	st := openAPIStore(t)
	h := New(st, Config{})
	created := decodePlanEntrySave[types.Account](t, doRowRequest(t, h, http.MethodPost, "/v1/accounts",
		`{"name":"Card","kind":"cash","enabled":true}`))
	if !created.Saved {
		t.Fatalf("create failed: %+v", created.Issues)
	}
	id := created.Result.ID
	seedAPIClosingDayFinding(t, st, id, 15)

	// Becoming a credit card without setting a day fills the detected day.
	changed := decodePlanEntrySave[types.Account](t, doRowRequest(t, h, http.MethodPatch, "/v1/accounts/"+id,
		`{"name":"Card","kind":"credit_card","enabled":true}`))
	if !changed.Saved {
		t.Fatalf("kind change failed: %+v", changed.Issues)
	}
	if changed.Result.StatementClosingDay == nil || *changed.Result.StatementClosingDay != 15 {
		t.Fatalf("day=%+v want 15", changed.Result.StatementClosingDay)
	}
	if closingDaySourceOf(changed.Result.StatementClosingDaySource) != types.ClosingDaySourceDetected {
		t.Fatalf("source=%+v want detected", changed.Result.StatementClosingDaySource)
	}
}

func TestClosingDayExplicitDayWinsAndIsOwner(t *testing.T) {
	st := openAPIStore(t)
	h := New(st, Config{})
	created := decodePlanEntrySave[types.Account](t, doRowRequest(t, h, http.MethodPost, "/v1/accounts",
		`{"name":"Card","kind":"cash","enabled":true}`))
	if !created.Saved {
		t.Fatalf("create failed: %+v", created.Issues)
	}
	id := created.Result.ID
	seedAPIClosingDayFinding(t, st, id, 15)

	changed := decodePlanEntrySave[types.Account](t, doRowRequest(t, h, http.MethodPatch, "/v1/accounts/"+id,
		`{"name":"Card","kind":"credit_card","enabled":true,"statementClosingDay":20}`))
	if !changed.Saved {
		t.Fatalf("kind change failed: %+v", changed.Issues)
	}
	if changed.Result.StatementClosingDay == nil || *changed.Result.StatementClosingDay != 20 {
		t.Fatalf("day=%+v want 20", changed.Result.StatementClosingDay)
	}
	if closingDaySourceOf(changed.Result.StatementClosingDaySource) != types.ClosingDaySourceOwner {
		t.Fatalf("source=%+v want owner", changed.Result.StatementClosingDaySource)
	}
}

func TestClosingDayOwnerClearBlocksLaterAutoFill(t *testing.T) {
	st := openAPIStore(t)
	h := New(st, Config{})
	created := decodePlanEntrySave[types.Account](t, doRowRequest(t, h, http.MethodPost, "/v1/accounts",
		`{"name":"Card","kind":"credit_card","enabled":true,"statementClosingDay":15}`))
	if !created.Saved {
		t.Fatalf("create failed: %+v", created.Issues)
	}
	id := created.Result.ID
	if closingDaySourceOf(created.Result.StatementClosingDaySource) != types.ClosingDaySourceOwner {
		t.Fatalf("create source=%+v want owner", created.Result.StatementClosingDaySource)
	}

	cleared := decodePlanEntrySave[types.Account](t, doRowRequest(t, h, http.MethodPatch, "/v1/accounts/"+id,
		`{"name":"Card","kind":"credit_card","enabled":true,"statementClosingDay":null}`))
	if !cleared.Saved {
		t.Fatalf("clear failed: %+v", cleared.Issues)
	}
	if cleared.Result.StatementClosingDay != nil {
		t.Fatalf("clear left day=%v", *cleared.Result.StatementClosingDay)
	}
	if closingDaySourceOf(cleared.Result.StatementClosingDaySource) != types.ClosingDaySourceOwner {
		t.Fatalf("clear source=%+v want owner", cleared.Result.StatementClosingDaySource)
	}

	// A later rename without a day keeps the unknown day: the owner clear
	// blocks kind-confirm auto-fill.
	renamed := decodePlanEntrySave[types.Account](t, doRowRequest(t, h, http.MethodPatch, "/v1/accounts/"+id,
		`{"name":"Renamed","kind":"credit_card","enabled":true}`))
	if !renamed.Saved {
		t.Fatalf("rename failed: %+v", renamed.Issues)
	}
	if renamed.Result.StatementClosingDay != nil {
		t.Fatalf("rename filled day=%v", *renamed.Result.StatementClosingDay)
	}
	if closingDaySourceOf(renamed.Result.StatementClosingDaySource) != types.ClosingDaySourceOwner {
		t.Fatalf("rename source=%+v want owner", renamed.Result.StatementClosingDaySource)
	}

	// A later strong finding stays a finding only.
	seedAPIClosingDayFinding(t, st, id, 15)
	model, err := st.LoadModel()
	if err != nil {
		t.Fatal(err)
	}
	for _, account := range model.Accounts {
		if account.ID == id && (account.StatementClosingDay != nil || closingDaySourceOf(account.StatementClosingDaySource) != types.ClosingDaySourceOwner) {
			t.Fatalf("publish filled after owner clear: %+v %+v", account.StatementClosingDay, account.StatementClosingDaySource)
		}
	}
}

func TestClosingDaySourceNeverAcceptedFromClient(t *testing.T) {
	st := openAPIStore(t)
	h := New(st, Config{})
	// The account write shape carries no provenance field, so a client
	// cannot forge it: the request is rejected before any write.
	resp := doRowRequest(t, h, http.MethodPost, "/v1/accounts",
		`{"name":"Card","kind":"credit_card","enabled":true,"statementClosingDay":15,"statementClosingDaySource":"detected"}`)
	if resp.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status=%d want 422, body %s", resp.Code, resp.Body.String())
	}
}
