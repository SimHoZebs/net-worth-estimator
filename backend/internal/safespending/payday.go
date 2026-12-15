package safespending

import (
	"time"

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

	payoffDay := calendarDay(settings.CardPayoffDay, types.DefaultCardPayoffDay)
	// The summary carries the effective selections the server used, so the
	// frontend reads them as the single source instead of recomputing
	// fallbacks. They echo for every summary, even without income.
	st.s.EffectiveCashAccountIDs = sortedSelected(st.selected)
	st.s.EffectiveCardAccountIDs = effectiveCardIDs(model, settings)
	st.s.EffectiveBillScheduleIDs = effectiveBillScheduleIDs(model, st.settings, st.selected)
	st.s.EffectiveIncomeScheduleIDs = effectiveIncomeScheduleIDs(model, st.settings, st.selected)
	st.s.CandidateBillScheduleIDs = candidateBillScheduleIDs(model, st.settings, st.selected)
	st.s.CandidateIncomeScheduleIDs = candidateIncomeScheduleIDs(model, st.settings, st.selected)
	st.s.CandidateCardAccountIDs = candidateCardAccountIDs(model)
	st.s.CandidateCashAccountIDs = candidateCashAccountIDs(model, st.latest)
	forecasts, _ := forecastLedgerPaydays(st, today, horizon)
	if len(forecasts) > 0 {
		// forecastLedgerPaydays already trims the forecast to its anchor:
		// the latest paycheck on or before the cash cut, or the first
		// upcoming one when no paycheck has been received yet. It is
		// forecasts[0], computed once here. The window floor is that
		// anchor date, or the cash cut when the anchor is upcoming, so an
		// unlinked bill due before that paycheck stays visible instead of
		// rendering a backwards range.
		st.s.PeriodStart = forecasts[0].date
		if forecasts[0].date > today {
			st.s.PeriodStart = today
		}
		second := ""
		if len(forecasts) > 1 {
			second = forecasts[1].date
		}
		st.periodEnd = receivedPeriodEnd(second, horizon)
		// The next paycheck is the first ledger date after the cash cut:
		// the ledger start itself when no paycheck has been received. A
		// ledger with exactly one paycheck has no next paycheck, so the
		// cash check stays empty.
		nextDate := second
		if forecasts[0].date > today {
			nextDate = forecasts[0].date
		}
		if nextDate != "" {
			next := nextDate
			st.s.NextPaycheck = &next
		}
		// Unlinked occurrences from before the anchor period stay outside
		// the forecast: only in-period occurrences, plus linked or pending
		// evidence, count.
		buildObligations(st, model, settings, horizon)
		statements := buildLedgerStatements(st, payoffDay, horizon, forecasts)
		// Card repayments net the statements above, then leave the served
		// rows: the ledger, cash check and timeline below read direct bills.
		compactCardRepayments(st)
		buildPaycheckLedger(st, forecasts, statements, horizon)
		// The Per-paycheck breakdown's range is ledger semantics, so the
		// ledger owner serves it: the same month-end cutoff the card uses
		// for its itemized bill rows decides whether the latest received
		// paycheck carries a visible bill row into the range.
		st.s.ShownPaychecks = shownPaycheckDates(st.s.Paychecks, firstOfNextMonth(today))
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

// shownPaycheckDates is the Per-paycheck breakdown range over the served
// paycheck ledger: a contiguous slice from the earliest of the first
// paycheck paying an open statement, the default paycheck (the first not
// yet received, or the last published one when all are received), and the
// latest received paycheck when any of its bill rows is visible under
// visibleBefore, through the later of the same inclusions. Closed and
// scheduled statements do not extend the range. An empty visibleBefore
// disables the cutoff, so any served bill row counts.
func shownPaycheckDates(paychecks []types.SafeSpendingPaycheck, visibleBefore string) []string {
	if len(paychecks) == 0 {
		return []string{}
	}
	hasOpen := func(paycheck types.SafeSpendingPaycheck) bool {
		for _, statement := range paycheck.Statements {
			if statement.Kind == "open" {
				return true
			}
		}
		return false
	}
	firstOpen, lastOpen := -1, -1
	defaultIndex := -1
	latestReceived := -1
	for i, paycheck := range paychecks {
		if hasOpen(paycheck) {
			if firstOpen == -1 {
				firstOpen = i
			}
			lastOpen = i
		}
		if !paycheck.Received && defaultIndex == -1 {
			defaultIndex = i
		}
		if paycheck.Received {
			latestReceived = i
		}
	}
	if defaultIndex == -1 {
		defaultIndex = len(paychecks) - 1
	}
	first, last := defaultIndex, defaultIndex
	if firstOpen != -1 {
		first = min(firstOpen, defaultIndex)
		last = max(lastOpen, defaultIndex)
	}
	if latestReceived != -1 {
		visible := false
		for _, bill := range paychecks[latestReceived].Bills {
			if visibleBefore == "" || bill.Date < visibleBefore {
				visible = true
				break
			}
		}
		if visible {
			first = min(first, latestReceived)
			last = max(last, latestReceived)
		}
	}
	dates := []string{}
	for i := first; i <= last; i++ {
		dates = append(dates, paychecks[i].Date)
	}
	return dates
}

// firstOfNextMonth is the first day of the month after date: bill rows dated
// on or after it are outside the month-end display cutoff.
func firstOfNextMonth(date string) string {
	anchor := domain.MustParseIsoDate(date)
	return domain.FormatIsoDate(time.Date(anchor.Year(), anchor.Month()+1, 1, 0, 0, 0, 0, time.UTC))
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
