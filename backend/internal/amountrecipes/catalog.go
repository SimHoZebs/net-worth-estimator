// Package amountrecipes owns the single versioned catalog of built-in amount
// recipes. The frontend imports the canonical JSON directly; the backend embeds
// a byte-identical generated copy. scripts/refresh-amount-recipes keeps them
// in sync, and the package test rejects a stale copy.
package amountrecipes

import (
	"embed"
	"encoding/json"
	"fmt"

	"github.com/simhozebs/net-worth-estimator/backend/internal/domain"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

//go:embed catalog.json
var catalogFiles embed.FS

// Version is the current catalog shape. A change to copy, descriptors, or
// editing metadata must bump it and update both consumers deliberately.
const Version = 2

// FieldDescriptor is one edited control in a built-in recipe.
type FieldDescriptor struct {
	Key            string   `json:"key"`
	Label          string   `json:"label"`
	Path           []string `json:"path"`
	Default        string   `json:"default"`
	Control        string   `json:"control"`
	Options        string   `json:"options,omitempty"`
	EmptyLabel     string   `json:"emptyLabel,omitempty"`
	Placeholder    string   `json:"placeholder,omitempty"`
	Step           string   `json:"step,omitempty"`
	ClassName      string   `json:"className,omitempty"`
	AccountDefault bool     `json:"accountDefault,omitempty"`
	Numeric        bool     `json:"numeric,omitempty"`
	JSON           bool     `json:"json,omitempty"`
	Textarea       bool     `json:"textarea,omitempty"`
}

type ProviderNormalization struct {
	Path     []string `json:"path"`
	Provider string   `json:"provider"`
}

// Recipe carries both the wire amount and the editor metadata, so seed rows
// and the rich amount editor cannot drift apart.
type Recipe struct {
	ID                string                            `json:"id"`
	Label             string                            `json:"label"`
	Summary           string                            `json:"summary"`
	WhenToUse         string                            `json:"whenToUse"`
	Resolver          string                            `json:"resolver"`
	Fields            []FieldDescriptor                 `json:"fields"`
	Skeleton          types.TransactionAmountResolution `json:"skeleton"`
	NormalizeProvider *ProviderNormalization            `json:"normalizeProvider,omitempty"`
}

type catalog struct {
	Version int      `json:"version"`
	Recipes []Recipe `json:"recipes"`
}

// Load parses and validates the embedded catalog. Every built-in amount must
// satisfy the same descriptor checks as imported payloads.
func Load() ([]Recipe, error) {
	raw, err := catalogFiles.ReadFile("catalog.json")
	if err != nil {
		return nil, err
	}
	var parsed catalog
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, fmt.Errorf("parse amount recipe catalog: %w", err)
	}
	if parsed.Version != Version {
		return nil, fmt.Errorf("amount recipe catalog version = %d, want %d", parsed.Version, Version)
	}
	if len(parsed.Recipes) != 11 {
		return nil, fmt.Errorf("amount recipe catalog has %d recipes, want 11", len(parsed.Recipes))
	}
	seen := map[string]bool{}
	for _, recipe := range parsed.Recipes {
		if recipe.ID == "" || recipe.Label == "" || seen[recipe.ID] {
			return nil, fmt.Errorf("invalid amount recipe %q", recipe.ID)
		}
		seen[recipe.ID] = true
		if _, err := domain.ValidateAmountDescriptor(recipe.Skeleton, nil); err != nil {
			return nil, fmt.Errorf("recipe %s: %w", recipe.ID, err)
		}
	}
	return parsed.Recipes, nil
}

// Presets renders the catalog as the factory rows stored for a new user.
func Presets() ([]types.AmountPreset, error) {
	recipes, err := Load()
	if err != nil {
		return nil, err
	}
	out := make([]types.AmountPreset, 0, len(recipes))
	for _, recipe := range recipes {
		out = append(out, types.AmountPreset{
			Name:    recipe.ID,
			Label:   recipe.Label,
			Summary: recipe.Summary,
			WhenUse: recipe.WhenToUse,
			Amount:  recipe.Skeleton,
			Enabled: true,
		})
	}
	return out, nil
}
