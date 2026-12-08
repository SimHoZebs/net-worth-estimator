package safespending

import (
	"sort"

	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

type cashDay struct {
	income, outgoing           float64
	incomeUnknown, debtUnknown bool
}

type cashFlow map[string]*cashDay

func (f cashFlow) at(date string) *cashDay {
	if f[date] == nil {
		f[date] = &cashDay{}
	}
	return f[date]
}

// checkpoint checks opening cash and every dated debit. Overdue bills are
// due immediately; income on a date is assumed to arrive before that date's
// planned payments, but never finances a payment dated earlier. If an
// unpriced event prevents an ending balance, low still describes the known
// prefix. A later event cannot repair a shortfall at an earlier checkpoint.
func (f cashFlow) checkpoint(opening *float64, through string) (balance, low *float64) {
	if opening == nil {
		return nil, nil
	}
	dates := make([]string, 0, len(f))
	for date := range f {
		if date <= through {
			dates = append(dates, date)
		}
	}
	sort.Strings(dates)
	cash, minimum := *opening, *opening
	for _, date := range dates {
		day := f[date]
		if day.incomeUnknown || day.debtUnknown {
			return nil, money(minimum)
		}
		cash += day.income - day.outgoing
		minimum = min(minimum, cash)
	}
	return money(cash), money(minimum)
}

// computeCashCheck derives spare cash: spendable cash now, plus a ledger
// paycheck dated exactly today that is not already in cash, minus the direct
// bills and card payoffs dated before the next paycheck. A paycheck dated
// before today with no recorded deposit is not added: cash really is short
// then. Overdue bills are due immediately. A card payoff counts while its
// statement still carries an outstanding remainder. Any unknown due leaves
// spare unknown with its reason already recorded, never an invented zero.
//
// Browsable history never inflates cash: bills dated before PeriodStart
// without a linked or barred claim are skipped, and a statement whose payoff
// predates PeriodStart counts only while an outstanding remainder is still
// owed before the next paycheck; settled zero-outstanding has no effect.
func computeCashCheck(st *cutState, statements []statementSlice, forecasts []paydayForecast, extra []timelineEvent) {
	s := st.s
	s.Cash.DueItems = []types.SafeSpendingDueItem{}
	next := s.NextPaycheck
	if next == nil {
		if len(s.Paychecks) == 0 {
			// forecastLedgerPaydays already recorded payday-unavailable.
			return
		}
		reason(&s.Reasons, ReasonPaydayUnavailable)
		return
	}
	// A paycheck dated exactly today counts as arriving today, like the dated
	// timeline treats it — unless an exact claim already put it in cash.
	// Pending counts like posted here too: the hold is already in cash.
	today := s.CashAsOf
	todayUnknown := false
	for _, forecast := range forecasts {
		if forecast.date != today {
			continue
		}
		if forecast.claimed {
			break
		}
		if forecast.income == nil {
			reason(&s.Reasons, ReasonIncomeUnavailable)
			todayUnknown = true
			break
		}
		s.Cash.PaycheckToday = money(*forecast.income)
		break
	}
	due := 0.0
	known := true
	dueItems := []types.SafeSpendingDueItem{}
	// A tracked card with no statement closing day cannot prove its
	// obligations are covered: spare stays unknown, never a silent zero.
	if st.unknownClosingDay {
		known = false
	}
	// Placed purchases debit cash before the next paycheck exactly like
	// bills: a placed cash purchase dated before it, and a card purchase
	// whose payoff falls before it. Set-asides are not cash movements.
	for _, event := range extra {
		if event.date >= *next {
			continue
		}
		amount := *money(event.amount)
		due += amount
		if amount == 0 {
			continue
		}
		dueItems = append(dueItems, types.SafeSpendingDueItem{
			Kind:       "purchase",
			Date:       event.date,
			Amount:     money(amount),
			PurchaseID: event.purchaseID,
		})
	}
	for _, bill := range s.Bills {
		if bill.Date >= *next {
			continue
		}
		// Unlinked history outside the received period says nothing about
		// payment; it stays out of the cash check.
		if bill.Date < s.PeriodStart && bill.TransactionID == nil {
			continue
		}
		amount, outstanding := st.billCashDebit(bill)
		if !outstanding {
			continue
		}
		item := types.SafeSpendingDueItem{
			Kind:   "bill",
			Date:   bill.Date,
			BillID: bill.ID,
			Name:   bill.Name,
		}
		if amount == nil {
			known = false
			dueItems = append(dueItems, item)
			continue
		}
		rounded := *money(*amount)
		due += rounded
		if rounded == 0 {
			continue
		}
		item.Amount = money(rounded)
		dueItems = append(dueItems, item)
	}
	for _, slice := range statements {
		if slice.payoff >= *next {
			continue
		}
		owed := slice.outstanding
		if owed == nil {
			owed = slice.amount
		}
		if slice.payoff < s.PeriodStart && (owed == nil || *owed == 0) {
			// Historical statement: no effect unless an outstanding
			// remainder is still owed before the next paycheck; a settled
			// zero-outstanding close is never counted again.
			continue
		}
		item := types.SafeSpendingDueItem{
			Kind:          "statement",
			Date:          slice.payoff,
			CardAccountID: slice.cardID,
			Close:         slice.close,
		}
		if owed == nil {
			known = false
			dueItems = append(dueItems, item)
			continue
		}
		rounded := *money(*owed)
		due += rounded
		if rounded == 0 {
			continue
		}
		item.Amount = money(rounded)
		dueItems = append(dueItems, item)
	}
	sort.SliceStable(dueItems, func(i, j int) bool { return dueItems[i].Date < dueItems[j].Date })
	s.Cash.DueItems = dueItems
	if known {
		s.Cash.DueBeforeNextPaycheck = money(due)
	}
	// Spare adds today's paycheck the way the dated timeline credits it:
	// income arriving today joins cash before today's payments. An unknown
	// today amount leaves spare unknown instead of inventing a zero.
	todayPay := 0.0
	if s.Cash.PaycheckToday != nil {
		todayPay = *s.Cash.PaycheckToday
	} else if todayUnknown {
		known = false
	}
	if known && s.Cash.Available != nil {
		s.Cash.Spare = money(*s.Cash.Available + todayPay - due)
	}
}

// computeTimeline keeps the full dated cash timeline through the horizon and
// reports its lowest point. Every bill debits once at its date, scheduled
// income adds, and every priced statement debits at its payoff date, so the
// scheduled card charges inside future statements land at their payoff.
func computeTimeline(st *cutState, forecasts []paydayForecast, statements []statementSlice, horizon string, extra []timelineEvent) {
	s := st.s
	flow := baseCashFlow(st, forecasts, statements, horizon)
	for _, event := range extra {
		flow.at(event.date).outgoing += event.amount
	}
	endBalance, fullMinimum := flow.checkpoint(s.Cash.Available, horizon)
	if endBalance != nil || fullMinimum != nil && *fullMinimum < 0 {
		s.ForecastCashRoom = fullMinimum
	}
	computePaycheckCashLows(st, flow)
}

// computePaycheckCashLows records each published paycheck's lowest projected
// cash within its own period, on the same dated timeline that reports
// forecastCashRoom. The paycheck covering the cash cut (the latest received
// period) has its window start at the cash cut using the cash available now,
// so the union of the per-period windows covers every dated checkpoint and
// the minimum of the known lows equals the overall guard; every later
// paycheck's window starts on its paycheck date after that day's income
// lands: its low is the minimum of the running balances after each dated
// checkpoint inside the window, and the pre-paycheck carried balance is not
// a candidate. A later window with no dated checkpoint has constant cash,
// so its low is the carried entering balance.
// Browsable history periods predate the cash cut and are not on the forward
// timeline, so their cashLow stays null rather than inventing a past low.
// Savings goals never enter: they move money
// between displayed amounts without moving observed cash. Set-asides never
// enter either: only the accepted placed-purchase debits in extra count.
// Any unpriced event on or before a period's end leaves that period and every
// later one unknown.
func computePaycheckCashLows(st *cutState, flow cashFlow) {
	s := st.s
	if s.Cash.Available == nil {
		return
	}
	dates := make([]string, 0, len(flow))
	for date := range flow {
		dates = append(dates, date)
	}
	sort.Strings(dates)
	// Replay the timeline once, remembering the running balance and the
	// lowest point after each date plus whether any event so far is
	// unpriced. Income on a date arrives before that date's payments, but
	// never finances an earlier payment: same order as checkpoint.
	balances := make([]float64, 0, len(dates))
	tainted := make([]bool, 0, len(dates))
	cash := *s.Cash.Available
	unknown := false
	for _, date := range dates {
		day := flow[date]
		if day.incomeUnknown || day.debtUnknown {
			unknown = true
		} else {
			cash += day.income - day.outgoing
		}
		balances = append(balances, cash)
		tainted = append(tainted, unknown)
	}
	// anchor is the paycheck covering the cash cut; its window starts there.
	anchor := sort.Search(len(s.Paychecks), func(i int) bool { return s.Paychecks[i].Date >= s.PeriodStart })
	for i := range s.Paychecks {
		paycheck := &s.Paychecks[i]
		if paycheck.Date < s.PeriodStart {
			// Settled history is not on the forward timeline; its past
			// low cannot be projected, never invented.
			paycheck.CashLow = nil
			continue
		}
		start := s.CashAsOf
		if i != anchor {
			start = paycheck.Date
		}
		if taintedThrough(dates, tainted, paycheck.PeriodEnd) {
			continue
		}
		low := enteringBalance(s.Cash.Available, dates, balances, start)
		inWindow := false
		for j, date := range dates {
			if date < start || date > paycheck.PeriodEnd {
				continue
			}
			if !inWindow && i != anchor {
				// A later paycheck's window opens on its paycheck date
				// after income lands; the pre-paycheck carried balance
				// is not a candidate.
				low = balances[j]
			} else {
				low = min(low, balances[j])
			}
			inWindow = true
		}
		// inWindow false: no dated checkpoint inside, cash is constant,
		// keep the carried entering balance.
		paycheck.CashLow = money(low)
	}
}

// taintedThrough reports whether any dated event on or before through is
// unpriced, in which case every balance from that date on is unknown.
func taintedThrough(dates []string, tainted []bool, through string) bool {
	for j, date := range dates {
		if date > through {
			break
		}
		if tainted[j] {
			return true
		}
	}
	return false
}

// enteringBalance is the projected cash just before start: the cash available
// now when no dated event precedes it, else the running balance after the
// latest earlier date. It seeds the anchor paycheck's window and is the
// low for a later window that contains no dated checkpoint.
func enteringBalance(opening *float64, dates []string, balances []float64, start string) float64 {
	low := *opening
	for j, date := range dates {
		if date >= start {
			break
		}
		low = balances[j]
	}
	return low
}

// baseCashFlow builds the dated cash timeline without planned-purchase
// draws: every bill once at its date, scheduled income, every priced
// statement at its payoff. Unknown amounts mark the day unknown.
// Browsable history is ignored: unlinked bills before PeriodStart are
// skipped, and a historical statement contributes only an outstanding
// remainder due before the next paycheck; settled history has no effect.
func baseCashFlow(st *cutState, forecasts []paydayForecast, statements []statementSlice, horizon string) cashFlow {
	s := st.s
	flow := cashFlow{}
	for _, bill := range s.Bills {
		if bill.Date > horizon {
			continue
		}
		// Unlinked history outside the received period says nothing about
		// payment; it stays outside the dated timeline.
		if bill.Date < s.PeriodStart && bill.TransactionID == nil {
			continue
		}
		amount, outstanding := st.billCashDebit(bill)
		if !outstanding {
			continue
		}
		day := flow.at(max(s.CashAsOf, bill.Date))
		if amount == nil {
			day.debtUnknown = true
			continue
		}
		day.outgoing += *amount
	}
	for _, item := range forecastTimelinePaydays(forecasts, s.CashAsOf, horizon) {
		day := flow.at(item.date)
		if item.income == nil {
			day.incomeUnknown = true
			continue
		}
		day.income += *item.income
	}
	for _, slice := range statements {
		if slice.payoff > horizon {
			continue
		}
		owed := slice.outstanding
		if owed == nil {
			owed = slice.amount
		}
		if slice.payoff < s.PeriodStart {
			// Historical statement: no effect unless an outstanding
			// remainder is still owed before the next paycheck; a
			// settled zero-outstanding close is never counted again.
			if owed == nil || *owed == 0 {
				continue
			}
			if next := s.NextPaycheck; next == nil || slice.payoff >= *next {
				continue
			}
		}
		day := flow.at(max(s.CashAsOf, slice.payoff))
		if owed == nil {
			day.debtUnknown = true
			continue
		}
		day.outgoing += *owed
	}
	if st.unknownClosingDay {
		// A tracked card with no closing day hides obligations of unknown
		// size and date; nothing is silently dropped as zero.
		flow.at(s.CashAsOf).debtUnknown = true
	}
	return flow
}

func sortedBillsThrough(bills []types.SafeSpendingBill, date string) int {
	return sort.Search(len(bills), func(i int) bool { return bills[i].Date > date })
}
