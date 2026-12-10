package domain

import "github.com/simhozebs/net-worth-estimator/backend/internal/types"

// Participation rules: which stored rows each surface counts. The claims
// themselves live in TERMS section B; the six-state application is the
// participation matrix in docs/pending-settlement.md. Every surface reads
// its rule here instead of re-deriving enabled, pending, and void inline,
// so a lifecycle row cannot move one screen while vanishing from another
// without the difference being a named rule.

// ExecutionParticipates is the execution rule: enabled alone decides
// whether a recorded row moves current and projected balances. Sync
// translation stores pending and void rows disabled, so they execute only
// once something enables them (claiming a pending hold enables it).
func ExecutionParticipates(transaction types.Transaction) bool {
	return transaction.Enabled
}

// EvidenceParticipates is the evidence rule shared by Safe Spending and
// card statement derivation: a row is factual evidence when it is enabled
// or pending and not void. The evidence package re-exports it as Fact for
// its consumers; the semantics live here so both packages share one rule.
func EvidenceParticipates(transaction types.Transaction) bool {
	return (transaction.Enabled || transaction.Pending) && !transaction.Void && transaction.Source != "projected"
}

// ConfirmedPaymentParticipates is the confirmed-payment rule for statement
// payments: only an enabled, settled, non-void row confirms a credit. The
// pending exclusion is the conservative-credit exception: a pending
// credit is not confirmed even when it already executed as a claimed hold.
func ConfirmedPaymentParticipates(transaction types.Transaction) bool {
	return transaction.Enabled && !transaction.Pending && !transaction.Void
}

// FundingRecordedParticipates decides which recorded actuals appear in a
// funding-gap ledger. A claimed pending hold already executed under the
// execution rule, so it counts here too; an unclaimed pending row, a void
// row, and a disabled row never do.
func FundingRecordedParticipates(transaction types.Transaction) bool {
	return transaction.Enabled && !transaction.Void && (!transaction.Pending || transaction.Claim != nil)
}

// ClaimedActualParticipates decides which rows feed the claimed-average
// baseline: claimed, enabled, non-void rows. A claimed pending hold that
// already executed counts; void and disabled claims never do.
func ClaimedActualParticipates(transaction types.Transaction) bool {
	return transaction.Claim != nil && transaction.Enabled && !transaction.Void
}
