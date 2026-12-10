package safespending

import (
	"github.com/simhozebs/net-worth-estimator/backend/internal/domain"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

// BuildAtCut forecasts from one factual cut on the paycheck ledger: paycheck
// periods run from each scheduled paycheck through the day before the next,
// serving only from the anchor — the latest received paycheck, or the first
// upcoming one — through the horizon, for cash, timeline, and bills alike.
// The profile supplies the monthly savings goal, split across each calendar
// month's paychecks; a missing profile means a goal of zero.
func BuildAtCut(model *types.FinancialModel, settings *types.SafeSpendingSettings, profile *types.FinancialProfile, factualCut int64) types.SafeSpendingSummary {
	st := buildAtCut(model, settings, profile, factualCut)
	return *st.s
}

// BuildWithRecordedAmounts returns the summary and the recorded amounts
// resolved during the same single evidence pass, keyed by transaction ID.
// Amounts the pass could not resolve are absent from the map, so callers
// keep them unknown instead of inventing a zero. The spending review
// prices its rows from this map so its amounts cannot drift from the
// summary built beside them.
func BuildWithRecordedAmounts(model *types.FinancialModel, settings *types.SafeSpendingSettings, profile *types.FinancialProfile, factualCut int64) (types.SafeSpendingSummary, map[string]float64) {
	st := buildAtCut(model, settings, profile, factualCut)
	amounts := make(map[string]float64, len(st.model.Transactions))
	if st.ctx != nil {
		for _, tx := range st.model.Transactions {
			if amount, ok := st.ctx.latest[tx.ID]; ok {
				amounts[tx.ID] = amount
			}
		}
	}
	return *st.s, amounts
}

func buildAtCut(model *types.FinancialModel, settings *types.SafeSpendingSettings, profile *types.FinancialProfile, factualCut int64) *cutState {
	if settings == nil {
		settings = &types.SafeSpendingSettings{}
	}
	if model == nil {
		model = &types.FinancialModel{}
	}
	st := cashEvidence(model, settings, factualCut)
	st.profile = profile
	today := st.s.CashAsOf
	horizon := domain.AddMonthsClamped(today, 12)

	payoffDay := calendarDay(settings.CardPayoffDay, types.DefaultSafeSpendingPaydayDay)
	// The summary carries the effective selections the server used, so the
	// frontend reads them as the single source instead of recomputing
	// fallbacks. They echo for every summary, even without income.
	st.s.EffectiveCashAccountIDs = sortedSelected(st.selected)
	st.s.EffectiveCardAccountIDs = effectiveCardIDs(model, settings)
	st.s.EffectiveBillScheduleIDs = effectiveBillScheduleIDs(model, st.settings, st.selected)
	st.s.EffectiveIncomeScheduleIDs = effectiveIncomeScheduleIDs(model, st.settings, st.selected)
	st.s.CandidateBillScheduleIDs = candidateBillScheduleIDs(model, st.settings, st.selected)
	st.s.CandidateIncomeScheduleIDs = candidateIncomeScheduleIDs(model, st.settings, st.selected)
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
		}
		// Unlinked occurrences from before the anchor period stay outside
		// the forecast: only in-period occurrences, plus linked or pending
		// evidence, count.
		buildObligations(st, model, settings, horizon, forecasts[0].date)
		statements := buildLedgerStatements(st, payoffDay, horizon, forecasts)
		// Card repayments net the statements above, then leave the served
		// rows: the ledger, cash check and timeline below read direct bills.
		compactCardRepayments(st)
		buildPaycheckLedger(st, forecasts, statements, horizon)
		// Planned purchases are draws on the paycheck ledger; placement reads
		// the base timeline and reapplies accepted draws.
		base := baseCashFlow(st, forecasts, statements, horizon)
		purchaseEvents := applyPurchases(st, statements, base, horizon)
		computeCashCheck(st, statements, forecasts, purchaseEvents)
		computeTimeline(st, forecasts, statements, horizon, purchaseEvents)
		// Later bills stay timeline inputs; the internal bill list keeps
		// only the received period's window: unlinked occurrences from
		// before the anchor period stay out, while linked or barred rows
		// stay exactly as before.
		st.s.Bills = billsThroughReceivedPeriod(st.s.Bills, st.s.PeriodStart, st.periodEnd)
	} else {
		// No ledger paychecks: no placement, but every queued purchase is
		// reported. Planned purchases remain model data; nothing is invented.
		applyPurchases(st, nil, baseCashFlow(st, nil, nil, horizon), horizon)
	}
	if st.s.Cash.DueItems == nil {
		st.s.Cash.DueItems = []types.SafeSpendingDueItem{}
	}
	st.sortReasons()
	return st
}

// billsThroughReceivedPeriod bounds the internal bill rows to the received
// period window: occurrences from the period start, plus any linked or
// barred row dated before it, truncated at periodEnd. Unlinked occurrences
// from before the anchor period stay out of the list.
func billsThroughReceivedPeriod(bills []types.SafeSpendingBill, periodStart, periodEnd string) []types.SafeSpendingBill {
	kept := make([]types.SafeSpendingBill, 0, len(bills))
	for _, bill := range bills {
		if bill.Date < periodStart && bill.TransactionID == nil {
			continue
		}
		kept = append(kept, bill)
	}
	return kept[:sortedBillsThrough(kept, periodEnd)]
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

// PreviousIsoDay returns the UTC calendar day before a validated date. It
// is the one implementation other packages reuse for period arithmetic.
func PreviousIsoDay(date string) string {
	return previousIsoDay(date)
}

func shiftIsoDay(date string, days int) string {
	return domain.FormatIsoDate(domain.MustParseIsoDate(date).AddDate(0, 0, days))
}
