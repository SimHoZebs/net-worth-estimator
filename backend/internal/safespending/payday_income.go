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
		if prior == nil || (prior.Pending && !tx.Pending) {
			byClaim[*tx.Claim] = tx
		}
	}
	settled := map[types.TransactionClaim]bool{}
	pending := map[types.TransactionClaim]bool{}
	for claim, tx := range byClaim {
		if evidence.Posted(*tx, cut) {
			settled[claim] = true
		} else if tx.Pending {
			pending[claim] = true
		}
	}
	return claimStateResult{byClaim: byClaim, settled: settled, pending: pending}
}

// incomeRules is the single selection of recurring inflows into selected cash.
func incomeRules(st *cutState) []types.Schedule {
	selected := map[string]bool{}
	for _, id := range st.settings.IncomeScheduleIDs {
		selected[id] = true
	}
	rules := []types.Schedule{}
	for _, rule := range st.model.Schedules {
		if !rule.Enabled || !selected[rule.ID] || rule.SourceAccountID != nil {
			continue
		}
		if !slices.ContainsFunc(rule.Destinations, func(id string) bool { return st.selected[id] }) {
			continue
		}
		rules = append(rules, rule)
	}
	return rules
}

type paydayForecast struct {
	date           string
	income         *float64
	receipts       []*incomeReceipt
	receiptUnknown bool
}

// forecastPaydays is the future-only cash-timeline input. A posted claim has
// already entered cash, so it advances the actual next payday instead of
// supplying another inflow. Pending claims cannot establish the amount.
func forecastPaydays(st *cutState, today, payoff string) ([]paydayForecast, bool) {
	return forecastIncome(st, today, today, payoff, false)
}

// forecastCyclePaydays keeps the scheduled funding occurrence in the cycle
// budget even when its posted claim is absent from the future cash timeline.
// Its amount is the recorded actual, not a second scheduled inflow.
func forecastCyclePaydays(st *cutState, windowStart, payoff string) ([]paydayForecast, bool) {
	return forecastIncome(st, windowStart, st.s.CashAsOf, payoff, true)
}

func forecastIncome(st *cutState, windowStart, today, payoff string, includeSettled bool) ([]paydayForecast, bool) {
	rules := incomeRules(st)
	// Expansion inputs are internally derived cut dates, so an error is
	// unreachable; fail closed with no forecast rather than panicking.
	occurrences, err := domain.ResolveOccurrences(rules, nil, windowStart, domain.AddMonthsClamped(today, 12), true)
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
				if !includeSettled {
					continue
				}
				remaining = true
				receipt := st.reconciliation.byTransaction[st.claims.byClaim[claim].ID]
				if receipt == nil {
					known = false
					item.receiptUnknown = true
				} else {
					total += receipt.amount
					item.receipts = append(item.receipts, receipt)
				}
				continue
			}
			if date < today {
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
		return []paydayForecast{{date: payoff}}, false
	}
	sort.Slice(forecasts, func(i, j int) bool { return forecasts[i].date < forecasts[j].date })
	if forecasts[0].income == nil {
		reason(&st.s.Reasons, ReasonIncomeUnavailable)
	}
	return forecasts, true
}

func allDestinationsSelected(destinations []string, selected map[string]bool) bool {
	for _, id := range destinations {
		if !selected[id] {
			return false
		}
	}
	return len(destinations) > 0
}
