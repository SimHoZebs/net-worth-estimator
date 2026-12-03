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
