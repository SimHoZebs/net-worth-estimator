package amountrecipes

import (
	"os"
	"testing"
)

func TestEmbeddedCatalogMatchesCanonicalSource(t *testing.T) {
	canonical, err := os.ReadFile("../../../frontend/src/domain/amountRecipes.v1.json")
	if err != nil {
		t.Fatalf("read canonical catalog: %v", err)
	}
	embedded, err := catalogFiles.ReadFile("catalog.json")
	if err != nil {
		t.Fatalf("read embedded catalog: %v", err)
	}
	if string(canonical) != string(embedded) {
		t.Fatal("embedded catalog is stale; run scripts/refresh-amount-recipes")
	}
}

func TestCatalogSeedsTenValidPresets(t *testing.T) {
	recipes, err := Load()
	if err != nil {
		t.Fatalf("load catalog: %v", err)
	}
	if len(recipes) != 10 {
		t.Fatalf("recipes = %d, want 10", len(recipes))
	}
	presets, err := Presets()
	if err != nil {
		t.Fatalf("presets: %v", err)
	}
	if len(presets) != 10 {
		t.Fatalf("presets = %d, want 10", len(presets))
	}
}
