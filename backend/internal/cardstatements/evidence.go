package cardstatements

import (
	"github.com/simhozebs/net-worth-estimator/backend/internal/domain"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

// RecordedBalance is the latest checkpoint observed for each account and the
// posted balance replayed to one instant.
type RecordedBalance struct {
	Latest   map[string]types.Checkpoint
	Balances map[string]float64
}

// Evidence is the read-only slice of one factual cut that statement derivation
// needs. It exposes recorded balances, resolved amounts, claim state and the
// cut's bills without exposing the summary the Safe Spending engine assembles,
// so statement pricing does not import that engine.
type Evidence interface {
	// Cut is the factual instant the evidence is read at.
	Cut() int64
	// CashAsOf is the UTC calendar date of the cut.
	CashAsOf() string
	// RecordedBalanceAt returns the observation and replayed balance for every
	// account at the instant, including instants earlier than the cut.
	RecordedBalanceAt(cut int64) RecordedBalance
	// RecordedAmount returns the amount already recorded for a movement.
	RecordedAmount(transactionID string) (float64, bool)
	// ResolveOccurrence prices a scheduled occurrence at a date.
	ResolveOccurrence(occurrence domain.DatedTransactionOccurrence, date string) (float64, error)
	// HoldAmount prices a bank-reported authorization from its own hold.
	HoldAmount(tx types.Transaction) *float64
	// ClaimSettled reports whether an exact occurrence was posted.
	ClaimSettled(claim types.TransactionClaim) bool
	// ClaimPending reports whether an exact occurrence is authorized only.
	ClaimPending(claim types.TransactionClaim) bool
	// Bills lists the cut's upcoming cash bills.
	Bills() []types.SafeSpendingBill
}
