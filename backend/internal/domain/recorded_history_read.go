package domain

import "github.com/simhozebs/net-worth-estimator/backend/internal/types"

// RecordedHistoryRead is the read-only result of one canonical recorded-history
// application. It carries values only: no SimulationState, transition runtime,
// or mutable balance map escapes the domain. Callers read through accessors so
// shared recorded-history evidence cannot be rewritten after the read.
type RecordedHistoryRead struct {
	balances map[string]float64
	observed map[string]types.Checkpoint
}

// ApplyRecordedHistoryAt applies recorded history through an exact cut with the
// same chronological application that current position and projection
// preparation use. asOfDate is a YYYY-MM-DD day-close cut or an RFC 3339 exact
// instant. The returned view is read-only.
func ApplyRecordedHistoryAt(model *types.FinancialModel, asOfDate string, overrides types.ModelOverrides) (RecordedHistoryRead, error) {
	cutInstant, cutDay, err := ParseAsOfCut(asOfDate)
	if err != nil {
		return RecordedHistoryRead{}, err
	}
	position, err := prepareFinancePositionAt(model, cutDay, cutInstant, overrides)
	if err != nil {
		return RecordedHistoryRead{}, err
	}
	observed := make(map[string]types.Checkpoint, len(position.appliedHistory.latestObserved))
	for id, checkpoint := range position.appliedHistory.latestObserved {
		observed[id] = checkpoint
	}
	return RecordedHistoryRead{balances: SnapshotBalances(position.state.Balances), observed: observed}, nil
}

// Balance reports the authoritative recorded balance of one account at the cut.
func (r RecordedHistoryRead) Balance(accountID string) (float64, bool) {
	balance, ok := r.balances[accountID]
	return balance, ok
}

// Observation reports the latest checkpoint at or before the cut for one
// account. The checkpoint is a value copy; mutating it cannot affect the read.
func (r RecordedHistoryRead) Observation(accountID string) (types.Checkpoint, bool) {
	checkpoint, ok := r.observed[accountID]
	return checkpoint, ok
}
