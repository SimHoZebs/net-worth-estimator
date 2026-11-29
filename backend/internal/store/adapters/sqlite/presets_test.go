package sqlite

import (
	"github.com/simhozebs/net-worth-estimator/backend/internal/store"
	"testing"

	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

func testPresetFixture(name string) types.AmountPreset {
	return types.AmountPreset{
		Name: name, Label: "Label " + name, Enabled: true,
		Amount: types.TransactionAmountResolution{
			Resolver: "expression",
			Config:   map[string]any{"expression": "10"},
			Inputs:   map[string]types.AmountInputBinding{},
		},
	}
}

func TestAmountPresetsSeedDefaults(t *testing.T) {
	scoped := openTestStore(t)
	presets, err := scoped.ListAmountPresets()
	if err != nil {
		t.Fatalf("list presets: %v", err)
	}
	if len(presets) != 10 {
		t.Fatalf("seeded presets = %d, want 10", len(presets))
	}
	names := map[string]bool{}
	for _, preset := range presets {
		if preset.ID == "" || preset.Label == "" {
			t.Fatalf("seed preset missing id/label: %+v", preset)
		}
		if names[preset.Name] {
			t.Fatalf("duplicate seed preset name %s", preset.Name)
		}
		names[preset.Name] = true
	}
	for _, want := range []string{"fixed", "growth", "schedule-percent", "owed-balance", "federal-tax"} {
		if !names[want] {
			t.Fatalf("seed presets missing %s", want)
		}
	}
	for _, preset := range presets {
		switch preset.Name {
		case "schedule-percent":
			if preset.Amount.Inputs["base"].Provider != "model-value" {
				t.Fatalf("schedule-percent provider = %q, want model-value", preset.Amount.Inputs["base"].Provider)
			}
		case "investment-growth":
			if preset.Amount.Inputs["brokerage"].Provider != "account-balance" {
				t.Fatalf("investment-growth provider = %q, want account-balance", preset.Amount.Inputs["brokerage"].Provider)
			}
		case "owed-balance":
			if preset.Amount.Inputs["balance"].Provider != "account-balance" {
				t.Fatalf("owed-balance provider = %q, want account-balance", preset.Amount.Inputs["balance"].Provider)
			}
		}
	}
}

func TestAmountPresetCRUD(t *testing.T) {
	scoped := openTestStore(t)
	created, err := scoped.CreateAmountPreset(testPresetFixture("custom"))
	if err != nil {
		t.Fatalf("create preset: %v", err)
	}
	if created.ID == "" {
		t.Fatal("created preset has no id")
	}
	generated, err := scoped.CreateAmountPreset(types.AmountPreset{
		Label: "Generated", Enabled: true,
		Amount: types.TransactionAmountResolution{
			Resolver: "expression",
			Config:   map[string]any{"expression": "5"},
			Inputs:   map[string]types.AmountInputBinding{},
		},
	})
	if err == nil {
		t.Fatalf("create preset with empty name = %+v, want error", generated)
	}
	if _, err := scoped.CreateAmountPreset(testPresetFixture("custom")); !store.IsIDConflict(err) {
		t.Fatalf("duplicate preset err = %v, want id-conflict", err)
	}
	prefixed, err := scoped.CreateAmountPreset(types.AmountPreset{ID: "sync-x", Name: "sync", Label: "Sync"})
	if err != nil {
		t.Fatalf("preset IDs have no reserved namespaces: %v", err)
	}
	if err := scoped.DeleteAmountPreset(prefixed.ID); err != nil {
		t.Fatal(err)
	}
	created.Label = "Renamed"
	created.Enabled = false
	updated, err := scoped.UpdateAmountPreset(created)
	if err != nil || updated.Label != "Renamed" || updated.Enabled {
		t.Fatalf("update preset = %+v, err %v", updated, err)
	}
	renamed := updated
	renamed.Name = "other"
	if _, err := scoped.UpdateAmountPreset(renamed); err == nil {
		t.Fatal("preset rename succeeded, want immutable error")
	}
	if _, err := scoped.UpdateAmountPreset(testPresetFixture("missing")); !store.IsNotFound(err) {
		t.Fatalf("update missing err = %v, want not-found", err)
	}
	if err := scoped.DeleteAmountPreset(created.ID); err != nil {
		t.Fatalf("delete preset: %v", err)
	}
	if err := scoped.DeleteAmountPreset(created.ID); !store.IsNotFound(err) {
		t.Fatalf("delete missing err = %v, want not-found", err)
	}
}

func TestAmountPresetMovePreservesOrder(t *testing.T) {
	scoped := openTestStore(t)
	presets, err := scoped.ListAmountPresets()
	if err != nil {
		t.Fatalf("list presets: %v", err)
	}
	if len(presets) < 2 {
		t.Fatalf("need seeded presets, got %d", len(presets))
	}
	first, second := presets[0].ID, presets[1].ID
	if err := scoped.MoveAmountPreset(first, ""); err != nil {
		t.Fatalf("move preset to end: %v", err)
	}
	ordered, err := scoped.ListAmountPresets()
	if err != nil {
		t.Fatalf("list presets: %v", err)
	}
	if ordered[len(ordered)-1].ID != first {
		t.Fatalf("last preset = %s, want %s", ordered[len(ordered)-1].ID, first)
	}
	if err := scoped.MoveAmountPreset(first, second); err != nil {
		t.Fatalf("move preset before: %v", err)
	}
	ordered, err = scoped.ListAmountPresets()
	if err != nil {
		t.Fatalf("list presets: %v", err)
	}
	for i, preset := range ordered {
		if preset.ID == first && (i+1 >= len(ordered) || ordered[i+1].ID != second) {
			t.Fatalf("preset %s not immediately before %s", first, second)
		}
	}
	if err := scoped.MoveAmountPreset("missing", ""); !store.IsNotFound(err) {
		t.Fatalf("move missing err = %v, want not-found", err)
	}
}

func TestClearPreservesAmountPresets(t *testing.T) {
	scoped := openTestStore(t)
	if _, err := scoped.CreateAccount(types.Account{ID: "checking", Name: "Checking", Enabled: true}); err != nil {
		t.Fatalf("create account: %v", err)
	}
	if err := scoped.Clear(); err != nil {
		t.Fatalf("clear: %v", err)
	}
	presets, err := scoped.ListAmountPresets()
	if err != nil {
		t.Fatalf("list presets after clear: %v", err)
	}
	if len(presets) != 10 {
		t.Fatalf("presets after clear = %d, want 10 seeds kept", len(presets))
	}
	if exists, err := scoped.ModelExists(); err != nil || exists {
		t.Fatalf("model exists after clear = %v, err %v", exists, err)
	}
}
