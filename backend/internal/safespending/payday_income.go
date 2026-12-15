package safespending

import (
	"slices"
	"sort"

	"github.com/simhozebs/net-worth-estimator/backend/internal/domain"
	"github.com/simhozebs/net-worth-estimator/backend/internal/evidence"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

// claimState indexes one winning transaction per exact occurrence at the cut.
// A posted settlement always wins over an authorization, regardless of input
// order. The winning transaction and the settled/pending sets are derived
// together so obligations, paydays, and statement replay cannot drift.
type claimStateResult struct {
	byClaim map[types.TransactionClaim]*types.Transaction
	settled map[types.TransactionClaim]bool
	pending map[types.TransactionClaim]bool
}

func claimState(model *types.FinancialModel, cut int64) claimStateResult {
	byClaim := map[types.TransactionClaim]*types.Transaction{}
	for i := range model.Transactions {
		tx := &model.Transactions[i]
		if tx.Claim == nil || !evidence.RecordedByCut(*tx, cut) {
			continue
		}
		prior := byClaim[*tx.Claim]
		// Evidence rows only: not settled means pending, so a settled row
		// always wins the occurrence over an authorization.
		if prior == nil || (!domain.SettledParticipates(*prior) && domain.SettledParticipates(*tx)) {
			byClaim[*tx.Claim] = tx
		}
	}
	settled := map[types.TransactionClaim]bool{}
	pending := map[types.TransactionClaim]bool{}
	for claim, tx := range byClaim {
		if evidence.Posted(*tx, cut) {
			settled[claim] = true
		} else if !domain.SettledParticipates(*tx) {
			pending[claim] = true
		}
	}
	return claimStateResult{byClaim: byClaim, settled: settled, pending: pending}
}

// incomeRules is the single selection of recurring inflows into selected cash.
func incomeRules(st *cutState) []types.Schedule {
	return effectiveIncomes(st.model.Schedules, st.selected, st.settings.IncomeScheduleIDs)
}

// eligibleIncomes is the Configure candidate set: enabled schedules with
// no source account and at least one destination that is a selected cash
// account. Selection never changes eligibility.
func eligibleIncomes(rules []types.Schedule, selected map[string]bool) []types.Schedule {
	all := []types.Schedule{}
	for _, rule := range rules {
		if !rule.Enabled || rule.SourceAccountID != nil {
			continue
		}
		if !slices.ContainsFunc(rule.Destinations, func(id string) bool { return selected[id] }) {
			continue
		}
		all = append(all, rule)
	}
	return all
}

// effectiveIncomes keeps every eligible income schedule when the stored
// selection is automatic (null); an explicit list is authoritative:
// choosing no income means no income, and unknown ids select nothing
// instead of falling back to the full set.
func effectiveIncomes(rules []types.Schedule, selected map[string]bool, stored []string) []types.Schedule {
	all := eligibleIncomes(rules, selected)
	if stored == nil {
		return all
	}
	chosen := []types.Schedule{}
	for _, rule := range all {
		if slices.Contains(stored, rule.ID) {
			chosen = append(chosen, rule)
		}
	}
	return chosen
}

type paydayForecast struct {
	date    string
	income  *float64
	claimed bool
}

// forecastLedgerPaydays resolves the scheduled paycheck occurrences the
// ledger serves: from the anchor — the latest paycheck on or before today,
// or the first upcoming one when none has been received — through the
// 12-month horizon. The wider expansion below only locates that anchor;
// occurrences before it are dropped before returning. A paycheck is a
// scheduled occurrence of a selected income schedule, using the recorded
// actual once it is claimed; pending counts like posted. A past occurrence
// without a claim still funds its period at its scheduled amount. An
// unresolvable scheduled amount leaves that paycheck unknown.
func forecastLedgerPaydays(st *cutState, today, horizon string) ([]paydayForecast, bool) {
	rules := incomeRules(st)
	// Expansion inputs are internally derived cut dates, so an error is
	// unreachable; fail closed with no forecast rather than panicking.
	occurrences, err := domain.ResolveOccurrences(rules, nil, shiftIsoDay(domain.AddMonthsClamped(today, -12), -1), horizon, true)
	if err != nil {
		return nil, false
	}
	var forecasts []paydayForecast
	for date, rows := range occurrences.ByDate {
		item := paydayForecast{date: date}
		total := 0.0
		known, remaining := true, false
		for _, row := range rows {
			claim := types.TransactionClaim{ScheduleID: row.Rule.ID, OccurrenceDate: date}
			// A pending claim counts like a posted one for calculation: the
			// shared reconciled receipt funds this occurrence once instead of
			// a scheduled estimate; display and stored pending status are
			// unchanged.
			if st.claims.settled[claim] || st.claims.pending[claim] {
				remaining = true
				item.claimed = true
				receipt := st.paycheckReceipts.byTransaction[st.claims.byClaim[claim].ID]
				if receipt == nil {
					known = false
				} else {
					total += receipt.amount
				}
				continue
			}
			remaining = true
			amount, err := st.ctx.resolve(row, date)
			if err != nil || amount < 0 || !allDestinationsSelected(row.Rule.Destinations, st.selected) {
				known = false
			} else {
				total += amount
			}
		}
		if remaining {
			if known {
				item.income = money(total)
			}
			forecasts = append(forecasts, item)
		}
	}
	if len(forecasts) == 0 {
		reason(&st.s.Reasons, ReasonPaydayUnavailable)
		return nil, false
	}
	sort.Slice(forecasts, func(i, j int) bool { return forecasts[i].date < forecasts[j].date })
	// Serve only from the anchor onward: the latest received paycheck, or
	// the first upcoming one (index 0) when every occurrence is future.
	anchor := 0
	for i := range forecasts {
		if forecasts[i].date <= today {
			anchor = i
		}
	}
	return forecasts[anchor:], true
}

// forecastTimelinePaydays is the future-only cash-timeline input. A claimed
// occurrence has already entered cash, so it never supplies another inflow;
// only future unclaimed paychecks add to the timeline.
func forecastTimelinePaydays(forecasts []paydayForecast, today, horizon string) []paydayForecast {
	future := []paydayForecast{}
	for _, item := range forecasts {
		if item.claimed || item.date < today || item.date > horizon {
			continue
		}
		future = append(future, item)
	}
	return future
}

func allDestinationsSelected(destinations []string, selected map[string]bool) bool {
	for _, id := range destinations {
		if !selected[id] {
			return false
		}
	}
	return len(destinations) > 0
}
