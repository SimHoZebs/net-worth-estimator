package domain

import "github.com/simhozebs/net-worth-estimator/backend/internal/types"

// ResolveCurrentPosition uses the same historical preparation as projections,
// but never simulates future events, executes forecast evaluations, or
// validates forecast evaluation configuration.
// asOfDate is a "YYYY-MM-DD" date (inclusive end of that UTC day) or an RFC 3339 timestamp for an
// exact cut: only events and observations at or before the cut apply, so
// an 11:00 actual never affects a 10:00 balance. Balances replay recorded
// actuals only: the latest applicable checkpoint plus later transaction
// effects. The latest observation and its timestamp travel separately,
// identical to the projection baseline at the same cut.
func ResolveCurrentPosition(model *types.FinancialModel, asOfDate string, overrides types.ModelOverrides) (*types.CurrentPosition, error) {
	cutInstant, cutDay, err := ParseAsOfCut(asOfDate)
	if err != nil {
		return nil, &SimulationPreparationError{Issues: []types.ModelValidationIssue{{
			Severity: types.SeverityError,
			Code:     "settings.projection-start.format",
			Message:  err.Error(),
			Path:     []any{"asOfDate"},
		}}}
	}
	position, err := prepareFinancePositionAt(model, cutDay, cutInstant, overrides)
	if err != nil {
		return nil, err
	}
	result := &types.CurrentPosition{
		AsOfDate: asOfDate,
		NetWorth: roundCurrency(ComputeNetWorth(position.state.Balances, position.model.Accounts)),
		Accounts: make([]types.PositionAccount, 0, len(position.model.Accounts)),
	}
	for _, account := range position.model.Accounts {
		row := types.PositionAccount{
			UnroundedBalance: position.state.Balances[account.ID],
			AccountID:        account.ID,
			Balance:          roundCurrency(position.state.Balances[account.ID]),
		}
		if observed, ok := position.appliedHistory.latestObserved[account.ID]; ok {
			// Observed and available balances are served cent-rounded like
			// every other wire amount; the exact replayed balance above
			// stays available internally as UnroundedBalance.
			observedBalance := roundCurrency(observed.Balance)
			observedInstant := CheckpointInstant(observed)
			row.ObservedBalance = &observedBalance
			row.ObservedAt = &observedInstant
			if observed.AvailableBalance != nil {
				availableBalance := roundCurrency(*observed.AvailableBalance)
				row.AvailableBalance = &availableBalance
			}
		}
		result.Accounts = append(result.Accounts, row)
	}
	return result, nil
}
