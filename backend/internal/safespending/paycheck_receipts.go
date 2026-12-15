package safespending

import (
	"github.com/simhozebs/net-worth-estimator/backend/internal/evidence"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

type paycheckReceipt struct {
	transactionID string
	amount        float64
}

// paycheckReceipts owns the canonical receipts from recorded replay.
// Paydays look up exact claims in byTransaction so a claimed occurrence
// carries its recorded actual once instead of a second scheduled inflow.
// A pending receipt counts like a posted one and settles once per movement.
type paycheckReceipts struct {
	byTransaction map[string]*paycheckReceipt
}

func (st *cutState) selectedCashRoute(tx types.Transaction) bool {
	return tx.SourceAccountID == nil && len(tx.Destinations) == 1 && st.selected[tx.Destinations[0]]
}

// collectPaycheckReceipts records the exact-claim receipt for every claimed movement
// into selected cash. Unclaimed recorded income needs no receipt: it is
// already in cash and never funds a scheduled paycheck a second time.
// Pending authorizations count like posted settlements, once per movement,
// and a superseded duplicate never counts.
func (st *cutState) collectPaycheckReceipts() paycheckReceipts {
	r := paycheckReceipts{
		byTransaction: map[string]*paycheckReceipt{},
	}
	for _, tx := range st.transactions {
		if !st.selectedCashRoute(tx) || !evidence.RecordedByCut(tx, st.cut) {
			continue
		}
		if st.superseded(tx) {
			continue
		}
		if tx.Claim == nil {
			continue
		}
		amount, known := st.ctx.latest[tx.ID]
		if !known || amount < 0 {
			continue
		}
		r.byTransaction[tx.ID] = &paycheckReceipt{transactionID: tx.ID, amount: amount}
	}
	return r
}
