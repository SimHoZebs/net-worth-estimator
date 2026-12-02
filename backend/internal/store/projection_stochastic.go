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
// revision and dirty guard rejects stale builds. The stored trial count,
// seed, and evaluation fingerprint record the last published build; a
// request with different parameters rebuilds and replaces them.
type StochasticProjectionWrite struct {
	StateID         string
	Revision        int64
	TrialCount      int
	Seed            *int64
	EvaluationsJSON string
	Statistics      []types.MonteCarloStatistic
	Outputs         []types.EvaluationOutput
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
