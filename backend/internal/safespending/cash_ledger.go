package safespending

// cashView identifies one consumer of the shared dated cash ledger. A movement
// may belong to several views at different dates, so entries keep their own
// date and a view mask.
type cashView uint8

const (
	// viewTimeline is the future cash timeline with statement reserves
	// deducted, pricing the end-of-horizon and shortfall checkpoints.
	viewTimeline cashView = 1 << iota
	// viewCycle is the active cycle's paycheck funding ledger.
	viewCycle
	// viewPrior is the earlier-income ledger that offsets that cycle's cushion.
	viewPrior
	// viewFollowing is the next cycle's paycheck funding ledger.
	viewFollowing
)

// cashEntry is one dated cash movement. Future cash, cycle funding and the
// following cycle slice the same bill, income and reserve evidence at different
// dates, so a shared cashFlow cannot hold them; the tagged entry can.
type cashEntry struct {
	date    string
	amount  float64
	income  bool
	unknown bool
	views   cashView
}

// cashLedger is built once per evidence cut. All budget consumers derive their
// own view from it instead of replaying evidence into parallel ledgers.
type cashLedger struct {
	entries []cashEntry
}

// add records one movement. A nil amount is an unknown income or debt; it
// propagates through every view that contains this entry.
func (l *cashLedger) add(date string, views cashView, amount *float64, income bool) {
	if amount == nil {
		l.entries = append(l.entries, cashEntry{date: date, income: income, unknown: true, views: views})
		return
	}
	l.entries = append(l.entries, cashEntry{date: date, amount: *amount, income: income, views: views})
}

// flow derives one view by filtering tags. It is pure: the shared ledger is
// never mutated and entry order is irrelevant, since cashDay accumulates sums
// and ORs its unknown flags before checkpoints sort the dates.
func (l *cashLedger) flow(view cashView) cashFlow {
	f := make(cashFlow, len(l.entries))
	for _, entry := range l.entries {
		if entry.views&view == 0 {
			continue
		}
		day := f.at(entry.date)
		if entry.unknown {
			if entry.income {
				day.incomeUnknown = true
			} else {
				day.debtUnknown = true
			}
			continue
		}
		if entry.income {
			day.income += entry.amount
		} else {
			day.outgoing += entry.amount
		}
	}
	return f
}
