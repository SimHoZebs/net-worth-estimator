package integration

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/simhozebs/net-worth-estimator/backend/internal/store"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

var mergeHoldClaim = types.TransactionClaim{ScheduleID: "rent", OccurrenceDate: "2026-10-15"}
var mergePostedOtherClaim = types.TransactionClaim{ScheduleID: "rent", OccurrenceDate: "2026-11-15"}

// seedMergeWorld stores one pending hold and its posted charge on a cash
// account, then creates the rent schedule and applies the requested claims
// by hand. Rows land before the schedule exists so the post-sync claim
// sweep cannot claim them on its own.
func seedMergeWorld(t *testing.T, database store.Store, holdClaim, postedClaim *types.TransactionClaim) (holdID, postedID string) {
	t.Helper()
	account, err := database.CreateAccount(types.Account{Name: "Cash", Kind: types.AccountKindCash, Enabled: true})
	if err != nil {
		t.Fatalf("seed account: %v", err)
	}
	amount := types.TransactionAmountResolution{Resolver: "expression", Config: map[string]any{"expression": "42.10"}, Inputs: map[string]types.AmountInputBinding{}}
	holdTime := time.Date(2026, 10, 15, 12, 0, 0, 0, time.UTC).Unix()
	postedTime := time.Date(2026, 10, 16, 12, 0, 0, 0, time.UTC).Unix()
	hold := types.Transaction{
		Name: "Corner Store hold", Source: store.SourceBankSync, SourceAccountID: ptr(account.ID),
		Amount: amount, TransactionTime: holdTime, Enabled: false, Pending: true,
	}
	posted := types.Transaction{
		Name: "Corner Store", Source: store.SourceBankSync, SourceAccountID: ptr(account.ID),
		Amount: amount, PostedTime: postedTime, TransactionTime: postedTime, Enabled: true,
	}
	upsert := func(transaction types.Transaction, key string) {
		if _, err := database.ApplySync(nil, []store.BankDirective{{
			Upsert: &store.BankUpsert{Transaction: transaction, Keys: []store.BankKey{{Provider: store.ProviderSimpleFIN, AccountID: "bridge-cash", TransactionID: key}}},
		}}); err != nil {
			t.Fatalf("seed %s: %v", transaction.Name, err)
		}
	}
	upsert(hold, "merge-auth")
	upsert(posted, "merge-post")
	if _, err := database.CreateSchedule(types.Schedule{
		ID: "rent", Name: "Rent", SourceAccountID: ptr(account.ID), Amount: amount,
		Recurrence: types.Recurrence{Unit: types.RecurrenceMonth, Interval: 1, MonthlyMode: types.RecurrenceMonthlyByDate},
		StartDate:  "2026-10-15", Enabled: true,
	}); err != nil {
		t.Fatalf("seed schedule: %v", err)
	}
	model, err := database.LoadModel()
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	for _, transaction := range model.Transactions {
		switch transaction.Name {
		case hold.Name:
			holdID = transaction.ID
		case posted.Name:
			postedID = transaction.ID
		}
	}
	if holdID == "" || postedID == "" {
		t.Fatalf("seeded rows missing: %+v", model.Transactions)
	}
	claim := func(id string, claim *types.TransactionClaim) {
		if claim == nil {
			return
		}
		if _, err := database.SetTransactionClaims([]types.TransactionClaimUpdate{{TransactionID: id, Claim: *claim}}); err != nil {
			t.Fatalf("seed claim on %s: %v", id, err)
		}
	}
	claim(holdID, holdClaim)
	claim(postedID, postedClaim)
	return holdID, postedID
}

func callMergeHold(t *testing.T, handler http.Handler, holdID, postedID string) (saved bool, issues []types.ModelValidationIssue) {
	t.Helper()
	body := fmt.Sprintf(`{"postedTransactionId":%q}`, postedID)
	response := doRowRequest(t, handler, http.MethodPost, "/v1/transactions/"+holdID+"/merge", body)
	if response.Code != http.StatusOK {
		t.Fatalf("merge status = %d, body %s", response.Code, response.Body.String())
	}
	var payload struct {
		Saved  bool                         `json:"saved"`
		Issues []types.ModelValidationIssue `json:"issues"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode merge: %v", err)
	}
	return payload.Saved, payload.Issues
}

func loadMergeRow(t *testing.T, database store.Store, id string) (types.Transaction, bool) {
	t.Helper()
	model, err := database.LoadModel()
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	for _, transaction := range model.Transactions {
		if transaction.ID == id {
			return transaction, true
		}
	}
	return types.Transaction{}, false
}

func TestMergeClaimedPendingHoldIntoUnclaimedPostedCharge(t *testing.T) {
	database := openAPIStore(t)
	handler := New(database, Config{})
	holdID, postedID := seedMergeWorld(t, database, &mergeHoldClaim, nil)

	saved, _ := callMergeHold(t, handler, holdID, postedID)
	if !saved {
		t.Fatalf("merge not saved")
	}
	if _, ok := loadMergeRow(t, database, holdID); ok {
		t.Fatalf("hold survived the merge")
	}
	posted, ok := loadMergeRow(t, database, postedID)
	if !ok || posted.Claim == nil || *posted.Claim != mergeHoldClaim {
		t.Fatalf("posted charge = %+v, want the hold's claim", posted)
	}
	model, err := database.LoadModel()
	if err != nil {
		t.Fatal(err)
	}
	claims := 0
	for _, transaction := range model.Transactions {
		if transaction.Claim != nil {
			claims++
		}
	}
	if claims != 1 {
		t.Fatalf("claims after merge = %d, want exactly one", claims)
	}
	// The hold's bank key stays suppressed: re-delivering the hold does
	// not resurrect it.
	before := len(model.Transactions)
	holdTime := time.Date(2026, 10, 15, 12, 0, 0, 0, time.UTC).Unix()
	amount := types.TransactionAmountResolution{Resolver: "expression", Config: map[string]any{"expression": "42.10"}, Inputs: map[string]types.AmountInputBinding{}}
	again := types.Transaction{
		Name: "Corner Store hold", Source: store.SourceBankSync, SourceAccountID: posted.SourceAccountID,
		Amount: amount, TransactionTime: holdTime, Enabled: false, Pending: true,
	}
	summary, err := database.ApplySync(nil, []store.BankDirective{{
		Upsert: &store.BankUpsert{Transaction: again, Keys: []store.BankKey{{Provider: store.ProviderSimpleFIN, AccountID: "bridge-cash", TransactionID: "merge-auth"}}},
	}})
	if err != nil {
		t.Fatalf("re-deliver hold: %v", err)
	}
	if summary.PendingInserted != 0 {
		t.Fatalf("re-delivered hold counted: %+v, want suppression", summary)
	}
	after, err := database.LoadModel()
	if err != nil {
		t.Fatal(err)
	}
	if len(after.Transactions) != before {
		t.Fatalf("transactions after re-delivery = %d, want %d", len(after.Transactions), before)
	}
}

func TestMergeHoldIntoDisabledSettledCharge(t *testing.T) {
	database := openAPIStore(t)
	handler := New(database, Config{})
	holdID, postedID := seedMergeWorld(t, database, &mergeHoldClaim, nil)

	posted, ok := loadMergeRow(t, database, postedID)
	if !ok {
		t.Fatalf("posted charge missing")
	}
	posted.Enabled = false
	if _, err := database.UpdateTransaction(posted); err != nil {
		t.Fatalf("disable posted charge: %v", err)
	}

	saved, _ := callMergeHold(t, handler, holdID, postedID)
	if !saved {
		t.Fatalf("merge into disabled settled charge not saved")
	}
	if _, ok := loadMergeRow(t, database, holdID); ok {
		t.Fatalf("hold survived the merge")
	}
	merged, ok := loadMergeRow(t, database, postedID)
	if !ok || merged.Claim == nil || *merged.Claim != mergeHoldClaim {
		t.Fatalf("posted charge = %+v, want the hold's claim", merged)
	}
	if merged.Enabled {
		t.Fatalf("posted charge enabled by the merge: %+v, want it disabled", merged)
	}
	// The hold's bank key stays suppressed: re-delivering the hold does
	// not resurrect it.
	before := 1
	holdTime := time.Date(2026, 10, 15, 12, 0, 0, 0, time.UTC).Unix()
	amount := types.TransactionAmountResolution{Resolver: "expression", Config: map[string]any{"expression": "42.10"}, Inputs: map[string]types.AmountInputBinding{}}
	again := types.Transaction{
		Name: "Corner Store hold", Source: store.SourceBankSync, SourceAccountID: merged.SourceAccountID,
		Amount: amount, TransactionTime: holdTime, Enabled: false, Pending: true,
	}
	summary, err := database.ApplySync(nil, []store.BankDirective{{
		Upsert: &store.BankUpsert{Transaction: again, Keys: []store.BankKey{{Provider: store.ProviderSimpleFIN, AccountID: "bridge-cash", TransactionID: "merge-auth"}}},
	}})
	if err != nil {
		t.Fatalf("re-deliver hold: %v", err)
	}
	if summary.PendingInserted != 0 {
		t.Fatalf("re-delivered hold counted: %+v, want suppression", summary)
	}
	model, err := database.LoadModel()
	if err != nil {
		t.Fatal(err)
	}
	if len(model.Transactions) != before {
		t.Fatalf("transactions after re-delivery = %d, want %d", len(model.Transactions), before)
	}
}

func TestMergeRejectsWhenClaimsDiffer(t *testing.T) {
	database := openAPIStore(t)
	handler := New(database, Config{})
	holdID, postedID := seedMergeWorld(t, database, &mergeHoldClaim, &mergePostedOtherClaim)

	saved, issues := callMergeHold(t, handler, holdID, postedID)
	if saved {
		t.Fatalf("merge saved despite differing claims")
	}
	found := false
	for _, issue := range issues {
		if issue.Code == "transaction.merge.claim.conflict" && issue.Severity == types.SeverityError {
			found = true
		}
	}
	if !found {
		t.Fatalf("issues = %+v, want transaction.merge.claim.conflict", issues)
	}
	hold, ok := loadMergeRow(t, database, holdID)
	if !ok || hold.Claim == nil || *hold.Claim != mergeHoldClaim {
		t.Fatalf("hold after rejected merge = %+v (present %v), want it unchanged", hold, ok)
	}
	posted, _ := loadMergeRow(t, database, postedID)
	if posted.Claim == nil || *posted.Claim != mergePostedOtherClaim {
		t.Fatalf("posted charge after rejected merge = %+v, want its claim intact", posted)
	}
}

func TestMergeClaimedVoidHold(t *testing.T) {
	database := openAPIStore(t)
	handler := New(database, Config{})
	holdID, postedID := seedMergeWorld(t, database, &mergeHoldClaim, nil)
	if _, err := database.ApplySync(nil, []store.BankDirective{{Void: holdID}}); err != nil {
		t.Fatalf("void hold: %v", err)
	}

	saved, _ := callMergeHold(t, handler, holdID, postedID)
	if !saved {
		t.Fatalf("merge of claimed void hold not saved")
	}
	if _, ok := loadMergeRow(t, database, holdID); ok {
		t.Fatalf("void hold survived the merge")
	}
	posted, ok := loadMergeRow(t, database, postedID)
	if !ok || posted.Claim == nil || *posted.Claim != mergeHoldClaim {
		t.Fatalf("posted charge = %+v, want the void hold's claim", posted)
	}
}

// seedExtraPendingRow stores a second pending bank hold on the posted
// charge's account and returns its ID.
func seedExtraPendingRow(t *testing.T, database store.Store, accountID string) string {
	t.Helper()
	holdTime := time.Date(2026, 10, 17, 12, 0, 0, 0, time.UTC).Unix()
	amount := types.TransactionAmountResolution{Resolver: "expression", Config: map[string]any{"expression": "42.10"}, Inputs: map[string]types.AmountInputBinding{}}
	pending := types.Transaction{
		Name: "Corner Store pending", Source: store.SourceBankSync, SourceAccountID: ptr(accountID),
		Amount: amount, TransactionTime: holdTime, Enabled: false, Pending: true,
	}
	if _, err := database.ApplySync(nil, []store.BankDirective{{
		Upsert: &store.BankUpsert{Transaction: pending, Keys: []store.BankKey{{Provider: store.ProviderSimpleFIN, AccountID: "bridge-cash", TransactionID: "merge-auth-2"}}},
	}}); err != nil {
		t.Fatalf("seed pending row: %v", err)
	}
	model, err := database.LoadModel()
	if err != nil {
		t.Fatal(err)
	}
	for _, transaction := range model.Transactions {
		if transaction.Name == pending.Name {
			return transaction.ID
		}
	}
	t.Fatalf("pending row missing in %+v", model.Transactions)
	return ""
}

func hasIssueCode(issues []types.ModelValidationIssue, code string) bool {
	for _, issue := range issues {
		if issue.Code == code && issue.Severity == types.SeverityError {
			return true
		}
	}
	return false
}

func TestMergeRejectsPendingPostedCharge(t *testing.T) {
	database := openAPIStore(t)
	handler := New(database, Config{})
	holdID, postedID := seedMergeWorld(t, database, &mergeHoldClaim, nil)
	posted, _ := loadMergeRow(t, database, postedID)
	if posted.SourceAccountID == nil {
		t.Fatalf("posted charge has no account")
	}
	pendingID := seedExtraPendingRow(t, database, *posted.SourceAccountID)

	saved, issues := callMergeHold(t, handler, holdID, pendingID)
	if saved {
		t.Fatalf("merge into a pending row saved")
	}
	if !hasIssueCode(issues, "transaction.merge.ineligible") {
		t.Fatalf("issues = %+v, want transaction.merge.ineligible", issues)
	}
	if _, ok := loadMergeRow(t, database, holdID); !ok {
		t.Fatalf("hold removed by rejected merge")
	}
	if _, ok := loadMergeRow(t, database, pendingID); !ok {
		t.Fatalf("pending row removed by rejected merge")
	}
}

func TestMergeRejectsSettledNonHold(t *testing.T) {
	database := openAPIStore(t)
	handler := New(database, Config{})
	_, postedID := seedMergeWorld(t, database, nil, nil)
	posted, _ := loadMergeRow(t, database, postedID)
	if posted.SourceAccountID == nil {
		t.Fatalf("posted charge has no account")
	}
	pendingID := seedExtraPendingRow(t, database, *posted.SourceAccountID)

	saved, issues := callMergeHold(t, handler, postedID, pendingID)
	if saved {
		t.Fatalf("merge of a settled non-hold saved")
	}
	if !hasIssueCode(issues, "transaction.merge.ineligible") {
		t.Fatalf("issues = %+v, want transaction.merge.ineligible", issues)
	}
	if _, ok := loadMergeRow(t, database, postedID); !ok {
		t.Fatalf("settled row removed by rejected merge")
	}
}

func TestMergeUnclaimedHold(t *testing.T) {
	database := openAPIStore(t)
	handler := New(database, Config{})
	holdID, postedID := seedMergeWorld(t, database, nil, nil)

	saved, _ := callMergeHold(t, handler, holdID, postedID)
	if !saved {
		t.Fatalf("merge of unclaimed hold not saved")
	}
	if _, ok := loadMergeRow(t, database, holdID); ok {
		t.Fatalf("hold survived the merge")
	}
	posted, ok := loadMergeRow(t, database, postedID)
	if !ok || posted.Claim != nil {
		t.Fatalf("posted charge = %+v, want it unclaimed", posted)
	}
}
