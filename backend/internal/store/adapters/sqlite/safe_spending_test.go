package sqlite

import (
	"database/sql"
	"math"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

func TestSafeSpendingSettingsPersistAndClear(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.db")
	database, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	empty, err := database.GetSafeSpendingSettings()
	if err != nil || empty != nil {
		t.Fatalf("fresh = %v, %v", empty, err)
	}
	// The writer shares the decode/HTTP validity rule: the zero payoff day
	// is rejected instead of silently defaulting to 30.
	if err := database.SetSafeSpendingSettings(types.SafeSpendingSettings{}); err == nil {
		t.Fatal("saved settings with zero payoff day")
	}
	if got, err := database.GetSafeSpendingSettings(); err != nil || got != nil {
		t.Fatalf("rejected write persisted %+v, %v", got, err)
	}
	settings := types.SafeSpendingSettings{
		CardPayoffDay: 31, SavingsTarget: 345.67,
		CardAccountIDs: []string{"card"}, IncomeScheduleIDs: []string{},
	}
	if err := database.SetSafeSpendingSettings(settings); err != nil {
		t.Fatal(err)
	}
	if err := database.Close(); err != nil {
		t.Fatal(err)
	}
	database, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	for _, invalid := range []types.SafeSpendingSettings{
		{CardPayoffDay: 0}, {CardPayoffDay: -1}, {CardPayoffDay: 32},
		{SavingsTarget: -1}, {SavingsTarget: math.NaN()}, {SavingsTarget: math.Inf(1)},
	} {
		if err := database.SetSafeSpendingSettings(invalid); err == nil {
			t.Errorf("saved invalid settings: %+v", invalid)
		}
	}
	got, err := database.GetSafeSpendingSettings()
	if err != nil || !reflect.DeepEqual(got, &settings) {
		t.Fatalf("reload = %#v, %v", got, err)
	}
	if err := database.Clear(); err != nil {
		t.Fatal(err)
	}
	got, err = database.GetSafeSpendingSettings()
	if err != nil || got != nil {
		t.Fatalf("clear = %v, %v", got, err)
	}
}

func TestSafeSpendingSettingsRequiresCurrentStoredDocument(t *testing.T) {
	for _, raw := range []string{
		`null`,
		`{"reserve":100}`, // a retired reserve-only document has no runtime fallback
		`{"cardPayoffDay":30}`,
		`{"cardPayoffDay":30,"savingsTarget":null}`,
	} {
		if settings, err := decodeSafeSpendingSettings(raw); err == nil {
			t.Errorf("decoded invalid document %s: %+v", raw, settings)
		}
	}
}

func TestSafeSpendingSettingsRetiredCycleStartDayStillLoads(t *testing.T) {
	// A stored document carrying the retired cycleStartDay still loads: the
	// decoder ignores unknown keys, and writes carry only current keys.
	settings, err := decodeSafeSpendingSettings(`{"cycleStartDay":20,"cardPayoffDay":30,"savingsTarget":5}`)
	if err != nil || settings.CardPayoffDay != 30 || settings.SavingsTarget != 5 {
		t.Fatalf("retired cycleStartDay did not load: %+v, %v", settings, err)
	}
	path := filepath.Join(t.TempDir(), "settings.db")
	database, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	if err := database.SetSafeSpendingSettings(*settings); err != nil {
		t.Fatal(err)
	}
	if err := database.Close(); err != nil {
		t.Fatal(err)
	}
	inspection, err := sql.Open("sqlite", "file:"+path+"?mode=ro")
	if err != nil {
		t.Fatal(err)
	}
	defer inspection.Close()
	var raw string
	if err := inspection.QueryRow(`SELECT settings_json FROM safe_spending_settings WHERE id = 1`).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(raw, "cycleStartDay") {
		t.Fatalf("write carried the retired key: %s", raw)
	}
}
