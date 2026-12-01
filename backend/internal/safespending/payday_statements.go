package safespending

import (
	"sort"

	"github.com/simhozebs/net-worth-estimator/backend/internal/cardstatements"
)

type statementPayoff struct {
	date   string
	amount *float64
}

func buildStatements(st *cutState, payoff string) *float64 {
	exact := true
	total := 0.0
	cards := cardstatements.Cards(st.model, st.settings)
	tracked := cardstatements.TrackedCards(cards)
	for _, card := range cards {
		closes := cardstatements.StatementCloses(cardstatements.ClosingDay(card), st.s.CashAsOf, payoff, payoff, st.cut)
		amounts, known, _ := cardstatements.CardStatementRows(cardstatements.LedgerInput{
			Evidence: st,
			Model:    st.model,
			CardID:   card.ID,
			Tracked:  tracked,
			Closes:   closes,
			Payoffs:  []string{payoff},
		})
		if amounts == nil {
			amounts = make([]*float64, len(closes))
		}
		// CardStatementRows prices outstanding payoffs, where post-close
		// payments matter. Closed statement rows instead expose the billed
		// balance at close from the same authoritative calculation as Statements.
		closedBalances := make([]*float64, len(closes))
		for i, close := range closes {
			if !close.Closed {
				continue
			}
			closedBalances[i] = cardstatements.ClosedStatementBalance(st, card.ID, cardstatements.ClosingDay(card), close.Date)
			if closedBalances[i] == nil {
				known = false
				reason(&st.s.Reasons, ReasonStatementBalanceUnavailable)
			}
		}
		if !known {
			exact = false
		}
		for i, close := range closes {
			unavailable := amounts[i] == nil
			cause := ReasonStatementEstimateUnavailable
			if close.Closed {
				unavailable = closedBalances[i] == nil
				cause = ReasonStatementBalanceUnavailable
			}
			if unavailable && (close.Closed || amounts[0] != nil) {
				reason(&st.s.Reasons, cause)
			}
			if amounts[i] != nil {
				total += *amounts[i]
			}
		}
	}
	if !exact {
		return nil
	}
	return money(total)
}

func followingStatementReserves(st *cutState, payoffs []string, nextFundingDate string, firstReserve *float64) ([]statementPayoff, *float64, *float64) {
	totals := make([]float64, len(payoffs))
	followingKnown, carryKnown := true, true
	carried, outsideHorizon := 0.0, 0.0
	first, last := payoffs[0], payoffs[len(payoffs)-1]
	cards := cardstatements.Cards(st.model, st.settings)
	tracked := cardstatements.TrackedCards(cards)
	scope := cardstatements.CarryScope{Reset: st.s.CycleReset, NextFundingDate: nextFundingDate}
	for _, card := range cards {
		day := cardstatements.ClosingDay(card)
		closes := cardstatements.StatementCloses(day, st.s.CashAsOf, first, last, st.cut)
		ledger := cardstatements.LedgerInput{
			Evidence: st,
			Model:    st.model,
			CardID:   card.ID,
			Tracked:  tracked,
			Closes:   closes,
			Payoffs:  payoffs,
		}
		rows, exact, _ := cardstatements.CardStatementRows(ledger)
		followingKnown = followingKnown && exact
		if exact {
			for i, close := range closes {
				owner := sort.SearchStrings(payoffs, nextIsoDay(close.Date))
				totals[owner] += *rows[i]
			}
		} else if len(rows) > 0 && rows[0] != nil {
			reason(&st.s.Reasons, ReasonStatementEstimateUnavailable)
		}
		// Reserve pre-reset charges due at later payoffs only when their cash
		// debit belongs to the next funding bucket. An autopay funded in the
		// current bucket has already used cash, so net it against these charges.
		if scope.Reset <= cardstatements.LastClosingBefore(day, first) {
			continue
		}
		rows, exact, beyond := cardstatements.CarriedCardStatementRows(ledger, scope)
		carryKnown = carryKnown && exact
		outsideHorizon += beyond
		if exact {
			for i, close := range closes {
				owner := sort.SearchStrings(payoffs, nextIsoDay(close.Date))
				if owner > 0 && payoffs[owner] >= scope.NextFundingDate {
					carried += *rows[i]
				}
			}
		} else if len(rows) > 0 && rows[0] != nil {
			reason(&st.s.Reasons, ReasonStatementEstimateUnavailable)
		}
	}
	reserves := make([]statementPayoff, len(payoffs))
	for i, date := range payoffs {
		reserves[i].date = date
		if i == 0 {
			reserves[i].amount = firstReserve
		} else if followingKnown {
			reserves[i].amount = money(totals[i])
		}
	}
	var carriedAmount, outsideAmount *float64
	if carryKnown {
		carriedAmount = money(carried)
		outsideAmount = money(outsideHorizon)
	}
	return reserves, carriedAmount, outsideAmount
}
