package domain

import (
	"testing"

	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

// The backend carries only wiring: names, field keys, kinds, and required
// flags. Human words live in the frontend.

func fieldKeys(fields []AmountFieldSpec) map[string]AmountFieldSpec {
	out := make(map[string]AmountFieldSpec, len(fields))
	for _, field := range fields {
		out[field.Key] = field
	}
	return out
}

func TestListAmountSpecsAreMinimalWiring(t *testing.T) {
	resolvers := ListAmountResolverSpecs()
	byName := map[string]AmountResolverInfo{}
	for _, r := range resolvers {
		byName[r.Name] = r
	}
	expression, ok := byName["expression"]
	if !ok {
		t.Fatalf("missing resolver spec expression")
	}
	fields := fieldKeys(expression.ConfigFields)
	field, ok := fields["expression"]
	if !ok || !field.Required || field.Kind != "expression" {
		t.Fatalf("expression resolver wiring = %+v, want required expression field", expression.ConfigFields)
	}
	bracket, ok := byName["progressive-bracket"]
	if !ok {
		t.Fatalf("missing resolver spec progressive-bracket")
	}
	bracketFields := fieldKeys(bracket.ConfigFields)
	if _, ok := bracketFields["brackets"]; !ok {
		t.Fatalf("progressive-bracket resolver wiring = %+v, want brackets field", bracket.ConfigFields)
	}

	providers := ListAmountProviderSpecs()
	if len(providers) < 7 {
		t.Fatalf("providers = %d, want at least 7", len(providers))
	}
	byProvider := map[string]AmountProviderInfo{}
	for _, p := range providers {
		byProvider[p.Name] = p
	}
	rate, ok := byProvider["occurrence-rate"]
	if !ok {
		t.Fatalf("missing provider occurrence-rate")
	}
	if !rate.Volatile {
		t.Fatalf("occurrence-rate must report volatile wiring")
	}
	rateFields := fieldKeys(rate.ArgFields)
	if field, ok := rateFields["annualRate"]; !ok || !field.Required {
		t.Fatalf("occurrence-rate wiring = %+v, want required annualRate", rate.ArgFields)
	}
	if field, ok := rateFields["volatility"]; !ok || field.Required {
		t.Fatalf("occurrence-rate wiring = %+v, want optional volatility", rate.ArgFields)
	}
	for _, name := range []string{"model-value", "account-balance", "growth-factor", "terms-minimum", "late-fee", "balance-fee"} {
		provider, ok := byProvider[name]
		if !ok {
			t.Fatalf("missing provider %s", name)
		}
		if len(provider.ArgFields) == 0 {
			t.Fatalf("provider %s has no arg wiring", name)
		}
	}

}

func TestAmountSpecsDeriveFromRegistry(t *testing.T) {
	registerAmountResolver("test-spec-resolver", "Test spec resolver.", resolverDefinition{
		configFields: []AmountFieldSpec{{Key: "custom", Kind: "money", Required: true}},
		requiredInputs: func(config map[string]types.JsonValue) ([]string, error) {
			return []string{}, nil
		},
		resolve: func(config map[string]types.JsonValue, inputs map[string]float64) (float64, error) {
			return 0, nil
		},
	})
	registerAmountProvider("test-spec-provider", "Test spec provider.", providerDefinition{
		argFields: []AmountFieldSpec{{Key: "custom", Kind: "account", Required: true}},
		resolve: func(args map[string]types.JsonValue, ctx *AmountProviderContext) (float64, error) {
			return 0, nil
		},
	})
	byResolver := map[string]AmountResolverInfo{}
	for _, r := range ListAmountResolverSpecs() {
		byResolver[r.Name] = r
	}
	spec, ok := byResolver["test-spec-resolver"]
	if !ok {
		t.Fatalf("missing resolver spec test-spec-resolver")
	}
	fields := fieldKeys(spec.ConfigFields)
	field, ok := fields["custom"]
	if !ok || !field.Required || field.Kind != "money" {
		t.Fatalf("plugin resolver wiring = %+v, want required custom field", spec.ConfigFields)
	}
	byProvider := map[string]AmountProviderInfo{}
	for _, p := range ListAmountProviderSpecs() {
		byProvider[p.Name] = p
	}
	provider, ok := byProvider["test-spec-provider"]
	if !ok {
		t.Fatalf("missing provider spec test-spec-provider")
	}
	argFields := fieldKeys(provider.ArgFields)
	arg, ok := argFields["custom"]
	if !ok || !arg.Required || arg.Kind != "account" {
		t.Fatalf("plugin provider wiring = %+v, want required custom field", provider.ArgFields)
	}
}
