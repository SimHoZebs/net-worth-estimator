package projections

import (
	"github.com/danielgtaylor/huma/v2"
	"github.com/simhozebs/net-worth-estimator/backend/internal/authorization"
	"github.com/simhozebs/net-worth-estimator/backend/internal/store"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

type handlerStore interface {
	LoadModel() (*types.FinancialModel, error)
	ListTransferLinks() ([]types.TransferLink, error)
	GetProjectionState() (types.ProjectionState, error)
	InitializeProjectionState(projectionStart, horizonEnd, scopeID, engineVersion string) (types.ProjectionState, error)
	ReadDeterministicProjection(stateID string, revision int64) (*store.ProjectionPayload, []store.ProjectionEvent, bool, error)
	SaveDeterministicProjection(write store.DeterministicProjectionWrite) (bool, error)
	ListEvaluationOutputs(stateID, kind string) ([]types.EvaluationOutput, error)
	SaveStochasticProjection(write store.StochasticProjectionWrite) (bool, error)
	ReadStochasticProjection(stateID, kind string, revision int64, evaluationsJSON string) (*store.StochasticProjectionRead, bool, error)
}

type handler struct {
	store      handlerStore
	resourceID string
	readOnly   bool
}

// Register adds position and projection operations. Every operation is
// classified compute at registration, so the read-only kill switch and
// the per-user write check let them through for read-only contexts. In
// read-only mode the handlers skip the saved-projection path entirely
// (no canonical-state ensure, no publish) and compute inline.
func Register(api huma.API, st handlerStore, resourceID string, readOnly bool) {
	s := &handler{store: st, resourceID: resourceID, readOnly: readOnly}
	compute := huma.NewGroup(api, "/v1")
	computeMetadata := func() map[string]any {
		return map[string]any{authorization.OperationEffectKey: authorization.EffectCompute}
	}
	huma.Register(compute, huma.Operation{
		OperationID: "project-deterministic",
		Method:      "POST",
		Path:        "/projections/deterministic",
		Summary:     "Run a deterministic projection",
		Metadata:    computeMetadata(),
	}, s.projectDeterministic)
	huma.Register(compute, huma.Operation{
		OperationID: "resolve-current-position",
		Method:      "POST",
		Path:        "/position",
		Summary:     "Resolve current balances without a forecast",
		Metadata:    computeMetadata(),
	}, s.currentPosition)
	huma.Register(compute, huma.Operation{
		OperationID: "build-flow-graph",
		Method:      "POST",
		Path:        "/flows",
		Summary:     "Build a time-bounded financial flow graph",
		Metadata:    computeMetadata(),
	}, s.flowGraph)
	huma.Register(compute, huma.Operation{
		OperationID: "project-stochastic",
		Method:      "POST",
		Path:        "/projections/stochastic",
		Metadata:    computeMetadata(),
		// The domain engine validates the model and reports preparation failures
		// as SSE events. Preserve large models and optional/extra JSON fields.
		SkipValidateBody: true,
		MaxBodyBytes:     -1,
		BodyReadTimeout:  -1,
		Responses: map[string]*huma.Response{
			"200": {Description: "Success", Content: map[string]*huma.MediaType{
				"text/event-stream": {Schema: &huma.Schema{Type: "string"}},
			}},
		},
	}, s.stochasticSSE)
}
