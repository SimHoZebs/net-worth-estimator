package safespending

import (
	"sort"

	"github.com/simhozebs/net-worth-estimator/backend/internal/cardstatements"
	"github.com/simhozebs/net-worth-estimator/backend/internal/domain"
	"github.com/simhozebs/net-worth-estimator/backend/internal/evidence"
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

// EarliestCheckpointAfter returns the earliest bank observation for one
// account after a close. The scan uses exact instants, so several checks per
// day survive and arrival order never changes chronology.
func (st *cutState) EarliestCheckpointAfter(cardID string, afterExclusive, uptoInclusive int64) (types.Checkpoint, bool) {
	var earliest types.Checkpoint
	found := false
	for _, cp := range st.model.Checkpoints {
		if cp.AccountID != cardID {
			continue
		}
		if cp.ObservedAt <= afterExclusive || cp.ObservedAt > uptoInclusive {
			continue
		}
		if cp.ObservedAt > st.cut {
			continue
		}
		if !found || cp.ObservedAt < earliest.ObservedAt {
			earliest, found = cp, true
		}
	}
	return earliest, found
}

// PostedDeltaBetween replays the reverse span beside the forward replay. It
// sums posted cash deltas touching one card for facts settling in
// (fromExclusive, toInclusive], using the same fact gate as the forward
// application: pending authorizations are excluded, an unresolved amount or
// unknown routing in the span leaves the delta unknown, and chronology follows
// the canonical transaction instant with posted time as the settlement bound.
// Amounts resolve at toInclusive so recorded facts never borrow later
// observations, matching the forward rule that an unresolved movement
// invalidates only its own amount evidence.
func (st *cutState) PostedDeltaBetween(cardID string, fromExclusive, toInclusive int64) (float64, bool) {
	if toInclusive <= fromExclusive {
		return 0, true
	}
	tmp := cashEvidence(st.model, st.settings, toInclusive)
	ordered := append([]types.Transaction(nil), st.model.Transactions...)
	sort.SliceStable(ordered, func(i, j int) bool {
		return domain.CompareTransactionChronology(&ordered[i], &ordered[j]) < 0
	})
	total := 0.0
	for i := range ordered {
		tx := &ordered[i]
		if !domain.SettledParticipates(*tx) || !evidence.Touches(*tx, cardID) {
			continue
		}
		if !evidence.RecordedByCut(*tx, toInclusive) {
			continue
		}
		settled := max(domain.TransactionInstant(tx), tx.PostedTime)
		if settled <= fromExclusive || settled > toInclusive {
			continue
		}
		if len(tx.Destinations) > 1 {
			return 0, false
		}
		amount, known := tmp.ctx.latest[tx.ID]
		if !known {
			return 0, false
		}
		total += evidence.CashDelta(*tx, cardID, amount)
	}
	return total, true
}

func (st *cutState) ResolveOccurrence(occurrence domain.DatedTransactionOccurrence, date string) (float64, error) {
	return st.ctx.resolve(occurrence, date)
}

func (st *cutState) HoldAmount(tx types.Transaction) *float64 { return st.ctx.holdAmount(tx) }

func (st *cutState) ClaimSettled(claim types.TransactionClaim) bool { return st.claims.settled[claim] }

func (st *cutState) ClaimPending(claim types.TransactionClaim) bool { return st.claims.pending[claim] }

func (st *cutState) Bills() []types.SafeSpendingBill { return st.s.Bills }
