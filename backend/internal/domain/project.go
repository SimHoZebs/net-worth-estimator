package domain

import (
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

// Deterministic orchestration and evaluator registry. Go is the owner.

// EvaluationRegistry is the process-wide definition registry.
var evaluationRegistryInstance = NewEvaluationRegistry()

func init() {
	evaluationRegistryInstance.Register(financialIndependenceDefinition)
	evaluationRegistryInstance.Register(netWorthThresholdDefinition)
	evaluationRegistryInstance.Register(accountBalanceDefinition)
	evaluationRegistryInstance.Register(transactionFulfillmentDefinition)
	evaluationRegistryInstance.Register(cycleFulfillmentDefinition)
	// Hand each shipped definition's declared wire types to the types
	// table codec, which cannot import this registry, so its OpenAPI
	// schemas can be per-kind. Test-local registries never reach here.
	for _, definition := range evaluationRegistryInstance.definitions {
		types.RegisterEvaluationKindWireTypes(definition.Type, definition.ConfigType, definition.DeterministicType, definition.ProbabilisticType)
	}
}

// ProjectCore is the single composed projection entry point: prepare,
// simulate with links, adapt, and evaluate with an on/off switch. Every
// other entry point delegates to it so no caller can forget links or
// evaluations.
func ProjectCore(model *types.FinancialModel, settings *types.ProjectionRuntimeSettings, overrides types.ModelOverrides, monteCarloSample *types.MonteCarloSample, links []TransferLinkPair, evaluate bool) (*types.ProjectionPath, *types.ProjectionResult, error) {
	prepared, err := PrepareSimulationRequest(model, settings, overrides, monteCarloSample)
	if err != nil {
		return nil, nil, err
	}
	run, err := Simulate(prepared.Request)
	if err != nil {
		return nil, nil, err
	}
	path, baseResult := AdaptSimulationRunWithLinks(prepared, &run, links)
	if !evaluate {
		return path, baseResult, nil
	}
	result := *baseResult
	tables := SelectedModelEvaluations(model, settings)
	result.Evaluations = EvaluateProjectionPath(path, &tables, monteCarloSample)
	return path, &result, nil
}

// ProjectFinancialModel produces the full public projection result.
// Every call prepares, simulates, and evaluates directly. No content
// hashes and no cross-request caches exist: repeat requests recompute.
// Suffix reuse across requests arrives with slice persistence.
func ProjectFinancialModel(model *types.FinancialModel, settings *types.ProjectionRuntimeSettings, overrides types.ModelOverrides, monteCarloSample *types.MonteCarloSample) (*types.ProjectionResult, error) {
	_, result, err := ProjectCore(model, settings, overrides, monteCarloSample, nil, true)
	return result, err
}

// ProjectWithPath produces the evaluator-facing path plus the full public
// result. The unified builder persists both; readers reassemble results
// without recomputing.
func ProjectWithPath(model *types.FinancialModel, settings *types.ProjectionRuntimeSettings, overrides types.ModelOverrides, monteCarloSample *types.MonteCarloSample) (*types.ProjectionPath, *types.ProjectionResult, error) {
	return ProjectCore(model, settings, overrides, monteCarloSample, nil, true)
}

// SelectedModelEvaluations resolves the evaluations to run for one request:
// the model's own tables restricted by the settings' optional instance-ID
// selection. The model is the resolved one — stored for canonical requests,
// the request model otherwise — so evaluation configs always come from a
// validated source and never from the settings copy.
func SelectedModelEvaluations(model *types.FinancialModel, settings *types.ProjectionRuntimeSettings) types.EvaluationTables {
	if model == nil {
		return types.EmptyEvaluationTables()
	}
	var ids []string
	if settings != nil {
		ids = settings.EvaluationIDs
	}
	return model.Evaluations.Selected(ids)
}

// EvaluateProjectionPathOptional runs evaluations with an optional path.
// When path is nil, evaluators that need a projection emit a
// projection-unavailable diagnostic and stay indeterminate.
func EvaluateProjectionPathOptional(path *types.ProjectionPath, evaluations *types.EvaluationTables, monteCarloSample *types.MonteCarloSample) types.EvaluationResultTables {
	if evaluations == nil {
		empty := types.EmptyEvaluationTables()
		evaluations = &empty
	}
	set := NewEvaluationRuntimeSet(evaluations, evaluationRegistryInstance)
	timeline := types.TimelineFromPath(path)
	set.EvaluateDeterministic(&EvaluationInputs{
		Path:             path,
		Timeline:         timeline,
		MonteCarloSample: monteCarloSample,
		DetailLevel:      "detailed",
	})
	collection := set.Result()
	return collection.Evaluations
}

// EvaluateProjectionPath runs every evaluator against a built path. The
// projection entry points share it so stored and computed results attach
// identical evaluation tables.
func EvaluateProjectionPath(path *types.ProjectionPath, evaluations *types.EvaluationTables, monteCarloSample *types.MonteCarloSample) types.EvaluationResultTables {
	if path == nil {
		return EvaluateProjectionPathOptional(nil, evaluations, monteCarloSample)
	}
	return EvaluateProjectionPathOptional(path, evaluations, monteCarloSample)
}
