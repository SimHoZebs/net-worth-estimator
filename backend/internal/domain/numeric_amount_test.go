package domain_test

import (
	"math"
	"testing"

	"github.com/simhozebs/net-worth-estimator/backend/internal/domain"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

func TestParseNumericAmountPreservesAndNormalizesLiterals(t *testing.T) {
	for _, tc := range []struct {
		raw     string
		value   float64
		literal string
	}{
		{raw: "42.10", value: 42.1, literal: "42.10"},
		{raw: "001.2300", value: 1.23, literal: "001.2300"},
		{raw: "1.", value: 1, literal: "1."},
		{raw: " -001.20 ", value: -1.2, literal: "-001.20"},
		{raw: "+001.20", value: 1.2, literal: "001.20"},
		{raw: ".5", value: 0.5, literal: "0.5"},
		{raw: "-.5", value: -0.5, literal: "-0.5"},
		{raw: "1e3", value: 1000, literal: "1000"},
		{raw: "1E+3", value: 1000, literal: "1000"},
		{raw: "-1.5e-3", value: -0.0015, literal: "-0.0015"},
		{raw: " 42 ", value: 42, literal: "42"},
	} {
		t.Run(tc.raw, func(t *testing.T) {
			amount, err := domain.ParseNumericAmount(tc.raw)
			if err != nil {
				t.Fatal(err)
			}
			if amount.Value != tc.value || amount.Literal != tc.literal {
				t.Fatalf("amount = %+v, want value %v literal %q", amount, tc.value, tc.literal)
			}
			evaluated, err := domain.EvaluateArithmetic(amount.Literal, nil)
			if err != nil || math.Abs(evaluated-tc.value) > 1e-12 {
				t.Fatalf("evaluated = %v, err %v, want %v", evaluated, err, tc.value)
			}
		})
	}
}

func TestFixedAmountSharedRule(t *testing.T) {
	expression := func(config map[string]any, inputs map[string]types.AmountInputBinding) types.TransactionAmountResolution {
		return types.TransactionAmountResolution{Resolver: "expression", Config: config, Inputs: inputs}
	}
	literalInput := map[string]types.AmountInputBinding{
		"base": {Source: types.AmountInputSourceLiteral, Value: 500},
	}
	providerInput := map[string]types.AmountInputBinding{
		"growth": {Source: types.AmountInputSourceProvider, Provider: "growth-factor", Arguments: map[string]any{"annualGrowthRate": 0.03}},
	}
	for _, tc := range []struct {
		name   string
		amount types.TransactionAmountResolution
		value  float64
		fixed  bool
	}{
		{"numeric expression", expression(map[string]any{"expression": "10.5"}, nil), 10.5, true},
		{"leading plus", expression(map[string]any{"expression": "+42"}, nil), 42, true},
		{"leading dot", expression(map[string]any{"expression": ".5"}, nil), 0.5, true},
		{"padded expression", expression(map[string]any{"expression": "  42 "}, nil), 42, true},
		{"expression with identifier", expression(map[string]any{"expression": "balance * 2"}, nil), 0, false},
		{"bound literal input", expression(map[string]any{"expression": "500"}, literalInput), 0, false},
		{"bound provider input", expression(map[string]any{"expression": "(500) * growth"}, providerInput), 0, false},
		{"value config", expression(map[string]any{"value": 7.25}, nil), 0, false},
		{"amount config", expression(map[string]any{"amount": 3.0}, nil), 0, false},
		{"formula with value fallback", expression(map[string]any{"expression": "balance * 2", "value": 7.25}, nil), 0, false},
		{"non-string expression", expression(map[string]any{"expression": 42}, nil), 0, false},
		{"nonfinite expression", expression(map[string]any{"expression": "1e999"}, nil), 0, false},
		{"other resolver", types.TransactionAmountResolution{Resolver: "progressive-bracket", Config: map[string]any{"expression": "42"}, Inputs: nil}, 0, false},
		{"no config", expression(nil, nil), 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			value, fixed := domain.FixedAmount(tc.amount)
			if fixed != tc.fixed || (fixed && value != tc.value) {
				t.Fatalf("FixedAmount = (%v, %v), want (%v, %v)", value, fixed, tc.value, tc.fixed)
			}
		})
	}
}

func TestAnnualIncreasePercentReadsGrowthBinding(t *testing.T) {
	growth := types.TransactionAmountResolution{Inputs: map[string]types.AmountInputBinding{
		"growth": {Source: types.AmountInputSourceProvider, Provider: "growth-factor", Arguments: map[string]any{"annualGrowthRate": 0.03}},
	}}
	if got := domain.AnnualIncreasePercent(growth); math.Abs(got-3) > 1e-9 {
		t.Fatalf("AnnualIncreasePercent = %v, want 3", got)
	}
	if got := domain.AnnualIncreasePercent(types.TransactionAmountResolution{}); got != 0 {
		t.Fatalf("empty descriptor percent = %v, want 0", got)
	}
	otherName := types.TransactionAmountResolution{Inputs: map[string]types.AmountInputBinding{
		"growth2": {Source: types.AmountInputSourceProvider, Provider: "growth-factor", Arguments: map[string]any{"annualGrowthRate": 0.03}},
	}}
	if got := domain.AnnualIncreasePercent(otherName); got != 0 {
		t.Fatalf("differently named binding percent = %v, want 0", got)
	}
}

func TestParseNumericAmountRejectsInvalidAndNonFiniteValues(t *testing.T) {
	for _, raw := range []string{"", "n/a", "NaN", "+Inf", "-Inf", "1e999", "0x1p2", "1_000", "1 2", ".", "--1"} {
		t.Run(raw, func(t *testing.T) {
			if amount, err := domain.ParseNumericAmount(raw); err == nil {
				t.Fatalf("amount = %+v, want rejection", amount)
			}
		})
	}
}
