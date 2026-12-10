package domain

import (
	"math"
	"testing"

	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

// The binding's own validator is the only literal-shape authority. Descriptor
// validation and resolution must surface that exact diagnostic rather than a
// second hand-written finite-number check.
func TestAmountBindingDiagnosticIsSharedByDescriptorAndResolution(t *testing.T) {
	amount := types.TransactionAmountResolution{
		Resolver: "expression",
		Config:   map[string]types.JsonValue{"expression": "x"},
		Inputs: map[string]types.AmountInputBinding{
			"x": {Source: "literal", Value: math.NaN()},
		},
	}
	const want = "Invalid amount input 'x': literal amount input must be a finite number"
	if _, err := ValidateAmountDescriptor(amount, nil); err == nil || err.Error() != want {
		t.Fatalf("validate = %v, want %q", err, want)
	}
	if _, err := ResolveTransactionAmountDescriptor(amount, &AmountProviderContext{}); err == nil || err.Error() != want {
		t.Fatalf("resolve = %v, want %q", err, want)
	}
}

// Plugins extend amounts without touching Validate/Resolve: a resolver plus
// a provider registered here resolve through the generic path.

func TestCustomResolverAndProviderPlugin(t *testing.T) {
	registerAmountResolver("test-double", "Test resolver doubling one input.", resolverDefinition{
		requiredInputs: func(config map[string]types.JsonValue) ([]string, error) {
			return []string{"x"}, nil
		},
		resolve: func(config map[string]types.JsonValue, inputs map[string]float64) (float64, error) {
			return inputs["x"] * 2, nil
		},
	})
	registerAmountProvider("test-const", "Test provider returning a constant.", providerDefinition{
		resolve: func(args map[string]types.JsonValue, ctx *AmountProviderContext) (float64, error) {
			return 21, nil
		},
	})

	amount := types.TransactionAmountResolution{
		Resolver: "test-double",
		Config:   map[string]types.JsonValue{},
		Inputs: map[string]types.AmountInputBinding{
			"x": {Source: "provider", Provider: "test-const", Arguments: map[string]any{}},
		},
	}
	if _, err := ValidateAmountDescriptor(amount, &AmountReferenceContext{}); err != nil {
		t.Fatalf("validate plugin amount: %v", err)
	}
	value, err := ResolveTransactionAmountDescriptor(amount, &AmountProviderContext{})
	if err != nil {
		t.Fatalf("resolve plugin amount: %v", err)
	}
	if value != 42 {
		t.Fatalf("plugin value = %v, want 42", value)
	}

	found := false
	for _, info := range ListAmountResolverSpecs() {
		if info.Name == "test-double" {
			found = true
		}
	}
	if !found {
		t.Fatalf("test-double missing from ListAmountResolverSpecs")
	}
	found = false
	for _, info := range ListAmountProviderSpecs() {
		if info.Name == "test-const" {
			found = true
		}
	}
	if !found {
		t.Fatalf("test-const missing from ListAmountProviderSpecs")
	}

	mustPanic := func(fn func()) {
		defer func() {
			if recover() == nil {
				t.Fatalf("expected panic for duplicate registration")
			}
		}()
		fn()
	}
	mustPanic(func() {
		registerAmountResolver("test-double", "dup", resolverDefinition{
			requiredInputs: func(map[string]types.JsonValue) ([]string, error) { return nil, nil },
			resolve:        func(map[string]types.JsonValue, map[string]float64) (float64, error) { return 0, nil },
		})
	})
	mustPanic(func() {
		registerAmountProvider("test-const", "dup", providerDefinition{
			resolve: func(map[string]types.JsonValue, *AmountProviderContext) (float64, error) { return 0, nil },
		})
	})
}

func TestVolatileHookIsGeneric(t *testing.T) {
	registerAmountProvider("test-volatile", "Test volatile provider.", providerDefinition{
		resolve: func(args map[string]types.JsonValue, ctx *AmountProviderContext) (float64, error) {
			return 1, nil
		},
		volatileParams: func(args map[string]types.JsonValue) (float64, float64, bool) {
			return 0.1, 0.2, true
		},
	})
	amount := types.TransactionAmountResolution{
		Resolver: "expression",
		Config:   map[string]types.JsonValue{"expression": "v"},
		Inputs: map[string]types.AmountInputBinding{
			"v": {Source: "provider", Provider: "test-volatile", Arguments: map[string]any{}},
		},
	}
	params, found := VolatileRateInputOf(amount)
	if !found || params.Provider != "test-volatile" {
		t.Fatalf("generic volatile discovery failed: %+v %v", params, found)
	}
	if CountVolatileRateInputs(amount) != 1 {
		t.Fatalf("volatile count != 1")
	}
}
