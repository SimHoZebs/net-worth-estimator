package types

// Unified projection wire types.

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
		EngineVersion:    "v3",
		TrialCount:       DefaultProjectionTrialCount,
	}
}
