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
func computeCashCheck(st *cutState, statements []statementSlice, forecasts []paydayForecast, extra []timelineEvent) {
	s := st.s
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
	// Placed purchases debit cash before the next paycheck exactly like
	// bills: a placed cash purchase dated before it, and a card purchase
	// whose payoff falls before it. Set-asides are not cash movements.
	for _, event := range extra {
		if event.date < *next {
			due += event.amount
		}
	}
	for _, bill := range s.Bills {
		if bill.Date >= *next {
			continue
		}
		amount, outstanding := st.billCashDebit(bill)
		if !outstanding {
			continue
		}
		if amount == nil {
			known = false
			continue
		}
		due += *amount
	}
	for _, slice := range statements {
		if slice.payoff >= *next {
			continue
		}
		owed := slice.outstanding
		if owed == nil {
			owed = slice.amount
		}
		if owed == nil {
			known = false
			continue
		}
		due += *owed
	}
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
// forecastCashRoom. The first published paycheck's window starts at the cash
// cut using the cash available now, so the union of the per-period windows
// covers every dated checkpoint and the minimum of the known lows equals the
// overall guard; every later paycheck's window starts on its paycheck date
// from the carried balance. Savings goals never enter: they move money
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
	for i := range s.Paychecks {
		paycheck := &s.Paychecks[i]
		start := s.CashAsOf
		if i > 0 {
			start = paycheck.Date
		}
		if taintedThrough(dates, tainted, paycheck.PeriodEnd) {
			continue
		}
		low := enteringBalance(s.Cash.Available, dates, balances, start)
		for j, date := range dates {
			if date < start || date > paycheck.PeriodEnd {
				continue
			}
			low = min(low, balances[j])
		}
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
// latest earlier date.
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
func baseCashFlow(st *cutState, forecasts []paydayForecast, statements []statementSlice, horizon string) cashFlow {
	s := st.s
	flow := cashFlow{}
	for _, bill := range s.Bills {
		if bill.Date > horizon {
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
		day := flow.at(max(s.CashAsOf, slice.payoff))
		owed := slice.outstanding
		if owed == nil {
			owed = slice.amount
		}
		if owed == nil {
			day.debtUnknown = true
			continue
		}
		day.outgoing += *owed
	}
	return flow
}

func sortedBillsThrough(bills []types.SafeSpendingBill, date string) int {
	return sort.Search(len(bills), func(i int) bool { return bills[i].Date > date })
}
