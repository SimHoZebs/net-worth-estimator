package safespending

import (
	"time"

	"github.com/simhozebs/net-worth-estimator/backend/internal/cardstatements"
	"github.com/simhozebs/net-worth-estimator/backend/internal/domain"
	"github.com/simhozebs/net-worth-estimator/backend/internal/evidence"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

func utcDay(instant int64) string {
	return domain.FormatIsoDate(time.Unix(instant, 0))
}

type incomeReceipt struct {
	transactionID string
	amount        float64
}

// incomeReconciliation owns the canonical receipts from recorded replay.
// Paydays look up exact claims in byTransaction, and the cycle consumes
// received. No balance-gap inference is used; a pending receipt counts like a
// posted one and settles once per movement.
type incomeReconciliation struct {
	additional    []*incomeReceipt
	byTransaction map[string]*incomeReceipt
	unknown       bool
}

// received counts exact scheduled receipts once, then adds active-cycle income
// that is already in cash unless the dated cycle ledger already counted it.
func (r incomeReconciliation) received(accounted []*incomeReceipt) float64 {
	total := 0.0
	counted := make(map[string]bool, len(accounted))
	for _, receipt := range accounted {
		total += receipt.amount
		counted[receipt.transactionID] = true
	}
	for _, receipt := range r.additional {
		if !counted[receipt.transactionID] {
			total += receipt.amount
		}
	}
	return total
}

func (st *cutState) incomeCycleStart() string {
	cycleDay := calendarDay(st.settings.CycleStartDay, types.DefaultSafeSpendingCycleStartDay)
	return cardstatements.LastClosingBefore(cycleDay, nextIsoDay(st.s.CashAsOf))
}

func (st *cutState) selectedCashRoute(tx types.Transaction) bool {
	return tx.SourceAccountID == nil && len(tx.Destinations) == 1 && st.selected[tx.Destinations[0]]
}

// incomeRoute is the shared structural and date scope for category lookups and
// receipt accounting. Categories decide whether the inbound row is income;
// account routing and the active cycle decide whether it can affect this cushion.
func (st *cutState) incomeRoute(tx types.Transaction, cycleStart string) bool {
	if domain.IsOwnerAuthored(tx.Source) || !st.selectedCashRoute(tx) ||
		tx.TransactionTime <= 0 || utcDay(tx.TransactionTime) < cycleStart {
		return false
	}
	if tx.Claim != nil {
		winner := st.claims.byClaim[*tx.Claim]
		if winner == nil || winner.ID != tx.ID {
			return false
		}
	}
	return true
}

func (st *cutState) categorizedIncome(tx types.Transaction) bool {
	category, ok := st.categories[tx.ID]
	return ok && category.Category == types.CategoryIncome
}

// EmbeddedIncomeCategoryIDs returns active-cycle recorded income candidates.
func EmbeddedIncomeCategoryIDs(model *types.FinancialModel, settings *types.SafeSpendingSettings, cut int64) []string {
	ids := []string{}
	if model == nil {
		return ids
	}
	if settings == nil {
		settings = &types.SafeSpendingSettings{}
	}
	st := &cutState{
		s:        &types.SafeSpendingSummary{CashAsOf: domain.FormatIsoDate(time.Unix(cut, 0))},
		model:    model,
		settings: settings,
		latest:   pickCheckpoints(model, cut),
		selected: map[string]bool{},
		claims:   claimState(model, cut),
		cut:      cut,
	}
	for _, id := range effectiveAccounts(model, settings, st.latest) {
		st.selected[id] = true
	}
	cycleStart := st.incomeCycleStart()
	for _, tx := range model.Transactions {
		if !st.incomeRoute(tx, cycleStart) || !evidence.RecordedByCut(tx, cut) {
			continue
		}
		ids = append(ids, tx.ID)
	}
	return ids
}

// reconcileIncome reuses recorded amount replay for actual receipts and exact
// claims for scheduled paydays. Unclaimed rows never match a payday. Pending
// authorizations count like posted settlements, once per movement; nothing is
// inferred from the posted-versus-available gap.
func (st *cutState) reconcileIncome() incomeReconciliation {
	r := incomeReconciliation{
		byTransaction: map[string]*incomeReceipt{},
	}
	for _, tx := range st.transactions {
		if !st.selectedCashRoute(tx) || !evidence.RecordedByCut(tx, st.cut) {
			continue
		}
		if st.superseded(tx) {
			continue
		}
		categorized := st.incomeRoute(tx, st.cycleStart) && st.categorizedIncome(tx)
		amount, known := st.ctx.latest[tx.ID]
		if categorized && !known {
			r.unknown = true
			reason(&st.s.Reasons, ReasonIncomeUnavailable)
		}
		if (!categorized && tx.Claim == nil) || !known || !(amount >= 0) {
			continue
		}
		receipt := &incomeReceipt{transactionID: tx.ID, amount: amount}
		r.byTransaction[tx.ID] = receipt
		if categorized {
			r.additional = append(r.additional, receipt)
		}
	}
	return r
}
