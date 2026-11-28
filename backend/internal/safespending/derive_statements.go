package safespending

import (
	"sort"
	"time"

	"github.com/simhozebs/net-worth-estimator/backend/internal/domain"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

// defaultClosingDay is the statement closing day used when a card has no
// authored closing day. The card editor persists 1..31; 19 is its default.
const defaultClosingDay = 19

// DeriveStatements reconstructs the full close history of every enabled credit
// card from the card's closing-day cadence and recorded bank evidence. A closed
// statement starts from the latest balance check inside its cycle and applies
// posted activity after that check through the close. A close with no in-cycle
// check stays unknown. The open cycle is priced from the same evidence ledger
// so an estimated statement is never an invented fact.
func DeriveStatements(model *types.FinancialModel, settings *types.SafeSpendingSettings, cut int64) []types.DerivedStatement {
	if settings == nil {
		settings = &types.SafeSpendingSettings{}
	}
	if model == nil {
		model = &types.FinancialModel{}
	}
	st := cashEvidence(model, settings, cut)
	today := st.s.CashAsOf
	dayClose := cut >= domain.DayCloseUnix(today)

	cards := []types.Account{}
	for _, account := range model.Accounts {
		if account.Enabled && account.Kind == types.AccountKindCreditCard {
			cards = append(cards, account)
		}
	}
	tracked := trackedCards(cards)
	terms := domain.PaymentTermsByAccount(model)
	observations := checkpointObservations(model, cut, today)

	derived := []types.DerivedStatement{}
	for _, card := range cards {
		day := accountClosingDay(card)
		lastClosed := lastClosingBefore(day, today)
		if dayClose {
			lastClosed = lastClosingBefore(day, nextIsoDay(today))
		}
		estimated := nextClosingAfter(day, lastClosed)

		// A statement is priced only by an observation made within its own
		// cycle: after the previous close and on or before this close. Earlier
		// or missing observations never get reused as a later billed amount.
		closes := closeDatesBetween(day, firstHistoryClose(day, observations[card.ID], model, card.ID, today), lastClosed)
		closes = append(closes, estimated)

		amounts := map[string]*float64{}
		for _, close := range closes {
			if close == estimated {
				continue
			}
			amounts[close] = closedStatementBalance(model, settings, card.ID, day, close, cut)
		}

		// The open cycle has no close observation yet. Price it from the same
		// recorded history when a cycle observation is available; never turn an
		// estimate into a closed statement.
		if _, ok := amounts[estimated]; !ok && lastClosed != "" {
			estimate := estimateOpenCycle(st, card.ID, lastClosed, estimated, tracked)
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
				due := nextClosingAfter(termsForCard.DueDay, close)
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

// closedStatementBalance is the authoritative close price shared by the
// Statements read and Safe Spending. The latest checkpoint at or before the
// close must belong to this cycle. cashEvidence then reuses the canonical
// exact-time replay to apply only posted facts after that observation through
// the close; an unresolved post-check fact leaves the balance unknown.
func closedStatementBalance(model *types.FinancialModel, settings *types.SafeSpendingSettings, cardID string, day int, close string, cut int64) *float64 {
	closeCut := min(domain.DayCloseUnix(close), cut)
	if closeCut < domain.DayCloseUnix(close) {
		return nil
	}
	previous := lastClosingBefore(day, close)
	cycleStart := domain.DayCloseUnix(previous)
	if closeCut <= cycleStart {
		return nil
	}
	evidence := cashEvidence(model, settings, closeCut)
	checkpoint, observed := evidence.latest[cardID]
	if !observed || checkpoint.ObservedAt <= cycleStart || checkpoint.ObservedAt > closeCut {
		return nil
	}
	balance, known := evidence.balances[cardID]
	if !known {
		return nil
	}
	return money(max(0, -balance))
}

// firstHistoryClose bounds how far back unknown history is enumerated: the
// earliest of a card's first observation and its first posted movement.
func firstHistoryClose(day int, observations []checkpointObservation, model *types.FinancialModel, cardID, today string) string {
	start := today
	if len(observations) > 0 && observations[0].day < start {
		start = observations[0].day
	}
	for _, tx := range model.Transactions {
		if !recordedByCut(tx, domain.DayCloseUnix(today)) || !touches(tx, cardID) {
			continue
		}
		posted := postingDay(tx)
		if posted != "" && posted < start {
			start = posted
		}
	}
	return nextClosingAfter(day, previousIsoDay(start))
}

// closeDatesBetween enumerates closing dates from first through last inclusive.
func closeDatesBetween(day int, first, last string) []string {
	dates := []string{}
	if first == "" || first > last {
		return dates
	}
	for date := first; date <= last; date = nextClosingAfter(day, date) {
		dates = append(dates, date)
	}
	return dates
}

// estimateOpenCycle reuses the shared evidence application to price the current
// open cycle from the most recent closed statement. It never turns an estimate
// into a closed statement and needs no configured payoff day.
func estimateOpenCycle(st *cutState, cardID, lastClosed, estimated string, tracked map[string]bool) *float64 {
	closes := []statementClose{{date: lastClosed, closed: true}, {date: estimated, closed: false}}
	amounts, _ := cardStatementRows(st, cardID, closes, tracked, []string{nextIsoDay(estimated)})
	if len(amounts) < 2 || amounts[1] == nil {
		return nil
	}
	return amounts[1]
}

type statementClose struct {
	date   string
	closed bool
}

// effectiveCards mirrors the declared-credit-card selection in both paths. A
// null selection keeps every enabled credit card; an explicit selection is
// authoritative but still limited to declared cards.
func effectiveCards(model *types.FinancialModel, settings *types.SafeSpendingSettings) []types.Account {
	cards := []types.Account{}
	for _, account := range model.Accounts {
		if account.Enabled && account.Kind == types.AccountKindCreditCard {
			cards = append(cards, account)
		}
	}
	if settings.AccountIDs == nil {
		return cards
	}
	chosen := []types.Account{}
	for _, account := range cards {
		for _, id := range settings.AccountIDs {
			if account.ID == id {
				chosen = append(chosen, account)
				break
			}
		}
	}
	return chosen
}

func accountClosingDay(account types.Account) int {
	if day := account.StatementClosingDay; day >= 1 && day <= 31 {
		return day
	}
	return defaultClosingDay
}

func trackedCards(cards []types.Account) map[string]bool {
	tracked := map[string]bool{}
	for _, card := range cards {
		tracked[card.ID] = true
	}
	return tracked
}

// cardActivity carries the owed change for one dated row. A charge raises the
// balance of the statement whose period contains the row; a payment settles
// the oldest unpaid statement and any excess moves forward, never back.
type cardActivity struct {
	date    string
	charge  float64
	payment float64
}

// transferLeg tells how one single-destination movement touches a card. It
// follows cashDelta in the balance application: the source balance falls by the
// amount and the destination balance rises by it, so with debt = max(0,
// -balance) the source owes more (a charge) and the destination owes less (a
// payment). Each leg is dated on the card's own statement ledger.
type transferLeg int

const (
	legNone transferLeg = iota
	legCharge
	legPayment
)

// recordedLeg classifies a posted movement. Both ends must be tracked cards so
// that an internal transfer is never mistaken for cash settling a purchase.
// Multi-destination rows are rejected by the caller because no share is known.
func recordedLeg(tx types.Transaction, cardID string, tracked map[string]bool) transferLeg {
	if tx.SourceAccountID == nil || len(tx.Destinations) != 1 {
		return legNone
	}
	src := *tx.SourceAccountID
	dst := tx.Destinations[0]
	if !tracked[src] || !tracked[dst] || src == dst {
		return legNone
	}
	switch cardID {
	case src:
		return legCharge
	case dst:
		return legPayment
	}
	return legNone
}

// scheduledLeg classifies a rule occurrence on the same cashDelta basis. A
// rule authored on the card charges it, whether or not it hands the debt to a
// tracked destination; a rule landing on this card from a tracked card pays it
// down. A split routing has no per-card share, so the caller keeps the payoff
// unavailable.
func scheduledLeg(rule types.Schedule, cardID string, tracked map[string]bool) (transferLeg, bool) {
	if rule.SourceAccountID == nil {
		return legNone, true
	}
	if len(rule.Destinations) > 1 {
		return legNone, false
	}
	src := *rule.SourceAccountID
	if src == cardID {
		return legCharge, true
	}
	if len(rule.Destinations) == 1 && tracked[src] && rule.Destinations[0] == cardID {
		return legPayment, true
	}
	return legNone, true
}

// cardStatementRows computes one payoff per close in date order. Each newer
// statement is funded only by its own period's charges, so summing the rows
// never counts a carried balance twice. Payments are allocated oldest first
// across all rows with the remainder carried forward.
func cardStatementRows(st *cutState, cardID string, closes []statementClose, tracked map[string]bool, payoffs []string) ([]*float64, bool) {
	model, cut := st.model, st.cut
	day := defaultClosingDay
	for _, account := range model.Accounts {
		if account.ID == cardID {
			day = accountClosingDay(account)
			break
		}
	}
	for _, close := range closes {
		if close.closed && closedStatementBalance(model, st.settings, cardID, day, close.date, cut) == nil {
			return nil, false
		}
	}
	first := closes[0].date
	closeCut := min(domain.DayCloseUnix(first), cut)
	evidence := cashEvidence(model, st.settings, closeCut)
	balance, observed := evidence.balances[cardID]
	if !observed {
		return nil, false
	}
	// Opening balance is bank evidence at the close. Applying history to that instant
	// includes charges made after an earlier checkpoint.
	bases := make([]float64, len(closes))
	// A positive card balance is a credit against later charges.
	bases[0] = -balance
	unknownFrom := len(closes)

	claims := st.claims
	activities := []cardActivity{}
	for _, tx := range model.Transactions {
		if !recordedByCut(tx, cut) || !touches(tx, cardID) {
			continue
		}
		date := postingDay(tx)
		if tx.Pending {
			// An authorization that remains open cannot post into a prior
			// close. Keep the observed statement and locate the potential
			// liability using the earliest date it could still post.
			date = max(date, st.s.CashAsOf)
			if cut >= domain.DayCloseUnix(date) {
				date = nextIsoDay(date)
			}
		}
		if date <= first {
			continue
		}
		leg := recordedLeg(tx, cardID, tracked)
		isPayment := leg == legPayment || (leg == legNone && cashPaymentToCard(model, tx, cardID))
		// A split incoming transfer can be a payment without a known
		// allocation; it may change the oldest statement rather than just
		// the open one.
		if len(tx.Destinations) > 1 && contains(tx.Destinations, cardID) && tx.SourceAccountID != nil {
			return nil, false
		}
		period := periodOf(closes, date)
		if !isPayment && period < 0 {
			continue
		}
		amount, known := st.ctx.latest[tx.ID]
		if tx.Pending {
			// A bank-reported authorization is evidence at the cut. A priced
			// card purchase is priced as posted, into the earliest open
			// statement selected above. A pending repayment is not confirmed
			// cash, so it keeps the conservative gate rather than lowering a
			// payoff or borrowing from a later funding bucket.
			if isPayment {
				return nil, false
			}
			if tx.Claim != nil && claims.settled[*tx.Claim] {
				continue
			}
			if held := pendingCardChargeAmount(st, tx); held != nil {
				amount, known = *held, true
			}
		}
		if !known || len(tx.Destinations) > 1 {
			if isPayment {
				return nil, false
			}
			unknownFrom = min(unknownFrom, period)
			continue
		}
		switch leg {
		case legCharge:
			// The source balance falls, so this card owes more as of the date.
			activities = append(activities, cardActivity{date: date, charge: amount})
		case legPayment:
			// The destination balance rises, so this card owes less. No cash
			// movement is added: history application already applied cashDelta once.
			activities = append(activities, cardActivity{date: date, payment: amount})
		default:
			if isPayment {
				activities = append(activities, cardActivity{date: date, payment: amount})
			} else {
				activities = append(activities, cardActivity{date: date, charge: -cashDelta(tx, cardID, amount)})
			}
		}
	}

	cardRules := []types.Schedule{}
	for _, rule := range model.Schedules {
		if !rule.Enabled || rule.SourceAccountID == nil {
			continue
		}
		// A rule on the card is a charge unless it hands the debt to another
		// tracked card. A rule from a tracked card into this one adds debt too.
		if *rule.SourceAccountID == cardID ||
			(tracked[*rule.SourceAccountID] && contains(rule.Destinations, cardID)) {
			cardRules = append(cardRules, rule)
		}
	}
	through := payoffs[len(payoffs)-1]
	occurrences := domain.ResolveOccurrences(cardRules, nil, nextIsoDay(first), through, true)
	for date, rows := range occurrences.ByDate {
		for _, row := range rows {
			claim := types.TransactionClaim{ScheduleID: row.Rule.ID, OccurrenceDate: date}
			if claims.settled[claim] || claims.pending[claim] {
				continue
			}
			leg, ok := scheduledLeg(*row.Rule, cardID, tracked)
			if leg != legPayment && periodOf(closes, date) < 0 {
				continue
			}
			amount, err := st.ctx.resolve(row, date)
			if !ok || err != nil || amount < 0 {
				if leg != legCharge {
					return nil, false
				}
				unknownFrom = min(unknownFrom, periodOf(closes, date))
				continue
			}
			switch leg {
			case legCharge:
				activities = append(activities, cardActivity{date: date, charge: amount})
			case legPayment:
				activities = append(activities, cardActivity{date: date, payment: amount})
			}
		}
	}

	for _, bill := range st.s.Bills {
		date := max(st.s.CashAsOf, bill.Date)
		if date > through || bill.Status == "paid" {
			continue
		}
		applies, allocated := scheduledPaymentTo(bill.ScheduleID, model, cardID)
		if !applies {
			continue
		}
		if !allocated {
			return nil, false
		}
		if bill.Status == "unpaid" {
			if bill.Amount == nil {
				return nil, false
			}
			activities = append(activities, cardActivity{date: date, payment: *bill.Amount})
			continue
		}
		return nil, false
	}

	// Net each period before clamping so a refund before a purchase cannot be
	// discarded by an intermediate zero.
	for _, activity := range activities {
		if index := periodOf(closes, activity.date); index > 0 {
			bases[index] += activity.charge
		}
	}

	// Prior payments settle the oldest outstanding amounts first, so a later
	// payment cannot reduce an earlier statement before that one is covered.
	sort.SliceStable(activities, func(i, j int) bool { return activities[i].date < activities[j].date })
	remaining := 0.0
	rows := make([]*float64, len(closes))
	i, nextActivity := 0, 0
	for _, payoff := range payoffs {
		start := nextActivity
		for nextActivity < len(activities) && activities[nextActivity].date <= payoff {
			nextActivity++
		}
		credits := activities[start:nextActivity]
		for i < len(closes) && closes[i].date < payoff {
			if i >= unknownFrom {
				return rows, false
			}
			base := bases[i] - remaining
			remaining = max(0, -base)
			for len(credits) > 0 && base > 0 {
				applied := min(base, credits[0].payment)
				base -= applied
				credits[0].payment -= applied
				if credits[0].payment <= 0 {
					credits = credits[1:]
				}
			}
			rows[i] = money(max(0, base))
			i++
		}
		for _, credit := range credits {
			remaining += credit.payment
		}
	}
	return rows, true
}

// pendingCardChargeAmount prices a bank-reported card purchase from its own
// hold, falling back to an exact claimed occurrence when the hold is unpriced.
func pendingCardChargeAmount(st *cutState, tx types.Transaction) *float64 {
	if held := st.ctx.holdAmount(tx); held != nil {
		return held
	}
	return claimedCardChargeAmount(st, tx)
}

// claimedCardChargeAmount prices a pending card purchase from the exact
// schedule it claims when the bank hold has no usable amount. The claim
// suppresses that occurrence in the rule loop, so this is its single count.
func claimedCardChargeAmount(st *cutState, tx types.Transaction) *float64 {
	if tx.Claim == nil {
		return nil
	}
	for i := range st.model.Schedules {
		rule := &st.model.Schedules[i]
		if rule.ID != tx.Claim.ScheduleID {
			continue
		}
		occurrence := domain.DatedTransactionOccurrence{
			Transaction: &types.Transaction{
				ID:              rule.ID,
				Amount:          rule.Amount,
				SourceAccountID: rule.SourceAccountID,
				Destinations:    rule.Destinations,
			},
			Rule: rule,
		}
		amount, err := st.ctx.resolve(occurrence, tx.Claim.OccurrenceDate)
		if err != nil || amount < 0 {
			return nil
		}
		return money(amount)
	}
	return nil
}

// periodOf maps a posted date to its close. Debt after the last included
// close is not yet part of any priced statement row.
func periodOf(closes []statementClose, date string) int {
	for i := 1; i < len(closes); i++ {
		if date <= closes[i].date {
			return i
		}
	}
	return -1
}

// cashPaymentToCard identifies a settlement by a cash account, selected or
// not. An external refund has no source account and adjusts the open statement
// instead. Split routing is rejected by the caller because no share is known.
func cashPaymentToCard(model *types.FinancialModel, tx types.Transaction, cardID string) bool {
	if tx.SourceAccountID == nil || !contains(tx.Destinations, cardID) {
		return false
	}
	for _, account := range model.Accounts {
		if account.ID == *tx.SourceAccountID {
			return account.Kind == types.AccountKindCash || account.Kind == types.AccountKindInvestment
		}
	}
	return false
}

func scheduledPaymentTo(scheduleID *string, model *types.FinancialModel, cardID string) (applies, allocated bool) {
	if scheduleID == nil {
		return false, false
	}
	for _, rule := range model.Schedules {
		if rule.ID == *scheduleID {
			return contains(rule.Destinations, cardID), len(rule.Destinations) == 1
		}
	}
	return false, false
}

func contains(values []string, value string) bool {
	for _, item := range values {
		if item == value {
			return true
		}
	}
	return false
}
