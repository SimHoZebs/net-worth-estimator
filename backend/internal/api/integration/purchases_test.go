package integration

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/simhozebs/net-worth-estimator/backend/internal/store"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

func TestPlannedPurchaseHTTPRoundTrip(t *testing.T) {
	database := openAPIStore(t)
	handler := New(database, Config{})
	account := doRowRequest(t, handler, "POST", "/v1/accounts", `{"id":"cash","name":"Cash","kind":"cash","enabled":true}`)
	if account.Code != 200 {
		t.Fatal(account.Body.String())
	}
	const id = "01900000-0000-7000-8000-000000000022"
	body := `{"id":"` + id + `","name":"Laptop","fundingAccountId":"cash","cost":500,"earliestDate":"2026-02-01","enabled":true,"priority":3}`
	created := doRowRequest(t, handler, "POST", "/v1/planned-purchases", body)
	var result writeResult[types.PlannedPurchase]
	if created.Code != 200 {
		t.Fatalf("create: %d %s", created.Code, created.Body.String())
	}
	if err := json.Unmarshal(created.Body.Bytes(), &result); err != nil || !result.Saved || result.Result.Priority != 3 {
		t.Fatalf("create: %s %v", created.Body.String(), err)
	}
	if w := doRowRequest(t, handler, "POST", "/v1/planned-purchases", body); w.Code != 409 {
		t.Fatalf("retry: %d %s", w.Code, w.Body.String())
	}
	row := result.Result
	row.Cost = 600
	update, _ := json.Marshal(row)
	if w := doRowRequest(t, handler, "PATCH", "/v1/planned-purchases/"+id, string(update)); w.Code != 200 {
		t.Fatalf("update: %d %s", w.Code, w.Body.String())
	}
	list := doRowRequest(t, handler, "GET", "/v1/planned-purchases", "")
	if list.Code != 200 || !strings.Contains(list.Body.String(), `"cost":600`) {
		t.Fatalf("list: %d %s", list.Code, list.Body.String())
	}
	doc, err := database.LoadModel()
	if err != nil || len(doc.Transactions) != 0 || len(doc.PlannedPurchases) != 1 {
		t.Fatalf("purchase became a transaction: %+v %v", doc, err)
	}
	for _, change := range []string{`"cost":-1`, `"cost":0`, `"earliestDate":"2026-02-30"`, `"fundingAccountId":"missing"`, `"priority":-1`} {
		var invalid map[string]any
		json.Unmarshal([]byte(body), &invalid)
		json.Unmarshal([]byte("{"+change+"}"), &invalid)
		data, _ := json.Marshal(invalid)
		w := doRowRequest(t, handler, "PATCH", "/v1/planned-purchases/"+id, string(data))
		if w.Code == 200 {
			var rejected writeResult[types.PlannedPurchase]
			json.Unmarshal(w.Body.Bytes(), &rejected)
			if rejected.Saved {
				t.Fatalf("invalid purchase saved: %s", change)
			}
		} else if w.Code != 422 {
			t.Fatalf("invalid purchase: %d %s", w.Code, w.Body.String())
		}
	}
	for _, method := range []string{"POST", "PATCH", "DELETE"} {
		path := "/v1/planned-purchases"
		if method != "POST" {
			path += "/" + id
		}
		if w := doRowRequest(t, New(database, Config{ReadOnly: true}), method, path, body); w.Code != http.StatusForbidden {
			t.Fatalf("read-only %s: %d", method, w.Code)
		}
	}
	if w := doRowRequest(t, handler, "DELETE", "/v1/planned-purchases/"+id, ""); w.Code != 200 {
		t.Fatal(w.Body.String())
	}
	if w := doRowRequest(t, handler, "DELETE", "/v1/planned-purchases/"+id, ""); w.Code != 404 {
		t.Fatalf("delete missing: %d", w.Code)
	}
}

func TestPlannedPurchaseAppendAndReorder(t *testing.T) {
	database := openAPIStore(t)
	_, _ = database.CreateAccount(types.Account{ID: "cash", Name: "Cash", Kind: "cash", Enabled: true})
	handler := New(database, Config{})
	for i := 0; i < 3; i++ {
		body := fmt.Sprintf(`{"id":"01900000-0000-7000-8000-%012d","name":"Item","fundingAccountId":"cash","cost":100,"earliestDate":"2026-02-01","enabled":true}`, i)
		w := doRowRequest(t, handler, "POST", "/v1/planned-purchases", body)
		var result writeResult[types.PlannedPurchase]
		json.Unmarshal(w.Body.Bytes(), &result)
		if w.Code != 200 || !result.Saved || result.Result.Priority != i {
			t.Fatalf("append: %d %s", w.Code, w.Body.String())
		}
	}
	w := doRowRequest(t, handler, "POST", "/v1/planned-purchases/reorder", `{"id":"01900000-0000-7000-8000-000000000002","beforeId":"01900000-0000-7000-8000-000000000000"}`)
	if w.Code != 200 {
		t.Fatal(w.Body.String())
	}
	doc, _ := database.LoadModel()
	if doc.PlannedPurchases[0].ID != "01900000-0000-7000-8000-000000000002" || doc.PlannedPurchases[0].Priority != 0 {
		t.Fatalf("order: %+v", doc.PlannedPurchases)
	}
}

func TestPlannedPurchaseSetAsidePerPaycheckField(t *testing.T) {
	database := openAPIStore(t)
	handler := New(database, Config{})
	_ = doRowRequest(t, handler, "POST", "/v1/accounts", `{"id":"cash","name":"Cash","kind":"cash","enabled":true}`)
	const id = "01900000-0000-7000-8000-000000000023"
	// field is optional on create; omitted -> null.
	body := `{"id":"` + id + `","name":"Laptop","fundingAccountId":"cash","cost":2400,"earliestDate":"2026-11-26","enabled":true,"priority":0}`
	if w := doRowRequest(t, handler, "POST", "/v1/planned-purchases", body); w.Code != 200 {
		t.Fatalf("create: %d %s", w.Code, w.Body.String())
	}
	doc, _ := database.LoadModel()
	if len(doc.PlannedPurchases) != 1 || doc.PlannedPurchases[0].SetAsidePerPaycheck != nil {
		t.Fatalf("omitted setAsidePerPaycheck not null %+v", doc.PlannedPurchases)
	}
	// create with field round-trips.
	id2 := "01900000-0000-7000-8000-000000000024"
	body2 := `{"id":"` + id2 + `","name":"Save","fundingAccountId":"cash","cost":2400,"earliestDate":"2026-11-26","enabled":true,"priority":1,"setAsidePerPaycheck":800}`
	if w := doRowRequest(t, handler, "POST", "/v1/planned-purchases", body2); w.Code != 200 {
		t.Fatalf("create2: %d %s", w.Code, w.Body.String())
	}
	// patch sets/clears it.
	if w := doRowRequest(t, handler, "PATCH", "/v1/planned-purchases/"+id, `{"name":"Laptop","fundingAccountId":"cash","cost":2400,"earliestDate":"2026-11-26","enabled":true,"setAsidePerPaycheck":600}`); w.Code != 200 {
		t.Fatalf("patch: %d %s", w.Code, w.Body.String())
	}
	doc, _ = database.LoadModel()
	var p1, p2 *types.PlannedPurchase
	for i := range doc.PlannedPurchases {
		if doc.PlannedPurchases[i].ID == id {
			p1 = &doc.PlannedPurchases[i]
		}
		if doc.PlannedPurchases[i].ID == id2 {
			p2 = &doc.PlannedPurchases[i]
		}
	}
	if p1.SetAsidePerPaycheck == nil || *p1.SetAsidePerPaycheck != 600 {
		t.Fatalf("patched setAside %+v", p1)
	}
	if p2.SetAsidePerPaycheck == nil || *p2.SetAsidePerPaycheck != 800 {
		t.Fatalf("created setAside %+v", p2)
	}
	// list returns the field.
	list := doRowRequest(t, handler, "GET", "/v1/planned-purchases", "")
	if !strings.Contains(list.Body.String(), `"setAsidePerPaycheck":600`) {
		t.Fatalf("list %s", list.Body.String())
	}
	// invalid: 0, negative, > cost, non-finite rejected.
	for _, change := range []string{`"setAsidePerPaycheck":0`, `"setAsidePerPaycheck":-5`, `"setAsidePerPaycheck":99999`, `"setAsidePerPaycheck":1e999`} {
		var invalid map[string]any
		json.Unmarshal([]byte(body2), &invalid)
		json.Unmarshal([]byte("{"+change+"}"), &invalid)
		data, _ := json.Marshal(invalid)
		w := doRowRequest(t, handler, "PATCH", "/v1/planned-purchases/"+id2, string(data))
		if w.Code == 200 {
			var rejected writeResult[types.PlannedPurchase]
			json.Unmarshal(w.Body.Bytes(), &rejected)
			if rejected.Saved {
				t.Fatalf("invalid saved: %s", change)
			}
		} else if w.Code != 422 {
			t.Fatalf("invalid: %d %s", w.Code, w.Body.String())
		}
	}
	// export round-trip.
	doc, _ = database.LoadModel()
	exported, _ := json.Marshal(doc)
	if !strings.Contains(string(exported), `"setAsidePerPaycheck":800`) {
		t.Fatalf("export missing setAsidePerPaycheck %s", string(exported))
	}
}

func TestSafeSpendingPreviewPurchase(t *testing.T) {
	database := openAPIStore(t)
	handler := New(database, Config{})
	_ = doRowRequest(t, handler, "POST", "/v1/accounts", `{"id":"cash","name":"Cash","kind":"cash","enabled":true}`)
	_ = doRowRequest(t, handler, "POST", "/v1/accounts", `{"id":"checking","name":"Checking","kind":"cash","enabled":true}`)
	// a saved purchase on cash.
	const saved = "01900000-0000-7000-8000-000000000025"
	_ = doRowRequest(t, handler, "POST", "/v1/planned-purchases", `{"id":"`+saved+`","name":"Saved","fundingAccountId":"cash","cost":100,"earliestDate":"2026-11-26","enabled":true,"priority":0}`)
	before, _ := json.Marshal(mustLoadModel(t, database))

	// baseline summary.
	baseResp := doRowRequest(t, handler, "GET", "/v1/safe-spending-summary", "")
	var base types.SafeSpendingSummary
	json.Unmarshal(baseResp.Body.Bytes(), &base)

	// Preview replacing an existing id.
	previewReplace := `{"purchase":{"id":"` + saved + `","name":"Saved","fundingAccountId":"cash","cost":500,"earliestDate":"2026-11-26","enabled":true,"priority":0}}`
	w := doRowRequest(t, handler, "POST", "/v1/safe-spending-summary/preview", previewReplace)
	if w.Code != 200 {
		t.Fatalf("preview replace: %d %s", w.Code, w.Body.String())
	}
	var replaced types.SafeSpendingSummary
	json.Unmarshal(w.Body.Bytes(), &replaced)
	if len(replaced.PlannedPurchases) != 1 || replaced.PlannedPurchases[0].PurchaseID != saved {
		t.Fatalf("preview replace purchases %+v", replaced.PlannedPurchases)
	}
	// appending a new purchase adds one queue entry.
	previewAppend := `{"purchase":{"id":"01900000-0000-7000-8000-000000000026","name":"Draft","fundingAccountId":"cash","cost":50,"earliestDate":"2026-11-26","enabled":true}}`
	w2 := doRowRequest(t, handler, "POST", "/v1/safe-spending-summary/preview", previewAppend)
	if w2.Code != 200 {
		t.Fatalf("preview append: %d %s", w2.Code, w2.Body.String())
	}
	var appended types.SafeSpendingSummary
	json.Unmarshal(w2.Body.Bytes(), &appended)
	if len(appended.PlannedPurchases) != 2 {
		t.Fatalf("preview append purchases %+v", appended.PlannedPurchases)
	}
	// appended at end of queue.
	if appended.PlannedPurchases[len(appended.PlannedPurchases)-1].PurchaseID != "01900000-0000-7000-8000-000000000026" {
		t.Fatalf("appended order %+v", appended.PlannedPurchases)
	}
	// absent id appends.
	w3 := doRowRequest(t, handler, "POST", "/v1/safe-spending-summary/preview", `{"purchase":{"name":"NoId","fundingAccountId":"cash","cost":50,"earliestDate":"2026-11-26","enabled":true}}`)
	if w3.Code != 200 {
		t.Fatalf("preview no id: %d %s", w3.Code, w3.Body.String())
	}
	// invalid setAsidePerPaycheck rejected.
	w4 := doRowRequest(t, handler, "POST", "/v1/safe-spending-summary/preview", `{"purchase":{"name":"X","fundingAccountId":"cash","cost":100,"earliestDate":"2026-11-26","enabled":true,"setAsidePerPaycheck":500}}`)
	if w4.Code != 422 {
		t.Fatalf("preview invalid setAside %d %s", w4.Code, w4.Body.String())
	}
	// read-only mode: preview is a compute-only POST, allowed; nothing written.
	ro := New(database, Config{ReadOnly: true})
	if w := doRowRequest(t, ro, "POST", "/v1/safe-spending-summary/preview", previewReplace); w.Code != http.StatusOK {
		t.Fatalf("read-only preview %d %s", w.Code, w.Body.String())
	}
	// nothing written.
	after, _ := json.Marshal(mustLoadModel(t, database))
	if string(before) != string(after) {
		t.Fatalf("preview wrote!\nbefore %s\nafter %s", before, after)
	}
	// baseline unchanged vs fresh read.
	baseResp2 := doRowRequest(t, handler, "GET", "/v1/safe-spending-summary", "")
	var base2 types.SafeSpendingSummary
	json.Unmarshal(baseResp2.Body.Bytes(), &base2)
	if len(base2.PlannedPurchases) != len(base.PlannedPurchases) {
		t.Fatalf("baseline changed %+v", base2.PlannedPurchases)
	}
}

func mustLoadModel(t *testing.T, database store.Store) *types.FinancialModel {
	t.Helper()
	doc, err := database.LoadModel()
	if err != nil {
		t.Fatal(err)
	}
	return doc
}

func TestPlannedPurchasePatchOmissionClearsSetAsidePerPaycheck(t *testing.T) {
	database := openAPIStore(t)
	handler := New(database, Config{})
	_ = doRowRequest(t, handler, "POST", "/v1/accounts", `{"id":"cash","name":"Cash","kind":"cash","enabled":true}`)
	const id = "01900000-0000-7000-8000-000000000027"
	// create with setAsidePerPaycheck set.
	if w := doRowRequest(t, handler, "POST", "/v1/planned-purchases", `{"id":"`+id+`","name":"Laptop","fundingAccountId":"cash","cost":2400,"earliestDate":"2026-11-26","enabled":true,"setAsidePerPaycheck":800}`); w.Code != 200 {
		t.Fatalf("create: %d %s", w.Code, w.Body.String())
	}
	doc, _ := database.LoadModel()
	if len(doc.PlannedPurchases) != 1 || doc.PlannedPurchases[0].SetAsidePerPaycheck == nil || *doc.PlannedPurchases[0].SetAsidePerPaycheck != 800 {
		t.Fatalf("created %+v", doc.PlannedPurchases)
	}
	// PATCH is full-replace: omitted setAsidePerPaycheck clears it (null).
	patch := `{"name":"Laptop","fundingAccountId":"cash","cost":2400,"earliestDate":"2026-11-26","enabled":true}`
	if w := doRowRequest(t, handler, "PATCH", "/v1/planned-purchases/"+id, patch); w.Code != 200 {
		t.Fatalf("patch omit: %d %s", w.Code, w.Body.String())
	}
	doc, _ = database.LoadModel()
	if doc.PlannedPurchases[0].SetAsidePerPaycheck != nil {
		t.Fatalf("omitted not cleared %+v", doc.PlannedPurchases[0])
	}
	// explicit null also clears.
	if w := doRowRequest(t, handler, "PATCH", "/v1/planned-purchases/"+id, `{"name":"Laptop","fundingAccountId":"cash","cost":2400,"earliestDate":"2026-11-26","enabled":true,"setAsidePerPaycheck":800}`); w.Code != 200 {
		t.Fatalf("patch set: %d %s", w.Code, w.Body.String())
	}
	if w := doRowRequest(t, handler, "PATCH", "/v1/planned-purchases/"+id, `{"name":"Laptop","fundingAccountId":"cash","cost":2400,"earliestDate":"2026-11-26","enabled":true,"setAsidePerPaycheck":null}`); w.Code != 200 {
		t.Fatalf("patch null: %d %s", w.Code, w.Body.String())
	}
	doc, _ = database.LoadModel()
	if doc.PlannedPurchases[0].SetAsidePerPaycheck != nil {
		t.Fatalf("null not cleared %+v", doc.PlannedPurchases[0])
	}
	// priority, unlike setAsidePerPaycheck, is preserved when omitted.
	if w := doRowRequest(t, handler, "PATCH", "/v1/planned-purchases/"+id, `{"name":"Laptop","fundingAccountId":"cash","cost":2400,"earliestDate":"2026-11-26","enabled":true,"priority":5}`); w.Code != 200 {
		t.Fatalf("patch priority: %d %s", w.Code, w.Body.String())
	}
	if w := doRowRequest(t, handler, "PATCH", "/v1/planned-purchases/"+id, `{"name":"Laptop","fundingAccountId":"cash","cost":2400,"earliestDate":"2026-11-26","enabled":true}`); w.Code != 200 {
		t.Fatalf("patch omit priority: %d %s", w.Code, w.Body.String())
	}
	doc, _ = database.LoadModel()
	if doc.PlannedPurchases[0].Priority != 5 {
		t.Fatalf("priority not preserved %+v", doc.PlannedPurchases[0])
	}
}
