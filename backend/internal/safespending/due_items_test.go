package safespending

import (
	"sort"
	"testing"

	moneypkg "github.com/simhozebs/net-worth-estimator/backend/internal/money"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

func dueCents(t *testing.T, value float64) int64 {
	t.Helper()
	cents, ok := moneypkg.Cents(value)
	if !ok {
		t.Fatalf("amount %v is not integer cents", value)
	}
	return cents
}

// kindDueItems filters due items by kind.
func kindDueItems(items []types.SafeSpendingDueItem, kind string) []types.SafeSpendingDueItem {
	var out []types.SafeSpendingDueItem
	for _, item := range items {
		if item.Kind == kind {
			out = append(out, item)
		}
	}
	return out
}

func assertDueSum(t *testing.T, summary types.SafeSpendingSummary) {
	t.Helper()
	if summary.Cash.DueBeforeNextPaycheck == nil {
		t.Fatalf("dueBeforeNextPaycheck unknown, items %+v", summary.Cash.DueItems)
	}
	var sum int64
	for _, item := range summary.Cash.DueItems {
		if item.Amount == nil {
			t.Fatalf("known total with null item %+v", item)
		}
		sum += dueCents(t, *item.Amount)
	}
	if want := dueCents(t, *summary.Cash.DueBeforeNextPaycheck); sum != want {
		t.Fatalf("dueItems sum %d cents, dueBeforeNextPaycheck %d cents; items %+v", sum, want, summary.Cash.DueItems)
	}
}

// A direct bill, a card statement payoff and a placed purchase each appear as
// one due item, and the items sum to dueBeforeNextPaycheck in cents.
func TestDueItemsBillStatementPurchaseSumToTotal(t *testing.T) {
	sc := newScenario(t).at(situationCut).cash("main", 1000).
		card("card-a", 14, 0).
		observedAt("card-a", "2026-10-14T23:59:59Z").
		paycheck("salary", 4000, 30, "main").
		billOnce("rent", "2026-11-21", 91.08, "main").
		cardCharge("card-a", "2026-11-05", 120).
		settings(func(s *types.SafeSpendingSettings) { s.CardPayoffDay = 15 })
	sc.model.PlannedPurchases = []types.PlannedPurchase{{ID: "p1", Name: "Laptop", FundingAccountID: ptr("main"), Cost: 50, EarliestDate: "2026-11-26", Enabled: true, Priority: 0}}
	s := sc.build()

	if s.Cash.DueItems == nil {
		t.Fatal("dueItems must never be null")
	}
	assertDueSum(t, s)

	bills := kindDueItems(s.Cash.DueItems, "bill")
	if len(bills) != 1 || bills[0].Name != "rent" || bills[0].BillID == "" || bills[0].Date != "2026-11-21" {
		t.Fatalf("bill item %+v", bills)
	}
	if bills[0].Amount == nil || dueCents(t, *bills[0].Amount) != dueCents(t, 91.08) {
		t.Fatalf("bill amount %+v", bills[0])
	}

	statements := kindDueItems(s.Cash.DueItems, "statement")
	if len(statements) != 1 || statements[0].CardAccountID != "card-a" {
		t.Fatalf("statement item %+v", statements)
	}
	if statements[0].Date != "2026-11-15" {
		t.Fatalf("statement payoff date %+v", statements[0])
	}
	if statements[0].Amount == nil || dueCents(t, *statements[0].Amount) != dueCents(t, 120) {
		t.Fatalf("statement amount %+v", statements[0])
	}

	purchases := kindDueItems(s.Cash.DueItems, "purchase")
	if len(purchases) != 1 || purchases[0].PurchaseID != "p1" || purchases[0].Date != "2026-11-26" {
		t.Fatalf("purchase item %+v", purchases)
	}
	if purchases[0].Amount == nil || dueCents(t, *purchases[0].Amount) != dueCents(t, 50) {
		t.Fatalf("purchase amount %+v", purchases[0])
	}
}

// The Oct 14 statement's payoff (Oct 15) predates the anchor paycheck, so
// it is not priced as its own slice. Its unpaid remainder rides in the
// latest closed statement instead: billed $500 at the Nov 14 close, settled
// $300 by the Nov 16 payment, outstanding $200 with payoff Nov 15 — before
// the Nov 30 next paycheck, so the $200 remainder is the due item.
func TestDueItemsStatementRemainderCountsViaLatestClose(t *testing.T) {
	s := newScenario(t).at(situationCut).cash("main", 1000).
		card("card-a", 14, 500).
		observedAt("card-a", "2026-10-14T23:59:59Z").
		paycheck("salary", 4000, 30, "main").
		postedPayment("main", "card-a", "2026-11-16", 300).
		settings(func(s *types.SafeSpendingSettings) { s.CardPayoffDay = 15 }).
		build()

	statements := kindDueItems(s.Cash.DueItems, "statement")
	if len(statements) != 1 || statements[0].CardAccountID != "card-a" {
		t.Fatalf("statement item %+v", statements)
	}
	if statements[0].Date != "2026-11-15" {
		t.Fatalf("statement payoff date %+v", statements[0])
	}
	if statements[0].Amount == nil || dueCents(t, *statements[0].Amount) != dueCents(t, 200) {
		t.Fatalf("statement amount %+v", statements[0])
	}
	assertDueSum(t, s)
}

// The Nov 14 close is billed $500 but the Nov 16 payment settles it in
// full: outstanding $0 contributes nothing and is not listed.
func TestDueItemsSettledStatementExcluded(t *testing.T) {
	s := newScenario(t).at(situationCut).cash("main", 1000).
		card("card-a", 14, 500).
		observedAt("card-a", "2026-10-14T23:59:59Z").
		paycheck("salary", 4000, 30, "main").
		postedPayment("main", "card-a", "2026-11-16", 500).
		settings(func(s *types.SafeSpendingSettings) { s.CardPayoffDay = 15 }).
		build()

	for _, item := range s.Cash.DueItems {
		if item.Kind == "statement" && item.CardAccountID == "card-a" {
			t.Fatalf("settled statement counted %+v", item)
		}
	}
	assertDueSum(t, s)
	if dueCents(t, *s.Cash.DueBeforeNextPaycheck) != 0 {
		t.Fatalf("due %+v items %+v", s.Cash.DueBeforeNextPaycheck, s.Cash.DueItems)
	}
}

// An unknown bill amount leaves dueBeforeNextPaycheck unknown while the bill
// item is still listed, its amount null; known contributions keep amounts.
func TestDueItemsUnknownBillAmountListsItemWithNullAmount(t *testing.T) {
	s := newScenario(t).at(situationCut).cash("main", 1000).
		paycheck("salary", 4000, 30, "main").
		billOnce("rent", "2026-11-21", 91.08, "main").
		billUnknownAmount("mystery", "2026-11-22", "main").
		build()

	if s.Cash.DueBeforeNextPaycheck != nil {
		t.Fatalf("dueBeforeNextPaycheck known %v, want null", *s.Cash.DueBeforeNextPaycheck)
	}
	if len(s.Cash.DueItems) == 0 {
		t.Fatal("no due items listed")
	}
	var foundUnknown, foundKnown bool
	for _, item := range s.Cash.DueItems {
		if item.Kind != "bill" {
			continue
		}
		if item.Name == "mystery" {
			foundUnknown = true
			if item.Amount != nil {
				t.Fatalf("unknown bill has amount %+v", item)
			}
			if item.Date != "2026-11-22" || item.BillID == "" {
				t.Fatalf("unknown bill item %+v", item)
			}
		}
		if item.Name == "rent" {
			foundKnown = true
			if item.Amount == nil {
				t.Fatalf("known bill lost amount %+v", item)
			}
		}
	}
	if !foundUnknown || !foundKnown {
		t.Fatalf("unknown=%v known=%v items %+v", foundUnknown, foundKnown, s.Cash.DueItems)
	}
}

// Due items across all three kinds are listed in date order.
func TestDueItemsInDateOrder(t *testing.T) {
	sc := newScenario(t).at(situationCut).cash("main", 100000).
		card("card-a", 14, 30).
		paycheck("salary", 4000, 30, "main").
		billOnce("late-bill", "2026-11-27", 10, "main").
		billOnce("early-bill", "2026-11-21", 20, "main").
		cardCharge("card-a", "2026-11-05", 30).
		settings(func(s *types.SafeSpendingSettings) { s.CardPayoffDay = 15 })
	sc.model.PlannedPurchases = []types.PlannedPurchase{{ID: "p1", Name: "p1", FundingAccountID: ptr("main"), Cost: 5, EarliestDate: "2026-11-26", Enabled: true, Priority: 0}}
	s := sc.build()

	if len(s.Cash.DueItems) < 4 {
		t.Fatalf("not enough items %+v", s.Cash.DueItems)
	}
	dates := make([]string, 0, len(s.Cash.DueItems))
	for _, item := range s.Cash.DueItems {
		dates = append(dates, item.Date)
	}
	if !sort.StringsAreSorted(dates) {
		t.Fatalf("due items out of date order %+v", s.Cash.DueItems)
	}
	// All three kinds participate.
	seen := map[string]bool{}
	for _, item := range s.Cash.DueItems {
		seen[item.Kind] = true
	}
	for _, kind := range []string{"bill", "statement", "purchase"} {
		if !seen[kind] {
			t.Fatalf("kind %s missing %+v", kind, s.Cash.DueItems)
		}
	}
}

// With no paycheck ahead and no contributions, dueItems is an empty array,
// never null.
func TestDueItemsEmptyArrayNeverNull(t *testing.T) {
	s := newScenario(t).at(situationCut).cash("main", 1000).build()
	if s.Cash.DueItems == nil || len(s.Cash.DueItems) != 0 {
		t.Fatalf("dueItems %+v", s.Cash.DueItems)
	}
}

// Here a $50 charge inside the cycle is paid before the Nov 14 close, so the
// billed balance and the outstanding remainder are both zero.
func TestDueItemsZeroOutstandingStatementInWindowExcluded(t *testing.T) {
	s := newScenario(t).at(situationCut).cash("main", 1000).
		card("card-a", 14, 0).
		observedAt("card-a", "2026-10-14T23:59:59Z").
		paycheck("salary", 4000, 30, "main").
		cardCharge("card-a", "2026-11-05", 50).
		postedPayment("main", "card-a", "2026-11-10", 50).
		settings(func(s *types.SafeSpendingSettings) { s.CardPayoffDay = 15 }).
		build()

	for _, item := range s.Cash.DueItems {
		if item.Kind == "statement" && item.CardAccountID == "card-a" {
			t.Fatalf("zero-outstanding statement counted %+v", item)
		}
	}
	assertDueSum(t, s)
	if dueCents(t, *s.Cash.DueBeforeNextPaycheck) != 0 {
		t.Fatalf("due %+v items %+v", s.Cash.DueBeforeNextPaycheck, s.Cash.DueItems)
	}
}

// A direct bill whose known amount is exactly zero in cents contributes
// nothing and is not listed; the total stays known and sums to it in cents.
func TestDueItemsKnownZeroBillContributionOmitted(t *testing.T) {
	s := newScenario(t).at(situationCut).cash("main", 1000).
		paycheck("salary", 4000, 30, "main").
		billOnce("zero-bill", "2026-11-21", 0, "main").
		build()

	for _, item := range s.Cash.DueItems {
		if item.Kind == "bill" && item.BillID == "schedule:zero-bill:2026-11-21" {
			t.Fatalf("zero-amount bill counted %+v", item)
		}
	}
	assertDueSum(t, s)
	if dueCents(t, *s.Cash.DueBeforeNextPaycheck) != 0 {
		t.Fatalf("due %+v items %+v", s.Cash.DueBeforeNextPaycheck, s.Cash.DueItems)
	}
}

// A placed purchase whose known amount is exactly zero in cents contributes
// nothing and is not listed; the total stays known and sums to it in cents.
func TestDueItemsKnownZeroPurchaseContributionOmitted(t *testing.T) {
	sc := newScenario(t).at(situationCut).cash("main", 1000).
		paycheck("salary", 4000, 30, "main")
	sc.model.PlannedPurchases = []types.PlannedPurchase{{ID: "p1", Name: "Free", FundingAccountID: ptr("main"), Cost: 0, EarliestDate: "2026-11-26", Enabled: true, Priority: 0}}
	s := sc.build()

	for _, item := range s.Cash.DueItems {
		if item.Kind == "purchase" && item.PurchaseID == "p1" {
			t.Fatalf("zero-amount purchase counted %+v", item)
		}
	}
	assertDueSum(t, s)
	if dueCents(t, *s.Cash.DueBeforeNextPaycheck) != 0 {
		t.Fatalf("due %+v items %+v", s.Cash.DueBeforeNextPaycheck, s.Cash.DueItems)
	}
}

// A statement whose owed amount is unknown (no balance observation prices
// its Oct 19 close) is listed with null amount; dueBeforeNextPaycheck is
// unknown. The ghost card carries no checkpoint at all, so its billed
// balance stays unknown instead of inventing a zero.
func TestDueItemsUnknownOwedStatementListedWithNullAmount(t *testing.T) {
	sc := newScenario(t).at(situationCut).cash("main", 1000).
		paycheck("salary", 4000, 30, "main")
	sc.model.Accounts = append(sc.model.Accounts, types.Account{ID: "ghost", Name: "Ghost", Kind: types.AccountKindCreditCard, Enabled: true, StatementClosingDay: intDay(19)})
	sc.cardIDs = append(sc.cardIDs, "ghost")
	s := sc.build()

	if s.Cash.DueBeforeNextPaycheck != nil {
		t.Fatalf("dueBeforeNextPaycheck known %v, want null", *s.Cash.DueBeforeNextPaycheck)
	}
	statements := kindDueItems(s.Cash.DueItems, "statement")
	if len(statements) != 1 {
		t.Fatalf("dueItems %+v", s.Cash.DueItems)
	}
	item := statements[0]
	if item.CardAccountID != "ghost" {
		t.Fatalf("statement item %+v", item)
	}
	if item.Date != "2026-10-30" || item.Amount != nil {
		t.Fatalf("statement date/amount %+v", item)
	}
}
