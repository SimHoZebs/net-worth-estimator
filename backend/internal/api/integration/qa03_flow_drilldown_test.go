package integration

import (
	"bytes"
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/simhozebs/net-worth-estimator/backend/internal/store"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

// QA-03 journey 4: flow drilldowns over the stored model.
//
// Rows enter through the production row APIs, and the journey pins two
// backend properties of the flow graph: node-level sums describe the same
// money as the edge totals, and narrowing the window drops the rows
// outside it.

func qa03FlowsGraph(t *testing.T, handler http.Handler, start, end string) *types.FlowGraph {
	t.Helper()
	raw, err := json.Marshal(projectionRequestBody{
		Settings: qa03ProjectionSettings(),
		Range:    &projectionRange{StartDate: start, EndDate: end},
	})
	if err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodPost, "/v1/flows", bytes.NewReader(raw))
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("flows status = %d, body %s", response.Code, response.Body.String())
	}
	var payload struct {
		Graph *types.FlowGraph `json:"graph"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	if payload.Graph == nil {
		t.Fatalf("flows has no graph: %s", response.Body.String())
	}
	return payload.Graph
}

func qa03CreateRow(t *testing.T, handler http.Handler, path, body string) string {
	t.Helper()
	response := doRowRequest(t, handler, http.MethodPost, path, body)
	if response.Code != http.StatusOK {
		t.Fatalf("POST %s = %d %s", path, response.Code, response.Body.String())
	}
	var payload struct {
		Result struct {
			ID string `json:"id"`
		} `json:"value"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	if payload.Result.ID == "" {
		t.Fatalf("POST %s returned no row ID: %s", path, response.Body.String())
	}
	return payload.Result.ID
}

func TestQA03FlowDrilldownNodeSumsAndJuneNarrowing(t *testing.T) {
	database := openAPIStore(t)
	handler := New(database, Config{})

	checking := qa03CreateRow(t, handler, "/v1/accounts", `{"name":"Checking","kind":"cash","enabled":true}`)
	savings := qa03CreateRow(t, handler, "/v1/accounts", `{"name":"Savings","kind":"cash","enabled":true}`)
	if _, err := database.SaveCheckpoint(types.Checkpoint{AccountID: checking, Balance: 5000, Source: store.SourceUser, ObservedAt: 1774958400}); err != nil {
		t.Fatalf("seed checkpoint: %v", err)
	}

	// One inflow, one outflow, one account-to-account transfer in June, and
	// a second outflow in July so window narrowing has something to drop.
	outflowJune := qa03CreateRow(t, handler, "/v1/transactions",
		`{"name":"Groceries","sourceAccountId":"`+checking+`","destinations":null,"amount":{"resolver":"expression","config":{"expression":"100"},"inputs":{}},"date":"2026-06-15","enabled":true}`)
	inflowJune := qa03CreateRow(t, handler, "/v1/transactions",
		`{"name":"Salary","sourceAccountId":null,"destinations":["`+checking+`"],"amount":{"resolver":"expression","config":{"expression":"2000"},"inputs":{}},"date":"2026-06-15","enabled":true}`)
	transferJune := qa03CreateRow(t, handler, "/v1/transactions",
		`{"name":"Save","sourceAccountId":"`+checking+`","destinations":["`+savings+`"],"amount":{"resolver":"expression","config":{"expression":"500"},"inputs":{}},"date":"2026-06-15","enabled":true}`)
	outflowJuly := qa03CreateRow(t, handler, "/v1/transactions",
		`{"name":"Fuel","sourceAccountId":"`+checking+`","destinations":null,"amount":{"resolver":"expression","config":{"expression":"40"},"inputs":{}},"date":"2026-07-15","enabled":true}`)

	model, err := database.LoadModel()
	if err != nil {
		t.Fatal(err)
	}
	known := map[string]bool{}
	for _, transaction := range model.Transactions {
		known[transaction.ID] = true
	}
	for _, id := range []string{outflowJune, inflowJune, transferJune, outflowJuly} {
		if !known[id] {
			t.Fatalf("transaction %s missing from the stored model", id)
		}
	}

	graph := qa03FlowsGraph(t, handler, "2026-01-01", "2026-12-31")

	// Node-level sums describe the same money as the edge totals: every
	// edge credits its from-side and its to-side, so both node sums equal
	// the all-edges total with transfers counted once.
	var nodeIn, nodeOut float64
	for _, node := range graph.Nodes {
		nodeIn += node.Inflow
		nodeOut += node.Outflow
	}
	edgeIn := graph.Totals.Actual.Inflow + graph.Totals.Projected.Inflow
	edgeOut := graph.Totals.Actual.Outflow + graph.Totals.Projected.Outflow
	edgeTransfer := graph.Totals.Actual.Transfer + graph.Totals.Projected.Transfer
	edgeAll := edgeIn + edgeOut + edgeTransfer
	if math.Abs(nodeIn-edgeAll) > 0.001 || math.Abs(nodeOut-edgeAll) > 0.001 {
		t.Fatalf("nodes in=%.2f out=%.2f disagree with all-edges total %.2f",
			nodeIn, nodeOut, edgeAll)
	}

	// Narrowing the window to June drops the July source and its amount.
	june := qa03FlowsGraph(t, handler, "2026-06-01", "2026-06-30")
	juneOut := june.Totals.Actual.Outflow + june.Totals.Projected.Outflow
	if math.Abs(juneOut-100) > 0.001 {
		t.Fatalf("june outflow = %.2f, want 100 without July", juneOut)
	}
	for _, edge := range june.Edges {
		for _, source := range edge.Sources {
			if source.TransactionID == outflowJuly {
				t.Fatalf("july source %+v leaks into the june window", source)
			}
		}
	}
}
