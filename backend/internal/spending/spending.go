// Package spending owns the recorded-spending selection rule once.
//
// The selection follows the former frontend Safe Spending Details filter
// (safeSpendingActivity.ts): effective cash and tracked card account sets
// from the Safe Spending summary, per-card open-statement starts falling
// back to periodStart, disabled non-pending rows excluded, schedule
// occurrences absent (only recorded transactions are input), pending
// included, void excluded, structural transfers detected through declared
// account pairs and confirmed transfer links, refunds kept as credits, and
// an unknown amount leaving dependent totals unknown. Two deliberate
// differences from the old frontend filter are documented in
// docs/spending-review.md: amounts resolve through the Safe Spending
// evidence cut, so calculated amounts the summary can price are known
// where the frontend showed Unavailable, and grouped display accounts are
// not remapped onto display account IDs.
//
// Amounts arrive resolved (Row.Amount with Row.AmountKnown) so this
// package owns selection and aggregation, not amount resolution. The API
// handler resolves recorded amounts through the Safe Spending evidence cut.
package spending

import (
	"math"
	"sort"
	"strings"
	"time"

	"github.com/simhozebs/net-worth-estimator/backend/internal/domain"
	"github.com/simhozebs/net-worth-estimator/backend/internal/evidence"
	"github.com/simhozebs/net-worth-estimator/backend/internal/money"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

// Row is one recorded transaction with its resolved amount and current
// category assignment. Amount is the unsigned magnitude; direction comes
// from the transaction route. Receipts are the transaction's stored
// receipts; only a receipt in confirmed current state allocates (see
// allocations.go).
type Row struct {
	Transaction    types.Transaction
	Amount         float64
	AmountKnown    bool
	Category       string
	CategorySource string
	Receipts       []types.Receipt
}

// Input carries every fact the selection reads. Summary supplies the
// effective account sets, the received-period window, and the paycheck
// ledger whose open statements start each card's window.
type Input struct {
	Rows          []Row
	Accounts      []types.Account
	Schedules     []types.Schedule
	Summary       types.SafeSpendingSummary
	TransferLinks []types.TransferLink
	// Anchor is the period anchor date (YYYY-MM-DD). Empty defaults to
	// the summary cashAsOf day, the current period.
	Anchor string
}

type normRow struct {
	row         Row
	instant     int64
	day         string
	sortDate    string
	cents       int64
	centsOK     bool
	magnitude   float64
	category    string
	allocations []allocPart
}

type selRow struct {
	norm          normRow
	direction     string
	refund        bool
	transfer      bool
	cashSelection bool
	spendingCents int64
	amountKnown   bool
}

func normalizeRows(rows []Row) []normRow {
	out := make([]normRow, 0, len(rows))
	for _, row := range rows {
		instant := row.Transaction.TransactionTime
		if instant <= 0 {
			instant = row.Transaction.PostedTime
		}
		day := ""
		sortDate := ""
		if instant > 0 {
			at := time.Unix(instant, 0).UTC()
			day = domain.FormatIsoDate(at)
			sortDate = at.Format(time.RFC3339)
		}
		magnitude := row.Amount
		if math.IsNaN(magnitude) || magnitude < 0 {
			magnitude = 0
		}
		cents, ok := money.Cents(magnitude)
		centsOK := row.AmountKnown && ok && !math.IsInf(row.Amount, 0)
		category := strings.TrimSpace(row.Category)
		out = append(out, normRow{
			row:         row,
			instant:     instant,
			day:         day,
			sortDate:    sortDate,
			cents:       cents,
			centsOK:     centsOK,
			magnitude:   magnitude,
			category:    category,
			allocations: computeAllocations(row, cents, centsOK, category),
		})
	}
	return out
}

func isSpendCategory(category string) bool {
	if category == "" || !types.ValidCategory(category) {
		return false
	}
	switch types.CategoryGroup(category) {
	case types.CategoryIncome, types.CategoryTransferIn, types.CategoryTransferOut:
		return false
	}
	return true
}

func dedupe(ids []string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, id := range ids {
		if !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	return out
}

// openStatementStarts returns the earliest open statement start per card
// across the summary paycheck ledger.
func openStatementStarts(paychecks []types.SafeSpendingPaycheck) map[string]string {
	starts := map[string]string{}
	for _, paycheck := range paychecks {
		for _, statement := range paycheck.Statements {
			if statement.Kind != "open" || statement.Start == "" {
				continue
			}
			if known, ok := starts[statement.CardAccountID]; !ok || statement.Start < known {
				starts[statement.CardAccountID] = statement.Start
			}
		}
	}
	return starts
}

type window struct {
	cashStart  string
	cardStarts map[string]string
	fallback   string
	end        string
}

// selectWindow runs the Details selection for one window. Card selections
// run before cash selections and the first selection of a row wins, as in
// the frontend loop over accountTransactions per selected account.
// schedule rows never reach here: only recorded transactions are input.
func selectWindow(rows []normRow, cardIDs, cashIDs []string, w window, linkByID map[string]types.TransferLink) (spending, cashPayments []selRow) {
	type selection struct {
		accountID string
		cash      bool
		start     string
	}
	selections := []selection{}
	for _, id := range dedupe(cardIDs) {
		start := w.fallback
		if w.cardStarts != nil {
			if s, ok := w.cardStarts[id]; ok {
				start = s
			}
		}
		selections = append(selections, selection{id, false, start})
	}
	for _, id := range dedupe(cashIDs) {
		selections = append(selections, selection{id, true, w.cashStart})
	}

	spendingByID := map[string]selRow{}
	cashByEdge := map[string]selRow{}
	for _, sel := range selections {
		for _, r := range rows {
			tx := r.row.Transaction
			if !evidence.Touches(tx, sel.accountID) {
				continue
			}
			if r.day == "" || r.day > w.end {
				continue
			}
			if sel.start != "" && r.day < sel.start {
				continue
			}
			if tx.Void || (!tx.Enabled && !tx.Pending) {
				continue
			}
			link, linked := linkByID[tx.ID]
			transfer := (tx.SourceAccountID != nil && len(tx.Destinations) > 0) || linked
			direction := "in"
			if tx.SourceAccountID != nil {
				direction = "out"
			}
			refund := direction == "in" && isSpendCategory(r.category)
			chosen := selRow{norm: r, direction: direction, refund: refund, transfer: transfer, cashSelection: sel.cash, amountKnown: r.centsOK}
			if r.centsOK && !transfer {
				if direction == "out" {
					chosen.spendingCents = r.cents
				} else if refund {
					chosen.spendingCents = -r.cents
				}
			}
			if transfer {
				if !sel.cash || direction != "out" {
					continue
				}
				key := tx.ID
				if linked {
					key = transferEdgeKey(link)
				}
				if _, exists := cashByEdge[key]; !exists {
					cashByEdge[key] = chosen
				}
				continue
			}
			if r.category == types.CategoryIncome {
				continue
			}
			if direction == "in" && !refund {
				continue
			}
			if _, exists := spendingByID[tx.ID]; !exists {
				spendingByID[tx.ID] = chosen
			}
		}
	}
	for _, row := range spendingByID {
		spending = append(spending, row)
	}
	for _, row := range cashByEdge {
		cashPayments = append(cashPayments, row)
	}
	sortSel(spending)
	sortSel(cashPayments)
	return spending, cashPayments
}

func transferEdgeKey(link types.TransferLink) string {
	legs := []string{link.LegA, link.LegB}
	sort.Strings(legs)
	return legs[0] + "\x00" + legs[1]
}

func sortSel(rows []selRow) {
	sort.SliceStable(rows, func(i, j int) bool {
		if rows[i].norm.sortDate != rows[j].norm.sortDate {
			return rows[i].norm.sortDate > rows[j].norm.sortDate
		}
		return rows[i].norm.row.Transaction.ID < rows[j].norm.row.Transaction.ID
	})
}

// spendingUnknown mirrors the frontend activityRow flag: a spending row
// whose amount is not known.
func (s selRow) spendingUnknown() bool {
	if s.transfer {
		return false
	}
	if s.norm.category == types.CategoryIncome {
		return false
	}
	if s.direction == "out" || s.refund {
		return !s.norm.centsOK
	}
	return false
}

func dollars(cents int64) float64 { return float64(cents) / 100 }

func dollarsPtr(cents int64, known bool) *float64 {
	if !known {
		return nil
	}
	v := dollars(cents)
	return &v
}

func totalCentsOf(rows []selRow, useSpending bool) (int64, bool) {
	var total int64
	for _, row := range rows {
		if !row.norm.centsOK {
			return 0, false
		}
		if useSpending {
			total += row.spendingCents
		} else {
			total += row.norm.cents
		}
	}
	return total, true
}

func buildActivity(input Input, rows []normRow, linkByID map[string]types.TransferLink) types.SpendingActivity {
	summary := input.Summary
	cardIDs := dedupe(summary.EffectiveCardAccountIDs)
	spending, cashPayments := selectWindow(rows, summary.EffectiveCardAccountIDs, summary.EffectiveCashAccountIDs, window{
		cashStart:  summary.PeriodStart,
		cardStarts: openStatementStarts(summary.Paychecks),
		fallback:   summary.PeriodStart,
		end:        summary.CashAsOf,
	}, linkByID)

	names := map[string]string{}
	for _, account := range input.Accounts {
		names[account.ID] = account.Name
	}
	totalCents, totalKnown := totalCentsOf(spending, true)
	byCard := []types.SpendingByCard{}
	for _, id := range cardIDs {
		cardRows := []selRow{}
		for _, row := range spending {
			if evidence.Touches(row.norm.row.Transaction, id) {
				cardRows = append(cardRows, row)
			}
		}
		cents, known := totalCentsOf(cardRows, true)
		name := names[id]
		if name == "" {
			name = id
		}
		byCard = append(byCard, types.SpendingByCard{ID: id, Name: name, Amount: dollarsPtr(cents, known)})
	}
	cashCents, cashKnown := totalCentsOf(cashPayments, false)
	return types.SpendingActivity{
		Spending:          activityRows(spending),
		CashPayments:      activityRows(cashPayments),
		Total:             dollarsPtr(totalCents, totalKnown),
		ByCard:            byCard,
		CashPaymentsTotal: dollarsPtr(cashCents, cashKnown),
		Count:             len(spending) + len(cashPayments),
	}
}

func activityRows(rows []selRow) []types.SpendingActivityRow {
	out := make([]types.SpendingActivityRow, 0, len(rows))
	for _, row := range rows {
		out = append(out, activityRow(row))
	}
	return out
}

func activityRow(row selRow) types.SpendingActivityRow {
	tx := row.norm.row.Transaction
	flow := "income"
	switch {
	case row.transfer:
		flow = "transfer"
	case row.direction == "out":
		flow = "expense"
	}
	amount := row.norm.magnitude
	if row.norm.centsOK {
		amount = dollars(row.norm.cents)
	}
	spendingAmount := 0.0
	switch {
	case row.transfer:
		spendingAmount = 0
	case row.norm.centsOK:
		spendingAmount = dollars(row.spendingCents)
	case row.direction == "out":
		spendingAmount = amount
	case row.refund:
		spendingAmount = -amount
	}
	destinations := append([]string(nil), tx.Destinations...)
	if destinations == nil {
		destinations = []string{}
	}
	out := types.SpendingActivityRow{
		TransactionID:         tx.ID,
		Date:                  row.norm.day,
		SortDate:              row.norm.sortDate,
		Name:                  tx.Name,
		Direction:             row.direction,
		Flow:                  flow,
		Amount:                amount,
		SpendingAmount:        spendingAmount,
		SpendingAmountUnknown: row.spendingUnknown(),
		AmountKnown:           row.norm.row.AmountKnown,
		Pending:               tx.Pending,
		SourceAccountID:       tx.SourceAccountID,
		Destinations:          destinations,
		MerchantKey:           domain.NormalizedMerchantKey(tx.Name),
	}
	if row.norm.sortDate == "" {
		out.SortDate = row.norm.day
	}
	if types.ValidCategory(row.norm.category) {
		out.Category = row.norm.category
	}
	switch row.norm.row.CategorySource {
	case types.CategorySourceBank, types.CategorySourceInferred, types.CategorySourceUser:
		out.CategorySource = row.norm.row.CategorySource
	}
	if tx.Claim != nil {
		scheduleID := tx.Claim.ScheduleID
		occurrence := tx.Claim.OccurrenceDate
		out.ScheduleID = &scheduleID
		out.ClaimOccurrenceDate = &occurrence
	}
	return out
}
