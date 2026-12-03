package safespending

import (
	"github.com/simhozebs/net-worth-estimator/backend/internal/domain"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

// BuildAtCut forecasts from one factual cut on the paycheck ledger: paycheck
// periods run from each scheduled paycheck through the day before the next,
// starting with the latest received paycheck.
func BuildAtCut(model *types.FinancialModel, settings *types.SafeSpendingSettings, factualCut int64) types.SafeSpendingSummary {
	if settings == nil {
		settings = &types.SafeSpendingSettings{}
	}
	if model == nil {
		model = &types.FinancialModel{}
	}
	st := cashEvidence(model, settings, factualCut)
	today := st.s.CashAsOf
	horizon := domain.AddMonthsClamped(today, 12)

	payoffDay := calendarDay(settings.CardPayoffDay, types.DefaultSafeSpendingPaydayDay)
	// The summary carries the effective selections the server used, so the
	// frontend reads them as the single source instead of recomputing
	// fallbacks. They echo for every summary, even without income.
	st.s.EffectiveCashAccountIDs = sortedSelected(st.selected)
	st.s.EffectiveCardAccountIDs = effectiveCardIDs(model, settings)
	st.s.EffectiveBillScheduleIDs = effectiveBillScheduleIDs(model, st.settings, st.selected)
	forecasts, _ := forecastLedgerPaydays(st, today, horizon)
	if len(forecasts) > 0 {
		// The ledger starts with the latest paycheck on or before the
		// cash cut, or with the first upcoming one when no paycheck has
		// been received yet. The bills window still starts at the cash
		// cut then, so an unlinked bill due before that paycheck stays
		// visible instead of rendering a backwards range.
		first := 0
		for i := range forecasts {
			if forecasts[i].date <= today {
				first = i
			}
		}
		st.s.PeriodStart = forecasts[first].date
		if forecasts[first].date > today {
			st.s.PeriodStart = today
		}
		second := ""
		if first+1 < len(forecasts) {
			second = forecasts[first+1].date
		}
		st.periodEnd = receivedPeriodEnd(second, horizon)
		// The next paycheck is the first ledger date after the cash cut:
		// the ledger start itself when no paycheck has been received.
		nextDate := second
		if forecasts[first].date > today {
			nextDate = forecasts[first].date
		}
		if nextDate != "" {
			next := nextDate
			st.s.NextPaycheck = &next
			st.s.Cash.NextPaycheck = &next
		}
		// Unlinked occurrences from an earlier period stay outside the
		// forecast: only the received period's own occurrences, plus linked
		// or pending evidence, count.
		buildObligations(st, model, settings, horizon)
		statements := buildLedgerStatements(st, payoffDay, horizon, forecasts[first:])
		// Card repayments net the statements above, then leave the served
		// rows: the ledger, cash check and timeline below read direct bills.
		compactCardRepayments(st)
		buildPaycheckLedger(st, forecasts[first:], statements, horizon)
		// Planned purchases are draws on the paycheck ledger; placement reads
		// the base timeline and reapplies accepted draws.
		base := baseCashFlow(st, forecasts, statements, horizon)
		purchaseEvents := applyPurchases(st, statements, base, horizon)
		computeCashCheck(st, statements, forecasts, purchaseEvents)
		computeTimeline(st, forecasts, statements, horizon, purchaseEvents)
		// Later bills are timeline inputs, not the first period's ledger.
		st.s.Bills = st.s.Bills[:sortedBillsThrough(st.s.Bills, st.periodEnd)]
		computePaymentProgress(st)
	} else {
		// No ledger paychecks: no placement, but every queued purchase is
		// reported. Planned purchases remain model data; nothing is invented.
		applyPurchases(st, nil, baseCashFlow(st, nil, nil, horizon), horizon)
	}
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

func shiftIsoDay(date string, days int) string {
	return domain.FormatIsoDate(domain.MustParseIsoDate(date).AddDate(0, 0, days))
}
