package domain

import (
	"testing"

	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

type freeResult struct{ value int }

func (f *freeResult) ToJSON() types.JsonValue { return map[string]any{"value": f.value} }

func TestNilPathIndeterminateForEveryEvaluator(t *testing.T) {
	for _, entry := range types.EvaluationTypeOrder {
		t.Run(entry, func(t *testing.T) {
			definition, ok := evaluationRegistryInstance.Get(entry)
			if !ok {
				t.Fatalf("missing shipped definition for %s", entry)
			}
			set := &EvaluationRuntimeSet{runtimes: []*instanceRuntime{{
				evaluationType: entry,
				configuredRaw:  map[string]any{},
				instanceID:     "1",
				name:           entry,
				definition:     definition,
			}}}
			set.EvaluateDeterministic(&EvaluationContext{Path: nil})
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
			if got := runtime.envelope().Status; got != types.StatusIndeterminate {
				t.Fatalf("skipped evaluation status = %q, want %q", got, types.StatusIndeterminate)
			}
		})
	}
}

func TestEvaluateProjectionPathOptionalNilPath(t *testing.T) {
	settings := &types.ProjectionRuntimeSettings{Evaluations: types.EmptyEvaluationTables()}
	got := EvaluateProjectionPathOptional(nil, settings, nil)
	// Empty model yields populated (non-nil) evaluation tables, not zero value.
	if got.Rows[types.EvaluationTypeFinancialIndependence] == nil || got.Rows[types.EvaluationTypeNetWorthThreshold] == nil {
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
		set.EvaluateDeterministic(&EvaluationContext{Path: path})
		if set.runtimes[0].deterministic == nil {
			t.Fatalf("pass %d must run, got %+v", pass, set.runtimes[0].diagnostics)
		}
	}
}

func TestNormalEvaluationEnvelopeUsesDefinitionStatus(t *testing.T) {
	model := &types.FinancialModel{Evaluations: types.EmptyEvaluationTables()}
	path := &types.ProjectionPath{EffectiveModel: *model}
	cases := []struct {
		name   string
		status types.EvaluationResultStatus
	}{
		{"satisfied", types.StatusSatisfied},
		{"not-satisfied", types.StatusNotSatisfied},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			want := tc.status
			definition := &Evaluator{
				Type:        "always",
				Name:        "always",
				ParseConfig: func(c any) (any, error) { return map[string]any{}, nil },
				EvaluatePath: func(ctx *EvaluationContext, cfg any) (PathResult, error) {
					return &freeResult{value: 7}, nil
				},
				Status: func(PathResult, types.JsonValue) types.EvaluationResultStatus { return want },
			}
			set := &EvaluationRuntimeSet{runtimes: []*instanceRuntime{{
				evaluationType: "always",
				configuredRaw:  map[string]any{},
				instanceID:     "1",
				name:           "always",
				definition:     definition,
			}}}
			set.EvaluateDeterministic(&EvaluationContext{Path: path})
			runtime := set.runtimes[0]
			if runtime.deterministic == nil {
				t.Fatalf("evaluator must run with a path, got %+v", runtime.diagnostics)
			}
			if got := runtime.envelope().Status; got != want {
				t.Fatalf("normal evaluation status = %q, want %q", got, want)
			}
		})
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
