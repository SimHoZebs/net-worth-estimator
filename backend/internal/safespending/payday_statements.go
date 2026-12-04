package safespending

import (
	"sort"

	"github.com/simhozebs/net-worth-estimator/backend/internal/cardstatements"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

// statementSlice is one card close priced from the evidence cut. Closed
// closes carry their billed balance, the open close carries recorded spending
// so far, and later closes carry scheduled card charges. Every amount is an
// outstanding remainder: recorded and scheduled payments settle oldest first.
type statementSlice struct {
	cardID string
	start  string
	close  string
	kind   string
	payoff string
	// amount is the billed balance at close (closed) or charges so far plus
	// scheduled charges (open/scheduled); payments never reduce it. Used for
	// paycheck left. nil leaves it unknown.
	amount *float64
	// outstanding is the remainder still owed after payments; used for the
	// cash check and timeline. nil leaves it unknown.
	outstanding *float64
}

// buildLedgerStatements prices every tracked card's closes through the
// horizon, reaching back to cover every close whose payoff maps to a
// published paycheck. Only closes whose payoff falls inside the horizon join
// the ledger. A close without evidence leaves its amount unknown instead of
// inventing a zero.
func buildLedgerStatements(st *cutState, payoffDay int, horizon string, ledger []paydayForecast) []statementSlice {
	cards := cardstatements.Cards(st.model, st.settings)
	tracked := cardstatements.TrackedCards(cards)
	type cardScope struct {
		card     types.Account
		day      int
		kept     []cardstatements.StatementClose
		origKept int
		priced   []statementSlice
		changed  bool
	}
	scopes := make([]cardScope, 0, len(cards))
	for _, card := range cards {
		day, known := cardstatements.ClosingDay(card)
		if !known {
			// A tracked card with no statement closing day produces no
			// statements: nothing can prove which paychecks it funds, so
			// every dependent left stays null with a reason naming the
			// card, the cash check stays conservative, and no card
			// purchase is placed with invented funding. Never a zero.
			st.unknownClosingDay = true
			reason(&st.s.Reasons, ReasonCardClosingDayUnknown+": "+card.Name)
			continue
		}
		// StatementCloses marks the latest billed close closed and enumerates
		// the open and future closes; the day-close nuance bills a close on
		// today's date once end-of-day evidence exists.
		closes := cardstatements.StatementCloses(day, st.s.CashAsOf, horizon, nextIsoDay(horizon), st.cut)
		kept := make([]cardstatements.StatementClose, 0, len(closes))
		for _, close := range closes {
			if payoff := cardstatements.NextClosingAfter(payoffDay, close.Date); payoff <= horizon {
				kept = append(kept, close)
			}
		}
		if len(kept) == 0 {
			continue
		}
		scopes = append(scopes, cardScope{card: card, day: day, kept: kept, origKept: len(kept), changed: true})
	}
	price := func(scope *cardScope) {
		prepended := len(scope.kept) - scope.origKept
		orig := scope.kept[prepended:]
		history := scope.kept[:prepended]
		origLen := len(orig)
		payoffs := []string{}
		seen := map[string]bool{}
		for _, close := range orig {
			payoff := cardstatements.NextClosingAfter(payoffDay, close.Date)
			if !seen[payoff] {
				seen[payoff] = true
				payoffs = append(payoffs, payoff)
			}
		}
		sort.Strings(payoffs)
		// Price every close in the last payoff's bucket so each payment
		// settles oldest first across the whole horizon. Payoff bucketing
		// would strand a payment dated after a close's own payoff on a
		// later close.
		ledgerInput := cardstatements.LedgerInput{
			Evidence: st,
			Model:    st.model,
			CardID:   scope.card.ID,
			Tracked:  tracked,
			Closes:   orig,
			Payoffs:  []string{payoffs[len(payoffs)-1]},
		}
		rows, _ := cardstatements.CardStatementRows(ledgerInput)
		if rows == nil || len(rows) < origLen {
			padded := make([]*float64, origLen)
			copy(padded, rows)
			rows = padded
		}
		billed := cardstatements.CardStatementBilledRows(ledgerInput)
		if billed == nil || len(billed) < origLen {
			padded := make([]*float64, origLen)
			copy(padded, billed)
			billed = padded
		}
		pricedOpen := false
		scope.priced = scope.priced[:0]
		for i, close := range orig {
			kind := "scheduled"
			if close.Closed {
				kind = "closed"
			} else if !pricedOpen {
				kind = "open"
				pricedOpen = true
			}
			// A close without evidence leaves its amount unknown instead of
			// inventing a zero: a billed close without a balance and any
			// other close without an estimate each name their own reason.
			if rows[i] == nil {
				if kind == "closed" {
					reason(&st.s.Reasons, ReasonStatementBalanceUnavailable)
				} else {
					reason(&st.s.Reasons, ReasonStatementEstimateUnavailable)
				}
			}
			// A closed statement uses its billed balance at close; an
			// open or scheduled statement uses charges so far plus
			// scheduled charges. Payments never reduce amount; the
			// still-owed remainder is carried in outstanding.
			amount := billed[i]
			if kind == "closed" {
				if b := cardstatements.ClosedStatementBalance(st, scope.card.ID, close.Date); b != nil {
					amount = b
				}
			} else {
				// open/scheduled: charges so far plus scheduled; for
				// no-payment opens amount == outstanding.
				amount = rows[i]
			}
			scope.priced = append(scope.priced, statementSlice{
				cardID:      scope.card.ID,
				start:       nextIsoDay(cardstatements.LastClosingBefore(scope.day, close.Date)),
				close:       close.Date,
				kind:        kind,
				payoff:      cardstatements.NextClosingAfter(payoffDay, close.Date),
				amount:      amount,
				outstanding: rows[i],
			})
		}
		// Historical closes added for browsable periods: a closed statement
		// carries its billed balance at close; its outstanding is settled to
		// zero when the billed amount is known, else unknown-is-null so an
		// unknown history never reads as paid and never taints cash.
		for _, close := range history {
			var amount *float64
			if b := cardstatements.ClosedStatementBalance(st, scope.card.ID, close.Date); b != nil {
				amount = b
			} else {
				reason(&st.s.Reasons, ReasonStatementBalanceUnavailable)
			}
			var outstanding *float64
			if amount != nil {
				outstanding = money(0)
			}
			scope.priced = append([]statementSlice{{
				cardID:      scope.card.ID,
				start:       nextIsoDay(cardstatements.LastClosingBefore(scope.day, close.Date)),
				close:       close.Date,
				kind:        "closed",
				payoff:      cardstatements.NextClosingAfter(payoffDay, close.Date),
				amount:      amount,
				outstanding: outstanding,
			}}, scope.priced...)
		}
	}
	// The scope reaches back to every close whose payoff maps to a published
	// paycheck. Published paychecks need priced statements first, and newly
	// priced statements can publish more paychecks, so extend and republish
	// until the scope stops growing. Each round only adds closes, and closes
	// below the ledger start never map to a paycheck, so this terminates.
	for {
		slices := []statementSlice{}
		for i := range scopes {
			if scopes[i].changed {
				price(&scopes[i])
				scopes[i].changed = false
			}
			slices = append(slices, scopes[i].priced...)
		}
		published := publishedPayoffs(ledger, slices, st.s.CashAsOf)
		extended := false
		dates := make([]string, 0, len(ledger))
		for _, forecast := range ledger {
			dates = append(dates, forecast.date)
		}
		for i := range scopes {
			prev := cardstatements.LastClosingBefore(scopes[i].day, scopes[i].kept[0].Date)
			for payoff := cardstatements.NextClosingAfter(payoffDay, prev); payoff >= ledger[0].date; payoff = cardstatements.NextClosingAfter(payoffDay, prev) {
				// Only closes mapping to a published paycheck join the
				// scope; older closes may still map to one, so an omitted
				// mapping skips the close without stopping the walk.
				if owner := latestPaycheckOnOrBefore(dates, payoff); owner != "" && published[owner] {
					scopes[i].kept = append([]cardstatements.StatementClose{{Date: prev, Closed: true}}, scopes[i].kept...)
					scopes[i].changed = true
					extended = true
				}
				prev = cardstatements.LastClosingBefore(scopes[i].day, prev)
			}
		}
		if !extended {
			return slices
		}
	}
}

// publishedPayoffs maps each ledger paycheck date to whether it is
// published. Every paycheck in the expansion is published: every upcoming
// paycheck, and every received paycheck in the 12-month history window —
// even a settled one with no live statement feeding it — so browsable
// history steps back through settled periods. Publishing history never
// moves cash; cash checks stay anchored at the latest received period.
func publishedPayoffs(ledger []paydayForecast, _ []statementSlice, _ string) map[string]bool {
	published := map[string]bool{}
	for _, forecast := range ledger {
		published[forecast.date] = true
	}
	return published
}
