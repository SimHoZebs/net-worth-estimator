package spending

import (
	"math/big"
	"sort"
	"strings"

	"github.com/simhozebs/net-worth-estimator/backend/internal/receipts"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

// allocPart is one unsigned-magnitude allocation of a transaction to a
// category key (merged per category, in first-appearance order). The
// signed spending effect is applied by the selection: refunds negate.
type allocPart struct {
	category string
	cents    int64
}

func singleAllocation(category string, cents int64) []allocPart {
	return []allocPart{{category: category, cents: cents}}
}

// itemCategoryAllocates reports whether an item category may receive an
// allocation. It must be assignable and must name spending the selection
// counts: INCOME and TRANSFER_* items never move money out of spending, so
// they fall back to the transaction category like an uncategorized item.
// TRANSFER_OUT_PAYMENTS_TO_PEOPLE is the one transfer key that counts as
// spending, so it allocates to itself.
func itemCategoryAllocates(category string) bool {
	if !types.AssignableCategory(category) {
		return false
	}
	if category == types.CategoryTransferOutPaymentsToPeople {
		return true
	}
	switch types.CategoryGroup(category) {
	case types.CategoryIncome, types.CategoryTransferIn, types.CategoryTransferOut:
		return false
	}
	return true
}

// computeAllocations categorises a transaction's amount. Only a receipt in
// confirmed current state allocates, its tax, tip and discount prorate
// across every item with a known total, and the remainder takes the
// transaction's own category. Every other case stays one allocation at the
// transaction category. See docs/spending-review.md.
func computeAllocations(row Row, txCents int64, centsOK bool, txCategory string) []allocPart {
	if !centsOK {
		return singleAllocation(txCategory, txCents)
	}
	var eligible []*types.ReceiptDetails
	for i := range row.Receipts {
		if details, ok := receipts.CurrentConfirmed(row.Receipts[i], row.Transaction); ok {
			eligible = append(eligible, details)
		}
	}
	if len(eligible) != 1 {
		return singleAllocation(txCategory, txCents)
	}
	details := eligible[0]

	pool := int64(0)
	for _, value := range []*int64{details.TaxCents, details.TipCents} {
		if value != nil {
			pool += *value
		}
	}
	if details.DiscountCents != nil {
		pool -= *details.DiscountCents
	}

	type knownItem struct {
		index int
		total int64
	}
	known := []knownItem{}
	for i, item := range details.Items {
		if item.TotalCents == nil {
			continue
		}
		if *item.TotalCents < 0 {
			return singleAllocation(txCategory, txCents)
		}
		known = append(known, knownItem{index: i, total: *item.TotalCents})
	}
	totals := make([]int64, len(known))
	for i, item := range known {
		totals[i] = item.total
	}
	shares := prorate(pool, totals)
	allocatedByIndex := map[int]int64{}
	var allocatedSum int64
	for pos, item := range known {
		amount := item.total + shares[pos]
		if amount < 0 {
			return singleAllocation(txCategory, txCents)
		}
		allocatedByIndex[item.index] = amount
		allocatedSum += amount
	}
	if allocatedSum > txCents {
		return singleAllocation(txCategory, txCents)
	}

	merged := []allocPart{}
	add := func(category string, cents int64) {
		for i := range merged {
			if merged[i].category == category {
				merged[i].cents += cents
				return
			}
		}
		merged = append(merged, allocPart{category: category, cents: cents})
	}
	for i, item := range details.Items {
		amount, isKnown := allocatedByIndex[i]
		if !isKnown {
			// A null-total item carries no known amount; the remainder
			// below absorbs whatever it covers at the transaction category.
			continue
		}
		category := strings.TrimSpace(item.Category)
		if !itemCategoryAllocates(category) {
			category = txCategory
		}
		add(category, amount)
	}
	if remainder := txCents - allocatedSum; remainder > 0 {
		add(txCategory, remainder)
	}
	if len(merged) == 0 {
		return singleAllocation(txCategory, txCents)
	}
	var nonZero []allocPart
	for _, part := range merged {
		if part.cents != 0 {
			nonZero = append(nonZero, part)
		}
	}
	if len(nonZero) == 0 {
		return singleAllocation(txCategory, txCents)
	}
	return nonZero
}

// prorate splits pool cents across totals by largest remainder, in integer
// cents. Ties go to the earlier item. A negative pool (a discount larger
// than tax plus tip) prorates by magnitude and negates. A zero total pool
// leaves every share zero, so the caller's remainder absorbs the pool.
func prorate(pool int64, totals []int64) []int64 {
	shares := make([]int64, len(totals))
	if pool == 0 || len(totals) == 0 {
		return shares
	}
	var subtotal int64
	for _, total := range totals {
		subtotal += total
	}
	if subtotal <= 0 {
		return shares
	}
	magnitude := pool
	sign := int64(1)
	if magnitude < 0 {
		magnitude = -magnitude
		sign = -1
	}
	denominator := big.NewInt(subtotal)
	poolBig := big.NewInt(magnitude)
	remainders := make([]*big.Int, len(totals))
	var distributed int64
	for i, total := range totals {
		numerator := new(big.Int).Mul(poolBig, big.NewInt(total))
		base := new(big.Int)
		remainder := new(big.Int)
		base.QuoRem(numerator, denominator, remainder)
		shares[i] = base.Int64()
		remainders[i] = remainder
		distributed += shares[i]
	}
	order := make([]int, len(totals))
	for i := range order {
		order[i] = i
	}
	sort.SliceStable(order, func(a, b int) bool {
		return remainders[order[a]].Cmp(remainders[order[b]]) > 0
	})
	// The leftover is below the item count: each floor dropped less than
	// one cent. One cent each goes to the largest remainders, ties to the
	// earlier item through the stable order above.
	for i := int64(0); i < magnitude-distributed && i < int64(len(order)); i++ {
		shares[order[i]]++
	}
	for i := range shares {
		shares[i] *= sign
	}
	return shares
}
