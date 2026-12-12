package integration

import (
	"encoding/json"
	"net/http"
	"strconv"
	"testing"

	"github.com/simhozebs/net-worth-estimator/backend/internal/store"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

func kindSourceOf(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

func provisionNoticeCard(t *testing.T, st store.Store, bridgeID, name string) string {
	t.Helper()
	if err := st.InitializeModel(); err != nil {
		t.Fatal(err)
	}
	resolved, provisioned, _, err := st.ProvisionSyncAccounts([]store.SyncProvision{
		{BridgeID: bridgeID, Name: name, Institution: "Chase Bank", Currency: "USD"},
	})
	if err != nil {
		t.Fatalf("provision: %v", err)
	}
	if provisioned != 1 {
		t.Fatalf("provisioned = %d, want 1", provisioned)
	}
	return resolved[bridgeID]
}

type noticeListPayload struct {
	Batches []types.AccountClassificationNoticeBatch `json:"batches"`
}

func readNotices(t *testing.T, handler http.Handler, path string) noticeListPayload {
	t.Helper()
	resp := doRowRequest(t, handler, http.MethodGet, path, "")
	if resp.Code != http.StatusOK {
		t.Fatalf("GET %s status=%d body %s", path, resp.Code, resp.Body.String())
	}
	var payload noticeListPayload
	if err := json.Unmarshal(resp.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode notices: %v", err)
	}
	return payload
}

func TestKindSourceManualCreateIsOwnerAndNotForgeable(t *testing.T) {
	st := openAPIStore(t)
	h := New(st, Config{})
	created := decodePlanEntrySave[types.Account](t, doRowRequest(t, h, http.MethodPost, "/v1/accounts",
		`{"name":"Card","kind":"credit_card","enabled":true}`))
	if !created.Saved || kindSourceOf(created.Result.KindSource) != types.KindSourceOwner {
		t.Fatalf("created = %+v source=%q, want saved owner", created, kindSourceOf(created.Result.KindSource))
	}
	resp := doRowRequest(t, h, http.MethodPost, "/v1/accounts",
		`{"name":"Card","kind":"cash","enabled":true,"kindSource":"system"}`)
	if resp.Code != http.StatusUnprocessableEntity {
		t.Fatalf("forged kindSource status=%d want 422, body %s", resp.Code, resp.Body.String())
	}
}

func TestClassificationNoticeEndpointsDismissAndRevert(t *testing.T) {
	st := openAPIStore(t)
	h := New(st, Config{})
	provisionNoticeCard(t, st, "bridge-card", "Travel Rewards Card")

	payload := readNotices(t, h, "/v1/account-classification-notices")
	if len(payload.Batches) != 1 || len(payload.Batches[0].Notices) != 1 {
		t.Fatalf("batches = %+v, want one notice", payload.Batches)
	}
	notice := payload.Batches[0].Notices[0]
	if notice.AccountKind != types.AccountKindCreditCard || len(notice.Reasons) == 0 {
		t.Fatalf("notice = %+v", notice)
	}

	// Dismiss is idempotent over HTTP.
	for range 2 {
		resp := doRowRequest(t, h, http.MethodPost, "/v1/account-classification-notices/"+notice.ClassificationID+"/dismiss", "")
		if resp.Code != http.StatusOK {
			t.Fatalf("dismiss status=%d body %s", resp.Code, resp.Body.String())
		}
	}
	if got := readNotices(t, h, "/v1/account-classification-notices"); len(got.Batches) != 0 {
		t.Fatalf("batches after dismiss = %+v, want none", got.Batches)
	}

	// A second provisioned card reverts through the endpoint.
	provisionNoticeCard(t, st, "bridge-card-2", "Sapphire Preferred")
	payload = readNotices(t, h, "/v1/account-classification-notices")
	if len(payload.Batches) != 1 || len(payload.Batches[0].Notices) != 1 {
		t.Fatalf("batches = %+v, want one notice", payload.Batches)
	}
	second := payload.Batches[0].Notices[0]
	resp := doRowRequest(t, h, http.MethodPost, "/v1/account-classification-notices/"+second.ClassificationID+"/revert", "")
	if resp.Code != http.StatusOK {
		t.Fatalf("revert status=%d body %s", resp.Code, resp.Body.String())
	}
	var reverted struct {
		Classification types.AccountClassification `json:"classification"`
	}
	if err := json.Unmarshal(resp.Body.Bytes(), &reverted); err != nil {
		t.Fatalf("decode revert: %v", err)
	}
	if reverted.Classification.Outcome != types.AccountClassificationReverted {
		t.Fatalf("reverted = %+v", reverted.Classification)
	}
	model, err := st.LoadModel()
	if err != nil {
		t.Fatal(err)
	}
	for _, account := range model.Accounts {
		if account.ID == second.AccountID &&
			(account.Kind != types.AccountKindCash || kindSourceOf(account.KindSource) != types.KindSourceOwner) {
			t.Fatalf("account after revert = %+v, want cash/owner", account)
		}
	}
}

func TestAccountPatchCorrectionClosesClassification(t *testing.T) {
	st := openAPIStore(t)
	h := New(st, Config{})
	cardID := provisionNoticeCard(t, st, "bridge-card", "Travel Rewards Card")

	// A same-kind rename preserves system provenance.
	renamed := decodePlanEntrySave[types.Account](t, doRowRequest(t, h, http.MethodPatch, "/v1/accounts/"+cardID,
		`{"name":"Renamed Card","kind":"credit_card","enabled":true}`))
	if !renamed.Saved || kindSourceOf(renamed.Result.KindSource) != types.KindSourceSystem {
		t.Fatalf("renamed = %+v source=%q, want saved system", renamed, kindSourceOf(renamed.Result.KindSource))
	}

	// Changing the kind is an owner correction.
	corrected := decodePlanEntrySave[types.Account](t, doRowRequest(t, h, http.MethodPatch, "/v1/accounts/"+cardID,
		`{"name":"Renamed Card","kind":"cash","enabled":true}`))
	if !corrected.Saved || kindSourceOf(corrected.Result.KindSource) != types.KindSourceOwner {
		t.Fatalf("corrected = %+v source=%q, want saved owner", corrected, kindSourceOf(corrected.Result.KindSource))
	}
	if got := readNotices(t, h, "/v1/account-classification-notices"); len(got.Batches) != 0 {
		t.Fatalf("notices after correction = %+v, want none", got.Batches)
	}
}

// A revert that would leave a card strands its confirmed statement
// allocations exactly like the editor kind edit does, so the same guard
// refuses it with 409 and changes nothing.
func TestRevertRefusedWithLiveStatementAllocation(t *testing.T) {
	st := openAPIStore(t)
	h := New(st, Config{})
	cardID := provisionNoticeCard(t, st, "bridge-card", "Travel Rewards Card")

	// Give the provisioned card a closing day and a balance at the close
	// so a derived statement exists; same-kind writes keep system provenance.
	patch := decodePlanEntrySave[types.Account](t, doRowRequest(t, h, http.MethodPatch, "/v1/accounts/"+cardID,
		`{"name":"Travel Rewards Card","kind":"credit_card","enabled":true,"statementClosingDay":31,"balance":-100.30,"observedAt":`+strconv.FormatInt(mustDayClose(t, "2026-01-31"), 10)+`}`))
	if !patch.Saved || kindSourceOf(patch.Result.KindSource) != types.KindSourceSystem {
		t.Fatalf("patch = %+v source=%q, want saved system", patch, kindSourceOf(patch.Result.KindSource))
	}
	checking := createStatementTestAccount(t, h, "Checking", "cash")
	saveDueTerms(t, h, cardID, 20)
	payment := createStatementTestRecord(t, h, `{"name":"Card payoff","sourceAccountId":"`+checking+`","destinations":["`+cardID+`"],"amount":{"resolver":"expression","config":{"expression":"100.30"},"inputs":{}},"date":"2026-01-31","enabled":true}`)
	statementID := "2026-01-31~" + cardID
	applied := doRowRequest(t, h, http.MethodPost, "/v1/card-statements/"+statementID+"/allocations",
		`{"transactionId":"`+payment+`","amount":100.30,"evidence":"full"}`)
	if applied.Code != http.StatusOK {
		t.Fatalf("allocation status = %d, body %s", applied.Code, applied.Body.String())
	}
	var allocation struct {
		Allocation struct{ ID string } `json:"allocation"`
	}
	if err := json.Unmarshal(applied.Body.Bytes(), &allocation); err != nil {
		t.Fatal(err)
	}

	payload := readNotices(t, h, "/v1/account-classification-notices")
	if len(payload.Batches) != 1 || len(payload.Batches[0].Notices) != 1 {
		t.Fatalf("batches = %+v, want one notice", payload.Batches)
	}
	classificationID := payload.Batches[0].Notices[0].ClassificationID

	resp := doRowRequest(t, h, http.MethodPost, "/v1/account-classification-notices/"+classificationID+"/revert", "")
	if resp.Code != http.StatusConflict {
		t.Fatalf("revert with live allocation status = %d, want 409, body %s", resp.Code, resp.Body.String())
	}
	model, err := st.LoadModel()
	if err != nil {
		t.Fatal(err)
	}
	for _, account := range model.Accounts {
		if account.ID == cardID &&
			(account.Kind != types.AccountKindCreditCard || kindSourceOf(account.KindSource) != types.KindSourceSystem) {
			t.Fatalf("account after refused revert = %+v, want credit_card/system unchanged", account)
		}
	}
	c, err := st.GetAccountClassification(classificationID)
	if err != nil {
		t.Fatal(err)
	}
	if c.Outcome != types.AccountClassificationActive {
		t.Fatalf("outcome = %q, want active unchanged", c.Outcome)
	}

	// Dismissing the allocation lifts the guard and the revert succeeds.
	dismiss := doRowRequest(t, h, http.MethodPatch, "/v1/statement-allocations/"+allocation.Allocation.ID, `{"state":"dismissed"}`)
	if dismiss.Code != http.StatusOK {
		t.Fatalf("dismiss allocation status = %d, body %s", dismiss.Code, dismiss.Body.String())
	}
	resp = doRowRequest(t, h, http.MethodPost, "/v1/account-classification-notices/"+classificationID+"/revert", "")
	if resp.Code != http.StatusOK {
		t.Fatalf("revert after dismiss status = %d, body %s", resp.Code, resp.Body.String())
	}
}
