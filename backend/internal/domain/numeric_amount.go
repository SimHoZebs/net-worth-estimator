package domain

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"

	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

var numericAmountPattern = regexp.MustCompile(`^[+-]?(?:[0-9]+(?:\.[0-9]*)?|\.[0-9]+)(?:[eE][+-]?[0-9]+)?$`)

// NumericAmount is a finite numeric amount and its arithmetic-compatible
// decimal spelling.
type NumericAmount struct {
	Value   float64
	Literal string
}

// ParseNumericAmount accepts finite decimal and exponent spellings. Literal
// preserves an already-valid decimal spelling after trimming. Leading plus,
// leading-dot, and exponent forms normalize to decimal text the arithmetic
// expression evaluator accepts.
func ParseNumericAmount(raw string) (NumericAmount, error) {
	text := strings.TrimSpace(raw)
	if !numericAmountPattern.MatchString(text) {
		return NumericAmount{}, fmt.Errorf("invalid numeric amount %q", raw)
	}
	value, err := strconv.ParseFloat(text, 64)
	if err != nil {
		return NumericAmount{}, fmt.Errorf("invalid numeric amount %q: %w", raw, err)
	}
	if math.IsNaN(value) || math.IsInf(value, 0) {
		return NumericAmount{}, fmt.Errorf("numeric amount %q must be finite", raw)
	}

	unsigned := strings.TrimPrefix(text, "+")
	sign := ""
	if strings.HasPrefix(unsigned, "-") {
		sign = "-"
		unsigned = strings.TrimPrefix(unsigned, "-")
	}
	literal := sign + unsigned
	if strings.ContainsAny(unsigned, "eE") {
		literal = strconv.FormatFloat(value, 'f', -1, 64)
	} else if strings.HasPrefix(unsigned, ".") {
		literal = sign + "0" + unsigned
	}
	return NumericAmount{Value: value, Literal: literal}, nil
}

// GrowthInputName is the single input every growth-compiled descriptor
// reads. The write path stores its growth-factor binding under this name.
const GrowthInputName = "growth"

// FixedAmount is the one fixed-figure rule every amount reader shares: a
// plain expression resolver with no bound inputs whose expression parses as
// a finite number. Generic value/amount config keys never count, because
// the write path never emits them as a stored shape. The boolean reports
// whether the descriptor carries a fixed figure at all; calculated recipes
// and provider-bound inputs report false.
func FixedAmount(amount types.TransactionAmountResolution) (float64, bool) {
	if amount.Resolver != "expression" || len(amount.Inputs) != 0 {
		return 0, false
	}
	expression, ok := amount.Config["expression"].(string)
	if !ok {
		return 0, false
	}
	parsed, err := ParseNumericAmount(expression)
	if err != nil {
		return 0, false
	}
	return parsed.Value, true
}

// AnnualIncreasePercent is the yearly percent carried by the single growth
// binding the write path stores: the growth-factor provider bound as
// "growth" with its annualGrowthRate argument, times 100. Descriptors
// without that binding report zero.
func AnnualIncreasePercent(amount types.TransactionAmountResolution) float64 {
	binding, ok := amount.Inputs[GrowthInputName]
	if !ok || binding.Source != types.AmountInputSourceProvider || binding.Provider != "growth-factor" {
		return 0
	}
	rate, ok := finiteAmountNumber(binding.Arguments["annualGrowthRate"])
	if !ok {
		return 0
	}
	return rate * 100
}

func finiteAmountNumber(raw any) (float64, bool) {
	switch value := raw.(type) {
	case float64:
		if math.IsNaN(value) || math.IsInf(value, 0) {
			return 0, false
		}
		return value, true
	case float32:
		mapped := float64(value)
		if math.IsNaN(mapped) || math.IsInf(mapped, 0) {
			return 0, false
		}
		return mapped, true
	case int:
		return float64(value), true
	case int64:
		return float64(value), true
	default:
		return 0, false
	}
}
