package domain

import (
	"testing"

	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

func TestVolatileRateInputOf(t *testing.T) {
	fixed := types.TransactionAmountResolution{Inputs: map[string]types.AmountInputBinding{}}
	if _, found := VolatileRateInputOf(fixed); found {
		t.Fatalf("fixed amount should not be volatile")
	}
	volatile := types.TransactionAmountResolution{Inputs: map[string]types.AmountInputBinding{
		"rate": {Source: "provider", Provider: "occurrence-rate", Arguments: map[string]any{"annualRate": 0.07, "volatility": 0.12}},
	}}
	params, found := VolatileRateInputOf(volatile)
	if !found {
		t.Fatalf("volatile amount should be found")
	}
	if params.Volatility != 0.12 || params.AnnualRate != 0.07 {
		t.Fatalf("volatile params mismatch: %+v", params)
	}
	flatRate := types.TransactionAmountResolution{Inputs: map[string]types.AmountInputBinding{
		"rate": {Source: "provider", Provider: "occurrence-rate", Arguments: map[string]any{"annualRate": 0.07}},
	}}
	if _, found := VolatileRateInputOf(flatRate); found {
		t.Fatalf("flat rate without volatility should not be volatile")
	}
}
