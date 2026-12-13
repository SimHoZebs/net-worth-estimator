package spending

import (
	"github.com/simhozebs/net-worth-estimator/backend/internal/domain"
	"github.com/simhozebs/net-worth-estimator/backend/internal/evidence"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

// CardTotal is one card's Safe Spending total over its activity window:
// summed spending cents for counted rows (outgoing spend from the card
// positive, incoming spend-category refunds and credits negative,
// structural transfers excluded, pending included, void and
// disabled-non-pending excluded, recorded rows only). Amount is nil and
// Unavailable is true when any contributing row's amount is unknown;
// an unavailable total is never reported as zero. PeriodStart is the
// earliest open statement start for the card in the paycheck ledger,
// falling back to the received-period start; Through is CashAsOf.
type CardTotal struct {
	AccountID   string
	Amount      *float64
	Unavailable bool
	PeriodStart string
	Through     string
}

// cardWindowStart resolves one card's activity start: the earliest open
// statement start, falling back to the received-period start.
func cardWindowStart(summary types.SafeSpendingSummary, starts map[string]string, accountID string) string {
	if start, ok := starts[accountID]; ok {
		return start
	}
	return summary.PeriodStart
}

// cardTotalFromSpending sums one card's already-selected spending rows.
// buildActivity and CardTotalForAccount both sum through here, so the
// owner ByCard amount and a recipient card total cannot drift.
func cardTotalFromSpending(spending []selRow, summary types.SafeSpendingSummary, accountID string) CardTotal {
	cardRows := []selRow{}
	for _, row := range spending {
		if evidence.Touches(row.norm.row.Transaction, accountID) {
			cardRows = append(cardRows, row)
		}
	}
	cents, known := totalCentsOf(cardRows, true)
	return CardTotal{
		AccountID:   accountID,
		Amount:      dollarsPtr(cents, known),
		Unavailable: !known,
		PeriodStart: cardWindowStart(summary, openStatementStarts(summary.Paychecks), accountID),
		Through:     summary.CashAsOf,
	}
}

func transferLinkByID(links []types.TransferLink) map[string]types.TransferLink {
	linkByID := map[string]types.TransferLink{}
	for _, link := range links {
		linkByID[link.LegA] = link
		linkByID[link.LegB] = link
	}
	return linkByID
}

// CardTotalForAccount computes one card's total with the exact ByCard
// selection: when the card is one of the summary's effective cards the
// full effective selection runs and the card's rows sum through the same
// helper as buildActivity. A card outside the effective set (for example
// a credit card the owner shares by total but does not track in Safe
// Spending) runs the same window selection for that card alone, so its
// total still follows the per-card window rules.
func CardTotalForAccount(input Input, accountID string) CardTotal {
	summary := input.Summary
	rows := normalizeRows(input.Rows)
	linkByID := transferLinkByID(input.TransferLinks)
	window := window{
		cashStart:  summary.PeriodStart,
		cardStarts: openStatementStarts(summary.Paychecks),
		fallback:   summary.PeriodStart,
		end:        summary.CashAsOf,
	}
	cardIDs := summary.EffectiveCardAccountIDs
	effective := false
	for _, id := range cardIDs {
		if id == accountID {
			effective = true
			break
		}
	}
	if !effective {
		cardIDs = []string{accountID}
	}
	spending, _ := selectWindow(rows, cardIDs, summary.EffectiveCashAccountIDs, window, linkByID)
	return cardTotalFromSpending(spending, summary, accountID)
}

// RecordedRows builds spending rows from a stored model the way the
// spending review handler does: amounts resolve through the Safe
// Spending evidence cut (recordedAmounts), with a static-descriptor
// fallback for rows the replayed cut did not record; anything else stays
// unknown (AmountKnown false, amount zero). Categories overlay from the
// caller's category map. Receipts are left for the caller to attach.
func RecordedRows(model *types.FinancialModel, recordedAmounts map[string]float64, categories map[string]types.TransactionCategory) []Row {
	if model == nil {
		return nil
	}
	rows := make([]Row, 0, len(model.Transactions))
	for _, tx := range model.Transactions {
		amount, known := recordedAmounts[tx.ID]
		if !known {
			amount, known = staticAmount(tx.Amount)
		}
		if !known {
			amount = 0
		}
		row := Row{
			Transaction: tx,
			Amount:      amount,
			AmountKnown: known,
		}
		if item, ok := categories[tx.ID]; ok {
			row.Category = item.Category
			row.CategorySource = item.Source
		}
		rows = append(rows, row)
	}
	return rows
}

// staticAmount resolves a descriptor whose inputs are all literals, so a
// recorded row the replayed evidence cut did not reach still prices from
// its own static amount. Provider-backed amounts stay unknown here.
func staticAmount(amount types.TransactionAmountResolution) (float64, bool) {
	for _, binding := range amount.Inputs {
		if binding.Source != types.AmountInputSourceLiteral {
			return 0, false
		}
	}
	value, err := domain.ResolveTransactionAmountDescriptor(amount, &domain.AmountProviderContext{})
	if err != nil {
		return 0, false
	}
	return value, true
}
