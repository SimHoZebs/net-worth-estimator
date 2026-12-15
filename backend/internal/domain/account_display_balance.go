package domain

import "github.com/simhozebs/net-worth-estimator/backend/internal/types"

// The visible loan reaches a balance target only when its complete balance
// does. Paying principal alone cannot mark outstanding interest as paid off.
func evaluateDisplayAccountBalanceTimeline(timeline *types.EvaluationTimeline, display *types.AccountDisplay, target float64) ReachedDatePathResult {
	if timeline == nil {
		return ReachedDatePathResult{}
	}
	firstProjectedDate := (*string)(nil)
	for _, row := range timeline.Rows {
		if row.IsHistorical {
			continue
		}
		date := string(row.Date)
		if firstProjectedDate == nil {
			firstProjectedDate = &date
		}
		// Cent comparison over rounded parts: the displayed loan balance is
		// the sum of the rounded component balances.
		total, complete := 0.0, true
		for _, component := range display.Components {
			balance, present := accountBalanceInRow(&row, component.AccountID)
			if !present {
				complete = false
				break
			}
			total += roundCurrency(balance)
		}
		if complete && roundCurrency(total) >= roundCurrency(target) {
			date := string(row.Date)
			return ReachedDatePathResult{
				AlreadyMet:       firstProjectedDate != nil && date == *firstProjectedDate,
				Reached:          true,
				FirstReachedDate: &date,
			}
		}
	}
	return ReachedDatePathResult{}
}
