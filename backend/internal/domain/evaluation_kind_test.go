package domain

import (
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

// Rerunning the base simulation must NOT be the default: the Simulator flag
// alone grants permission, and readers keep it false.

func TestEvaluationKindIsExplicit(t *testing.T) {
	if (&Evaluator{}).IsSimulator() {
		t.Fatal("zero-value definition must be a reader")
	}
	if !(&Evaluator{Simulator: true}).IsSimulator() {
		t.Fatal("simulator flag must grant simulation permission")
	}
}

func TestEvaluationRegistryRejectsDuplicateType(t *testing.T) {
	registry := NewEvaluationRegistry()
	registry.Register(&Evaluator{Type: "duplicate", Name: "first", References: noReferences, RewriteReferences: rewriteNoReferences})
	defer func() {
		if recover() == nil {
			t.Fatal("duplicate registration must panic")
		}
	}()
	registry.Register(&Evaluator{Type: "duplicate", Name: "second", References: noReferences, RewriteReferences: rewriteNoReferences})
}

func TestEvaluationRegistryRejectsMissingReferenceHooks(t *testing.T) {
	registry := NewEvaluationRegistry()
	defer func() {
		if recover() == nil {
			t.Fatal("registration without reference hooks must panic")
		}
	}()
	registry.Register(&Evaluator{Type: "hookless", Name: "hookless"})
}

func TestEvaluationRegistryClassifiesShippedDefinitions(t *testing.T) {
	for _, entry := range types.EvaluationTypeOrder {
		definition, ok := evaluationRegistryInstance.Get(entry)
		if !ok {
			t.Fatalf("missing shipped definition for %s", entry)
		}
		switch entry {
		case types.EvaluationTypeFinancialIndependence:
			if !definition.IsSimulator() {
				t.Fatalf("%s must be an explicit simulator", entry)
			}
		default:
			if definition.IsSimulator() {
				t.Fatalf("%s must be a reader", entry)
			}
		}
	}
}

type cannedResult struct{ value float64 }

func (r *cannedResult) ToJSON() types.JsonValue { return map[string]any{"value": r.value} }

func kindTestPath(t *testing.T) *types.ProjectionPath {
	t.Helper()
	floor := 0.0
	model := &types.FinancialModel{
		Accounts:    []types.Account{{ID: "cash", Name: "Cash", Kind: types.AccountKindCash, MinBalance: &floor, Enabled: true, Display: types.PassthroughDisplay("cash", "Cash")}},
		Evaluations: types.EmptyEvaluationTables(),
	}
	settings := &types.ProjectionRuntimeSettings{FallbackProjectionStartDate: "2026-02-01", HorizonYears: 1}
	path, _, err := ProjectRawFinancialModel(model, settings, types.EmptyModelOverrides(), nil)
	if err != nil {
		t.Fatal(err)
	}
	return path
}

func TestReaderEvaluationCannotResimulate(t *testing.T) {
	path := kindTestPath(t)
	oldTries, oldPause := resimGuardTries, resimGuardPause
	resimGuardTries, resimGuardPause = 3, time.Millisecond
	defer func() { resimGuardTries, resimGuardPause = oldTries, oldPause }()
	resimulating := &Evaluator{
		Type: "test-resimulate",
		Name: "test resimulate",
		// Reader subtype: resimulation is refused by the guard.
		ParseConfig:       func(config any) (any, error) { return config, nil },
		References:        noReferences,
		RewriteReferences: rewriteNoReferences,
		EvaluatePath: func(ctx *EvaluationContext, _ any) (PathResult, error) {
			if _, err := Simulate(types.SimulationRequest{}); err != nil {
				return nil, err
			}
			return &cannedResult{}, nil
		},
		CreateAccumulator: func(any, PathResult) (Accumulator, error) { return nil, nil },
		Accumulate:        func(Accumulator, PathResult) error { return nil },
		Finalize:          func(Accumulator) (types.JsonValue, error) { return nil, nil },
		Status:            func(PathResult, types.JsonValue) types.EvaluationResultStatus { return types.StatusSatisfied },
	}
	registry := NewEvaluationRegistry()
	registry.Register(resimulating)
	// Drive the runtime directly: ParseConfig then guarded EvaluatePath.
	parsed, err := resimulating.ParseConfig(map[string]any{})
	if err != nil {
		t.Fatal(err)
	}
	set := &EvaluationRuntimeSet{runtimes: []*instanceRuntime{{
		evaluationType: resimulating.Type,
		configuredRaw:  parsed,
		instanceID:     "resim",
		name:           "resim",
		definition:     resimulating,
	}}}
	set.EvaluateDeterministic(&EvaluationContext{Path: path})
	runtime := set.runtimes[0]
	if runtime.deterministic != nil {
		t.Fatal("reader resimulation must not produce a result")
	}
	found := false
	for _, diagnostic := range runtime.diagnostics {
		if diagnostic.Code == "evaluation-runtime-error" && strings.Contains(diagnostic.Message, "must not rerun the base simulation") {
			found = true
		}
	}
	if !found {
		t.Fatalf("reader resimulation must report a reader violation, got %+v", runtime.diagnostics)
	}
}

func TestResimulationGuardToleratesBriefCrossRequestOverlap(t *testing.T) {
	oldTries, oldPause := resimGuardTries, resimGuardPause
	resimGuardTries, resimGuardPause = 50, time.Millisecond
	defer func() { resimGuardTries, resimGuardPause = oldTries, oldPause }()
	release := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		withReaderGuard(
			&Evaluator{Type: "test-reader", Name: "test reader"},
			"test-reader",
			func() (PathResult, error) {
				close(release)
				time.Sleep(10 * time.Millisecond)
				return &cannedResult{}, nil
			},
		)
	}()
	<-release
	if err := requireResimulationAllowed("Simulate"); err != nil {
		t.Fatalf("brief cross-request overlap must be retried, got %v", err)
	}
	wg.Wait()
}

func kindTestModel(t *testing.T) (*types.FinancialModel, *types.ProjectionRuntimeSettings) {
	floor := 0.0
	model := &types.FinancialModel{
		Accounts:    []types.Account{{ID: "cash", Name: "Cash", Kind: types.AccountKindCash, MinBalance: &floor, Enabled: true, Display: types.PassthroughDisplay("cash", "Cash")}},
		Evaluations: types.EmptyEvaluationTables(),
		Transactions: []types.Transaction{{
			ID: "pay", Name: "Pay", Destinations: []string{"cash"}, Enabled: true,
			Amount:          types.TransactionAmountResolution{Resolver: "expression", Config: map[string]any{"expression": "100"}},
			PostedTime:      mustMidnightUnix(t, "2026-02-05"),
			TransactionTime: mustMidnightUnix(t, "2026-02-05"),
		}},
	}
	settings := &types.ProjectionRuntimeSettings{FallbackProjectionStartDate: "2026-02-01", HorizonYears: 1}
	return model, settings
}

func TestEvalOnlyChangeRecomputesBasePath(t *testing.T) {
	model, settings := kindTestModel(t)
	first, err := ProjectFinancialModel(model, settings, types.EmptyModelOverrides(), nil)
	if err != nil {
		t.Fatal(err)
	}
	withEval := *settings
	withEval.Evaluations.SetTable(types.EvaluationTypeNetWorthThreshold, []types.EvaluationInstance[types.JsonValue]{
		{InstanceID: "t", Name: "T", Enabled: true, Config: map[string]any{"target": 50.0}},
	})
	second, err := ProjectFinancialModel(model, &withEval, types.EmptyModelOverrides(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(first.Timeline, second.Timeline) {
		t.Fatal("eval-only change must not alter the base timeline")
	}
	if len(first.Evaluations.Rows[types.EvaluationTypeNetWorthThreshold]) != 0 {
		t.Fatalf("first result must carry no threshold eval, got %+v", first.Evaluations.Rows[types.EvaluationTypeNetWorthThreshold])
	}
	if len(second.Evaluations.Rows[types.EvaluationTypeNetWorthThreshold]) != 1 {
		t.Fatalf("second result must carry the threshold eval, got %+v", second.Evaluations.Rows[types.EvaluationTypeNetWorthThreshold])
	}
	// Each call computes independently, so no result leaks evaluations
	// into the next caller.
	third, err := ProjectFinancialModel(model, settings, types.EmptyModelOverrides(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(third.Evaluations.Rows[types.EvaluationTypeNetWorthThreshold]) != 0 {
		t.Fatal("fresh result must not leak evaluations across calls")
	}
}

func TestUnifiedSetPreservesGlobalOrder(t *testing.T) {
	path := kindTestPath(t)
	tables := types.EmptyEvaluationTables()
	tables.Rows[types.EvaluationTypeNetWorthThreshold] = []types.EvaluationInstance[types.JsonValue]{
		{InstanceID: "t", Name: "T", Enabled: true, Config: map[string]any{"target": 50.0}},
	}
	set := NewEvaluationRuntimeSet(&tables, evaluationRegistryInstance)
	// One set holds every evaluator; classification is by subtype at
	// registration, not by a runtime split.
	if len(set.runtimes) != 1 {
		t.Fatalf("unified set must hold all 1 runtimes, got %d", len(set.runtimes))
	}
	simulators := 0
	for _, runtime := range set.runtimes {
		if runtime.definition != nil && runtime.definition.IsSimulator() {
			simulators++
		}
	}
	if simulators != 0 {
		t.Fatalf("unified set must classify exactly 0 simulator by subtype, got %d", simulators)
	}

	ctx := &EvaluationContext{Path: path, DetailLevel: "detailed"}
	set.EvaluateDeterministic(ctx)
	collection := set.Result()

	if len(collection.Evaluations.Rows[types.EvaluationTypeNetWorthThreshold]) != 1 {
		t.Fatalf("result must carry the threshold eval, got %+v", collection.Evaluations.Rows[types.EvaluationTypeNetWorthThreshold])
	}
}

// A simulator evaluation must resimulate even while another request holds a
// reader guard: the guard is process-global and base plus eval-overlay
// requests evaluate concurrently, so a foreign reader must never block a
// simulator's own entitled simulation.
func TestSimulatorResimulationAllowedDuringConcurrentReader(t *testing.T) {
	path := kindTestPath(t)
	entered := make(chan struct{})
	release := make(chan struct{})
	var once sync.Once
	unblock := func() { once.Do(func() { close(release) }) }
	defer unblock()
	blockingReader := &Evaluator{
		Type:        "test-blocking-reader",
		Name:        "test blocking reader",
		ParseConfig: func(config any) (any, error) { return config, nil },
		EvaluatePath: func(ctx *EvaluationContext, _ any) (PathResult, error) {
			close(entered)
			<-release
			return &cannedResult{}, nil
		},
		Status: func(PathResult, types.JsonValue) types.EvaluationResultStatus {
			return types.StatusSatisfied
		},
	}
	readerSet := &EvaluationRuntimeSet{runtimes: []*instanceRuntime{{
		evaluationType: blockingReader.Type,
		configuredRaw:  map[string]any{},
		instanceID:     "reader",
		name:           "reader",
		definition:     blockingReader,
	}}}
	readerDone := make(chan struct{})
	go func() {
		defer close(readerDone)
		readerSet.EvaluateDeterministic(&EvaluationContext{Path: path})
	}()
	<-entered
	simulator := &Evaluator{Simulator: true,
		Type:        "test-concurrent-simulator",
		Name:        "test concurrent simulator",
		ParseConfig: func(config any) (any, error) { return config, nil },
		EvaluatePath: func(ctx *EvaluationContext, _ any) (PathResult, error) {
			if err := requireResimulationAllowed("simulatePurchases"); err != nil {
				return nil, err
			}
			return &cannedResult{}, nil
		},
		Status: func(PathResult, types.JsonValue) types.EvaluationResultStatus {
			return types.StatusSatisfied
		},
	}
	simulatorSet := &EvaluationRuntimeSet{runtimes: []*instanceRuntime{{
		evaluationType: simulator.Type,
		configuredRaw:  map[string]any{},
		instanceID:     "simulator",
		name:           "simulator",
		definition:     simulator,
	}}}
	simulatorSet.EvaluateDeterministic(&EvaluationContext{Path: path})
	unblock()
	<-readerDone
	runtime := simulatorSet.runtimes[0]
	if runtime.deterministic == nil {
		t.Fatalf("simulator must resimulate during a concurrent reader, got %+v", runtime.diagnostics)
	}
	for _, diagnostic := range runtime.diagnostics {
		if diagnostic.Code == "evaluation-runtime-error" {
			t.Fatalf("simulator must not report a reader violation, got %+v", runtime.diagnostics)
		}
	}
}
