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
// due immediately. Income on a date is assumed to arrive before that date's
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

func (f cashFlow) net() *float64 {
	dates := make([]string, 0, len(f))
	for date := range f {
		dates = append(dates, date)
	}
	sort.Strings(dates)
	net := 0.0
	for _, date := range dates {
		day := f[date]
		if day.incomeUnknown || day.debtUnknown {
			return nil
		}
		net += day.income - day.outgoing
	}
	return money(net)
}

// buildCashLedger assembles every dated cash movement once from one evidence
// cut. Each entry carries the views it contributes to and the date at which
// that view sees it, so the forecast, active cycle, prior cushion and following
// cycle derive their ledgers by filtering tags rather than replaying evidence
// into parallel cashFlows.
func buildCashLedger(st *cutState, incomes, cycleIncomes []paydayForecast, nextIncomeDate, end string, reserves []statementPayoff, carriedDebt, outsideHorizonDebt *float64, cycle, following cycleBudgetScope) cashLedger {
	s := st.s
	today := s.CashAsOf
	ledger := cashLedger{}

	// Posted payments are reflected in cash. A pending payment debits only the
	// part of the estimate not already covered by its hold. The timeline takes
	// every bill from today; each cycle view takes its own disjoint window.
	for _, bill := range s.Bills {
		amount, outstanding := st.billCashDebit(bill)
		if !outstanding {
			continue
		}
		ledger.add(max(today, bill.Date), viewTimeline, amount, false)
		switch {
		case bill.Date >= cycle.start && bill.Date <= cycle.end:
			ledger.add(bill.Date, viewCycle, amount, false)
		case bill.Date < cycle.start:
			ledger.add(bill.Date, viewPrior, amount, false)
		}
		if bill.Date >= following.start && bill.Date <= following.end {
			ledger.add(bill.Date, viewFollowing, amount, false)
		}
	}

	// Future cash omits settled claims; cycle budgets retain them at their
	// recorded receipt amount. Both are the same payday's evidence seen from
	// different windows, so they stay distinct tagged entries.
	for _, income := range incomes {
		if income.date > end {
			break
		}
		ledger.add(income.date, viewTimeline, income.income, true)
	}
	for _, income := range cycleIncomes {
		switch {
		case income.date == cycle.payday:
			ledger.add(income.date, viewCycle, income.income, true)
		case income.date < cycle.payday:
			ledger.add(income.date, viewPrior, income.income, true)
		}
		if income.date == following.payday {
			ledger.add(income.date, viewFollowing, income.income, true)
		}
	}
	if !cycle.known {
		ledger.add(cycle.payday, viewCycle, nil, true)
	}
	if !following.known {
		ledger.add(following.payday, viewFollowing, nil, true)
	}

	// Statement reserves debit the future cash timeline at their close date.
	// A cycle reserves its own card payoff; an earlier reserve offsets that
	// cycle's cushion. The following cycle prices its payoff once, net of any
	// current-cycle debt that payoff still carries.
	for _, reserve := range reserves {
		ledger.add(reserve.date, viewTimeline, reserve.amount, false)
		switch {
		case reserve.date == cycle.payoff:
			ledger.add(cycle.payoff, viewCycle, reserve.amount, false)
		case reserve.date < cycle.start:
			ledger.add(reserve.date, viewPrior, reserve.amount, false)
		}
	}
	payoffKnown := false
	for _, reserve := range reserves {
		if reserve.date != following.payoff {
			continue
		}
		payoffKnown = true
		if reserve.amount == nil || (carriedDebt == nil && following.payoff <= nextIncomeDate) {
			ledger.add(following.payoff, viewFollowing, nil, false)
			continue
		}
		amount := *reserve.amount
		if carriedDebt != nil && following.payoff <= nextIncomeDate {
			amount -= *carriedDebt
		}
		ledger.add(following.payoff, viewFollowing, money(amount), false)
	}
	if !payoffKnown {
		ledger.add(following.payoff, viewFollowing, nil, false)
	}

	// Reserve current-cycle card debt actually paid in the next funding
	// bucket, plus debt beyond the horizon, without adding another bank
	// withdrawal. The cycle reserves the same debt at its own payoff when that
	// payoff lands inside the current funding bucket.
	if cycle.payoff < nextIncomeDate {
		ledger.add(cycle.payoff, viewCycle, carriedDebt, false)
	}
	ledger.add(cycle.payoff, viewCycle, outsideHorizonDebt, false)
	return ledger
}

func computeForecast(st *cutState, incomes, cycleIncomes []paydayForecast, nextIncomeDate, end string, reserves []statementPayoff, carriedDebt, outsideHorizonDebt *float64, cycle, following cycleBudgetScope) {
	s := st.s
	ledger := buildCashLedger(st, incomes, cycleIncomes, nextIncomeDate, end, reserves, carriedDebt, outsideHorizonDebt, cycle, following)

	timeline := ledger.flow(viewTimeline)
	endBalance, fullMinimum := timeline.checkpoint(s.CheckingAvailable, end)
	if endBalance != nil || fullMinimum != nil && *fullMinimum < 0 {
		s.ForecastCashRoom = fullMinimum
	}

	// The cycle budget is independent of the cash timeline: it belongs to the
	// paycheck funding the active spending cycle, not the upcoming payoff. Its
	// income ledger retains settled funding occurrences that the future-only
	// cash timeline correctly omits.
	computeCycleBudget(st, &ledger, cycleIncomes, cycle, following)
	computeFollowingBudget(st, &ledger)
	// Next-cycle spending adds the following cycle's own income to the budget
	// with cash cushion carried forward: the same funding room the active
	// cycle shows as With cash cushion.
	if s.NextCycleIncome != nil && s.FundingRoom != nil {
		s.NextCycleDiscretionary = money(*s.NextCycleIncome + *s.FundingRoom)
	}
}

func sortedBillsThrough(bills []types.SafeSpendingBill, date string) int {
	return sort.Search(len(bills), func(i int) bool { return bills[i].Date > date })
}
