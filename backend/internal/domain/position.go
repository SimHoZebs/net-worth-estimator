package domain

import (
	"math"
	"time"

	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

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
	captureInstant := int64(0)
	if firstSync, ok := firstBankSyncInstant(model); ok && firstSync > 0 && firstSync <= cutInstant {
		captureInstant = firstSync
	}
	position, err := prepareFinancePositionAtCapture(model, cutDay, cutInstant, overrides, captureInstant)
	if err != nil {
		return nil, err
	}
	netWorth := roundCurrency(ComputeNetWorth(position.state.Balances, position.model.Accounts))
	result := &types.CurrentPosition{
		AsOfDate: asOfDate,
		NetWorth: netWorth,
		Accounts: make([]types.PositionAccount, 0, len(position.model.Accounts)),
	}
	if captureInstant > 0 && position.appliedHistory != nil && position.appliedHistory.captureBalances != nil {
		baselineNetWorth := roundCurrency(ComputeNetWorth(position.appliedHistory.captureBalances, position.model.Accounts))
		result.ChangeSinceFirstSync = netWorthChangeFromBaseline(netWorth, baselineNetWorth, captureInstant)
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

// firstBankSyncInstant is the earliest exact observation instant among
// bank-sync checkpoints, or false when the model carries none.
func firstBankSyncInstant(model *types.FinancialModel) (int64, bool) {
	if model == nil {
		return 0, false
	}
	var firstSync *int64
	for index := range model.Checkpoints {
		checkpoint := &model.Checkpoints[index]
		if checkpoint.Source != "banksync" {
			continue
		}
		instant := CheckpointInstant(*checkpoint)
		if firstSync == nil || instant < *firstSync {
			firstSync = &instant
		}
	}
	if firstSync == nil {
		return 0, false
	}
	return *firstSync, true
}

// netWorthChangeFromBaseline assembles the since-first-sync statistic
// from a current net worth and the baseline recorded at firstSyncInstant.
func netWorthChangeFromBaseline(currentNetWorth, baselineNetWorth float64, firstSyncInstant int64) *types.NetWorthChangeSinceFirstSync {
	amount := roundCurrency(currentNetWorth - baselineNetWorth)
	change := &types.NetWorthChangeSinceFirstSync{
		Amount:           amount,
		BaselineNetWorth: baselineNetWorth,
		Date:             FormatIsoDate(time.Unix(firstSyncInstant, 0).UTC()),
	}
	if baselineNetWorth != 0 {
		fraction := amount / math.Abs(baselineNetWorth)
		change.Fraction = &fraction
	}
	return change
}

// netWorthChangeSinceFirstSync computes the change since the first bank
// sync at or before cutInstant by replaying recorded history to that
// instant. It is the fallback for render paths that carry no captured
// baseline from their preparation replay (stored-result reconstruction);
// prepared reads thread the capture instead of paying this second replay.
// The baseline is the position at the exact instant, so no projection row
// needs to exist on that day. A missing baseline (no bank-sync checkpoint
// at or before the cut, or a failed replay) reports nil rather than
// failing the read that carries it.
func netWorthChangeSinceFirstSync(model *types.FinancialModel, currentNetWorth float64, cutInstant int64, overrides types.ModelOverrides) *types.NetWorthChangeSinceFirstSync {
	firstSync, ok := firstBankSyncInstant(model)
	if !ok || firstSync > cutInstant {
		return nil
	}
	day := FormatIsoDate(time.Unix(firstSync, 0).UTC())
	baseline, err := prepareFinancePositionAt(model, day, firstSync, overrides)
	if err != nil {
		return nil
	}
	baselineNetWorth := roundCurrency(ComputeNetWorth(baseline.state.Balances, baseline.model.Accounts))
	return netWorthChangeFromBaseline(currentNetWorth, baselineNetWorth, firstSync)
}
