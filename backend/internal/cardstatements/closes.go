package cardstatements

import (
	"github.com/simhozebs/net-worth-estimator/backend/internal/evidence"
)

// StatementClose is one close in the payoff ledger. A close on today's date is
// an estimate until end-of-day evidence.
type StatementClose struct {
	Date   string
	Closed bool
}

// StatementCloses assigns a statement to the first payoff strictly after its
// close.
func StatementCloses(day int, today, firstPayoff, lastPayoff string, cut int64) []StatementClose {
	closes := []StatementClose{}
	current := LastClosingBefore(day, today)
	if today < firstPayoff && cut >= dayCloseCut(today) {
		current = LastClosingBefore(day, shiftIsoDay(today, 1))
	}
	closes = append(closes, StatementClose{Date: current, Closed: true})
	for {
		next := NextClosingAfter(day, current)
		if next >= lastPayoff {
			break
		}
		closes = append(closes, StatementClose{Date: next})
		current = next
	}
	return closes
}

// ClosedStatementBalance is the authoritative close price shared by the
// Statements read and Safe Spending. It starts from the latest bank balance
// observed at or before the close, at any time, and replays posted facts
// after that observation through the close with the existing exact-time replay
// and fact gate. When no observation exists at or before the close, it derives
// the balance from the earliest observation after the close by removing the
// posted facts between the close and that observation, using the same fact
// gate and chronology in reverse. The balance is unknown only when no
// observation exists at all, or a fact inside the replayed span is unresolved
// or has unknown routing. Pending authorizations never enter the billed
// balance.
// The canonical recorded-history application behind current position is
// not used here: it would also settle pending authorizations as actuals, changing the billed
// balance when a posted payment has already won the same claim. The bounded
// difference is limited to that fact gate; observation selection and ordering
// remain the shared chronological primitives.
func ClosedStatementBalance(ev Evidence, cardID string, close string) *float64 {
	cut := ev.Cut()
	closeCut := min(dayCloseCut(close), cut)
	if closeCut < dayCloseCut(close) {
		return nil
	}
	recorded := ev.RecordedBalanceAt(closeCut)
	if _, observed := recorded.Latest[cardID]; observed {
		balance, known := recorded.Balances[cardID]
		if !known {
			return nil
		}
		return evidence.Money(max(0, -balance))
	}
	earliest, found := ev.EarliestCheckpointAfter(cardID, closeCut, cut)
	if !found {
		return nil
	}
	delta, known := ev.PostedDeltaBetween(cardID, closeCut, earliest.ObservedAt)
	if !known {
		return nil
	}
	return evidence.Money(max(0, -(earliest.Balance - delta)))
}
