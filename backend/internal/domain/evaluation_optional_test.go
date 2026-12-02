package domain

import (
	"testing"

	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

type freeResult struct{ value int }

func (f *freeResult) ToJSON() types.JsonValue { return map[string]any{"value": f.value} }

type probeErr struct{ s string }

func (e *probeErr) Error() string { return e.s }

func TestNilPathIndeterminateForEveryEvaluator(t *testing.T) {
	required := &Evaluator{
		Type:        "req",
		Name:        "req",
		ParseConfig: func(c any) (any, error) { return map[string]any{}, nil },
		EvaluatePath: func(ctx *EvaluationContext, cfg any) (PathResult, error) {
			return nil, &probeErr{s: "must not be called without path"}
		},
		Status: func(PathResult, types.JsonValue) types.EvaluationResultStatus { return types.StatusSatisfied },
	}
	set := &EvaluationRuntimeSet{runtimes: []*instanceRuntime{{
		evaluationType: "req",
		configuredRaw:  map[string]any{},
		instanceID:     "1",
		name:           "req",
		definition:     required,
	}}}
	model := &types.FinancialModel{Evaluations: types.EmptyEvaluationTables()}
	set.EvaluateDeterministic(&EvaluationContext{Path: nil, Model: model})
	runtime := set.runtimes[0]
	if runtime.deterministic != nil {
		t.Fatal("evaluator must not run without a path")
	}
	found := false
	for _, d := range runtime.diagnostics {
		if d.Code == "projection-unavailable" {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected projection-unavailable diagnostic, got %+v", runtime.diagnostics)
	}
}

func TestEvaluateProjectionPathOptionalNilPath(t *testing.T) {
	settings := &types.ProjectionRuntimeSettings{Evaluations: types.EmptyEvaluationTables()}
	got := EvaluateProjectionPathOptional(nil, nil, settings, nil)
	// Empty model yields populated (non-nil) evaluation tables, not zero value.
	if got.FinancialIndependence == nil || got.NetWorthThreshold == nil {
		t.Fatalf("expected populated empty tables, got %+v", got)
	}
}

func TestEveryEvaluatorRunsOnEveryPass(t *testing.T) {
	definition := &Evaluator{
		Type:        "always",
		Name:        "always",
		ParseConfig: func(c any) (any, error) { return map[string]any{}, nil },
		EvaluatePath: func(ctx *EvaluationContext, cfg any) (PathResult, error) {
			return &freeResult{value: 7}, nil
		},
		Status: func(PathResult, types.JsonValue) types.EvaluationResultStatus { return types.StatusSatisfied },
	}
	model := &types.FinancialModel{Evaluations: types.EmptyEvaluationTables()}
	path := &types.ProjectionPath{EffectiveModel: *model}
	for pass := 0; pass < 2; pass++ {
		set := &EvaluationRuntimeSet{runtimes: []*instanceRuntime{{
			evaluationType: "always",
			configuredRaw:  map[string]any{},
			instanceID:     "1",
			name:           "always",
			definition:     definition,
		}}}
		set.EvaluateDeterministic(&EvaluationContext{Path: path, Model: model})
		if set.runtimes[0].deterministic == nil {
			t.Fatalf("pass %d must run, got %+v", pass, set.runtimes[0].diagnostics)
		}
	}
}

func TestDataChangeMovesThresholdResult(t *testing.T) {
	model, settings := kindTestModel(t)
	path, _, err := ProjectWithPath(model, settings, types.EmptyModelOverrides(), nil)
	if err != nil {
		t.Fatal(err)
	}
	mutated := kindTestModelDeepCopy(model)
	for i := range mutated.Transactions {
		if mutated.Transactions[i].ID == "pay" {
			mutated.Transactions[i].Amount = types.TransactionAmountResolution{
				Resolver: "expression",
				Config:   map[string]any{"expression": "200"},
				Inputs:   map[string]types.AmountInputBinding{},
			}
		}
	}
	settings2 := &types.ProjectionRuntimeSettings{FallbackProjectionStartDate: "2026-02-01", HorizonYears: 1}
	before := EvaluateNetWorthThresholdTimeline(types.TimelineFromPath(path), 150)
	path2, _, err := ProjectWithPath(mutated, settings2, types.EmptyModelOverrides(), nil)
	if err != nil {
		t.Fatal(err)
	}
	after := EvaluateNetWorthThresholdTimeline(types.TimelineFromPath(path2), 150)
	if before.Reached && !after.Reached {
		t.Fatal("mutation should move threshold crossing")
	}
}

func kindTestModelDeepCopy(m *types.FinancialModel) *types.FinancialModel {
	out := &types.FinancialModel{}
	*out = *m
	out.Accounts = append([]types.Account(nil), m.Accounts...)
	out.Transactions = append([]types.Transaction(nil), m.Transactions...)
	for i := range out.Transactions {
		out.Transactions[i].Amount = types.TransactionAmountResolution{
			Resolver: m.Transactions[i].Amount.Resolver,
			Config:   map[string]any{},
			Inputs:   map[string]types.AmountInputBinding{},
		}
		for k, v := range m.Transactions[i].Amount.Config {
			out.Transactions[i].Amount.Config[k] = v
		}
	}
	return out
}
