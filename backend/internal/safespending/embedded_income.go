package safespending

import (
	"time"

	"github.com/simhozebs/net-worth-estimator/backend/internal/domain"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

type incomeReceipt struct {
	transactionID string
	amount        float64
}

type checkpointIncome struct {
	amount  float64
	matches int
}

// incomeReconciliation owns the canonical receipts from posted replay and
// available-checkpoint matching. Baselines consume settlements, paydays look
// up exact claims in byTransaction, and the cycle consumes received.
type incomeReconciliation struct {
	additional    []*incomeReceipt
	byTransaction map[string]*incomeReceipt
	settlements   map[string]checkpointIncome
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
	return lastClosingBefore(cycleDay, nextIsoDay(st.s.CashAsOf))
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

func (st *cutState) account(accountID string) (types.Account, bool) {
	for _, account := range st.model.Accounts {
		if account.ID == accountID {
			return account, true
		}
	}
	return types.Account{}, false
}

func (st *cutState) availableCheckpoint(tx types.Transaction) (types.Checkpoint, bool) {
	if tx.TransactionTime <= 0 || len(tx.Destinations) != 1 {
		return types.Checkpoint{}, false
	}
	accountID := tx.Destinations[0]
	account, ok := st.account(accountID)
	cp, observed := st.latest[accountID]
	return cp, ok && observed && cp.AvailableBalance != nil &&
		effectiveCashBasis(account, cp) == types.DisplayBasisAvailable &&
		tx.TransactionTime <= cp.ObservedAt
}

// EmbeddedIncomeCategoryIDs returns only active-cycle posted income candidates
// and pending credits that the latest per-account available checkpoint could
// already contain. Settled inflows outside the active cycle never enter.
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
		if !st.incomeRoute(tx, cycleStart) || !recordedByCut(tx, cut) {
			continue
		}
		if cp, observed := st.availableCheckpoint(tx); !tx.Pending || observed && *cp.AvailableBalance > cp.Balance {
			ids = append(ids, tx.ID)
		}
	}
	return ids
}

// reconcileIncome reuses posted amount replay for actual receipts and exact
// claims for scheduled paydays. Unclaimed rows never match a payday.
func (st *cutState) reconcileIncome() incomeReconciliation {
	r := incomeReconciliation{
		byTransaction: map[string]*incomeReceipt{},
		settlements:   map[string]checkpointIncome{},
	}
	cycleStart := st.incomeCycleStart()
	pending := map[string][]*incomeReceipt{}
	for _, tx := range st.transactions {
		if !st.selectedCashRoute(tx) || !recordedByCut(tx, st.cut) {
			continue
		}
		categorized := st.incomeRoute(tx, cycleStart) && st.categorizedIncome(tx)
		accountID := tx.Destinations[0]
		if tx.Pending {
			if !categorized {
				continue
			}
			cp, observed := st.availableCheckpoint(tx)
			if !observed || *cp.AvailableBalance <= cp.Balance {
				continue
			}
			if amount := st.ctx.holdAmount(tx); amount != nil {
				pending[accountID] = append(pending[accountID], &incomeReceipt{transactionID: tx.ID, amount: *amount})
			}
			continue
		}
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
		if !categorized {
			continue
		}
		r.additional = append(r.additional, receipt)
		cp, observed := st.availableCheckpoint(tx)
		if observed && amount > 0 && domain.TransactionInstant(&tx) > cp.ObservedAt &&
			*money(*cp.AvailableBalance - cp.Balance) == *money(amount) {
			match := r.settlements[accountID]
			r.settlements[accountID] = checkpointIncome{amount: amount, matches: match.matches + 1}
		}
	}
	// A unique pending credit must explain the entire gap; posted evidence
	// takes precedence when it also accounts for that gap.
	for _, account := range st.model.Accounts {
		matches := pending[account.ID]
		if len(matches) != 1 || r.settlements[account.ID].matches != 0 {
			continue
		}
		cp := st.latest[account.ID]
		if *money(*cp.AvailableBalance - cp.Balance) == *money(matches[0].amount) {
			r.additional = append(r.additional, matches[0])
		}
	}
	return r
}
