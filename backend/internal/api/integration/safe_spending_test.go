package integration

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

func TestSafeSpendingSettingsRejectAccountWithoutCashEvidence(t *testing.T) {
	database := openAPIStore(t)
	seedBaseline(t, database)
	handler := New(database, Config{})
	const path = "/v1/safe-spending-settings"
	model, err := database.LoadModel()
	if err != nil || model == nil {
		t.Fatalf("load seeded model: %v", err)
	}
	known := model.Checkpoints[0].AccountID
	unknown := "no-balance-account"
	model.Accounts = append(model.Accounts, types.Account{ID: unknown, Name: "No balance", Kind: types.AccountKindCash, Enabled: true})
	if _, err := database.(interface {
		CreateAccount(types.Account) (types.Account, error)
	}).CreateAccount(model.Accounts[len(model.Accounts)-1]); err != nil {
		t.Fatalf("seed cash account: %v", err)
	}
	withEvidence := `{"cardAccountIds":[],"incomeScheduleIds":[],"billScheduleIds":[],"cashAccountIds":["` + known + `"]}`
	if got := doRowRequest(t, handler, http.MethodPut, path, withEvidence); got.Code != 200 {
		t.Fatalf("PUT with balance evidence = %d %s", got.Code, got.Body.String())
	}
	withoutEvidence := `{"cardAccountIds":[],"incomeScheduleIds":[],"billScheduleIds":[],"cashAccountIds":["` + unknown + `"]}`
	got := doRowRequest(t, handler, http.MethodPut, path, withoutEvidence)
	if got.Code != 422 {
		t.Fatalf("PUT without balance evidence = %d %s, want 422", got.Code, got.Body.String())
	}
	if got := doRowRequest(t, handler, http.MethodGet, path, ""); got.Code != 200 ||
		!json.Valid(got.Body.Bytes()) {
		t.Fatalf("GET after rejected update = %d %s", got.Code, got.Body.String())
	}
}

func TestSafeSpendingSettingsHTTP(t *testing.T) {
	database := openAPIStore(t)
	handler := New(database, Config{})
	const path = "/v1/safe-spending-settings"
	readSettings := func(status int, body []byte) *types.SafeSpendingSettings {
		t.Helper()
		var doc struct {
			Settings *types.SafeSpendingSettings `json:"settings"`
		}
		if status != 200 || json.Unmarshal(body, &doc) != nil {
			t.Fatalf("settings response = %d %s", status, body)
		}
		return doc.Settings
	}
	empty := doRowRequest(t, handler, http.MethodGet, path, "")
	if settings := readSettings(empty.Code, empty.Body.Bytes()); settings != nil {
		t.Fatalf("GET returned unsaved settings: %+v", settings)
	}
	const base = `{"cardAccountIds":["card"],"cashAccountIds":null,"incomeScheduleIds":[],"billScheduleIds":["rent"]`
	defaulted := doRowRequest(t, handler, http.MethodPut, path, base+`}`)
	if settings := readSettings(defaulted.Code, defaulted.Body.Bytes()); settings == nil ||
		settings.CycleStartDay != 20 || settings.CardPayoffDay != 30 || settings.SavingsTarget != 0 {
		t.Fatalf("defaulted settings = %+v", settings)
	}
	const valid = base + `,"cycleStartDay":1,"cardPayoffDay":31,"savingsTarget":123.45}`
	saved := doRowRequest(t, handler, http.MethodPut, path, valid)
	if settings := readSettings(saved.Code, saved.Body.Bytes()); settings == nil ||
		settings.CycleStartDay != 1 || settings.CardPayoffDay != 31 || settings.SavingsTarget != 123.45 {
		t.Fatalf("saved settings = %+v", settings)
	}
	for _, invalid := range []struct {
		payload string
		status  int
	}{
		{`{"reserve":-1,"incomeScheduleIds":[]}`, 422}, // retired setting is not writable
		{base + `,"cycleStartDay":0}`, 422},
		{base + `,"cycleStartDay":32}`, 422},
		{base + `,"cardPayoffDay":0}`, 422},
		{base + `,"cardPayoffDay":32}`, 422},
		{base + `,"cardPayoffDay":1.5}`, 422},
		{base + `,"cycleStartDay":null}`, 422},
		{base + `,"cardPayoffDay":null}`, 422},
		{base + `,"savingsTarget":-0.01}`, 422},
		{base + `,"savingsTarget":null}`, 422},
		{base + `,"savingsTarget":1e400}`, 400},
	} {
		if got := doRowRequest(t, handler, http.MethodPut, path, invalid.payload); got.Code != invalid.status {
			t.Errorf("PUT %s = %d %s, want %d", invalid.payload, got.Code, got.Body.String(), invalid.status)
		}
	}
	readOnly := New(database, Config{ReadOnly: true})
	if got := doRowRequest(t, readOnly, http.MethodPut, path, valid); got.Code != 403 {
		t.Fatalf("read-only PUT = %d", got.Code)
	}
	loaded := doRowRequest(t, readOnly, http.MethodGet, path, "")
	if loaded.Code != 200 || loaded.Body.String() != saved.Body.String() {
		t.Fatalf("GET changed settings: %d %s", loaded.Code, loaded.Body.String())
	}
}
