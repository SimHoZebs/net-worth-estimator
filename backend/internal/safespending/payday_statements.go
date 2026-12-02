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
	amount *float64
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
		card    types.Account
		day     int
		kept    []cardstatements.StatementClose
		priced  []statementSlice
		changed bool
	}
	scopes := make([]cardScope, 0, len(cards))
	for _, card := range cards {
		day := cardstatements.ClosingDay(card)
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
		scopes = append(scopes, cardScope{card: card, day: day, kept: kept, changed: true})
	}
	price := func(scope *cardScope) {
		payoffs := []string{}
		seen := map[string]bool{}
		for _, close := range scope.kept {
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
		rows, _ := cardstatements.CardStatementRows(cardstatements.LedgerInput{
			Evidence: st,
			Model:    st.model,
			CardID:   scope.card.ID,
			Tracked:  tracked,
			Closes:   scope.kept,
			Payoffs:  []string{payoffs[len(payoffs)-1]},
		})
		if rows == nil || len(rows) < len(scope.kept) {
			padded := make([]*float64, len(scope.kept))
			copy(padded, rows)
			rows = padded
		}
		pricedOpen := false
		scope.priced = scope.priced[:0]
		for i, close := range scope.kept {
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
			scope.priced = append(scope.priced, statementSlice{
				cardID: scope.card.ID,
				start:  nextIsoDay(cardstatements.LastClosingBefore(scope.day, close.Date)),
				close:  close.Date,
				kind:   kind,
				payoff: cardstatements.NextClosingAfter(payoffDay, close.Date),
				amount: rows[i],
			})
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
// published: every upcoming paycheck, and every received paycheck with a
// live statement feeding it — an open or scheduled statement of any amount,
// or a closed one that still carries a remainder. A received paycheck that
// no live statement feeds is omitted; its period still drives the bills,
// the cash check and the payment progress.
func publishedPayoffs(ledger []paydayForecast, statements []statementSlice, cashAsOf string) map[string]bool {
	published := map[string]bool{}
	dates := make([]string, 0, len(ledger))
	for _, forecast := range ledger {
		dates = append(dates, forecast.date)
	}
	live := map[string]bool{}
	for _, slice := range statements {
		if owner := latestPaycheckOnOrBefore(dates, slice.payoff); owner != "" {
			if slice.kind != "closed" || slice.amount == nil || *slice.amount != 0 {
				live[owner] = true
			}
		}
	}
	for _, forecast := range ledger {
		if forecast.date > cashAsOf || live[forecast.date] {
			published[forecast.date] = true
		}
	}
	return published
}
