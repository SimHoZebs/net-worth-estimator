package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/simhozebs/net-worth-estimator/backend/internal/authorization"
	"github.com/simhozebs/net-worth-estimator/backend/internal/receipts"
	receiptmock "github.com/simhozebs/net-worth-estimator/backend/internal/receipts/adapters/mock"
	"github.com/simhozebs/net-worth-estimator/backend/internal/store"
	"github.com/simhozebs/net-worth-estimator/backend/internal/store/adapters/sqlite"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

func TestSpendingReviewHTTPAndUserIsolation(t *testing.T) {
	db, err := sqlite.SetupDatabase(filepath.Join(t.TempDir(), "spending-review-shared.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	now := time.Now().UTC()
	monthStart := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
	incomeStart := monthStart.AddDate(0, -8, 0).Format("2006-01-02")
	amount := func(value string) types.TransactionAmountResolution {
		return types.TransactionAmountResolution{Resolver: "expression", Config: map[string]any{"expression": value}, Inputs: map[string]types.AmountInputBinding{}}
	}
	type transferLegs struct{ paymentID, legID string }
	seed := func(subject string, groceryAmount string) transferLegs {
		st, err := db.EnsureUser(authorization.ActorKey("https://identity.example", subject), "https://identity.example", subject)
		if err != nil {
			t.Fatal(err)
		}
		for _, account := range []types.Account{
			{ID: "checking", Name: "Checking", Kind: types.AccountKindCash, Enabled: true},
			{ID: "card", Name: "Card", Kind: types.AccountKindCreditCard, Enabled: true},
		} {
			if _, err := st.CreateAccount(account); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := st.CreateSchedule(types.Schedule{
			ID: "salary", Name: "Salary", Destinations: []string{"checking"},
			Amount: amount("3000"), Recurrence: types.Recurrence{Unit: types.RecurrenceMonth, Interval: 1, MonthlyMode: types.RecurrenceMonthlyByDate},
			StartDate: incomeStart, Enabled: true,
		}); err != nil {
			t.Fatal(err)
		}
		if _, err := st.CreateSchedule(types.Schedule{
			ID: "coffee-sched", Name: "Coffee", SourceAccountID: ptr("card"),
			Amount: amount("6"), Recurrence: types.Recurrence{Unit: types.RecurrenceMonth, Interval: 1, MonthlyMode: types.RecurrenceMonthlyByDate},
			StartDate: monthStart.Format("2006-01-02"), Enabled: true,
		}); err != nil {
			t.Fatal(err)
		}
		if err := st.SetSafeSpendingSettings(types.SafeSpendingSettings{
			CardPayoffDay: 15, CashAccountIDs: []string{"checking"}, CardAccountIDs: []string{"card"},
			IncomeScheduleIDs: []string{"salary"}, BillScheduleIDs: []string{},
		}); err != nil {
			t.Fatal(err)
		}
		card := "card"
		checking := "checking"
		category := func(key string) *string { return &key }
		create := func(tx types.Transaction, cat *string) string {
			tx.ID = uuid.NewString()
			if _, err := st.CreateTransaction(tx); err != nil {
				t.Fatal(err)
			}
			if cat != nil {
				if _, err := st.SetUserTransactionCategory(tx.ID, cat); err != nil {
					t.Fatal(err)
				}
			}
			return tx.ID
		}
		at := monthStart.Add(2 * time.Hour)
		create(types.Transaction{
			Name: "Whole Foods Market", SourceAccountID: &card, Amount: amount(groceryAmount),
			PostedTime: at.Unix(), TransactionTime: at.Unix(), Enabled: true,
		}, category(types.CategoryFoodAndDrinkGroceries))
		create(types.Transaction{
			Name: "Blue Bottle Coffee", SourceAccountID: &card, Amount: amount("6"),
			PostedTime: at.Unix(), TransactionTime: at.Unix(), Enabled: true,
			Claim: &types.TransactionClaim{ScheduleID: "coffee-sched", OccurrenceDate: monthStart.Format("2006-01-02")},
		}, category(types.CategoryFoodAndDrinkCoffee))
		create(types.Transaction{
			Name: "Mystery Shop", SourceAccountID: &checking, Amount: amount("4"),
			PostedTime: at.Unix(), TransactionTime: at.Unix(), Enabled: true,
		}, nil)
		prior := monthStart.AddDate(0, -1, 0).Add(2 * time.Hour)
		create(types.Transaction{
			Name: "Whole Foods Market", SourceAccountID: &card, Amount: amount("20"),
			PostedTime: prior.Unix(), TransactionTime: prior.Unix(), Enabled: true,
		}, category(types.CategoryFoodAndDrinkGroceries))

		// A real confirmed transfer pair: bank legs with saved evidence, a
		// completed transfer analysis, and ConfirmTransferPair. The review
		// must list the cash leg under cash payments and neither leg as
		// spending.
		legAt := at.Unix()
		if _, err := st.ApplySync(nil, []store.BankDirective{
			{Upsert: &store.BankUpsert{
				Transaction: types.Transaction{
					Name: "Card Payment", Source: store.SourceBankSync, SourceAccountID: &checking,
					Amount: amount("80"), PostedTime: legAt, TransactionTime: legAt, Enabled: true,
				},
				Keys:  []store.BankKey{{Provider: store.ProviderSimpleFIN, AccountID: "bridge-checking", TransactionID: "payment-out"}},
				Facts: &types.TransactionFacts{Description: "Card Payment", Amount: "-80.00", Currency: "USD", PostedTime: legAt},
			}},
			{Upsert: &store.BankUpsert{
				Transaction: types.Transaction{
					Name: "Payment Received", Source: store.SourceBankSync, Destinations: []string{"card"},
					Amount: amount("80"), PostedTime: legAt, TransactionTime: legAt, Enabled: true,
				},
				Keys:  []store.BankKey{{Provider: store.ProviderSimpleFIN, AccountID: "bridge-card", TransactionID: "payment-in"}},
				Facts: &types.TransactionFacts{Description: "Payment Received", Amount: "80.00", Currency: "USD", PostedTime: legAt},
			}},
		}); err != nil {
			t.Fatal(err)
		}
		model, err := st.LoadModel()
		if err != nil {
			t.Fatal(err)
		}
		var legs transferLegs
		for _, tx := range model.Transactions {
			switch tx.Name {
			case "Card Payment":
				legs.paymentID = tx.ID
			case "Payment Received":
				legs.legID = tx.ID
			}
		}
		if legs.paymentID == "" || legs.legID == "" {
			t.Fatalf("%s: transfer legs missing from %+v", subject, model.Transactions)
		}
		run, _, claimed, err := st.ClaimAnalysis("transfer", "transfer-v2")
		if err != nil || !claimed {
			t.Fatalf("%s: claim analysis claimed=%v err=%v", subject, claimed, err)
		}
		pair := func(id, peer, role string) types.AnalysisDetection {
			return types.AnalysisDetection{
				TransactionID: id, Kind: "transfer", Provider: "simplefin", Product: "internal-transfer",
				Role: role, Strength: "strong",
				Evidence: []types.AnalysisEvidence{{Code: "transfer.exact-leg-match", Reason: "test pair", TransactionIDs: []string{id, peer}}},
			}
		}
		if err := st.CompleteAnalysis(run, []types.AnalysisDetection{
			pair(legs.paymentID, legs.legID, "outflow"),
			pair(legs.legID, legs.paymentID, "inflow"),
		}, ""); err != nil {
			t.Fatal(err)
		}
		findings, err := st.ListAnalysisFindings(types.AnalysisFindingFilter{TransactionIDs: []string{legs.paymentID}})
		if err != nil || len(findings) != 1 {
			t.Fatalf("%s: findings=%+v err=%v", subject, findings, err)
		}
		if _, err := st.ConfirmTransferPair(findings[0].ID, legs.legID, subject); err != nil {
			t.Fatalf("%s: confirm transfer pair: %v", subject, err)
		}
		return legs
	}
	legsBySubject := map[string]transferLegs{
		"alice": seed("alice", "40"),
		"bob":   seed("bob", "42"),
	}

	for i, subject := range []string{"alice", "bob"} {
		st, err := db.EnsureUser(authorization.ActorKey("https://identity.example", subject), "https://identity.example", subject)
		if err != nil {
			t.Fatal(err)
		}
		handler := New(st, Config{ReadOnly: true})
		response := doRowRequest(t, handler, http.MethodGet, "/v1/spending-review", "")
		if response.Code != http.StatusOK {
			t.Fatalf("%s: status=%d body=%s", subject, response.Code, response.Body.String())
		}
		if response.Header().Get("Cache-Control") != "private, no-store" {
			t.Fatalf("%s: cache policy %v", subject, response.Header())
		}
		var got types.SpendingReview
		if err := json.Unmarshal(response.Body.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		wantTotal := float64(50 + i*2) // groceries + coffee 6 + uncategorized 4
		wantFood := float64(46 + i*2)
		if got.PeriodKind != "paycheck" || got.PeriodStart != monthStart.Format("2006-01-02") ||
			got.Total == nil || *got.Total != wantTotal || got.Count != 3 ||
			got.Uncategorized.Total == nil || *got.Uncategorized.Total != 4 ||
			len(got.Groups) != 1 || got.Groups[0].Group != types.CategoryFoodAndDrink ||
			got.Groups[0].Total == nil || *got.Groups[0].Total != wantFood ||
			len(got.Merchants) == 0 || got.Merchants[0].MerchantKey != "whole" ||
			len(got.Recurring) != 1 || got.Recurring[0].ScheduleID != "coffee-sched" ||
			got.Activity.Total == nil || *got.Activity.Total != wantTotal {
			t.Fatalf("%s: review %+v", subject, got)
		}

		// The confirmed pair lists its cash leg under cash payments and
		// neither leg as spending, and links stay per-user.
		ownLegs := legsBySubject[subject]
		otherSubject := "bob"
		if subject == "bob" {
			otherSubject = "alice"
		}
		otherLegs := legsBySubject[otherSubject]
		links, err := st.ListTransferLinks()
		if err != nil || len(links) != 1 ||
			links[0].LegA == otherLegs.paymentID || links[0].LegB == otherLegs.legID ||
			links[0].LegA == otherLegs.legID || links[0].LegB == otherLegs.paymentID ||
			links[0].LegA != ownLegs.paymentID && links[0].LegB != ownLegs.paymentID {
			t.Fatalf("%s: transfer links=%+v err=%v, want only own pair %+v", subject, links, err, ownLegs)
		}
		if len(got.Activity.CashPayments) != 1 || got.Activity.CashPayments[0].TransactionID != ownLegs.paymentID ||
			got.Activity.CashPaymentsTotal == nil || *got.Activity.CashPaymentsTotal != 80 ||
			got.Activity.Count != 4 {
			t.Fatalf("%s: activity=%+v, want one cash payment for %+v", subject, got.Activity, ownLegs)
		}
		for _, row := range got.Activity.Spending {
			if row.TransactionID == ownLegs.paymentID || row.TransactionID == ownLegs.legID ||
				row.TransactionID == otherLegs.paymentID || row.TransactionID == otherLegs.legID {
				t.Fatalf("%s: transfer leg %s counted as spending in %+v", subject, row.TransactionID, got.Activity.Spending)
			}
		}
		for _, row := range got.Activity.CashPayments {
			if row.TransactionID == otherLegs.paymentID || row.TransactionID == otherLegs.legID {
				t.Fatalf("%s: other user's transfer leg %s in cash payments", subject, row.TransactionID)
			}
		}

		invalid := doRowRequest(t, handler, http.MethodGet, "/v1/spending-review?anchor=2026-13-01", "")
		if invalid.Code != http.StatusUnprocessableEntity {
			t.Fatalf("%s: invalid anchor status=%d, want 422 (%s)", subject, invalid.Code, invalid.Body.String())
		}
	}
}

// TestSpendingReviewCalculatedAmounts covers the deliberate amount
// resolution difference from the old frontend filter: amounts resolve
// through the Safe Spending evidence cut, so a calculated amount over
// literal inputs is known, while a provider-backed amount the cut cannot
// resolve stays unknown and nulls its dependent totals.
func TestSpendingReviewCalculatedAmounts(t *testing.T) {
	scoped := openAPIStore(t)
	now := time.Now().UTC()
	monthStart := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
	for _, account := range []types.Account{
		{ID: "checking", Name: "Checking", Kind: types.AccountKindCash, Enabled: true},
		{ID: "card", Name: "Card", Kind: types.AccountKindCreditCard, Enabled: true},
	} {
		if _, err := scoped.CreateAccount(account); err != nil {
			t.Fatal(err)
		}
	}
	if err := scoped.SetSafeSpendingSettings(types.SafeSpendingSettings{
		CardPayoffDay: 15, CashAccountIDs: []string{"checking"}, CardAccountIDs: []string{"card"},
		IncomeScheduleIDs: []string{}, BillScheduleIDs: []string{},
	}); err != nil {
		t.Fatal(err)
	}
	card := "card"
	checking := "checking"
	at := monthStart.Add(2 * time.Hour).Unix()
	calculated := types.TransactionAmountResolution{
		Resolver: "expression",
		Config:   map[string]any{"expression": "price * qty"},
		Inputs: map[string]types.AmountInputBinding{
			"price": {Source: types.AmountInputSourceLiteral, Value: 7.5},
			"qty":   {Source: types.AmountInputSourceLiteral, Value: 2.0},
		},
	}
	providerBacked := types.TransactionAmountResolution{
		Resolver: "expression",
		Config:   map[string]any{"expression": "balance"},
		Inputs: map[string]types.AmountInputBinding{
			"balance": {Source: types.AmountInputSourceProvider, Provider: "account-balance", Arguments: map[string]any{"id": "checking"}},
		},
	}
	literal := func(value string) types.TransactionAmountResolution {
		return types.TransactionAmountResolution{Resolver: "expression", Config: map[string]any{"expression": value}, Inputs: map[string]types.AmountInputBinding{}}
	}
	create := func(tx types.Transaction, category string) string {
		tx.ID = uuid.NewString()
		if _, err := scoped.CreateTransaction(tx); err != nil {
			t.Fatal(err)
		}
		if category != "" {
			if _, err := scoped.SetUserTransactionCategory(tx.ID, &category); err != nil {
				t.Fatal(err)
			}
		}
		return tx.ID
	}
	calculatedID := create(types.Transaction{
		Name: "Calculated Groceries", SourceAccountID: &card, Amount: calculated,
		PostedTime: at, TransactionTime: at, Enabled: true,
	}, types.CategoryFoodAndDrinkGroceries)
	providerID := create(types.Transaction{
		Name: "Provider Coffee", SourceAccountID: &card, Amount: providerBacked,
		PostedTime: at, TransactionTime: at, Enabled: true,
	}, types.CategoryFoodAndDrinkCoffee)
	create(types.Transaction{
		Name: "Mystery Shop", SourceAccountID: &checking, Amount: literal("4"),
		PostedTime: at, TransactionTime: at, Enabled: true,
	}, "")

	handler := New(scoped, Config{ReadOnly: true})
	response := doRowRequest(t, handler, http.MethodGet, "/v1/spending-review", "")
	if response.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
	}
	var got types.SpendingReview
	if err := json.Unmarshal(response.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Total != nil {
		t.Fatalf("total = %v, want null while the provider amount is unknown", *got.Total)
	}
	var food *types.SpendingGroup
	for i := range got.Groups {
		if got.Groups[i].Group == types.CategoryFoodAndDrink {
			food = &got.Groups[i]
		}
	}
	if food == nil {
		t.Fatalf("groups = %+v, want the food group", got.Groups)
	}
	if food.Total != nil {
		t.Fatalf("food total = %v, want null", *food.Total)
	}
	categories := map[string]types.SpendingCategory{}
	for _, category := range food.Categories {
		categories[category.Category] = category
	}
	groceries, ok := categories[types.CategoryFoodAndDrinkGroceries]
	if !ok || groceries.Total == nil || *groceries.Total != 15 {
		t.Fatalf("calculated groceries = %+v, want a known total of 15", groceries)
	}
	coffee, ok := categories[types.CategoryFoodAndDrinkCoffee]
	if !ok || coffee.Total != nil {
		t.Fatalf("provider coffee = %+v, want an unknown total", coffee)
	}
	if got.Uncategorized.Total == nil || *got.Uncategorized.Total != 4 {
		t.Fatalf("uncategorized = %+v, want a known total of 4", got.Uncategorized)
	}
	rows := map[string]types.SpendingActivityRow{}
	for _, row := range got.Activity.Spending {
		rows[row.TransactionID] = row
	}
	if row := rows[calculatedID]; !row.AmountKnown || row.SpendingAmountUnknown || row.SpendingAmount != 15 {
		t.Fatalf("calculated row = %+v, want known 15", row)
	}
	if row := rows[providerID]; row.AmountKnown || !row.SpendingAmountUnknown {
		t.Fatalf("provider row = %+v, want unknown", row)
	}
}

// TestSpendingReviewReceiptAllocations confirms a receipt with two
// categorized items on one transaction through the receipts service and
// reads the split back through the review endpoint: totals and counts
// follow the allocations, the transaction drills into both categories,
// and each partial allocation is exposed beside its transaction ID.
func TestSpendingReviewReceiptAllocations(t *testing.T) {
	scoped := openAPIStore(t)
	now := time.Now().UTC()
	monthStart := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
	for _, account := range []types.Account{
		{ID: "checking", Name: "Checking", Kind: types.AccountKindCash, Enabled: true},
		{ID: "card", Name: "Card", Kind: types.AccountKindCreditCard, Enabled: true},
	} {
		if _, err := scoped.CreateAccount(account); err != nil {
			t.Fatal(err)
		}
	}
	if err := scoped.SetSafeSpendingSettings(types.SafeSpendingSettings{
		CardPayoffDay: 15, CashAccountIDs: []string{"checking"}, CardAccountIDs: []string{"card"},
		IncomeScheduleIDs: []string{}, BillScheduleIDs: []string{},
	}); err != nil {
		t.Fatal(err)
	}
	card := "card"
	at := monthStart.Add(2 * time.Hour).Unix()
	txID := uuid.NewString()
	groceries := types.CategoryFoodAndDrinkGroceries
	if _, err := scoped.CreateTransaction(types.Transaction{
		ID: txID, Name: "Market Bistro", SourceAccountID: &card,
		Amount:     types.TransactionAmountResolution{Resolver: "expression", Config: map[string]any{"expression": "60"}, Inputs: map[string]types.AmountInputBinding{}},
		PostedTime: at, TransactionTime: at, Enabled: true,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := scoped.SetUserTransactionCategory(txID, &groceries); err != nil {
		t.Fatal(err)
	}

	svc := receipts.NewService(scoped, nil, "test")
	image, err := receipts.NormalizeImage(bytes.NewReader(receiptmock.SampleImage))
	if err != nil {
		t.Fatal(err)
	}
	attached, err := svc.Attach(context.Background(), txID, "receipt.png", image)
	if err != nil {
		t.Fatal(err)
	}
	cents := func(value int64) *int64 { return &value }
	details := types.ReceiptDetails{
		Merchant: "Market Bistro", Date: monthStart.Format("2006-01-02"), Currency: "USD", TotalCents: cents(6000),
		Items: []types.ReceiptItem{
			{Description: "Market run", Category: types.CategoryFoodAndDrinkGroceries, TotalCents: cents(900)},
			{Description: "Bistro dinner", Category: types.CategoryFoodAndDrinkDiningOut, TotalCents: cents(5100)},
		},
	}
	if _, err := svc.Review(attached.ID, attached.Revision, details, true); err != nil {
		t.Fatal(err)
	}

	handler := New(scoped, Config{ReadOnly: true})
	response := doRowRequest(t, handler, http.MethodGet, "/v1/spending-review", "")
	if response.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
	}
	var got types.SpendingReview
	if err := json.Unmarshal(response.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Total == nil || *got.Total != 60 || got.Count != 1 {
		t.Fatalf("review total/count = %v/%d, want 60/1 distinct", got.Total, got.Count)
	}
	if len(got.Groups) != 1 || got.Groups[0].Group != types.CategoryFoodAndDrink ||
		got.Groups[0].Total == nil || *got.Groups[0].Total != 60 || got.Groups[0].Count != 1 {
		t.Fatalf("groups = %+v, want one food group of 60 counting one transaction", got.Groups)
	}
	categories := map[string]types.SpendingCategory{}
	for _, category := range got.Groups[0].Categories {
		categories[category.Category] = category
	}
	gotGroceries, ok := categories[types.CategoryFoodAndDrinkGroceries]
	if !ok || gotGroceries.Total == nil || *gotGroceries.Total != 9 || gotGroceries.Count != 1 ||
		len(gotGroceries.TransactionIDs) != 1 || gotGroceries.TransactionIDs[0] != txID ||
		len(gotGroceries.Allocations) != 1 || gotGroceries.Allocations[0].TransactionID != txID ||
		gotGroceries.Allocations[0].Amount != 9 {
		t.Fatalf("groceries = %+v, want partial 9 of 60", gotGroceries)
	}
	gotDining, ok := categories[types.CategoryFoodAndDrinkDiningOut]
	if !ok || gotDining.Total == nil || *gotDining.Total != 51 || gotDining.Count != 1 ||
		len(gotDining.TransactionIDs) != 1 || gotDining.TransactionIDs[0] != txID ||
		len(gotDining.Allocations) != 1 || gotDining.Allocations[0].TransactionID != txID ||
		gotDining.Allocations[0].Amount != 51 {
		t.Fatalf("dining = %+v, want partial 51 of 60", gotDining)
	}
	// Details keeps the full transaction row; allocations describe the
	// category split, not the activity listing.
	if got.Activity.Total == nil || *got.Activity.Total != 60 || got.Activity.Count != 1 ||
		len(got.Activity.Spending) != 1 || got.Activity.Spending[0].SpendingAmount != 60 {
		t.Fatalf("activity = %+v, want the full $60 row", got.Activity)
	}
}
