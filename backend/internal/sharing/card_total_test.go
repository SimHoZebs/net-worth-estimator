package sharing_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/simhozebs/net-worth-estimator/backend/internal/api/socialtest"
	"github.com/simhozebs/net-worth-estimator/backend/internal/store"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

func cardTotalAmount(value string) types.TransactionAmountResolution {
	return types.TransactionAmountResolution{
		Resolver: "expression",
		Config:   map[string]any{"expression": value},
		Inputs:   map[string]types.AmountInputBinding{},
	}
}

// cardTotalOwner seeds one owner's workspace: a cash account, an enabled
// credit card, a salary schedule, and Safe Spending settings tracking
// both, so the owner's ByCard activity has a current received period.
func cardTotalOwner(t *testing.T, scoped store.Store) {
	t.Helper()
	now := time.Now().UTC()
	monthStart := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
	for _, account := range []types.Account{
		{ID: "visa", Name: "Visa Card", Kind: types.AccountKindCreditCard, Enabled: true},
		{ID: "amex", Name: "Amex Card", Kind: types.AccountKindCreditCard, Enabled: true},
		{ID: "discover", Name: "Discover Card", Kind: types.AccountKindCreditCard, Enabled: true},
	} {
		if _, err := scoped.CreateAccount(account); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := scoped.CreateSchedule(types.Schedule{
		ID: "salary", Name: "Salary", Destinations: []string{"checking"},
		Amount:     cardTotalAmount("3000"),
		Recurrence: types.Recurrence{Unit: types.RecurrenceMonth, Interval: 1, MonthlyMode: types.RecurrenceMonthlyByDate},
		StartDate:  monthStart.AddDate(0, -8, 0).Format("2006-01-02"), Enabled: true,
	}); err != nil {
		t.Fatal(err)
	}
	if err := scoped.SetSafeSpendingSettings(types.SafeSpendingSettings{
		CardPayoffDay: 15, CashAccountIDs: []string{"checking"},
		CardAccountIDs: []string{"visa", "amex", "discover"}, IncomeScheduleIDs: []string{"salary"},
	}); err != nil {
		t.Fatal(err)
	}
}

func cardTotalTx(t *testing.T, scoped store.Store, tx types.Transaction, category string) {
	t.Helper()
	tx.ID = uuid.NewString()
	if _, err := scoped.CreateTransaction(tx); err != nil {
		t.Fatal(err)
	}
	if category != "" {
		if _, err := scoped.SetUserTransactionCategory(tx.ID, &category); err != nil {
			t.Fatal(err)
		}
	}
}

func decodeCardTotals(t *testing.T, body []byte) []store.SharedCardTotal {
	t.Helper()
	var decoded struct {
		Totals []store.SharedCardTotal `json:"totals"`
	}
	if err := json.Unmarshal(body, &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded.Totals == nil {
		t.Fatalf("totals missing in %s", body)
	}
	return decoded.Totals
}

func decodeCardTotalShare(t *testing.T, body []byte) store.CardTotalShare {
	t.Helper()
	var decoded struct {
		Share store.CardTotalShare `json:"share"`
	}
	if err := json.Unmarshal(body, &decoded); err != nil {
		t.Fatal(err)
	}
	return decoded.Share
}

// The recipient read returns the owner's Safe Spending per-card total
// and nothing else: plain spend counts, a spend-category refund counts
// negative, a structural payment transfer is excluded, pending counts,
// void and disabled-non-pending rows are excluded, and no merchant or
// transaction name ever reaches the body.
func TestSharedCardTotalsMatchOwnerByCard(t *testing.T) {
	h, db := testHandler(t, false)
	alice, storeA := socialtest.MustUser(t, db, "alice")
	bob, _ := socialtest.MustUser(t, db, "bob")
	cardTotalOwner(t, storeA)
	group := mustGroup(t, db, "alice", "bob")

	visa := "visa"
	checking := "checking"
	now := time.Now().UTC()
	monthStart := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
	at := func(days int) int64 { return monthStart.AddDate(0, 0, days).Add(2 * time.Hour).Unix() }
	groceries := types.CategoryFoodAndDrinkGroceries

	cardTotalTx(t, storeA, types.Transaction{
		Name: "Groceries Store", SourceAccountID: &visa, Amount: cardTotalAmount("100"),
		PostedTime: at(1), TransactionTime: at(1), Enabled: true,
	}, groceries)
	cardTotalTx(t, storeA, types.Transaction{
		Name: "Refund Shop", Destinations: []string{"visa"}, Amount: cardTotalAmount("25"),
		PostedTime: at(2), TransactionTime: at(2), Enabled: true,
	}, groceries)
	cardTotalTx(t, storeA, types.Transaction{
		Name: "Card Payment", SourceAccountID: &checking, Destinations: []string{"visa"}, Amount: cardTotalAmount("60"),
		PostedTime: at(3), TransactionTime: at(3), Enabled: true,
	}, "")
	// Pending is a bank-row lifecycle: manual rows cannot carry it, so
	// the pending spend arrives through the sync apply path.
	if _, err := storeA.ApplySync(nil, []store.BankDirective{
		{Upsert: &store.BankUpsert{
			Transaction: types.Transaction{
				Name: "Pending Coffee", Source: store.SourceBankSync, SourceAccountID: &visa,
				Amount: cardTotalAmount("5"), PostedTime: at(4), TransactionTime: at(4), Pending: true,
			},
			Keys:  []store.BankKey{{Provider: store.ProviderSimpleFIN, AccountID: "bridge-visa", TransactionID: "pending-coffee"}},
			Facts: &types.TransactionFacts{Description: "Pending Coffee", Amount: "-5.00", Currency: "USD", PostedTime: at(4)},
		}},
	}); err != nil {
		t.Fatal(err)
	}
	cardTotalTx(t, storeA, types.Transaction{
		Name: "Voided Purchase", SourceAccountID: &visa, Amount: cardTotalAmount("1000"),
		PostedTime: at(5), TransactionTime: at(5), Enabled: false, Void: true,
	}, groceries)
	cardTotalTx(t, storeA, types.Transaction{
		Name: "Disabled Purchase", SourceAccountID: &visa, Amount: cardTotalAmount("1000"),
		PostedTime: at(6), TransactionTime: at(6), Enabled: false,
	}, groceries)
	cardTotalTx(t, storeA, types.Transaction{
		Name: "Ancient Purchase", SourceAccountID: &visa, Amount: cardTotalAmount("999"),
		PostedTime: at(-90), TransactionTime: at(-90), Enabled: true,
	}, groceries)

	// Owner creates the share over HTTP; a repeat create is idempotent.
	create := func() store.CardTotalShare {
		w := socialtest.Do(t, h, "POST", "/v1/groups/"+group+"/card-total-shares", "alice", `{"accountId":"visa"}`)
		if w.Code != http.StatusCreated {
			t.Fatalf("create share = %d (%s), want 201", w.Code, w.Body.String())
		}
		return decodeCardTotalShare(t, w.Body.Bytes())
	}
	share := create()
	if again := create(); again.ID != share.ID {
		t.Fatalf("repeat create = %+v, want existing %s", again, share.ID)
	}
	// Non-member create and a cash account are refused.
	w := socialtest.Do(t, h, "POST", "/v1/groups/"+group+"/card-total-shares", "carol", `{"accountId":"visa"}`)
	if w.Code != http.StatusNotFound {
		t.Fatalf("non-member create = %d (%s), want 404", w.Code, w.Body.String())
	}
	if _, err := db.EnsureGroupUser(testIssuer, "carol"); err != nil {
		t.Fatal(err)
	}
	w = socialtest.Do(t, h, "POST", "/v1/groups/"+group+"/card-total-shares", "alice", `{"accountId":"checking"}`)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("cash account create = %d (%s), want 400", w.Code, w.Body.String())
	}
	// Bob has no "visa" account of his own: alice's account id is refused.
	w = socialtest.Do(t, h, "POST", "/v1/groups/"+group+"/card-total-shares", "bob", `{"accountId":"visa"}`)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("foreign account create = %d (%s), want 400", w.Code, w.Body.String())
	}

	// Shares for cards that later become disabled or deleted are omitted.
	if _, err := db.CreateCardTotalShare(alice, group, "amex"); err != nil {
		t.Fatal(err)
	}
	if _, err := storeA.UpdateAccount(types.Account{
		ID: "amex", Name: "Amex Card", Kind: types.AccountKindCreditCard, Enabled: false,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.CreateCardTotalShare(alice, group, "discover"); err != nil {
		t.Fatal(err)
	}
	if err := storeA.DeleteAccount("discover"); err != nil {
		t.Fatal(err)
	}

	w = socialtest.Do(t, h, "GET", "/v1/shared/card-totals", "bob", "")
	if w.Code != http.StatusOK {
		t.Fatalf("recipient totals = %d (%s), want 200", w.Code, w.Body.String())
	}
	body := w.Body.String()
	for _, leaked := range []string{"Groceries Store", "Refund Shop", "Pending Coffee", "Card Payment", "Voided Purchase", `"name"`} {
		if strings.Contains(body, leaked) {
			t.Fatalf("recipient body leaks %q: %s", leaked, body)
		}
	}
	totals := decodeCardTotals(t, w.Body.Bytes())
	if len(totals) != 1 {
		t.Fatalf("totals = %+v, want only the visa share", totals)
	}
	total := totals[0]
	if total.GroupID != group || total.AccountID != "visa" || total.AccountName != "Visa Card" {
		t.Fatalf("total identity = %+v", total)
	}
	if total.OwnerUserID != alice || total.SourceDisplayName != "alice" {
		t.Fatalf("total source = %+v, want alice/alice", total)
	}
	// 100 spend - 25 refund + 5 pending = 80.
	if total.Total == nil || *total.Total != 80 || total.Unavailable {
		got := any(nil)
		if total.Total != nil {
			got = *total.Total
		}
		t.Fatalf("total = %v (%+v), want known 80", got, total)
	}
	if total.PeriodStart == "" || total.PeriodStart > total.Through {
		t.Fatalf("window = %q..%q, want start on or before through", total.PeriodStart, total.Through)
	}
	if total.Through != now.Format("2006-01-02") {
		t.Fatalf("through = %q, want CashAsOf %q", total.Through, now.Format("2006-01-02"))
	}

	// A provider-backed amount the evidence cut cannot resolve makes the
	// total unavailable (null), never zero.
	cardTotalTx(t, storeA, types.Transaction{
		Name: "Provider Purchase", SourceAccountID: &visa,
		Amount: types.TransactionAmountResolution{
			Resolver: "expression",
			Config:   map[string]any{"expression": "balance"},
			Inputs: map[string]types.AmountInputBinding{
				"balance": {Source: types.AmountInputSourceProvider, Provider: "account-balance", Arguments: map[string]any{"id": "checking"}},
			},
		},
		PostedTime: at(7), TransactionTime: at(7), Enabled: true,
	}, groceries)
	w = socialtest.Do(t, h, "GET", "/v1/shared/card-totals", "bob", "")
	totals = decodeCardTotals(t, w.Body.Bytes())
	if len(totals) != 1 || totals[0].Total != nil || !totals[0].Unavailable {
		t.Fatalf("unknown-amount totals = %+v, want one unavailable null total", totals)
	}
	if strings.Contains(w.Body.String(), "Provider Purchase") {
		t.Fatalf("recipient body leaks merchant name: %s", w.Body.String())
	}

	// Carol is not a group member and sees nothing.
	w = socialtest.Do(t, h, "GET", "/v1/shared/card-totals", "carol", "")
	if w.Code != http.StatusOK {
		t.Fatalf("outsider totals = %d (%s), want 200", w.Code, w.Body.String())
	}
	if totals := decodeCardTotals(t, w.Body.Bytes()); len(totals) != 0 {
		t.Fatalf("outsider totals = %+v, want empty", totals)
	}

	// Removal from the group ends access immediately.
	if err := db.RemoveMember(group, alice, bob); err != nil {
		t.Fatal(err)
	}
	w = socialtest.Do(t, h, "GET", "/v1/shared/card-totals", "bob", "")
	if totals := decodeCardTotals(t, w.Body.Bytes()); len(totals) != 0 {
		t.Fatalf("totals after removal = %+v, want empty", totals)
	}
}

func TestCardTotalShareHTTPRevokeAndAuth(t *testing.T) {
	h, db := testHandler(t, false)
	_, storeA := socialtest.MustUser(t, db, "alice")
	_, _ = socialtest.MustUser(t, db, "bob")
	cardTotalOwner(t, storeA)
	group := mustGroup(t, db, "alice", "bob")

	for _, route := range []struct{ method, target, body string }{
		{"POST", "/v1/groups/" + group + "/card-total-shares", `{"accountId":"visa"}`},
		{"GET", "/v1/groups/" + group + "/card-total-shares", ""},
		{"DELETE", "/v1/groups/" + group + "/card-total-shares/some-share", ""},
		{"GET", "/v1/shared/card-totals", ""},
	} {
		w := socialtest.Do(t, h, route.method, route.target, "", route.body)
		if w.Code != http.StatusUnauthorized {
			t.Fatalf("%s %s = %d, want 401", route.method, route.target, w.Code)
		}
	}

	w := socialtest.Do(t, h, "POST", "/v1/groups/"+group+"/card-total-shares", "alice", `{"accountId":"visa"}`)
	if w.Code != http.StatusCreated {
		t.Fatalf("create = %d (%s), want 201", w.Code, w.Body.String())
	}
	share := decodeCardTotalShare(t, w.Body.Bytes())

	w = socialtest.Do(t, h, "GET", "/v1/groups/"+group+"/card-total-shares", "alice", "")
	if w.Code != http.StatusOK {
		t.Fatalf("owner list = %d (%s), want 200", w.Code, w.Body.String())
	}
	var listed struct {
		Shares []store.CardTotalShare `json:"shares"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &listed); err != nil {
		t.Fatal(err)
	}
	if len(listed.Shares) != 1 || listed.Shares[0].ID != share.ID {
		t.Fatalf("owner list = %+v, want the one share", listed.Shares)
	}

	// Bob sees the total only while the grant is active.
	w = socialtest.Do(t, h, "GET", "/v1/shared/card-totals", "bob", "")
	if totals := decodeCardTotals(t, w.Body.Bytes()); len(totals) != 1 {
		t.Fatalf("totals before revoke = %+v, want one", totals)
	}
	// A foreign revoke is refused; the owner's revoke lands and a repeat
	// revoke returns the same recorded outcome shape.
	w = socialtest.Do(t, h, "DELETE", "/v1/groups/"+group+"/card-total-shares/"+share.ID, "bob", "")
	if w.Code != http.StatusNotFound {
		t.Fatalf("foreign revoke = %d (%s), want 404", w.Code, w.Body.String())
	}
	w = socialtest.Do(t, h, "DELETE", "/v1/groups/"+group+"/card-total-shares/"+share.ID, "alice", "")
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), share.ID) {
		t.Fatalf("revoke = %d (%s), want 200 with the share id", w.Code, w.Body.String())
	}
	w = socialtest.Do(t, h, "DELETE", "/v1/groups/"+group+"/card-total-shares/"+share.ID, "alice", "")
	if w.Code != http.StatusOK {
		t.Fatalf("repeat revoke = %d (%s), want 200", w.Code, w.Body.String())
	}
	w = socialtest.Do(t, h, "GET", "/v1/shared/card-totals", "bob", "")
	if totals := decodeCardTotals(t, w.Body.Bytes()); len(totals) != 0 {
		t.Fatalf("totals after revoke = %+v, want empty", totals)
	}
}
