package domain

import (
	"sort"
)

// Minimal discovery wiring for resolvers and providers.
//
// The wire shape (TransactionAmountResolution with resolver/config/inputs) is
// unchanged. This endpoint exposes only the machine facts a client needs
// to build and validate that wire shape without hard-coding registry
// logic: entry names, field keys, field kinds, and required flags.
// All human words (labels, summaries, templates, examples) live in the
// frontend. All builders compile down to the same wire shape validated
// by ValidateAmountDescriptor.

// Field kinds tell a client which control to render for a key:
// expression, money, percent, rate, volatility, account, transaction,
// transaction-or-account, brackets.
type AmountFieldSpec struct {
	Key      string `json:"key"`
	Kind     string `json:"kind"`
	Required bool   `json:"required"`
}

// ResolverSpecs returns wiring for every registered resolver.
func ListAmountResolverSpecs() []AmountResolverInfo {
	base := ListAmountResolvers()
	out := make([]AmountResolverInfo, 0, len(base))
	for _, info := range base {
		def, ok := amountResolvers[info.Name]
		if !ok {
			out = append(out, info)
			continue
		}
		spec := AmountResolverInfo{Name: def.name, Description: def.description}
		if spec.Name == "" {
			spec.Name = info.Name
		}
		if spec.Description == "" {
			spec.Description = info.Description
		}
		spec.ConfigFields = append([]AmountFieldSpec(nil), def.configFields...)
		out = append(out, spec)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// ProviderSpecs returns wiring for every amount provider.
func ListAmountProviderSpecs() []AmountProviderInfo {
	base := ListAmountProviders()
	out := make([]AmountProviderInfo, 0, len(base))
	for _, info := range base {
		def, ok := amountProviders[info.Name]
		if !ok {
			out = append(out, info)
			continue
		}
		spec := AmountProviderInfo{Name: def.name, Description: def.description, Volatile: def.volatile}
		if spec.Name == "" {
			spec.Name = info.Name
		}
		if spec.Description == "" {
			spec.Description = info.Description
		}
		spec.ArgFields = append([]AmountFieldSpec(nil), def.argFields...)
		out = append(out, spec)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}
