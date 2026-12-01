package safespending

import "github.com/simhozebs/net-worth-estimator/backend/internal/cardstatements"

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
func cycleScopes(cycleDay, payoffDay int, start, reset string, incomes []paydayForecast, incomeScheduleKnown bool) (cycleBudgetScope, cycleBudgetScope) {
	end := previousIsoDay(reset)
	current := cycleBudgetScope{start: start, end: end, payoff: cardstatements.NextClosingAfter(payoffDay, end)}
	current.payday, current.known = fundingDate(incomes, incomeScheduleKnown, current.payoff)

	followingStart := reset
	followingEnd := previousIsoDay(cardstatements.NextClosingAfter(cycleDay, followingStart))
	following := cycleBudgetScope{start: followingStart, end: followingEnd, payoff: cardstatements.NextClosingAfter(payoffDay, followingEnd)}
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

// computeCycleBudget derives the paycheck-funded amounts from the cycle and
// prior views of the shared cash ledger. Settled cycle paychecks, active-cycle
// income already in cash, and pending income counted once like posted are
// removed before earlier deficits are applied, so they can offset commitments
// without their surplus raising the cushion. The following cycle's funding
// receipt is also removed because that budget adds it back. An unknown
// income, bill, or payoff leaves the dependent total unknown.
func computeCycleBudget(st *cutState, ledger *cashLedger, cycleIncomes []paydayForecast, scope, following cycleBudgetScope) {
	cycle := ledger.flow(viewCycle)
	prior := ledger.flow(viewPrior)
	accountedReceipts := []*incomeReceipt{}
	receiptsKnown := true
	for _, income := range cycleIncomes {
		if income.date <= scope.payday || (following.known && income.date == following.payday) {
			accountedReceipts = append(accountedReceipts, income.receipts...)
			receiptsKnown = receiptsKnown && !income.receiptUnknown
		}
	}
	// Active-cycle income is already in cash even without a claim, pending
	// counts once like posted. Exact scheduled receipts above remain the
	// single deduction for the same transaction.
	received := st.reconciliation.received(accountedReceipts)
	receiptsKnown = receiptsKnown && !st.reconciliation.unknown
	// IncomeFunded and the after-goal amount do not depend on cash evidence.
	st.s.IncomeFunded = cycle.net()
	if st.s.IncomeFunded != nil {
		st.s.SavingsAllowance = money(*st.s.IncomeFunded - st.settings.SavingsTarget)
	}
	// FundingRoom starts with observed cash after removing receipts already
	// represented in this cycle's income ledger or available checkpoint. Earlier
	// income can offset an earlier deficit, but a positive earlier flow cannot
	// lift the cushion. Only positive adjusted cash adds to the budget.
	// Cash shortages remain visible in the dated cash forecast.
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
		floored := max(0, cushion)
		st.s.FundingRoom = money(floored + *st.s.IncomeFunded)
		st.s.CashCushion = money(*st.s.FundingRoom - *st.s.IncomeFunded)
		st.s.NextCycleCarryover = st.s.FundingRoom
	}
}

// computeFollowingBudget derives next-cycle income from the following view of
// the shared ledger. Its own card payoff is part of those dues. When that
// payoff has no estimate the total stays unknown; known cash and cycle amounts
// elsewhere are left intact.
func computeFollowingBudget(st *cutState, ledger *cashLedger) {
	st.s.NextCycleIncome = ledger.flow(viewFollowing).net()
}
