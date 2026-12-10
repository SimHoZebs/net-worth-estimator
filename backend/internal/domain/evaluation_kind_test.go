package domain

import (
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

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
	// The registered definitions and the wire order must name the same
	// set of kinds. The loop below catches a wire kind with no
	// registration; this catches the reverse, a registered definition
	// with no wire entry that instance building would silently omit.
	// Relative order is not asserted: result ordering follows the wire
	// list by design.
	wireKinds := make(map[string]bool, len(types.EvaluationTypeOrder))
	for _, entry := range types.EvaluationTypeOrder {
		if wireKinds[entry] {
			t.Fatalf("duplicate wire kind %s in EvaluationTypeOrder", entry)
		}
		wireKinds[entry] = true
	}
	registeredKinds := make(map[string]bool, len(evaluationRegistryInstance.definitions))
	for _, definition := range evaluationRegistryInstance.definitions {
		if registeredKinds[definition.Type] {
			t.Fatalf("duplicate registered definition for %s", definition.Type)
		}
		registeredKinds[definition.Type] = true
		if !wireKinds[definition.Type] {
			t.Fatalf("registered definition %s has no entry in EvaluationTypeOrder", definition.Type)
		}
	}
	if len(registeredKinds) != len(wireKinds) {
		t.Fatalf("registered definitions = %v, wire order = %v, want the same kinds", registeredKinds, wireKinds)
	}
	for _, entry := range types.EvaluationTypeOrder {
		definition, ok := evaluationRegistryInstance.Get(entry)
		if !ok {
			t.Fatalf("missing shipped definition for %s", entry)
		}
		if definition.Name == "" {
			t.Fatalf("%s must declare a Name", entry)
		}
		switch entry {
		case types.EvaluationTypeFinancialIndependence:
			if !definition.NeedsPath {
				t.Fatalf("%s must declare NeedsPath", entry)
			}
			if definition.EvaluateWithPath == nil {
				t.Fatalf("%s must declare EvaluateWithPath", entry)
			}
			if definition.EvaluatePath != nil {
				t.Fatalf("%s must not declare EvaluatePath", entry)
			}
		default:
			if definition.NeedsPath {
				t.Fatalf("%s must be a reader", entry)
			}
			if definition.EvaluatePath == nil {
				t.Fatalf("%s must declare EvaluatePath", entry)
			}
			if definition.EvaluateWithPath != nil {
				t.Fatalf("%s must not declare EvaluateWithPath", entry)
			}
		}
	}
}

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
	withEvalModel, _ := kindTestModel(t)
	withEvalModel.Evaluations.SetTable(types.EvaluationTypeNetWorthThreshold, []types.EvaluationInstance[types.JsonValue]{
		{InstanceID: "t", Name: "T", Enabled: true, Config: map[string]any{"target": 50.0}},
	})
	second, err := ProjectFinancialModel(withEvalModel, settings, types.EmptyModelOverrides(), nil)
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
	// One set holds every evaluator; the context view each one receives is
	// selected by its declared NeedsPath, not by a runtime split.
	if len(set.runtimes) != 1 {
		t.Fatalf("unified set must hold all 1 runtimes, got %d", len(set.runtimes))
	}
	needsPath := 0
	for _, runtime := range set.runtimes {
		if runtime.definition != nil && runtime.definition.NeedsPath {
			needsPath++
		}
	}
	if needsPath != 0 {
		t.Fatalf("unified set must classify exactly 0 NeedsPath definition, got %d", needsPath)
	}

	ctx := &EvaluationInputs{Path: path, DetailLevel: "detailed"}
	set.EvaluateDeterministic(ctx)
	collection := set.Result()

	if len(collection.Evaluations.Rows[types.EvaluationTypeNetWorthThreshold]) != 1 {
		t.Fatalf("result must carry the threshold eval, got %+v", collection.Evaluations.Rows[types.EvaluationTypeNetWorthThreshold])
	}
}

// Readers answer from the timeline only and must never run a simulation.
// The context split enforces what a reader can see; this test enforces
// what reader code may call, by scanning the reader definition sources
// for simulation entry points. Comment lines are ignored. funding.go is
// scanned whole: the reader-reachable evaluateTransactionEventsTimeline
// lives there, and no function in the file calls a simulation entry
// point, so no per-function scoping is needed.
func TestReaderDefinitionsNeverSimulate(t *testing.T) {
	readerFiles := []string{
		"evaluation_threshold.go",
		"evaluation_account_balance.go",
		"account_display_balance.go",
		"evaluation_fulfillment.go",
		"funding.go",
		"evaluation_cycle.go",
	}
	forbidden := []string{
		"Simulate(",
		"PrepareSimulationRequest(",
		"simulateScheduled(",
		"CreateTransitionRuntime(",
		"ProjectCore(",
		"ProjectFinancialModel(",
		"ProjectWithPath(",
		"ProjectRawFinancialModel",
	}
	for _, file := range readerFiles {
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatalf("read reader source %s: %v", file, err)
		}
		for index, line := range strings.Split(string(data), "\n") {
			if strings.HasPrefix(strings.TrimSpace(line), "//") {
				continue
			}
			for _, call := range forbidden {
				if strings.Contains(line, call) {
					t.Errorf("%s:%d: reader source must not call %s: %s", file, index+1, call, strings.TrimSpace(line))
				}
			}
		}
	}
}
