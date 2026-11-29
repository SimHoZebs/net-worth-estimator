package types

// Unified projection wire types. Source decides fact versus output.
// Facts use user or banksync. Engine output uses projected.

const (
	TransactionSourceUser      = "user"
	TransactionSourceBankSync  = "banksync"
	TransactionSourceProjected = "projected"
)

// ProviderConnection tracks one bank bridge connection per scope.
type ProviderConnection struct {
	ID           string `json:"id"`
	ProviderKey  string `json:"providerKey"`
	Status       string `json:"status"`
	SyncCursor   string `json:"syncCursor"`
	LastSyncedAt string `json:"lastSyncedAt"`
}

// ProjectionState owns one scope projection build. Dirty is a coarse flag: any
// authoritative write invalidates the whole window and bumps Revision. The
// next canonical request recomputes the full window and publishes atomically.
type ProjectionState struct {
	ID                string `json:"id"`
	ScopeID           string `json:"scopeId"`
	Revision          int64  `json:"revision"`
	PublishedRevision int64  `json:"publishedRevision"`
	Dirty             bool   `json:"dirty"`
	ProjectionStart   string `json:"projectionStart"`
	HorizonEnd        string `json:"horizonEnd"`
	CalendarTimezone  string `json:"calendarTimezone"`
	EngineVersion     string `json:"engineVersion"`
	TrialCount        int    `json:"trialCount"`
	StochasticSeed    *int64 `json:"stochasticSeed,omitempty"`
	// DetEvaluationsJSON and StochEvaluationsJSON record the canonical
	// evaluation tables the stored outputs were built with. A request
	// with different tables bypasses the stored outputs and computes.
	DetEvaluationsJSON   string `json:"detEvaluationsJson"`
	StochEvaluationsJSON string `json:"stochEvaluationsJson"`
}

// MonteCarloStatistic is one per-account (or portfolio, with empty AccountID)
// band summary at one projection date. Statistics are keyed by projection
// state and date, not by a partitioned slice.
type MonteCarloStatistic struct {
	StateID   string  `json:"stateId"`
	AccountID string  `json:"accountId"`
	AsOfAt    string  `json:"asOfAt"`
	P10       float64 `json:"p10"`
	P25       float64 `json:"p25"`
	P50       float64 `json:"p50"`
	P75       float64 `json:"p75"`
	P90       float64 `json:"p90"`
}

// EvaluationOutput is one evaluation result stored in its final wire shape.
// The two JSON columns are the exact payloads the domain produced; reads
// serve them without re-encoding.
type EvaluationOutput struct {
	StateID           string `json:"stateId"`
	Kind              string `json:"kind"`
	InstanceID        string `json:"instanceId"`
	Position          int    `json:"position"`
	Name              string `json:"name"`
	Status            string `json:"status"`
	DiagnosticsJSON   string `json:"diagnosticsJson"`
	BuiltRevision     int64  `json:"builtRevision"`
	DeterministicJSON string `json:"deterministicJson"`
	ProbabilisticJSON string `json:"probabilisticJson"`
}

// UnifiedProjectionDefaults owns assumed defaults for fresh states.
const DefaultProjectionTrialCount = 400

func UnifiedProjectionDefaults() ProjectionState {
	return ProjectionState{
		CalendarTimezone: "UTC",
		EngineVersion:    "v2",
		TrialCount:       DefaultProjectionTrialCount,
	}
}
