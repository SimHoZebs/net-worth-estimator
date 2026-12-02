package safespending

import (
	"sort"

	"github.com/simhozebs/net-worth-estimator/backend/internal/cardstatements"
	"github.com/simhozebs/net-worth-estimator/backend/internal/domain"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

// BuildAtCut forecasts from one factual cut, with independent reset, income
// and card payoff dates.
func BuildAtCut(model *types.FinancialModel, settings *types.SafeSpendingSettings, factualCut int64) types.SafeSpendingSummary {
	return BuildAtCutWithTransactionCategories(model, settings, factualCut, nil)
}

// BuildAtCutWithTransactionCategories adds the editable category sidecar as
// receipt evidence without changing the canonical financial model.
func BuildAtCutWithTransactionCategories(model *types.FinancialModel, settings *types.SafeSpendingSettings, factualCut int64, categories map[string]types.TransactionCategory) types.SafeSpendingSummary {
	if settings == nil {
		settings = &types.SafeSpendingSettings{}
	}
	if model == nil {
		model = &types.FinancialModel{}
	}
	st := cashEvidenceWithCategories(model, settings, factualCut, categories)
	today := st.s.CashAsOf
	cycleDay := calendarDay(settings.CycleStartDay, types.DefaultSafeSpendingCycleStartDay)
	st.s.CycleReset = cardstatements.NextClosingAfter(cycleDay, today)
	st.s.NextCycleEnd = previousIsoDay(cardstatements.NextClosingAfter(cycleDay, st.s.CycleReset))
	st.s.DaysUntilReset = int(domain.MustParseIsoDate(st.s.CycleReset).Sub(domain.MustParseIsoDate(today)).Hours() / 24)

	payoffDay := calendarDay(settings.CardPayoffDay, types.DefaultSafeSpendingPaydayDay)
	payoff := cardstatements.NextClosingAfter(payoffDay, previousIsoDay(today))
	nextPayoff := cardstatements.NextClosingAfter(payoffDay, payoff)
	st.s.PayoffDate = payoff
	st.s.PaymentPeriodStart = nextIsoDay(cardstatements.LastClosingBefore(payoffDay, payoff))
	incomes, _ := forecastPaydays(st, today, payoff)
	cycleIncomes, cycleIncomeScheduleKnown := forecastCyclePaydays(st, st.cycleStart, payoff)
	// Funding boundaries and the forecast horizon keep scheduled occurrences
	// even when an early posted claim removes them from the future cash timeline.
	boundaryIncomes := cycleIncomes[sort.Search(len(cycleIncomes), func(i int) bool {
		return cycleIncomes[i].date >= today
	}):]
	cycle, following := cycleScopes(cycleDay, payoffDay, st.cycleStart, st.s.CycleReset, cycleIncomes, cycleIncomeScheduleKnown)
	st.s.CycleStart, st.s.CycleEnd = cycle.start, cycle.end
	if cycle.known {
		st.s.CycleFundingPayday = &cycle.payday
	}

	// The payment period owns the ledger. An unlinked bill from an earlier
	// period is outside its scope, not an unpaid obligation to carry forward.
	nextIncomeDate := nextPayoff
	horizon := max(nextPayoff, st.s.NextCycleEnd)
	if len(boundaryIncomes) > 1 {
		// Keep the second scheduled funding boundary even when the first
		// paycheck posts early and drops out of the future-only cash timeline.
		nextIncomeDate = boundaryIncomes[1].date
		horizon = max(horizon, nextIncomeDate)
		for _, income := range boundaryIncomes[2:] {
			if income.date > horizon {
				// Include the bills owned by the final included paycheck, but
				// stop before a paycheck belonging to a later funding period.
				horizon = previousIsoDay(income.date)
				break
			}
		}
	}
	// The summary carries the effective selections the server used, so the
	// frontend reads them as the single source instead of recomputing
	// fallbacks.
	st.s.EffectiveCashAccountIDs = sortedSelected(st.selected)
	st.s.EffectiveCardAccountIDs = effectiveCardIDs(model, settings)
	st.s.EffectiveBillScheduleIDs = effectiveBillScheduleIDs(model, st.settings, st.selected)
	buildObligations(st, model, settings, st.s.PaymentPeriodStart, horizon)
	firstReserve := buildStatements(st, payoff)

	payoffs := []string{payoff}
	for date := nextPayoff; date <= horizon; date = cardstatements.NextClosingAfter(payoffDay, date) {
		payoffs = append(payoffs, date)
	}
	// The following cycle needs its own card liability. Extend only the
	// statement horizon so its payoff is estimated instead of assumed zero.
	if following.payoff > payoffs[len(payoffs)-1] {
		payoffs = append(payoffs, following.payoff)
	}
	reserves, carriedDebt, outsideHorizonDebt := followingStatementReserves(st, payoffs, nextIncomeDate, firstReserve)
	computeForecast(st, incomes, cycleIncomes, nextIncomeDate, horizon, reserves, carriedDebt, outsideHorizonDebt, cycle, following)
	computePaymentProgress(st)
	// Later bills are timeline inputs, not the upcoming payment ledger.
	st.s.Bills = st.s.Bills[:sortedBillsThrough(st.s.Bills, payoff)]
	st.sortReasons()
	return *st.s
}

func calendarDay(value, fallback int) int {
	if value >= 1 && value <= 31 {
		return value
	}
	return fallback
}

func nextIsoDay(date string) string {
	return domain.FormatIsoDate(domain.MustParseIsoDate(date).AddDate(0, 0, 1))
}

func previousIsoDay(date string) string {
	return domain.FormatIsoDate(domain.MustParseIsoDate(date).AddDate(0, 0, -1))
}
