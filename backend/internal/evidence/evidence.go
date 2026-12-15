// Package evidence decides which recorded movements are factual at an instant
// and how one movement redistributes a balance. Safe Spending and card
// statement derivation share these rules so both price the same history.
package evidence

import (
	"slices"
	"time"

	"github.com/simhozebs/net-worth-estimator/backend/internal/domain"
	"github.com/simhozebs/net-worth-estimator/backend/internal/money"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

// Fact reports whether a stored movement is owner or bank evidence rather than
// a projection row. Pending is bank evidence even when simulation intentionally
// disables it. The rule is owned by domain.EvidenceParticipates so every
// participation surface shares one definition.
func Fact(t types.Transaction) bool {
	return domain.EvidenceParticipates(t)
}

// Posted reports whether a stored movement is posted evidence at the cut:
// evidence on the settled side, posted at or before the cut.
func Posted(t types.Transaction, cut int64) bool {
	return Fact(t) && domain.SettledParticipates(t) && t.PostedTime > 0 && t.PostedTime <= cut && domain.TransactionInstant(&t) <= cut
}

// RecordedByCut reports whether a movement is evidence at the cut. Pending
// authorizations and posted settlements are equivalent here: a stored pending
// row counts once it has occurred, a bank row counts once it is also posted
// (posted time at or before the cut), void rows, projected rows, and facts
// dated after the cut never do. The stored Pending flag itself is unchanged.
// Unscheduled spending needs no claim, so it shares this predicate with, but
// does not require, the claim-based helper.
func RecordedByCut(t types.Transaction, cut int64) bool {
	// Within Fact, void rows are already out, so not settled means pending.
	return Posted(t, cut) || (Fact(t) && !domain.SettledParticipates(t) && OccurredInstant(&t) <= cut)
}

// OccurredInstant is the stable occurred time of a movement. Unlike
// domain.TransactionInstant it does not shift a posted bank row to its posted
// time, so checkpoint coverage cannot move one movement across a checkpoint
// between its occurred and posted timestamps. Canonical chronology
// (domain.TransactionInstant, domain.CompareTransactionChronology) stays
// untouched for ordering and replay.
func OccurredInstant(t *types.Transaction) int64 {
	if t.TransactionTime > 0 {
		return t.TransactionTime
	}
	return t.PostedTime
}

// Touches reports whether the movement names the account on either side.
func Touches(tx types.Transaction, id string) bool {
	return (tx.SourceAccountID != nil && *tx.SourceAccountID == id) || slices.Contains(tx.Destinations, id)
}

// CashDelta is used only for a single destination. Multi-destination recorded
// rows have no stored allocation evidence and are reported as uncertain by
// callers. The source balance falls by the amount and every matching
// destination balance rises by it.
func CashDelta(tx types.Transaction, id string, amount float64) float64 {
	delta := 0.0
	if tx.SourceAccountID != nil && *tx.SourceAccountID == id {
		delta -= amount
	}
	for _, dest := range tx.Destinations {
		if dest == id {
			delta += amount
		}
	}
	return delta
}

// TransactionDay is the calendar day a movement is dated on.
func TransactionDay(tx types.Transaction) string {
	return utcDay(domain.TransactionInstant(&tx))
}

// PostingDay is the calendar day the movement settles, never earlier than its
// transaction day.
func PostingDay(tx types.Transaction) string {
	return utcDay(max(domain.TransactionInstant(&tx), tx.PostedTime))
}

func utcDay(instant int64) string {
	return domain.FormatIsoDate(time.Unix(instant, 0))
}

// Money rounds one currency amount to cents with the shared money rule
// (shortest-representation, half away from zero; out-of-domain values pass
// through unchanged). Card statements and the Safe Spending summary share
// it so a billed balance prices identically in the history read and the
// payoff reserve.
func Money(value float64) *float64 {
	value = money.Round(value)
	return &value
}
