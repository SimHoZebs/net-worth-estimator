package cardstatements

import (
	"sort"

	"github.com/simhozebs/net-worth-estimator/backend/internal/domain"
	"github.com/simhozebs/net-worth-estimator/backend/internal/evidence"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

// LedgerInput is one card's statement slice priced from an evidence cut.
type LedgerInput struct {
	Evidence Evidence
	Model    *types.FinancialModel
	CardID   string
	Tracked  map[string]bool
	Closes   []StatementClose
	Payoffs  []string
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

// CardStatementRows prices one payoff per close in date order. Each newer
// statement is funded only by its own period's charges, so summing the rows
// never counts a balance twice. Payments are allocated oldest first
// across all rows with the remainder carried forward. A row is nil precisely
// when its own amount is unknown or an unknown older row makes its payment
// allocation ambiguous; exact is true only when every row is known and no
// pending gate holds.
func CardStatementRows(in LedgerInput) ([]*float64, bool) {
	return newStatementLedger(in).price()
}

// CardStatementBilledRows returns each close's billed amount (balance at
// close plus scheduled charges), before any payment reduces it. nil leaves a
// close unknown. Payments never reduce the billed amount.
func CardStatementBilledRows(in LedgerInput) []*float64 {
	l := newStatementLedger(in)
	if !l.prepare() || !l.collect() {
		return make([]*float64, len(in.Closes))
	}
	closes := in.Closes
	for _, activity := range l.activities {
		if index := periodOf(closes, activity.date); index > 0 {
			l.bases[index] += activity.charge
		}
	}
	rows := make([]*float64, len(closes))
	for i := range rows {
		known := true
		if i < len(l.basesKnown) {
			known = l.basesKnown[i]
		}
		if !known {
			rows[i] = nil
			continue
		}
		rows[i] = evidence.Money(max(0, l.bases[i]))
	}
	return rows
}

// statementLedger collects a card's dated activity and allocates it over
// closes and payoffs.
type statementLedger struct {
	in LedgerInput

	bases       []float64
	basesKnown  []bool
	activities  []cardActivity
	pendingGate bool
}

func newStatementLedger(in LedgerInput) *statementLedger {
	return &statementLedger{in: in}
}

func (l *statementLedger) price() ([]*float64, bool) {
	if !l.prepare() || !l.collect() {
		return nil, false
	}
	rows, known := l.allocate()
	return rows, known && !l.pendingGate
}

// prepare opens the ledger from the derived balance at the first close
// (rule 1, raw to preserve credit carry). A closed first close without a
// price leaves the opening unknown; later rows then depend on payment
// ambiguity in allocate. An open first close never happens in production
// (StatementCloses always closes its first date) and fails closed here.
func (l *statementLedger) prepare() bool {
	ev := l.in.Evidence
	cut := ev.Cut()
	if len(l.in.Closes) == 0 || len(l.in.Payoffs) == 0 {
		return false
	}
	first := l.in.Closes[0]
	if !first.Closed {
		return false
	}
	closeCut := min(dayCloseCut(first.Date), cut)
	l.bases = make([]float64, len(l.in.Closes))
	l.basesKnown = make([]bool, len(l.in.Closes))
	for i := range l.basesKnown {
		l.basesKnown[i] = true
	}
	recorded := ev.RecordedBalanceAt(closeCut)
	if _, observed := recorded.Latest[l.in.CardID]; observed {
		balance, known := recorded.Balances[l.in.CardID]
		if !known {
			l.basesKnown[0] = false
		} else {
			// Opening balance is bank evidence at the close. Applying history to that instant
			// includes charges made after an earlier checkpoint.
			// A positive card balance is a credit against later charges.
			l.bases[0] = -balance
		}
		return true
	}
	earliest, found := ev.EarliestCheckpointAfter(l.in.CardID, closeCut, cut)
	if !found {
		l.basesKnown[0] = false
		return true
	}
	delta, known := ev.PostedDeltaBetween(l.in.CardID, closeCut, earliest.ObservedAt)
	if !known {
		l.basesKnown[0] = false
		return true
	}
	l.bases[0] = -(earliest.Balance - delta)
	return true
}

// collect gathers the card's dated activity from recorded transactions,
// scheduled rules and unpaid bills.
func (l *statementLedger) collect() bool {
	claims := claimSet{settled: l.in.Evidence.ClaimSettled, pending: l.in.Evidence.ClaimPending}
	if !l.collectRecorded(claims) {
		return false
	}
	if !l.collectScheduled(claims) {
		return false
	}
	return l.collectBills()
}

// claimSet reads exact occurrence state from the evidence cut.
type claimSet struct {
	settled func(types.TransactionClaim) bool
	pending func(types.TransactionClaim) bool
}

// pendingCardChargeAmount prices a bank-reported card purchase from its own
// hold, falling back to an exact claimed occurrence when the hold is unpriced.
func (l *statementLedger) pendingCardChargeAmount(tx types.Transaction) *float64 {
	if held := l.in.Evidence.HoldAmount(tx); held != nil {
		return held
	}
	return l.claimedCardChargeAmount(tx)
}

// claimedCardChargeAmount prices a pending card purchase from the exact
// schedule it claims when the bank hold has no usable amount. The claim
// suppresses that occurrence in the rule loop, so this is its single count.
func (l *statementLedger) claimedCardChargeAmount(tx types.Transaction) *float64 {
	if tx.Claim == nil {
		return nil
	}
	for i := range l.in.Model.Schedules {
		rule := &l.in.Model.Schedules[i]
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
		amount, err := l.in.Evidence.ResolveOccurrence(occurrence, tx.Claim.OccurrenceDate)
		if err != nil || amount < 0 {
			return nil
		}
		return evidence.Money(amount)
	}
	return nil
}

// recordedLeg classifies a posted movement between tracked cards. Both ends
// must be tracked so that an internal transfer is never mistaken for cash
// settling a purchase; a single-destination credit from outside the tracked
// cards is classified by cardCredit. Multi-destination rows are rejected by
// the caller because no share is known.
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

func (l *statementLedger) collectRecorded(claims claimSet) bool {
	ev, model, cardID := l.in.Evidence, l.in.Model, l.in.CardID
	cut, cashAsOf := ev.Cut(), ev.CashAsOf()
	first := l.in.Closes[0].Date
	for _, tx := range model.Transactions {
		if !evidence.RecordedByCut(tx, cut) || !evidence.Touches(tx, cardID) {
			continue
		}
		date := evidence.PostingDay(tx)
		if tx.Pending {
			// An authorization that remains open cannot post into a prior
			// close. Keep the observed statement and locate the potential
			// liability using the earliest date it could still post.
			date = max(date, cashAsOf)
			if cut >= dayCloseCut(date) {
				date = shiftIsoDay(date, 1)
			}
		}
		if date <= first {
			continue
		}
		leg := recordedLeg(tx, cardID, l.in.Tracked)
		isPayment := leg == legPayment || (leg == legNone && cardCredit(tx, cardID, l.in.Tracked))
		// A split incoming transfer can be a payment without a known
		// allocation; it may change the oldest statement rather than just
		// the open one.
		if len(tx.Destinations) > 1 && contains(tx.Destinations, cardID) {
			return false
		}
		period := periodOf(l.in.Closes, date)
		if !isPayment && period < 0 {
			continue
		}
		amount, known := ev.RecordedAmount(tx.ID)
		if tx.Pending {
			// A bank-reported authorization is evidence at the cut. A priced
			// card purchase is forecast as posted, into the earliest open
			// statement selected above. A pending repayment is not confirmed
			// cash, so it keeps the conservative gate rather than lowering a
			// payoff or borrowing from a later funding bucket.
			if isPayment {
				return false
			}
			if tx.Claim != nil && claims.settled(*tx.Claim) {
				continue
			}
			if held := l.pendingCardChargeAmount(tx); held != nil {
				amount, known = *held, true
			}
		}
		if !known || len(tx.Destinations) > 1 {
			if isPayment {
				return false
			}
			if period >= 0 && period < len(l.basesKnown) {
				l.basesKnown[period] = false
			}
			continue
		}
		switch leg {
		case legCharge:
			// The source balance falls, so this card owes more as of the date.
			l.activities = append(l.activities, cardActivity{date: date, charge: amount})
		case legPayment:
			// The destination balance rises, so this card owes less. No cash
			// movement is added: history application already applied cashDelta once.
			l.activities = append(l.activities, cardActivity{date: date, payment: amount})
		default:
			if isPayment {
				l.activities = append(l.activities, cardActivity{date: date, payment: amount})
			} else {
				l.activities = append(l.activities, cardActivity{date: date, charge: -evidence.CashDelta(tx, cardID, amount)})
			}
		}
	}
	return true
}

func (l *statementLedger) collectScheduled(claims claimSet) bool {
	ev, model, cardID := l.in.Evidence, l.in.Model, l.in.CardID
	cardRules := []types.Schedule{}
	for _, rule := range model.Schedules {
		if !rule.Enabled || rule.SourceAccountID == nil {
			continue
		}
		// A rule on the card is a charge unless it hands the debt to another
		// tracked card. A rule from a tracked card into this one adds debt too.
		if *rule.SourceAccountID == cardID ||
			(l.in.Tracked[*rule.SourceAccountID] && contains(rule.Destinations, cardID)) {
			cardRules = append(cardRules, rule)
		}
	}
	first := l.in.Closes[0].Date
	through := l.in.Payoffs[len(l.in.Payoffs)-1]
	occurrences, err := domain.ResolveOccurrences(cardRules, nil, shiftIsoDay(first, 1), through, true)
	if err != nil {
		return false
	}
	for date, rows := range occurrences.ByDate {
		for _, row := range rows {
			claim := types.TransactionClaim{ScheduleID: row.Rule.ID, OccurrenceDate: date}
			if claims.settled(claim) || claims.pending(claim) {
				continue
			}
			leg, ok := scheduledLeg(*row.Rule, cardID, l.in.Tracked)
			if leg != legPayment && periodOf(l.in.Closes, date) < 0 {
				continue
			}
			amount, err := ev.ResolveOccurrence(row, date)
			if !ok || err != nil || amount < 0 {
				if leg != legCharge {
					return false
				}
				if period := periodOf(l.in.Closes, date); period >= 0 && period < len(l.basesKnown) {
					l.basesKnown[period] = false
				}
				continue
			}
			switch leg {
			case legCharge:
				l.activities = append(l.activities, cardActivity{date: date, charge: amount})
			case legPayment:
				l.activities = append(l.activities, cardActivity{date: date, payment: amount})
			}
		}
	}
	return true
}

func (l *statementLedger) collectBills() bool {
	ev, model, cardID := l.in.Evidence, l.in.Model, l.in.CardID
	through := l.in.Payoffs[len(l.in.Payoffs)-1]
	for _, bill := range ev.Bills() {
		date := max(ev.CashAsOf(), bill.Date)
		if date > through || bill.Status == "paid" {
			continue
		}
		applies, allocated := scheduledPaymentTo(bill.ScheduleID, model, cardID)
		if !applies {
			continue
		}
		if !allocated {
			return false
		}
		if bill.Status == "unpaid" {
			if bill.Amount == nil {
				return false
			}
			l.activities = append(l.activities, cardActivity{date: date, payment: *bill.Amount})
			continue
		}
		return false
	}
	return true
}

// allocate nets each period's charges and applies payments oldest first. Each
// newer statement starts at its own debt, so a balance is never counted
// twice. A row is nil when its own period is unknown, when carry into it is
// unknown, or when an unknown older row leaves its payment allocation
// ambiguous. Allocation is ambiguous only on unsettled carry at the unknown
// period: remaining credit or unconsumed payments still available after older
// known rows consumed what they could. An unknown period with no available
// carry or payments consumes nothing and creates no credit, so an unrelated
// newer row with no new payments stays known. A known credit base or
// overpayment entering an unknown period poisons downstream allocation, while
// a payment fully consumed by an older known row does not. exact is true only
// when every row is known.
func (l *statementLedger) allocate() ([]*float64, bool) {
	closes, payoffs := l.in.Closes, l.in.Payoffs
	// Net each period before clamping so a refund before a purchase cannot be
	// discarded by an intermediate zero.
	for _, activity := range l.activities {
		if index := periodOf(closes, activity.date); index > 0 {
			l.bases[index] += activity.charge
		}
	}

	// Prior payments settle the oldest outstanding amounts first. A later
	// next-funded payment cannot replace an earlier payment already applied
	// to the first payoff, and cannot roll into current-funded carryover.
	sort.SliceStable(l.activities, func(i, j int) bool { return l.activities[i].date < l.activities[j].date })
	remaining := 0.0
	carryUnknown := false
	rows := make([]*float64, len(closes))
	activities := l.activities
	i, nextActivity := 0, 0
	for _, payoff := range payoffs {
		start := nextActivity
		for nextActivity < len(activities) && activities[nextActivity].date <= payoff {
			nextActivity++
		}
		credits := activities[start:nextActivity]
		samePayoffPoisoned := false
		unconsumed := func() float64 {
			total := remaining
			for _, credit := range credits {
				if credit.payment <= 0 {
					continue
				}
				total += credit.payment
			}
			return total
		}
		for i < len(closes) && closes[i].Date < payoff {
			if carryUnknown || samePayoffPoisoned {
				rows[i] = nil
				i++
				continue
			}
			ownKnown := true
			if i < len(l.basesKnown) {
				ownKnown = l.basesKnown[i]
			}
			if !ownKnown {
				rows[i] = nil
				if unconsumed() > 0 {
					samePayoffPoisoned = true
					carryUnknown = true
					remaining = 0
				}
				i++
				continue
			}
			base := l.bases[i] - remaining
			remaining = max(0, -base)
			for len(credits) > 0 && base > 0 {
				applied := min(base, credits[0].payment)
				base -= applied
				credits[0].payment -= applied
				if credits[0].payment <= 0 {
					credits = credits[1:]
				}
			}
			rows[i] = evidence.Money(max(0, base))
			i++
		}
		if !carryUnknown {
			for _, credit := range credits {
				remaining += credit.payment
			}
		}
	}
	known := true
	for _, row := range rows {
		if row == nil {
			known = false
			break
		}
	}
	return rows, known
}

// estimateOpenCycle reuses the forecast's history application to price the current open
// cycle from the most recent closed statement. It never turns an estimate into
// a closed statement.
func estimateOpenCycle(ev Evidence, model *types.FinancialModel, cardID string, day int, lastClosed, estimated, payoff string, tracked map[string]bool) *float64 {
	closePayoff := payoff
	if closePayoff <= estimated {
		closePayoff = shiftIsoDay(estimated, 1)
	}
	closes := []StatementClose{{Date: lastClosed, Closed: true}, {Date: estimated, Closed: false}}
	amounts, _ := CardStatementRows(LedgerInput{
		Evidence: ev,
		Model:    model,
		CardID:   cardID,
		Tracked:  tracked,
		Closes:   closes,
		Payoffs:  []string{closePayoff},
	})
	if len(amounts) < 2 || amounts[1] == nil {
		return nil
	}
	return amounts[1]
}

// periodOf maps a posted date to its close. Debt after the last included
// close is not yet part of any payoff in this forecast.
func periodOf(closes []StatementClose, date string) int {
	for i := 1; i < len(closes); i++ {
		if date <= closes[i].Date {
			return i
		}
	}
	return -1
}

// cardCredit reports whether a movement is a single-destination credit to the
// card from outside a tracked-card transfer. A credit with no source account
// is a bank payment or a merchant refund, and a credit from a non-card source
// is a payment too; both allocate oldest unpaid statement first, exactly like
// a payment from a cash account. A transfer between two tracked cards already
// carries its payment leg, and split routing is rejected by the caller because
// no share is known.
func cardCredit(tx types.Transaction, cardID string, tracked map[string]bool) bool {
	if len(tx.Destinations) != 1 || tx.Destinations[0] != cardID {
		return false
	}
	return tx.SourceAccountID == nil || !tracked[*tx.SourceAccountID]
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
