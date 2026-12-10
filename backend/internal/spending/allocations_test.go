package spending

import (
	"testing"

	"github.com/simhozebs/net-worth-estimator/backend/internal/store"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

func centsPtr(value int64) *int64 { return &value }

func receiptItem(category string, total *int64) types.ReceiptItem {
	return types.ReceiptItem{Description: category + " item", Category: category, TotalCents: total}
}

// confirmedReceiptFor builds a receipt in confirmed current state for the
// row's transaction as it stands at fixture time.
func confirmedReceiptFor(t *testing.T, row Row, details types.ReceiptDetails) types.Receipt {
	t.Helper()
	return types.Receipt{
		ID:                     "receipt-" + row.Transaction.ID,
		TransactionID:          row.Transaction.ID,
		Confirmed:              &details,
		TransactionFingerprint: store.TransactionReceiptFingerprint(row.Transaction),
	}
}

func (r Row) withReceipts(list ...types.Receipt) Row {
	r.Receipts = list
	return r
}

func TestProrateLargestRemainderRounding(t *testing.T) {
	// 100 cents over three equal items: the first item takes the leftover
	// cent on the remainder tie.
	for _, tc := range []struct {
		name  string
		pool  int64
		total []int64
		want  []int64
	}{
		{"positive tie", 100, []int64{1000, 1000, 1000}, []int64{34, 33, 33}},
		{"negative tie", -100, []int64{1000, 1000, 1000}, []int64{-34, -33, -33}},
		{"largest remainder wins", 10, []int64{1, 2, 6}, []int64{1, 2, 7}},
		{"exact", 90, []int64{1000, 2000}, []int64{30, 60}},
		{"zero pool", 0, []int64{5, 7}, []int64{0, 0}},
		{"zero subtotal", 50, []int64{0, 0}, []int64{0, 0}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := prorate(tc.pool, tc.total)
			if len(got) != len(tc.want) {
				t.Fatalf("prorate(%d, %v) = %v, want %v", tc.pool, tc.total, got, tc.want)
			}
			var sum int64
			for i := range got {
				if got[i] != tc.want[i] {
					t.Fatalf("prorate(%d, %v) = %v, want %v", tc.pool, tc.total, got, tc.want)
				}
				sum += got[i]
			}
			wantSum := tc.pool
			if tc.name == "zero subtotal" {
				wantSum = 0
			}
			if sum != wantSum {
				t.Fatalf("shares sum = %d, want %d", sum, wantSum)
			}
		})
	}
}

func TestReceiptAllocationsProrateAndRemainder(t *testing.T) {
	row := baseRow(t, "split", "2026-06-10").amt(40).
		cat(types.CategoryFoodAndDrinkGroceries, types.CategorySourceUser)
	tax := int64(100)
	details := types.ReceiptDetails{
		Currency: "USD", TaxCents: &tax,
		Items: []types.ReceiptItem{
			receiptItem(types.CategoryFoodAndDrinkGroceries, centsPtr(1000)),
			receiptItem(types.CategoryFoodAndDrinkDiningOut, centsPtr(1000)),
			receiptItem(types.CategoryFoodAndDrinkCoffee, centsPtr(1000)),
		},
	}
	row = row.withReceipts(confirmedReceiptFor(t, row, details))
	review := buildReview(t, Input{Rows: []Row{row}, Summary: calendarSummary("2026-06-15")})

	food := groupByName(t, review, types.CategoryFoodAndDrink)
	amountPtr(t, food.Total, 40)
	// Distinct transactions, not allocation buckets.
	if review.Count != 1 || food.Count != 1 {
		t.Fatalf("review=%d food=%d, want one distinct transaction", review.Count, food.Count)
	}
	// Prorated tax is 34/33/33; the $9.00 remainder returns to the
	// transaction category (Groceries), so Groceries is 10.34 + 9.00.
	groceries := categoryByName(t, food, types.CategoryFoodAndDrinkGroceries)
	amountPtr(t, groceries.Total, 19.34)
	amountPtr(t, groceries.Average, 19.34)
	if groceries.Count != 1 {
		t.Fatalf("groceries count = %d, want 1", groceries.Count)
	}
	amountPtr(t, categoryByName(t, food, types.CategoryFoodAndDrinkDiningOut).Total, 10.33)
	amountPtr(t, categoryByName(t, food, types.CategoryFoodAndDrinkCoffee).Total, 10.33)
	for _, category := range []string{
		types.CategoryFoodAndDrinkGroceries,
		types.CategoryFoodAndDrinkDiningOut,
		types.CategoryFoodAndDrinkCoffee,
	} {
		equalIDs(t, categoryByName(t, food, category).TransactionIDs, "split")
	}
	// Every allocation is partial against the $40 transaction.
	for _, category := range food.Categories {
		if len(category.Allocations) != 1 || category.Allocations[0].TransactionID != "split" ||
			category.Allocations[0].Amount != *category.Total {
			t.Fatalf("category %s allocations = %+v, want one partial entry", category.Category, category.Allocations)
		}
	}
}

func TestReceiptAllocationsFullSplitCounts(t *testing.T) {
	row := baseRow(t, "full-split", "2026-06-10").amt(60).
		cat(types.CategoryFoodAndDrinkGroceries, types.CategorySourceUser)
	details := types.ReceiptDetails{
		Currency: "USD",
		Items: []types.ReceiptItem{
			receiptItem(types.CategoryFoodAndDrinkGroceries, centsPtr(1000)),
			receiptItem(types.CategoryFoodAndDrinkDiningOut, centsPtr(2000)),
			receiptItem(types.CategoryFoodAndDrinkCoffee, centsPtr(2000)),
			receiptItem(types.CategoryFoodAndDrinkGroceries, centsPtr(200)),
		},
	}
	row = row.withReceipts(confirmedReceiptFor(t, row, details))
	other := baseRow(t, "plain-groceries", "2026-06-11").amt(10).
		cat(types.CategoryFoodAndDrinkGroceries, types.CategorySourceUser)
	review := buildReview(t, Input{Rows: []Row{row, other}, Summary: calendarSummary("2026-06-15")})

	amountPtr(t, review.Total, 70)
	if review.Count != 2 {
		t.Fatalf("review count = %d, want 2 distinct transactions", review.Count)
	}
	food := groupByName(t, review, types.CategoryFoodAndDrink)
	amountPtr(t, food.Total, 70)
	if food.Count != 2 {
		t.Fatalf("food count = %d, want 2 distinct transactions", food.Count)
	}
	// Two Groceries items on one transaction still count it once there.
	// The split transaction allocates $12 by items plus the $8 remainder
	// back to Groceries, so $20 of the $60.
	groceries := categoryByName(t, food, types.CategoryFoodAndDrinkGroceries)
	amountPtr(t, groceries.Total, 30)
	if groceries.Count != 2 {
		t.Fatalf("groceries count = %d, want 2", groceries.Count)
	}
	equalIDs(t, groceries.TransactionIDs, "plain-groceries", "full-split")
	if len(groceries.Allocations) != 1 || groceries.Allocations[0].Amount != 20 {
		t.Fatalf("groceries allocations = %+v, want the partial 20", groceries.Allocations)
	}
	amountPtr(t, categoryByName(t, food, types.CategoryFoodAndDrinkDiningOut).Total, 20)
	amountPtr(t, categoryByName(t, food, types.CategoryFoodAndDrinkCoffee).Total, 20)
}

func TestReceiptAllocationsNullTotalAndUncategorizedItems(t *testing.T) {
	row := baseRow(t, "mixed-items", "2026-06-10").amt(20).
		cat(types.CategoryGeneralMerchandiseGeneralShopping, types.CategorySourceUser)
	details := types.ReceiptDetails{
		Currency: "USD",
		Items: []types.ReceiptItem{
			receiptItem(types.CategoryFoodAndDrinkDiningOut, nil),
			receiptItem("", centsPtr(400)),
			receiptItem(types.CategoryFoodAndDrinkGroceries, centsPtr(600)),
		},
	}
	row = row.withReceipts(confirmedReceiptFor(t, row, details))
	review := buildReview(t, Input{Rows: []Row{row}, Summary: calendarSummary("2026-06-15")})

	// Groceries takes its item; the uncategorized item and the $10
	// remainder (covering the null-total item) take the transaction
	// category. The null-total item contributes no amount of its own.
	food := groupByName(t, review, types.CategoryFoodAndDrink)
	groceries := categoryByName(t, food, types.CategoryFoodAndDrinkGroceries)
	amountPtr(t, groceries.Total, 6)
	if len(groceries.Allocations) != 1 || groceries.Allocations[0].Amount != 6 {
		t.Fatalf("groceries allocations = %+v", groceries.Allocations)
	}
	shop := groupByName(t, review, types.CategoryGeneralMerchandise)
	amountPtr(t, categoryByName(t, shop, types.CategoryGeneralMerchandiseGeneralShopping).Total, 14)
	if review.Count != 1 || food.Count != 1 || shop.Count != 1 {
		t.Fatalf("counts review=%d food=%d shop=%d, want one transaction in each touched group",
			review.Count, food.Count, shop.Count)
	}
	for _, group := range review.Groups {
		for _, category := range group.Categories {
			if category.Category == types.CategoryFoodAndDrinkDiningOut {
				t.Fatalf("null-total dining item allocated: %+v", category)
			}
		}
	}
}

func TestReceiptAllocationsRemainderToUncategorizedAndNeeds(t *testing.T) {
	uncatRow := baseRow(t, "uncat-split", "2026-06-10").amt(10)
	details := types.ReceiptDetails{
		Currency: "USD",
		Items:    []types.ReceiptItem{receiptItem(types.CategoryFoodAndDrinkGroceries, centsPtr(600))},
	}
	uncatRow = uncatRow.withReceipts(confirmedReceiptFor(t, uncatRow, details))

	needsRow := baseRow(t, "needs-split", "2026-06-11").amt(10).
		cat(types.CategoryFoodAndDrink, types.CategorySourceInferred)
	needsRow = needsRow.withReceipts(confirmedReceiptFor(t, needsRow, details))

	review := buildReview(t, Input{Rows: []Row{uncatRow, needsRow}, Summary: calendarSummary("2026-06-15")})
	amountPtr(t, review.Total, 20)
	if review.Count != 2 {
		t.Fatalf("review count = %d, want 2", review.Count)
	}
	amountPtr(t, review.Uncategorized.Total, 4)
	if review.Uncategorized.Count != 1 {
		t.Fatalf("uncategorized count = %d, want 1", review.Uncategorized.Count)
	}
	if len(review.Uncategorized.Allocations) != 1 || review.Uncategorized.Allocations[0].Amount != 4 {
		t.Fatalf("uncategorized allocations = %+v, want partial 4", review.Uncategorized.Allocations)
	}
	food := groupByName(t, review, types.CategoryFoodAndDrink)
	amountPtr(t, food.Total, 16)
	if food.Count != 2 {
		t.Fatalf("food count = %d, want 2 distinct transactions", food.Count)
	}
	amountPtr(t, categoryByName(t, food, types.CategoryFoodAndDrinkGroceries).Total, 12)
	amountPtr(t, food.NeedsCategoryTotal, 4)
	if food.NeedsCategoryCount != 1 {
		t.Fatalf("needs count = %d, want 1", food.NeedsCategoryCount)
	}
	if len(food.NeedsCategoryAllocations) != 1 || food.NeedsCategoryAllocations[0].Amount != 4 {
		t.Fatalf("needs allocations = %+v, want partial 4", food.NeedsCategoryAllocations)
	}
}

func TestReceiptAllocationsExceedingTotalStaySingle(t *testing.T) {
	row := baseRow(t, "exceeds", "2026-06-10").amt(15).
		cat(types.CategoryFoodAndDrinkGroceries, types.CategorySourceUser)
	tax := int64(100)
	details := types.ReceiptDetails{
		Currency: "USD", TaxCents: &tax,
		Items: []types.ReceiptItem{
			receiptItem(types.CategoryFoodAndDrinkGroceries, centsPtr(1000)),
			receiptItem(types.CategoryFoodAndDrinkDiningOut, centsPtr(1000)),
		},
	}
	row = row.withReceipts(confirmedReceiptFor(t, row, details))
	review := buildReview(t, Input{Rows: []Row{row}, Summary: calendarSummary("2026-06-15")})
	food := groupByName(t, review, types.CategoryFoodAndDrink)
	amountPtr(t, food.Total, 15)
	if len(food.Categories) != 1 || food.Categories[0].Category != types.CategoryFoodAndDrinkGroceries {
		t.Fatalf("categories = %+v, want the single transaction category", food.Categories)
	}
	if len(food.Categories[0].Allocations) != 0 {
		t.Fatalf("allocations = %+v, want none for a single allocation", food.Categories[0].Allocations)
	}
}

func TestReceiptAllocationsDraftStaleAndMultipleConfirmedIgnored(t *testing.T) {
	mkRow := func(id string) Row {
		return baseRow(t, id, "2026-06-10").amt(10).
			cat(types.CategoryFoodAndDrinkGroceries, types.CategorySourceUser)
	}
	details := types.ReceiptDetails{
		Currency: "USD",
		Items:    []types.ReceiptItem{receiptItem(types.CategoryFoodAndDrinkDiningOut, centsPtr(1000))},
	}
	rows := []Row{}
	add := func(row Row, receipts ...types.Receipt) {
		rows = append(rows, row.withReceipts(receipts...))
	}

	draftOnly := mkRow("draft-only")
	draftOnlyReceipt := confirmedReceiptFor(t, draftOnly, details)
	draftOnlyReceipt.Confirmed = nil
	draftOnlyReceipt.Draft = &details
	add(draftOnly, draftOnlyReceipt)

	newerDraft := mkRow("newer-draft")
	receipt := confirmedReceiptFor(t, newerDraft, details)
	draft := details
	draft.Merchant = "Newer unsaved draft"
	receipt.Draft = &draft
	add(newerDraft, receipt)

	sameDraft := mkRow("same-draft")
	receipt = confirmedReceiptFor(t, sameDraft, details)
	same := details
	receipt.Draft = &same
	add(sameDraft, receipt)

	stale := mkRow("stale")
	receipt = confirmedReceiptFor(t, stale, details)
	receipt.TransactionFingerprint = "stale-fingerprint"
	add(stale, receipt)

	multiple := mkRow("multiple-confirmed")
	second := confirmedReceiptFor(t, multiple, details)
	second.ID = "receipt-second"
	add(multiple, confirmedReceiptFor(t, multiple, details), second)

	review := buildReview(t, Input{Rows: rows, Summary: calendarSummary("2026-06-15")})
	food := groupByName(t, review, types.CategoryFoodAndDrink)
	amountPtr(t, food.Total, 50)
	// Only the receipt whose draft matches its confirmed slot allocates:
	// its single Dining item takes its whole $10. The draft-only, newer
	// draft, stale, and doubly confirmed transactions stay at Groceries.
	amountPtr(t, categoryByName(t, food, types.CategoryFoodAndDrinkGroceries).Total, 40)
	if got := categoryByName(t, food, types.CategoryFoodAndDrinkGroceries).Count; got != 4 {
		t.Fatalf("groceries count = %d, want 4", got)
	}
	amountPtr(t, categoryByName(t, food, types.CategoryFoodAndDrinkDiningOut).Total, 10)
	equalIDs(t, categoryByName(t, food, types.CategoryFoodAndDrinkDiningOut).TransactionIDs, "same-draft")
}

func TestExactlyOneConfirmedReceiptAllocatesAmongUnconfirmed(t *testing.T) {
	row := baseRow(t, "one-confirmed", "2026-06-10").amt(10).
		cat(types.CategoryFoodAndDrinkGroceries, types.CategorySourceUser)
	details := types.ReceiptDetails{
		Currency: "USD",
		Items:    []types.ReceiptItem{receiptItem(types.CategoryFoodAndDrinkDiningOut, centsPtr(600))},
	}
	confirmed := confirmedReceiptFor(t, row, details)
	unconfirmed := confirmedReceiptFor(t, row, details)
	unconfirmed.ID = "receipt-draft-only"
	unconfirmed.Confirmed = nil
	unconfirmed.Draft = &details
	row = row.withReceipts(confirmed, unconfirmed)
	review := buildReview(t, Input{Rows: []Row{row}, Summary: calendarSummary("2026-06-15")})
	food := groupByName(t, review, types.CategoryFoodAndDrink)
	amountPtr(t, categoryByName(t, food, types.CategoryFoodAndDrinkDiningOut).Total, 6)
	amountPtr(t, categoryByName(t, food, types.CategoryFoodAndDrinkGroceries).Total, 4)
}

func TestReceiptAllocationsUnknownAmountStaysSingleAndUnknown(t *testing.T) {
	row := baseRow(t, "unknown-amount", "2026-06-10").amt(0).unknownAmt().
		cat(types.CategoryFoodAndDrinkGroceries, types.CategorySourceUser)
	details := types.ReceiptDetails{
		Currency: "USD",
		Items:    []types.ReceiptItem{receiptItem(types.CategoryFoodAndDrinkDiningOut, centsPtr(600))},
	}
	row = row.withReceipts(confirmedReceiptFor(t, row, details))
	review := buildReview(t, Input{Rows: []Row{row}, Summary: calendarSummary("2026-06-15")})
	if review.Total != nil {
		t.Fatalf("total = %v, want null", *review.Total)
	}
	food := groupByName(t, review, types.CategoryFoodAndDrink)
	if len(food.Categories) != 1 || food.Categories[0].Category != types.CategoryFoodAndDrinkGroceries ||
		food.Categories[0].Total != nil || len(food.Categories[0].Allocations) != 0 {
		t.Fatalf("food = %+v, want one unknown Groceries allocation", food)
	}
}

func TestReceiptAllocationsRefundSignFollowsSelection(t *testing.T) {
	row := baseRow(t, "refund-split", "2026-06-10").fromNil().to(cardID).amt(60).
		cat(types.CategoryFoodAndDrinkGroceries, types.CategorySourceUser)
	details := types.ReceiptDetails{
		Currency: "USD",
		Items: []types.ReceiptItem{
			receiptItem(types.CategoryFoodAndDrinkGroceries, centsPtr(1000)),
			receiptItem(types.CategoryFoodAndDrinkDiningOut, centsPtr(5000)),
		},
	}
	row = row.withReceipts(confirmedReceiptFor(t, row, details))
	review := buildReview(t, Input{Rows: []Row{row}, Summary: calendarSummary("2026-06-15")})
	amountPtr(t, review.Total, -60)
	food := groupByName(t, review, types.CategoryFoodAndDrink)
	amountPtr(t, categoryByName(t, food, types.CategoryFoodAndDrinkGroceries).Total, -10)
	amountPtr(t, categoryByName(t, food, types.CategoryFoodAndDrinkDiningOut).Total, -50)
	dining := categoryByName(t, food, types.CategoryFoodAndDrinkDiningOut)
	if len(dining.Allocations) != 1 || dining.Allocations[0].Amount != -50 {
		t.Fatalf("dining allocations = %+v, want signed partial -50", dining.Allocations)
	}
}

func TestReceiptAllocationTypicalUsesAllocatedPeriodTotals(t *testing.T) {
	single := func(id, day string, amount float64) Row {
		return baseRow(t, id, day).amt(amount).
			cat(types.CategoryFoodAndDrinkDiningOut, types.CategorySourceUser)
	}
	// May: a $60 Groceries transaction whose confirmed receipt allocates
	// $30 to Dining Out and the $30 remainder back to Groceries.
	may := baseRow(t, "may-split", "2026-05-10").amt(60).
		cat(types.CategoryFoodAndDrinkGroceries, types.CategorySourceUser)
	details := types.ReceiptDetails{
		Currency: "USD",
		Items:    []types.ReceiptItem{receiptItem(types.CategoryFoodAndDrinkDiningOut, centsPtr(3000))},
	}
	may = may.withReceipts(confirmedReceiptFor(t, may, details))
	rows := []Row{
		single("dec", "2025-12-10", 10),
		single("jan", "2026-01-10", 20),
		single("feb", "2026-02-10", 30),
		single("mar", "2026-03-10", 40),
		single("apr", "2026-04-10", 50),
		may,
		single("jun", "2026-06-10", 5),
	}
	review := buildReview(t, Input{Rows: rows, Summary: calendarSummary("2026-06-15")})
	food := groupByName(t, review, types.CategoryFoodAndDrink)
	dining := categoryByName(t, food, types.CategoryFoodAndDrinkDiningOut)
	amountPtr(t, dining.Total, 5)
	// Preceding Dining totals [10, 20, 30, 40, 50, 30] sort to
	// [10, 20, 30, 30, 40, 50]; the median is 30. Ignoring the May
	// allocation would read 25.
	amountPtr(t, dining.Typical, 30)
}

func TestReceiptAllocationsDiscountProrates(t *testing.T) {
	row := baseRow(t, "discounted", "2026-06-10").amt(18).
		cat(types.CategoryFoodAndDrinkGroceries, types.CategorySourceUser)
	discount := int64(200)
	details := types.ReceiptDetails{
		Currency: "USD", DiscountCents: &discount,
		Items: []types.ReceiptItem{
			receiptItem(types.CategoryFoodAndDrinkGroceries, centsPtr(1000)),
			receiptItem(types.CategoryFoodAndDrinkDiningOut, centsPtr(1000)),
		},
	}
	row = row.withReceipts(confirmedReceiptFor(t, row, details))
	review := buildReview(t, Input{Rows: []Row{row}, Summary: calendarSummary("2026-06-15")})
	food := groupByName(t, review, types.CategoryFoodAndDrink)
	// Each known item gives up $1 of discount: 9 + 9, remainder zero.
	amountPtr(t, categoryByName(t, food, types.CategoryFoodAndDrinkGroceries).Total, 9)
	amountPtr(t, categoryByName(t, food, types.CategoryFoodAndDrinkDiningOut).Total, 9)
}

func TestReceiptAllocationsDiscountDrivingItemNegativeFallsBackWhole(t *testing.T) {
	row := baseRow(t, "over-discounted", "2026-06-10").amt(20).
		cat(types.CategoryFoodAndDrinkGroceries, types.CategorySourceUser)
	discount := int64(2500)
	details := types.ReceiptDetails{
		Currency: "USD", DiscountCents: &discount,
		Items: []types.ReceiptItem{
			receiptItem(types.CategoryFoodAndDrinkGroceries, centsPtr(1000)),
			receiptItem(types.CategoryFoodAndDrinkDiningOut, centsPtr(1000)),
		},
	}
	row = row.withReceipts(confirmedReceiptFor(t, row, details))
	review := buildReview(t, Input{Rows: []Row{row}, Summary: calendarSummary("2026-06-15")})
	food := groupByName(t, review, types.CategoryFoodAndDrink)
	// Each item would give up $12.50 of discount and go negative, so the
	// whole transaction stays one allocation at its own category.
	amountPtr(t, food.Total, 20)
	if len(food.Categories) != 1 || food.Categories[0].Category != types.CategoryFoodAndDrinkGroceries {
		t.Fatalf("categories = %+v, want the single transaction category", food.Categories)
	}
	if len(food.Categories[0].Allocations) != 0 {
		t.Fatalf("allocations = %+v, want none for a single allocation", food.Categories[0].Allocations)
	}
}

func TestReceiptAllocationsZeroTotalCategorizedItem(t *testing.T) {
	row := baseRow(t, "zero-item", "2026-06-10").amt(10).
		cat(types.CategoryGeneralMerchandiseGeneralShopping, types.CategorySourceUser)
	details := types.ReceiptDetails{
		Currency: "USD",
		Items: []types.ReceiptItem{
			receiptItem(types.CategoryFoodAndDrinkGroceries, centsPtr(0)),
			receiptItem(types.CategoryFoodAndDrinkDiningOut, centsPtr(1000)),
		},
	}
	row = row.withReceipts(confirmedReceiptFor(t, row, details))
	review := buildReview(t, Input{Rows: []Row{row}, Summary: calendarSummary("2026-06-15")})
	amountPtr(t, review.Total, 10)
	// The $0 Groceries item allocates zero and drops out: no zero bucket,
	// and the remainder is zero so the transaction category never counts.
	food := groupByName(t, review, types.CategoryFoodAndDrink)
	if len(food.Categories) != 1 || food.Categories[0].Category != types.CategoryFoodAndDrinkDiningOut {
		t.Fatalf("food categories = %+v, want only Dining out", food.Categories)
	}
	amountPtr(t, food.Categories[0].Total, 10)
	if len(review.Groups) != 1 {
		t.Fatalf("groups = %+v, want only the food group", review.Groups)
	}
}

func TestReceiptAllocationsNonSpendingItemCategoriesFallBack(t *testing.T) {
	row := baseRow(t, "non-spending-items", "2026-06-10").amt(20).
		cat(types.CategoryFoodAndDrinkGroceries, types.CategorySourceUser)
	details := types.ReceiptDetails{
		Currency: "USD",
		Items: []types.ReceiptItem{
			receiptItem(types.CategoryFoodAndDrinkGroceries, centsPtr(500)),
			receiptItem(types.CategoryIncome, centsPtr(500)),
			receiptItem(types.CategoryTransferInFromPeople, centsPtr(400)),
			receiptItem(types.CategoryTransferOutAccountTransfer, centsPtr(300)),
			receiptItem(types.CategoryTransferOutPaymentsToPeople, centsPtr(300)),
		},
	}
	row = row.withReceipts(confirmedReceiptFor(t, row, details))
	review := buildReview(t, Input{Rows: []Row{row}, Summary: calendarSummary("2026-06-15")})
	amountPtr(t, review.Total, 20)
	if len(review.Groups) != 2 {
		t.Fatalf("groups = %+v, want Food and Transfer out only", review.Groups)
	}
	// The INCOME and TRANSFER_* (except payments to people) items fall
	// back to Groceries with the Groceries item: 5 + 5 + 4 + 3 = 17.
	food := groupByName(t, review, types.CategoryFoodAndDrink)
	groceries := categoryByName(t, food, types.CategoryFoodAndDrinkGroceries)
	amountPtr(t, groceries.Total, 17)
	if len(groceries.Allocations) != 1 || groceries.Allocations[0].Amount != 17 {
		t.Fatalf("groceries allocations = %+v, want partial 17", groceries.Allocations)
	}
	people := groupByName(t, review, types.CategoryTransferOut)
	amountPtr(t, categoryByName(t, people, types.CategoryTransferOutPaymentsToPeople).Total, 3)
}

func TestReceiptAllocationsPendingRowAllocates(t *testing.T) {
	row := baseRow(t, "pending-split", "2026-06-10").pending().amt(10).
		cat(types.CategoryFoodAndDrinkGroceries, types.CategorySourceUser)
	details := types.ReceiptDetails{
		Currency: "USD",
		Items:    []types.ReceiptItem{receiptItem(types.CategoryFoodAndDrinkDiningOut, centsPtr(600))},
	}
	row = row.withReceipts(confirmedReceiptFor(t, row, details))
	review := buildReview(t, Input{Rows: []Row{row}, Summary: calendarSummary("2026-06-15")})
	food := groupByName(t, review, types.CategoryFoodAndDrink)
	amountPtr(t, categoryByName(t, food, types.CategoryFoodAndDrinkDiningOut).Total, 6)
	amountPtr(t, categoryByName(t, food, types.CategoryFoodAndDrinkGroceries).Total, 4)
	if len(review.Activity.Spending) != 1 || !review.Activity.Spending[0].Pending {
		t.Fatalf("activity = %+v, want the pending row counted", review.Activity.Spending)
	}
}
