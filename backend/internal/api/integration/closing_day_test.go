package integration

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

func TestClosingDayNullableRoundTripAndClear(t *testing.T) {
	st := openAPIStore(t)
	h := New(st, Config{})

	// create a card without a closing day -> unknown (null)
	created := decodePlanEntrySave[types.Account](t, doRowRequest(t, h, http.MethodPost, "/v1/accounts",
		`{"name":"Card","kind":"credit_card","enabled":true}`))
	if !created.Saved {
		t.Fatalf("create failed: %+v", created.Issues)
	}
	if created.Result.StatementClosingDay != nil {
		t.Fatalf("new card closing day=%v, want null", *created.Result.StatementClosingDay)
	}
	id := created.Result.ID

	// set a day 1..31
	set := decodePlanEntrySave[types.Account](t, doRowRequest(t, h, http.MethodPatch, "/v1/accounts/"+id,
		`{"name":"Card","kind":"credit_card","enabled":true,"statementClosingDay":15}`))
	if !set.Saved {
		t.Fatalf("set failed: %+v", set.Issues)
	}
	if set.Result.StatementClosingDay == nil || *set.Result.StatementClosingDay != 15 {
		t.Fatalf("closing day=%v, want 15", set.Result.StatementClosingDay)
	}

	// omitted field on update keeps stored value
	keep := decodePlanEntrySave[types.Account](t, doRowRequest(t, h, http.MethodPatch, "/v1/accounts/"+id,
		`{"name":"Renamed","kind":"credit_card","enabled":true}`))
	if !keep.Saved {
		t.Fatalf("rename failed: %+v", keep.Issues)
	}
	if keep.Result.StatementClosingDay == nil || *keep.Result.StatementClosingDay != 15 {
		t.Fatalf("omitted field lost stored day=%v", keep.Result.StatementClosingDay)
	}

	// explicit JSON null clears back to unknown
	clear := decodePlanEntrySave[types.Account](t, doRowRequest(t, h, http.MethodPatch, "/v1/accounts/"+id,
		`{"name":"Card","kind":"credit_card","enabled":true,"statementClosingDay":null}`))
	if !clear.Saved {
		t.Fatalf("clear failed: %+v", clear.Issues)
	}
	if clear.Result.StatementClosingDay != nil {
		t.Fatalf("clear left day=%v, want null", *clear.Result.StatementClosingDay)
	}

	// stored as NULL
	model, err := st.LoadModel()
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range model.Accounts {
		if a.ID == id && a.StatementClosingDay != nil {
			t.Fatalf("stored day=%v, want null", *a.StatementClosingDay)
		}
	}
}

func TestClosingDayRejectedOnNonCardAndOutOfRange(t *testing.T) {
	st := openAPIStore(t)
	h := New(st, Config{})

	// non-card cannot be saved with a closing day
	resp := doRowRequest(t, h, http.MethodPost, "/v1/accounts", `{"name":"Cash","kind":"cash","enabled":true,"statementClosingDay":19}`)
	var payload struct {
		Saved  bool                         `json:"saved"`
		Issues []types.ModelValidationIssue `json:"issues"`
	}
	if err := json.Unmarshal(resp.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	if payload.Saved {
		t.Fatal("non-card saved with a closing day")
	}
	found := false
	for _, i := range payload.Issues {
		if i.Code == "account.statementClosingDay.notCard" {
			found = true
		}
	}
	if !found {
		t.Fatalf("missing account.statementClosingDay.notCard, got %+v", payload.Issues)
	}

	// out of range rejected
	resp = doRowRequest(t, h, http.MethodPost, "/v1/accounts", `{"name":"Card","kind":"credit_card","enabled":true,"statementClosingDay":32}`)
	if resp.Code != http.StatusUnprocessableEntity && resp.Code != http.StatusOK {
		t.Fatalf("status=%d", resp.Code)
	}
	if resp.Code == http.StatusOK {
		payload.Saved = true
		if err := json.Unmarshal(resp.Body.Bytes(), &payload); err != nil {
			t.Fatal(err)
		}
		if payload.Saved {
			t.Fatal("out-of-range day saved")
		}
	}
}

func TestClosingDayClearedOnKindChange(t *testing.T) {
	st := openAPIStore(t)
	h := New(st, Config{})
	created := decodePlanEntrySave[types.Account](t, doRowRequest(t, h, http.MethodPost, "/v1/accounts",
		`{"name":"Card","kind":"credit_card","enabled":true,"statementClosingDay":15}`))
	if !created.Saved {
		t.Fatalf("create failed: %+v", created.Issues)
	}
	id := created.Result.ID
	// change card to another kind clears its day
	changed := decodePlanEntrySave[types.Account](t, doRowRequest(t, h, http.MethodPatch, "/v1/accounts/"+id,
		`{"name":"Card","kind":"cash","enabled":true}`))
	if !changed.Saved {
		t.Fatalf("kind change failed: %+v", changed.Issues)
	}
	if changed.Result.StatementClosingDay != nil {
		t.Fatalf("kind change left day=%v, want null", *changed.Result.StatementClosingDay)
	}
	// becoming a card starts unknown unless the same write sets a day
	card := decodePlanEntrySave[types.Account](t, doRowRequest(t, h, http.MethodPatch, "/v1/accounts/"+id,
		`{"name":"Card","kind":"credit_card","enabled":true}`))
	if !card.Saved {
		t.Fatalf("become card failed: %+v", card.Issues)
	}
	if card.Result.StatementClosingDay != nil {
		t.Fatalf("becoming a card kept day=%v, want null", *card.Result.StatementClosingDay)
	}
}
