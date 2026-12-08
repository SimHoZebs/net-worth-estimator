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
	if len(statements) != 1 || statements[0].CardAccountID != "card-a" || statements[0].Close != "2026-11-14" {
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

// A historical statement whose payoff predates the ledger still counts while
// an outstanding remainder is owed before the next paycheck; its remainder
// (not the billed amount) is the contribution.
func TestDueItemsHistoricalStatementWithOutstandingRemainderIncluded(t *testing.T) {
	next := "2026-11-30"
	summary := types.SafeSpendingSummary{PeriodStart: "2026-10-30", NextPaycheck: &next, Bills: []types.SafeSpendingBill{}}
	st := &cutState{s: &summary}
	statements := []statementSlice{{
		cardID:      "card-a",
		close:       "2026-10-14",
		kind:        "closed",
		payoff:      "2026-10-15",
		amount:      money(500),
		outstanding: money(200),
	}}
	computeCashCheck(st, statements, nil, nil)

	var historical *types.SafeSpendingDueItem
	for i := range summary.Cash.DueItems {
		if summary.Cash.DueItems[i].Kind == "statement" && summary.Cash.DueItems[i].CardAccountID == "card-a" {
			historical = &summary.Cash.DueItems[i]
		}
	}
	if historical == nil {
		t.Fatalf("historical statement missing %+v", summary.Cash.DueItems)
	}
	if historical.Close != "2026-10-14" || historical.Date != "2026-10-15" {
		t.Fatalf("historical dates %+v", historical)
	}
	if historical.Amount == nil || dueCents(t, *historical.Amount) != dueCents(t, 200) {
		t.Fatalf("historical amount %+v", historical)
	}
	assertDueSum(t, summary)
}

// A historical statement whose outstanding remainder is settled contributes
// nothing and is excluded.
func TestDueItemsSettledHistoricalStatementExcluded(t *testing.T) {
	next := "2026-11-30"
	summary := types.SafeSpendingSummary{PeriodStart: "2026-10-30", NextPaycheck: &next, Bills: []types.SafeSpendingBill{}}
	st := &cutState{s: &summary}
	statements := []statementSlice{{
		cardID:      "card-a",
		close:       "2026-10-14",
		kind:        "closed",
		payoff:      "2026-10-15",
		amount:      money(500),
		outstanding: money(0),
	}}
	computeCashCheck(st, statements, nil, nil)

	for _, item := range summary.Cash.DueItems {
		if item.Kind == "statement" && item.CardAccountID == "card-a" {
			t.Fatalf("settled historical statement counted %+v", item)
		}
	}
	assertDueSum(t, summary)
	if dueCents(t, *summary.Cash.DueBeforeNextPaycheck) != 0 {
		t.Fatalf("due %+v items %+v", summary.Cash.DueBeforeNextPaycheck, summary.Cash.DueItems)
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

// A statement inside the window whose known outstanding amount is exactly
// zero in cents contributes nothing and is not listed; the total stays known.
func TestDueItemsZeroOutstandingStatementInWindowExcluded(t *testing.T) {
	next := "2026-12-30"
	summary := types.SafeSpendingSummary{PeriodStart: "2026-10-30", NextPaycheck: &next, Bills: []types.SafeSpendingBill{}}
	st := &cutState{s: &summary}
	statements := []statementSlice{{
		cardID:      "student",
		close:       "2026-11-30",
		kind:        "closed",
		payoff:      "2026-11-30",
		amount:      money(500),
		outstanding: money(0),
	}}
	computeCashCheck(st, statements, nil, nil)

	for _, item := range summary.Cash.DueItems {
		if item.Kind == "statement" && item.CardAccountID == "student" {
			t.Fatalf("zero-outstanding statement counted %+v", item)
		}
	}
	assertDueSum(t, summary)
	if dueCents(t, *summary.Cash.DueBeforeNextPaycheck) != 0 {
		t.Fatalf("due %+v items %+v", summary.Cash.DueBeforeNextPaycheck, summary.Cash.DueItems)
	}
}

// A direct bill whose known amount is exactly zero in cents contributes
// nothing and is not listed; the total stays known and sums to it in cents.
func TestDueItemsKnownZeroBillContributionOmitted(t *testing.T) {
	next := "2026-12-30"
	summary := types.SafeSpendingSummary{PeriodStart: "2026-10-30", NextPaycheck: &next, Bills: []types.SafeSpendingBill{{
		ID: "zero-bill", Name: "Zero bill", Date: "2026-11-21", Amount: money(0), Status: "unpaid",
	}}}
	st := &cutState{s: &summary}
	computeCashCheck(st, nil, nil, nil)

	for _, item := range summary.Cash.DueItems {
		if item.Kind == "bill" && item.BillID == "zero-bill" {
			t.Fatalf("zero-amount bill counted %+v", item)
		}
	}
	assertDueSum(t, summary)
	if dueCents(t, *summary.Cash.DueBeforeNextPaycheck) != 0 {
		t.Fatalf("due %+v items %+v", summary.Cash.DueBeforeNextPaycheck, summary.Cash.DueItems)
	}
}

// A placed purchase whose known amount is exactly zero in cents contributes
// nothing and is not listed; the total stays known and sums to it in cents.
func TestDueItemsKnownZeroPurchaseContributionOmitted(t *testing.T) {
	next := "2026-12-30"
	summary := types.SafeSpendingSummary{PeriodStart: "2026-10-30", NextPaycheck: &next, Bills: []types.SafeSpendingBill{}}
	st := &cutState{s: &summary}
	extra := []timelineEvent{{date: "2026-11-26", amount: 0, purchaseID: "p1"}}
	computeCashCheck(st, nil, nil, extra)

	for _, item := range summary.Cash.DueItems {
		if item.Kind == "purchase" && item.PurchaseID == "p1" {
			t.Fatalf("zero-amount purchase counted %+v", item)
		}
	}
	assertDueSum(t, summary)
	if dueCents(t, *summary.Cash.DueBeforeNextPaycheck) != 0 {
		t.Fatalf("due %+v items %+v", summary.Cash.DueBeforeNextPaycheck, summary.Cash.DueItems)
	}
}

// A statement whose owed amount is unknown (no outstanding remainder and no
// billed amount) is listed with null amount; dueBeforeNextPaycheck is unknown.
func TestDueItemsUnknownOwedStatementListedWithNullAmount(t *testing.T) {
	next := "2026-12-30"
	summary := types.SafeSpendingSummary{PeriodStart: "2026-10-30", NextPaycheck: &next, Bills: []types.SafeSpendingBill{}}
	st := &cutState{s: &summary}
	statements := []statementSlice{{
		cardID: "student",
		close:  "2026-11-30",
		kind:   "closed",
		payoff: "2026-11-30",
		// amount and outstanding are both unknown.
	}}
	computeCashCheck(st, statements, nil, nil)

	if summary.Cash.DueBeforeNextPaycheck != nil {
		t.Fatalf("dueBeforeNextPaycheck known %v, want null", *summary.Cash.DueBeforeNextPaycheck)
	}
	if len(summary.Cash.DueItems) != 1 {
		t.Fatalf("dueItems %+v", summary.Cash.DueItems)
	}
	item := summary.Cash.DueItems[0]
	if item.Kind != "statement" || item.CardAccountID != "student" || item.Close != "2026-11-30" {
		t.Fatalf("statement item %+v", item)
	}
	if item.Date != "2026-11-30" || item.Amount != nil {
		t.Fatalf("statement date/amount %+v", item)
	}
}
