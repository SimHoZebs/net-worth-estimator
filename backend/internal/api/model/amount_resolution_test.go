package model

import (
	"strings"
	"testing"
)

func TestBuildLiteralResolutionKeepsWireShape(t *testing.T) {
	resolution, err := buildLiteralResolution(42.5)
	if err != nil {
		t.Fatal(err)
	}
	if resolution.Resolver != "expression" {
		t.Fatalf("resolver = %q, want expression", resolution.Resolver)
	}
	expression, _ := resolution.Config["expression"].(string)
	if expression != "42.5" {
		t.Fatalf("expression = %q, want 42.5", expression)
	}
	if len(resolution.Inputs) != 0 {
		t.Fatalf("inputs = %+v, want empty", resolution.Inputs)
	}
}

func TestBuildGrowthResolutionKeepsWireShape(t *testing.T) {
	resolution, err := buildGrowthResolution(950, 3)
	if err != nil {
		t.Fatal(err)
	}
	expression, _ := resolution.Config["expression"].(string)
	if expression != "(950) * growth" {
		t.Fatalf("expression = %q, want (950) * growth", expression)
	}
	binding, ok := resolution.Inputs["growth"]
	if !ok || binding.Provider != "growth-factor" {
		t.Fatalf("growth input = %+v, want growth-factor provider", resolution.Inputs)
	}
	rate, _ := binding.Arguments["annualGrowthRate"].(float64)
	if rate != 0.03 {
		t.Fatalf("annualGrowthRate = %v, want 0.03", rate)
	}
}

func TestBuildResolutionsRejectOutOfRange(t *testing.T) {
	if _, err := buildLiteralResolution(-1); err == nil || !strings.Contains(err.Error(), "between 0 and 10000000000") {
		t.Fatalf("literal negative = %v, want range error", err)
	}
	if _, err := buildGrowthResolution(100, 60); err == nil || !strings.Contains(err.Error(), "annual increase") {
		t.Fatalf("growth rate 60 = %v, want annual increase error", err)
	}
	if _, err := buildGrowthResolution(100, 0); err != nil {
		t.Fatalf("zero growth through growth builder = %v, want nil", err)
	}
}

func TestDecodeAmountResolutionRejectsMalformedDescriptors(t *testing.T) {
	if _, err := decodeAmountResolution([]byte(`{"config":{},"inputs":{}}`)); err == nil || !strings.Contains(err.Error(), "value or a resolver") {
		t.Fatalf("missing resolver = %v, want value-or-resolver error", err)
	}
	if _, err := decodeAmountResolution([]byte(`{"resolver":"expression","config":[],"inputs":{}}`)); err == nil {
		t.Fatal("array config returned no error")
	}
	if _, err := decodeAmountResolution([]byte(`{"resolver":"expression","config":{"expression":"1"},"inputs":{"x":{"source":"bogus"}}}`)); err == nil {
		t.Fatal("unknown input source returned no error")
	}
	resolution, err := decodeAmountResolution([]byte(`{"resolver":"expression","config":{"expression":"1+1"}}`))
	if err != nil {
		t.Fatal(err)
	}
	if len(resolution.Inputs) != 0 {
		t.Fatalf("inputs = %+v, want empty map", resolution.Inputs)
	}
}
