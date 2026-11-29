package store

import "github.com/simhozebs/net-worth-estimator/backend/internal/types"

// ProjectionStore owns deterministic and stochastic projection artifacts for
// one user scope. Generated rows stay separate from canonical model reads.
type ProjectionStore interface {
	ModelReader
	TransferLinkReader
	GetProjectionState() (types.ProjectionState, error)
	SaveProjectionState(state types.ProjectionState) (types.ProjectionState, error)
	// InitializeProjectionState version-stamps the state and freezes the
	// canonical window once. Conditional updates make concurrent first
	// requests idempotent.
	InitializeProjectionState(projectionStart, horizonEnd, scopeID, engineVersion string) (types.ProjectionState, error)
	MarkProjectionDirty(dirtyFrom int64) (types.ProjectionState, error)
	PublishProjection(revision int64) (types.ProjectionState, error)
	ListProjectionSlices() ([]types.ProjectionSlice, error)
	SaveProjectionSlice(slice types.ProjectionSlice) (types.ProjectionSlice, error)
	DeleteProjectionSlicesFrom(fromAt int64) error
	ListMonteCarloStatistics(sliceID string) ([]types.MonteCarloStatistic, error)
	SaveMonteCarloStatistics(stats []types.MonteCarloStatistic) error
	DeleteMonteCarloStatistics(sliceIDs []string) error
	// SaveStochasticProjection replaces statistics, evaluation outputs, and the
	// completion fingerprint in one revision-guarded transaction. It reports
	// false when the model revision, dirty marker, or frozen range settings no
	// longer match, leaving the previously published range untouched.
	SaveStochasticProjection(write StochasticProjectionWrite) (bool, error)
	// ReadStochasticProjection reads state, slices, statistics, evaluation
	// outputs, and projected dates from one snapshot. It serves only a clean,
	// published revision with the requested evaluation fingerprint.
	ReadStochasticProjection(stateID, kind string, revision int64, evaluationsJSON string) (*StochasticProjectionRead, bool, error)
	// SaveGeneratedTransactions replaces every touched slice's stored
	// engine-output transactions atomically. Generated rows never enter
	// model reads: every model query filters them by null slice.
	SaveGeneratedTransactions(rows []GeneratedTransaction) error
	// SaveDeterministicEvaluations records the deterministic evaluation
	// fingerprint for one revision without touching revision or dirty
	// bookkeeping. Reports false when a newer write already moved the
	// revision, so the caller can skip publishing a stale build.
	SaveDeterministicEvaluations(stateID string, revision int64, evalJSON string) (bool, error)
	ListGeneratedTransactions(sliceIDs []string) ([]GeneratedTransaction, error)
	DeleteGeneratedTransactions(sliceIDs []string) error
	SaveProjectionRows(rows []ProjectionRowPayload) error
	ListProjectionRows(sliceIDs []string) ([]ProjectionRowPayload, error)
	DeleteProjectionRows(sliceIDs []string) error
	// Evaluation outputs are one user-scoped table keyed by state, kind, and
	// instance. Both JSON payload columns are the domain's final wire bytes;
	// reads return them unchanged. Kind separates deterministic and stochastic
	// builds.
	SaveEvaluationOutputs(stateID, kind string, outputs []types.EvaluationOutput, builtRevision int64) error
	ListEvaluationOutputs(stateID, kind string) ([]types.EvaluationOutput, error)
}
