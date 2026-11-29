package safespending

import (
	"time"

	"github.com/simhozebs/net-worth-estimator/backend/internal/domain"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

type incomeReceipt struct {
	transaction types.Transaction
	amount      float64
}

func (st *cutState) incomeCycleStart() string {
	cycleDay := calendarDay(st.settings.CycleStartDay, types.DefaultSafeSpendingCycleStartDay)
	return lastClosingBefore(cycleDay, nextIsoDay(st.s.CashAsOf))
}

// incomeRoute is the shared structural and date scope for category lookups and
// receipt accounting. Categories decide whether the inbound row is income;
// account routing and the active cycle decide whether it can affect this cushion.
func (st *cutState) incomeRoute(tx types.Transaction, cycleStart string) bool {
	if domain.IsOwnerAuthored(tx.Source) || tx.SourceAccountID != nil ||
		len(tx.Destinations) != 1 || !st.selected[tx.Destinations[0]] ||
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

// pendingCheckpointPlausible reports whether an available-basis checkpoint can
// already contain this pending credit. The exact amount is checked separately.
func (st *cutState) pendingCheckpointPlausible(tx types.Transaction) bool {
	if !tx.Pending || !recordedByCut(tx, st.cut) || tx.TransactionTime <= 0 {
		return false
	}
	accountID := tx.Destinations[0]
	account, ok := st.account(accountID)
	cp, observed := st.latest[accountID]
	return ok && observed && cp.AvailableBalance != nil &&
		effectiveCashBasis(account, cp) == types.DisplayBasisAvailable &&
		tx.TransactionTime <= cp.ObservedAt && *cp.AvailableBalance-cp.Balance > 0
}

// postedSettlementEmbedded reports whether normal posted replay would add a
// credit twice: it occurred before the checkpoint, settled afterward, and its
// resolved amount exactly explains the checkpoint's positive available gap.
func (st *cutState) postedSettlementEmbedded(tx types.Transaction, amount float64) bool {
	if tx.Pending || amount <= 0 || tx.TransactionTime <= 0 {
		return false
	}
	accountID := tx.Destinations[0]
	account, ok := st.account(accountID)
	cp, observed := st.latest[accountID]
	if !ok || !observed || cp.AvailableBalance == nil ||
		effectiveCashBasis(account, cp) != types.DisplayBasisAvailable ||
		tx.TransactionTime > cp.ObservedAt || domain.TransactionInstant(&tx) <= cp.ObservedAt {
		return false
	}
	return *money(*cp.AvailableBalance - cp.Balance) == *money(amount)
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
		if posted(tx, cut) || tx.Pending && st.pendingCheckpointPlausible(tx) {
			ids = append(ids, tx.ID)
		}
	}
	return ids
}

// findPendingEmbeddedIncome accepts a pending credit only when one candidate
// uniquely explains its account's positive available-minus-posted gap. A
// settlement explaining that same gap takes precedence over a pending row.
func (st *cutState) findPendingEmbeddedIncome(cycleStart string, settlements map[string][]incomeReceipt) []incomeReceipt {
	candidates := map[string][]incomeReceipt{}
	for _, tx := range st.transactions {
		if !st.incomeRoute(tx, cycleStart) || !st.pendingCheckpointPlausible(tx) || !st.categorizedIncome(tx) {
			continue
		}
		accountID := tx.Destinations[0]
		if len(settlements[accountID]) > 0 {
			continue
		}
		amount := st.ctx.holdAmount(tx)
		if amount == nil {
			continue
		}
		candidates[accountID] = append(candidates[accountID], incomeReceipt{transaction: tx, amount: *amount})
	}
	receipts := []incomeReceipt{}
	for accountID, matches := range candidates {
		if len(matches) != 1 {
			continue
		}
		cp := st.latest[accountID]
		if *money(*cp.AvailableBalance - cp.Balance) != *money(matches[0].amount) {
			continue
		}
		receipts = append(receipts, matches[0])
	}
	return receipts
}

// additionalCycleIncome removes active-cycle posted income and proven embedded
// pending credits from the cushion unless the dated cycle ledger already
// counted that exact transaction as a scheduled receipt.
func (st *cutState) additionalCycleIncome(accounted map[string]bool) float64 {
	total := 0.0
	for _, receipt := range st.cycleIncome {
		if !accounted[receipt.transaction.ID] {
			total += receipt.amount
		}
	}
	return total
}
