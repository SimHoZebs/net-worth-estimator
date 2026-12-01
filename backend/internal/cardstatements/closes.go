package cardstatements

import (
	"github.com/simhozebs/net-worth-estimator/backend/internal/domain"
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
	if today < firstPayoff && cut >= domain.DayCloseUnix(today) {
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
// Statements read and Safe Spending. The latest checkpoint at or before the
// close must belong to this cycle. The evidence cut then reuses the canonical
// exact-time replay to apply only posted facts after that observation through
// the close; an unresolved post-check fact leaves the balance unknown.
// domain.ApplyRecordedHistoryAt is not used here: its canonical application
// would also settle pending authorizations as actuals, changing the billed
// balance when a posted payment has already won the same claim. The bounded
// difference is limited to that fact gate; observation selection and ordering
// remain the shared chronological primitives.
func ClosedStatementBalance(ev Evidence, cardID string, day int, close string) *float64 {
	cut := ev.Cut()
	closeCut := min(domain.DayCloseUnix(close), cut)
	if closeCut < domain.DayCloseUnix(close) {
		return nil
	}
	previous := LastClosingBefore(day, close)
	cycleStart := domain.DayCloseUnix(previous)
	if closeCut <= cycleStart {
		return nil
	}
	recorded := ev.RecordedBalanceAt(closeCut)
	checkpoint, observed := recorded.Latest[cardID]
	if !observed || checkpoint.ObservedAt <= cycleStart || checkpoint.ObservedAt > closeCut {
		return nil
	}
	balance, known := recorded.Balances[cardID]
	if !known {
		return nil
	}
	return evidence.Money(max(0, -balance))
}
