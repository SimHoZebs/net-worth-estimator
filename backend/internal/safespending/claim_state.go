package safespending

import (
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

// claimState indexes one winning transaction per exact occurrence at the cut.
// A posted settlement always wins over an authorization, regardless of input
// order. The winning transaction and the settled/pending sets are derived
// together so obligations and statement replay cannot drift.
type claimStateResult struct {
	byClaim map[types.TransactionClaim]*types.Transaction
	settled map[types.TransactionClaim]bool
	pending map[types.TransactionClaim]bool
}

func claimState(model *types.FinancialModel, cut int64) claimStateResult {
	byClaim := map[types.TransactionClaim]*types.Transaction{}
	for i := range model.Transactions {
		tx := &model.Transactions[i]
		if tx.Claim == nil || !recordedByCut(*tx, cut) {
			continue
		}
		prior := byClaim[*tx.Claim]
		if prior == nil || (prior.Pending && !tx.Pending) {
			byClaim[*tx.Claim] = tx
		}
	}
	settled := map[types.TransactionClaim]bool{}
	pending := map[types.TransactionClaim]bool{}
	for claim, tx := range byClaim {
		if posted(*tx, cut) {
			settled[claim] = true
		} else if tx.Pending {
			pending[claim] = true
		}
	}
	return claimStateResult{byClaim: byClaim, settled: settled, pending: pending}
}
