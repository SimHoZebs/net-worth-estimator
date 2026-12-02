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
	// account at the instant, including instants earlier than the cut. It is
	// the forward replay: the latest checkpoint at or before the instant plus
	// posted facts after that checkpoint through the instant.
	RecordedBalanceAt(cut int64) RecordedBalance
	// EarliestCheckpointAfter returns the earliest bank observation for one
	// account with an exact instant in (afterExclusive, uptoInclusive]. It is
	// the reverse anchor: when no observation exists at or before a close,
	// the close is derived by removing posted facts between the close and
	// this observation.
	EarliestCheckpointAfter(cardID string, afterExclusive, uptoInclusive int64) (types.Checkpoint, bool)
	// PostedDeltaBetween returns the summed posted cash delta touching one
	// account for facts with an exact application instant in
	// (fromExclusive, toInclusive] that are evidence at toInclusive. Pending
	// authorizations are excluded, matching the forward replay. It reports
	// unknown when any such fact has an unknown amount or unknown routing, so
	// the caller leaves the derived balance unknown rather than guessing.
	PostedDeltaBetween(cardID string, fromExclusive, toInclusive int64) (float64, bool)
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
