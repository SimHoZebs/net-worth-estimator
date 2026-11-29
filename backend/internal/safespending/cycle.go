package safespending

// cycleBudgetScope names the paycheck that funds one spending cycle. The
// cycle runs from its reset day through the day before the next reset; its
// card spending closes in that window and is paid at the following configured
// payoff. Bills with dates inside the cycle are funded by that same paycheck.
type cycleBudgetScope struct {
	start, end, payday, payoff string
	known                      bool
}

// cycleScopes resolves the active cycle and the following one from one
// evidence cut. A reset day begins the new cycle, so the active window starts
// on the reset itself. The funding payday is the actual scheduled income on or
// after the cycle's payoff; without income evidence the configured payoff is
// kept for arithmetic but the scope is not reported as known.
func cycleScopes(cycleDay, payoffDay int, today, reset string, incomes []paydayForecast, incomeScheduleKnown bool) (cycleBudgetScope, cycleBudgetScope) {
	start := lastClosingBefore(cycleDay, nextIsoDay(today))
	end := previousIsoDay(reset)
	current := cycleBudgetScope{start: start, end: end, payoff: nextClosingAfter(payoffDay, end)}
	current.payday, current.known = fundingDate(incomes, incomeScheduleKnown, current.payoff)

	followingStart := nextIsoDay(end)
	followingEnd := previousIsoDay(nextClosingAfter(cycleDay, followingStart))
	following := cycleBudgetScope{start: followingStart, end: followingEnd, payoff: nextClosingAfter(payoffDay, followingEnd)}
	following.payday, following.known = fundingDate(incomes, incomeScheduleKnown, following.payoff)
	return current, following
}

func fundingDate(incomes []paydayForecast, incomeScheduleKnown bool, payoff string) (string, bool) {
	if !incomeScheduleKnown {
		return payoff, false
	}
	for _, income := range incomes {
		if income.date >= payoff {
			return income.date, true
		}
	}
	return payoff, false
}

// computeCycleBudget derives the paycheck-funded amounts from the dated bill
// ledger, the statement payoff due on the configured payoff date, and the
// scheduled income on the funding payday. Settled cycle paychecks, active-cycle
// posted income, and uniquely verified pending income already embedded in
// available cash are removed before earlier deficits are applied, so they can
// offset commitments without their surplus raising the cushion. The following
// cycle's funding receipt is also removed because that budget adds it back.
// An unknown income, bill, or payoff leaves the dependent total unknown.
func computeCycleBudget(st *cutState, cycleIncomes []paydayForecast, reserves []statementPayoff, carriedDebt, outsideHorizonDebt *float64, nextIncomeDate string, scope, following cycleBudgetScope) {
	cycle, prior := cashFlow{}, cashFlow{}
	for _, bill := range st.s.Bills {
		amount, outstanding := billCashDebit(bill)
		if !outstanding {
			continue
		}
		switch {
		case bill.Date >= scope.start && bill.Date <= scope.end:
			cycle.at(bill.Date).debit(amount)
		case bill.Date < scope.start:
			prior.at(bill.Date).debit(amount)
		}
		// A bill between cycles belongs to exactly one of the cycle windows;
		// it is never charged to both a paycheck and a second cycle.
	}
	addIncome := func(flow cashFlow, date string, income paydayForecast) {
		day := flow.at(date)
		if income.income == nil {
			day.incomeUnknown = true
		} else {
			day.income += *income.income
		}
	}
	received, receiptsKnown := 0.0, true
	accountedReceipts := map[string]bool{}
	for _, income := range cycleIncomes {
		switch {
		case income.date == scope.payday:
			addIncome(cycle, income.date, income)
		case income.date < scope.payday:
			addIncome(prior, income.date, income)
		}
		if income.date <= scope.payday || (following.known && income.date == following.payday) {
			received += income.received
			for id := range income.receivedTransactions {
				accountedReceipts[id] = true
			}
			receiptsKnown = receiptsKnown && !income.receiptUnknown
		}
	}
	// Active-cycle posted income is already in cash even without a claim, and
	// a pending credit can be embedded in available cash. Exact scheduled
	// receipts above remain the single deduction for the same transaction.
	received += st.additionalCycleIncome(accountedReceipts)
	receiptsKnown = receiptsKnown && !st.cycleIncomeUnknown
	if !scope.known {
		cycle.at(scope.payday).incomeUnknown = true
	}
	for _, reserve := range reserves {
		switch {
		case reserve.date == scope.payoff:
			// The card payoff follows the configured payoff date even when the
			// selected paycheck lands on a different day.
			cycle.at(scope.payoff).debit(reserve.amount)
		case reserve.date < scope.start:
			prior.at(reserve.date).debit(reserve.amount)
		}
	}
	// Charges incurred in this spend cycle are owned by it even when their
	// card payoff lands in the next funding bucket. When that payoff is still
	// ahead of this cycle's payoff it is not in the dated reserve row, so
	// reserve the slice here once.
	if scope.payoff < nextIncomeDate {
		cycle.at(scope.payoff).debit(carriedDebt)
	}
	// Current-cycle charges whose payoff falls past the reserve horizon are
	// carried to the configured payoff once; the dated rows omit them.
	cycle.at(scope.payoff).debit(outsideHorizonDebt)
	// IncomeFunded and the after-goal amount do not depend on cash evidence.
	st.s.IncomeFunded = cycle.net()
	if st.s.IncomeFunded != nil {
		st.s.SavingsAllowance = money(*st.s.IncomeFunded - st.settings.SavingsTarget)
	}
	// FundingRoom starts with observed cash after removing receipts already
	// represented in this cycle's income ledger or available checkpoint. Earlier
	// income can offset an earlier deficit, but a positive earlier flow cannot
	// lift the cushion.
	// When an earlier flow is unknown its deficit is not invented: the cushion
	// stays at adjusted observed cash, leaving FundingRoom an upper bound rather
	// than a verified shortfall. Missing cash leaves the cushion unknown without
	// erasing the paycheck-funded amount.
	if !receiptsKnown {
		reason(&st.s.Reasons, ReasonIncomeUnavailable)
	}
	if receiptsKnown && st.s.CheckingAvailable != nil && st.s.IncomeFunded != nil {
		cushion := *st.s.CheckingAvailable - received
		if net := prior.net(); net != nil && *net < 0 {
			cushion += *net
		}
		st.s.FundingRoom = money(cushion + *st.s.IncomeFunded)
		st.s.NextCycleCarryover = st.s.FundingRoom
	}
}

// computeFollowingBudget applies the same dated-ledger selection to the
// following cycle so the next-cycle income describes that cycle rather than
// an unbounded horizon. Its own card payoff is part of those dues. When that
// payoff has no estimate the total stays unknown; known cash and cycle
// amounts elsewhere are left intact.
func computeFollowingBudget(st *cutState, cycleIncomes []paydayForecast, reserves []statementPayoff, carriedDebt *float64, nextIncomeDate string, scope cycleBudgetScope) {
	cycle := cashFlow{}
	for _, bill := range st.s.Bills {
		amount, outstanding := billCashDebit(bill)
		if !outstanding || bill.Date < scope.start || bill.Date > scope.end {
			continue
		}
		cycle.at(bill.Date).debit(amount)
	}
	for _, income := range cycleIncomes {
		if income.date != scope.payday {
			continue
		}
		day := cycle.at(income.date)
		if income.income == nil {
			day.incomeUnknown = true
		} else {
			day.income += *income.income
		}
	}
	payoffKnown := false
	for _, reserve := range reserves {
		if reserve.date != scope.payoff {
			continue
		}
		payoffKnown = true
		if reserve.amount == nil || (carriedDebt == nil && scope.payoff <= nextIncomeDate) {
			cycle.at(scope.payoff).debit(nil)
			continue
		}
		// A payoff at or just after the next income still carries this cycle's
		// spending. Remove that slice so only genuine next-cycle card spending
		// deducts the following paycheck.
		amount := *reserve.amount
		if carriedDebt != nil && scope.payoff <= nextIncomeDate {
			amount -= *carriedDebt
		}
		cycle.at(scope.payoff).debit(money(amount))
	}
	if !payoffKnown {
		cycle.at(scope.payoff).debit(nil)
	}
	if !scope.known {
		// Without a selected income there is no verified paycheck amount.
		cycle.at(scope.payday).incomeUnknown = true
	}
	st.s.NextCycleIncome = cycle.net()
}
