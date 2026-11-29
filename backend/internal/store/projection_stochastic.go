package store

import "github.com/simhozebs/net-worth-estimator/backend/internal/types"

// DeterministicProjectionWrite publishes one complete deterministic window
// atomically: the assembled projected rows, transaction events, evaluation
// outputs, evaluation fingerprint, and published revision. The revision guard
// rejects a build whose inputs moved while it ran.
type DeterministicProjectionWrite struct {
	StateID         string
	Revision        int64
	EvaluationsJSON string
	Rows            []types.ProjectionRow
	Events          []ProjectionEvent
	Outputs         []types.EvaluationOutput
}

// StochasticProjectionWrite replaces one published range atomically. The
// revision and dirty guard rejects stale builds. AllowSettingsSync permits the
// first range to replace an unset default count; PreviousTrialCount fences that
// synchronization against a concurrent first publication.
type StochasticProjectionWrite struct {
	StateID            string
	Revision           int64
	TrialCount         int
	Seed               *int64
	EvaluationsJSON    string
	PreviousTrialCount int
	AllowSettingsSync  bool
	Statistics         []types.MonteCarloStatistic
	Outputs            []types.EvaluationOutput
}

// StochasticProjectionRead is a consistent snapshot of one published range.
// ProjectionDates supplies the deterministic timeline used to verify complete
// statistic coverage before the range is served.
type StochasticProjectionRead struct {
	State           types.ProjectionState
	Statistics      []types.MonteCarloStatistic
	ProjectionDates []string
	Outputs         []types.EvaluationOutput
}
