package domain

import (
	"time"

	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

// ObservationKey identifies one checkpoint by account and exact instant.
type ObservationKey struct {
	AccountID  string
	ObservedAt int64
}

// NoopCheckpointKeys returns checkpoints whose raw recorded balance matches
// the actual-only balance immediately before their reset (within float
// tolerance). Persistence uses this exact set so a sub-dollar balance change
// is not mistaken for a no-op.
func NoopCheckpointKeys(model *types.FinancialModel, asOf string) (map[ObservationKey]struct{}, error) {
	instant, day, err := ParseAsOfCut(asOf)
	if err != nil {
		return nil, err
	}
	position, err := prepareFinancePositionAt(model, day, instant, types.ModelOverrides{})
	if err != nil {
		return nil, err
	}
	return position.appliedHistory.noopCheckpointKeys, nil
}

// RecordedBalancesAt returns the actual-only recorded balance per account
// after replaying model events up to instant. Scheduled guesses do not
// move these balances. Checkpoint pruning compares an incoming balance
// against this recorded value with the same tolerance the replay uses for
// no-op resets (see applyHistoryObservation).
func RecordedBalancesAt(model *types.FinancialModel, instant int64) (map[string]float64, error) {
	asOf := time.Unix(instant, 0).UTC().Format(time.RFC3339)
	cutInstant, day, err := ParseAsOfCut(asOf)
	if err != nil {
		return nil, err
	}
	position, err := prepareFinancePositionAt(model, day, cutInstant, types.ModelOverrides{})
	if err != nil {
		return nil, err
	}
	balances := make(map[string]float64, len(position.appliedHistory.state.Balances))
	for accountID, balance := range position.appliedHistory.state.Balances {
		balances[accountID] = balance
	}
	return balances, nil
}
