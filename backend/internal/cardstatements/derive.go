package cardstatements

import (
	"sort"
	"time"

	"github.com/simhozebs/net-worth-estimator/backend/internal/domain"
	"github.com/simhozebs/net-worth-estimator/backend/internal/evidence"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

// DeriveStatements reconstructs the full close history of every enabled credit
// card from the card's closing-day cadence and recorded bank evidence. A closed
// statement is the balance at the close derived from the nearest bank
// observation and the recorded activity between them: forward from the latest
// observation at or before the close, or backward from the earliest
// observation after the close. A close stays unknown only without any
// observation or with an unresolved movement in between. The open cycle is
// priced with the forecast engine (CardStatementRows); payment terms supply
// due dates.
func DeriveStatements(model *types.FinancialModel, settings *types.SafeSpendingSettings, ev Evidence) []types.DerivedStatement {
	if settings == nil {
		settings = &types.SafeSpendingSettings{}
	}
	if model == nil {
		model = &types.FinancialModel{}
	}
	today := ev.CashAsOf()
	cut := ev.Cut()
	dayClose := cut >= dayCloseCut(today)

	// DeriveStatements prices every enabled credit card and ignores the
	// selection: the history read is selection-agnostic, while the payoff
	// reserve path (Cards) stays selection-aware.
	cards := []types.Account{}
	for _, account := range model.Accounts {
		if account.Enabled && account.Kind == types.AccountKindCreditCard {
			cards = append(cards, account)
		}
	}
	tracked := TrackedCards(cards)
	terms := domain.PaymentTermsByAccount(model)
	observations := checkpointObservations(model, cut, today)

	payoffDay := clampDay(settings.CardPayoffDay, types.DefaultSafeSpendingPaydayDay)
	payoff := NextClosingAfter(payoffDay, today)

	derived := []types.DerivedStatement{}
	for _, card := range cards {
		day, known := ClosingDay(card)
		if !known {
			// A card with no closing day has no statement cadence: no
			// closes are derived and no close date is ever fabricated.
			continue
		}
		lastClosed := LastClosingBefore(day, today)
		if dayClose {
			lastClosed = LastClosingBefore(day, shiftIsoDay(today, 1))
		}
		estimated := NextClosingAfter(day, lastClosed)

		// History bounds stay sensible: enumeration starts at the first
		// observation or posted movement, so no unbounded history is priced.
		// A close before the first evidence is absent rather than guessed.
		closes := closeDatesBetween(day, firstHistoryClose(day, observations[card.ID], model, card.ID, today), lastClosed)
		closes = append(closes, estimated)

		amounts := map[string]*float64{}
		for _, close := range closes {
			if close == estimated {
				continue
			}
			amounts[close] = ClosedStatementBalance(ev, card.ID, close)
		}

		// The open cycle has no close observation yet. Price it with the
		// forecast engine when a cycle observation is available, so an
		// estimated statement is a history-application estimate, never an invented fact.
		if _, ok := amounts[estimated]; !ok && lastClosed != "" {
			estimate := estimateOpenCycle(ev, model, card.ID, day, lastClosed, estimated, payoff, tracked)
			if estimate != nil {
				amounts[estimated] = estimate
			}
		}

		for _, close := range closes {
			amount := amounts[close]
			kind := "estimated"
			if close != estimated {
				kind = "closed"
			}
			if amount == nil {
				kind = "unknown"
			}
			statement := types.DerivedStatement{
				ID:          types.DerivedStatementID(card.ID, close),
				AccountID:   card.ID,
				ClosingDate: close,
				Balance:     amount,
				Kind:        kind,
				Currency:    domain.DefaultCardStatementCurrency,
			}
			if termsForCard, ok := terms[card.ID]; ok && termsForCard.DueDay >= 1 && termsForCard.DueDay <= 31 {
				due := NextClosingAfter(termsForCard.DueDay, close)
				statement.DueDate = &due
			}
			derived = append(derived, statement)
		}
	}

	sort.Slice(derived, func(i, j int) bool {
		a, b := derived[i], derived[j]
		if a.ClosingDate != b.ClosingDate {
			return a.ClosingDate < b.ClosingDate
		}
		return a.AccountID < b.AccountID
	})
	return derived
}

type checkpointObservation struct {
	day        string
	observedAt int64
}

// checkpointObservations collects each card's bank observations in exact-time
// order. Calendar day is retained only for history bounds; selection never
// discards the observation instant.
func checkpointObservations(model *types.FinancialModel, cut int64, today string) map[string][]checkpointObservation {
	byCard := map[string][]checkpointObservation{}
	for _, cp := range model.Checkpoints {
		if cp.ObservedAt > cut {
			continue
		}
		day := domain.FormatIsoDate(time.Unix(cp.ObservedAt, 0).UTC())
		if day > today {
			day = today
		}
		byCard[cp.AccountID] = append(byCard[cp.AccountID], checkpointObservation{day: day, observedAt: cp.ObservedAt})
	}
	for _, rows := range byCard {
		sort.Slice(rows, func(i, j int) bool { return rows[i].observedAt < rows[j].observedAt })
	}
	return byCard
}

// firstHistoryClose bounds how far back unknown history is enumerated: the
// earliest of a card's first observation and its first posted movement.
func firstHistoryClose(day int, observations []checkpointObservation, model *types.FinancialModel, cardID, today string) string {
	start := today
	if len(observations) > 0 && observations[0].day < start {
		start = observations[0].day
	}
	for _, tx := range model.Transactions {
		if !evidence.RecordedByCut(tx, dayCloseCut(today)) || !evidence.Touches(tx, cardID) {
			continue
		}
		posted := evidence.PostingDay(tx)
		if posted != "" && posted < start {
			start = posted
		}
	}
	return NextClosingAfter(day, shiftIsoDay(start, -1))
}

// closeDatesBetween enumerates closing dates from first through last inclusive.
func closeDatesBetween(day int, first, last string) []string {
	dates := []string{}
	if first == "" || first > last {
		return dates
	}
	for date := first; date <= last; date = NextClosingAfter(day, date) {
		dates = append(dates, date)
	}
	return dates
}
