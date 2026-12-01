package safespending

import (
	"github.com/simhozebs/net-worth-estimator/backend/internal/cardstatements"
	"github.com/simhozebs/net-worth-estimator/backend/internal/domain"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

var _ cardstatements.Evidence = (*cutState)(nil)

// StatementEvidence returns the factual cut that card statement derivation
// reads. It is the same cash evidence as the Safe Spending summary's cut,
// without the summary's bill ledger: DeriveStatements prices the history read
// with no bills, exactly like the pre-package cashEvidence cut, while the
// Safe Spending summary path keeps building its own bills for the payoff
// reserve.
func StatementEvidence(model *types.FinancialModel, settings *types.SafeSpendingSettings, cut int64) cardstatements.Evidence {
	if settings == nil {
		settings = &types.SafeSpendingSettings{}
	}
	if model == nil {
		model = &types.FinancialModel{}
	}
	return cashEvidence(model, settings, cut)
}

func (st *cutState) Cut() int64 { return st.cut }

func (st *cutState) CashAsOf() string { return st.s.CashAsOf }

// RecordedBalanceAt caches one read-only evidence slice per instant. Statement
// derivation asks for the same close cut more than once (a closed row is priced
// and then re-read as a reserve), so the slice is cached inside one build
// instead of replaying the same posted history for every request.
func (st *cutState) RecordedBalanceAt(cut int64) cardstatements.RecordedBalance {
	if st.balanceViews == nil {
		st.balanceViews = map[int64]cardstatements.RecordedBalance{}
	}
	if view, ok := st.balanceViews[cut]; ok {
		return view
	}
	cutEvidence := cashEvidence(st.model, st.settings, cut)
	view := cardstatements.RecordedBalance{Latest: cutEvidence.latest, Balances: cutEvidence.balances}
	st.balanceViews[cut] = view
	return view
}

func (st *cutState) RecordedAmount(transactionID string) (float64, bool) {
	amount, known := st.ctx.latest[transactionID]
	return amount, known
}

func (st *cutState) ResolveOccurrence(occurrence domain.DatedTransactionOccurrence, date string) (float64, error) {
	return st.ctx.resolve(occurrence, date)
}

func (st *cutState) HoldAmount(tx types.Transaction) *float64 { return st.ctx.holdAmount(tx) }

func (st *cutState) ClaimSettled(claim types.TransactionClaim) bool { return st.claims.settled[claim] }

func (st *cutState) ClaimPending(claim types.TransactionClaim) bool { return st.claims.pending[claim] }

func (st *cutState) Bills() []types.SafeSpendingBill { return st.s.Bills }
