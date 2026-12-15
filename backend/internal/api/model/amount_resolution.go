package model

import (
	"encoding/json"
	"fmt"
	"math"
	"strconv"

	"github.com/simhozebs/net-worth-estimator/backend/internal/domain"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

// Typed amount descriptor shapes at the API boundary. The engine evaluates
// untyped maps, but writes construct and accept only these shapes so a
// malformed descriptor errors here with the same diagnostic the engine and
// model validation report, instead of reaching the store as an opaque map.

// growthInputName is the single input every growth-compiled descriptor
// reads, owned by domain so readers and writers cannot drift apart.
const growthInputName = domain.GrowthInputName

// literalAmountConfig is the typed form of the "expression" resolver config
// for a fixed amount.
type literalAmountConfig struct {
	Expression string
}

// growthFactorArguments is the typed form of the "growth-factor" provider
// arguments.
type growthFactorArguments struct {
	AnnualGrowthRate float64
}

// expressionWithGrowth composes a literal with the growth input through the
// structured builder instead of inline string concatenation: the literal is
// parenthesized once and multiplied by the single named growth input.
func expressionWithGrowth(literal string) string {
	return fmt.Sprintf("(%s) * %s", literal, growthInputName)
}

// buildLiteralResolution assembles the stored descriptor for a fixed amount.
func buildLiteralResolution(value float64) (types.TransactionAmountResolution, error) {
	if math.IsNaN(value) || math.IsInf(value, 0) || value < 0 || value > 1e10 {
		return types.TransactionAmountResolution{}, fmt.Errorf("amount must be between 0 and 10000000000")
	}
	expression := strconv.FormatFloat(value, 'f', -1, 64)
	if _, err := domain.ParseArithmetic(expression); err != nil {
		return types.TransactionAmountResolution{}, fmt.Errorf("amount must be between 0 and 10000000000")
	}
	typed := literalAmountConfig{Expression: expression}
	return types.TransactionAmountResolution{
		Resolver: "expression",
		Config:   map[string]any{"expression": typed.Expression},
		Inputs:   map[string]types.AmountInputBinding{},
	}, nil
}

// buildGrowthResolution assembles the stored descriptor for a literal with
// yearly growth: the same expression the editor used to build by hand, with
// the rate carried once in the typed growth-factor binding.
func buildGrowthResolution(value, annualIncreasePercent float64) (types.TransactionAmountResolution, error) {
	if math.IsNaN(value) || math.IsInf(value, 0) || value < 0 || value > 1e10 {
		return types.TransactionAmountResolution{}, fmt.Errorf("amount must be between 0 and 10000000000")
	}
	if math.IsNaN(annualIncreasePercent) || math.IsInf(annualIncreasePercent, 0) || annualIncreasePercent < -50 || annualIncreasePercent > 50 {
		return types.TransactionAmountResolution{}, fmt.Errorf("annual increase must be between -50 and 50 percent")
	}
	literal := strconv.FormatFloat(value, 'f', -1, 64)
	expression := expressionWithGrowth(literal)
	if _, err := domain.ParseArithmetic(expression); err != nil {
		return types.TransactionAmountResolution{}, fmt.Errorf("amount must be between 0 and 10000000000")
	}
	rate := growthFactorArguments{AnnualGrowthRate: annualIncreasePercent / 100}
	typed := literalAmountConfig{Expression: expression}
	return types.TransactionAmountResolution{
		Resolver: "expression",
		Config:   map[string]any{"expression": typed.Expression},
		Inputs: map[string]types.AmountInputBinding{
			growthInputName: {
				Source:    "provider",
				Provider:  "growth-factor",
				Arguments: map[string]any{"annualGrowthRate": rate.AnnualGrowthRate},
			},
		},
	}, nil
}

// decodeAmountResolution reads one authored amount descriptor at the API
// boundary into its typed shape. The resolver must name a resolver and the
// config must be an object; input bindings decode through their own strict
// union. Engine semantics stay in domain validation and resolution.
func decodeAmountResolution(data []byte) (types.TransactionAmountResolution, error) {
	var shadow struct {
		Resolver *string                             `json:"resolver"`
		Config   map[string]any                      `json:"config"`
		Inputs   map[string]types.AmountInputBinding `json:"inputs"`
	}
	if err := json.Unmarshal(data, &shadow); err != nil {
		return types.TransactionAmountResolution{}, err
	}
	if shadow.Resolver == nil || *shadow.Resolver == "" {
		return types.TransactionAmountResolution{}, fmt.Errorf("amount must state a value or a resolver")
	}
	if shadow.Config == nil {
		return types.TransactionAmountResolution{}, fmt.Errorf("amount config must be an object")
	}
	resolution := types.TransactionAmountResolution{Resolver: *shadow.Resolver, Config: shadow.Config, Inputs: shadow.Inputs}
	if resolution.Inputs == nil {
		resolution.Inputs = map[string]types.AmountInputBinding{}
	}
	for name, binding := range resolution.Inputs {
		if err := binding.Validate(); err != nil {
			return types.TransactionAmountResolution{}, fmt.Errorf("amount input %q: %w", name, err)
		}
	}
	return resolution, nil
}
