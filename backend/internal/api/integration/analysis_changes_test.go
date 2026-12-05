package integration

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/simhozebs/net-worth-estimator/backend/internal/analysis"
	"github.com/simhozebs/net-worth-estimator/backend/internal/simplefin"
	"github.com/simhozebs/net-worth-estimator/backend/internal/store"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

type analysisChangesStatus struct {
	Type            string `json:"type"`
	State           string `json:"state"`
	CurrentRevision int64  `json:"currentRevision"`
	Changes         *struct {
		AfterRevision   int64 `json:"afterRevision"`
		ThroughRevision int64 `json:"throughRevision"`
		Total           int   `json:"total"`
		Items           []struct {
			TransactionID string `json:"transactionId"`
			Revision      int64  `json:"revision"`
			Kind          string `json:"kind"`
		} `json:"items"`
	} `json:"changes"`
}

func syncBankTransactions(t *testing.T, scoped store.Store, transactions ...simplefin.Transaction) {
	t.Helper()
	set := &simplefin.AccountSet{Accounts: []simplefin.Account{{ID: "bank", ConnID: "test-conn", Currency: "USD", Balance: "100", BalanceDate: 1785628800, Transactions: transactions}}}
	translation, err := simplefin.Translate(set, map[string]string{simplefin.AccountKey("test-conn", "bank"): "checking"}, time.Unix(1785628800, 0))
	if err != nil {
		t.Fatal(err)
	}
	directives := simplefin.Reconcile(translation.Pending, translation.Settled, nil, map[string]bool{"checking": true})
	if _, err := scoped.ApplySync(nil, directives); err != nil {
		t.Fatal(err)
	}
}

func bnplStatus(t *testing.T, scoped store.Store) analysisChangesStatus {
	t.Helper()
	response := httptest.NewRecorder()
	New(scoped, Config{}).ServeHTTP(response, httptest.NewRequest("GET", "/v1/analyses", nil))
	var output struct {
		Analyses []analysisChangesStatus `json:"analyses"`
	}
	if response.Code != 200 || json.Unmarshal(response.Body.Bytes(), &output) != nil {
		t.Fatalf("GET /v1/analyses=%d %s", response.Code, response.Body.String())
	}
	for _, status := range output.Analyses {
		if status.Type == "bnpl" {
			return status
		}
	}
	t.Fatal("bnpl status missing")
	return analysisChangesStatus{}
}

func transactionIDs(t *testing.T, scoped store.Store) map[string]string {
	t.Helper()
	rows, err := scoped.LoadBankTransactions()
	if err != nil {
		t.Fatal(err)
	}
	ids := map[string]string{}
	for _, row := range rows {
		ids[row.Transaction.Name] = row.Transaction.ID
	}
	return ids
}

// The status read names the bank facts each Analysis reads anew: queued work
// lists changes after the latest succeeded run, a finished run keeps the
// window it read, and the next sync opens a window with only its own changes.
func TestAnalysisStatusListsChangesEachRunPicksUp(t *testing.T) {
	scoped := openAPIStore(t)
	if _, err := scoped.CreateAccount(types.Account{ID: "checking", Name: "Checking", Kind: types.AccountKindCash, Enabled: true}); err != nil {
		t.Fatal(err)
	}
	syncBankTransactions(t, scoped, simplefin.Transaction{ID: "first", Description: "KLARNA PAY IN 4", Amount: "-25", Posted: 1785628800})
	first := transactionIDs(t, scoped)["KLARNA PAY IN 4"]

	queued := bnplStatus(t, scoped)
	if queued.State != "queued" || queued.Changes == nil || queued.Changes.AfterRevision != 0 || queued.Changes.ThroughRevision != queued.CurrentRevision {
		t.Fatalf("queued window = %+v", queued)
	}
	if queued.Changes.Total != 1 || len(queued.Changes.Items) != 1 || queued.Changes.Items[0].TransactionID != first || queued.Changes.Items[0].Kind != "added" {
		t.Fatalf("queued changes = %+v", queued.Changes)
	}

	run, input, claimed, err := scoped.ClaimAnalysis("bnpl", analysis.BNPLVersion)
	if err != nil || !claimed {
		t.Fatalf("claim %v %v", claimed, err)
	}
	running := bnplStatus(t, scoped)
	if running.State != "running" || running.Changes == nil || running.Changes.ThroughRevision != run.InputRevision || running.Changes.Total != 1 {
		t.Fatalf("running window = %+v", running)
	}
	findings, err := (analysis.BNPL{}).Analyze(context.Background(), input)
	if err != nil {
		t.Fatal(err)
	}
	if err := scoped.CompleteAnalysis(run, findings, ""); err != nil {
		t.Fatal(err)
	}
	done := bnplStatus(t, scoped)
	if done.State != "succeeded" || done.Changes == nil || done.Changes.AfterRevision != 0 || done.Changes.ThroughRevision != run.InputRevision || done.Changes.Total != 1 {
		t.Fatalf("finished window = %+v", done)
	}

	syncBankTransactions(t, scoped,
		simplefin.Transaction{ID: "first", Description: "KLARNA PAY IN 4", Amount: "-25", Posted: 1785628800},
		simplefin.Transaction{ID: "second", Description: "AFFIRM PAY IN 4", Amount: "-40", Posted: 1785628800},
	)
	second := transactionIDs(t, scoped)["AFFIRM PAY IN 4"]
	next := bnplStatus(t, scoped)
	if next.State != "queued" || next.Changes == nil || next.Changes.AfterRevision != run.InputRevision || next.Changes.ThroughRevision != next.CurrentRevision {
		t.Fatalf("next window = %+v", next)
	}
	if next.Changes.Total != 1 || next.Changes.Items[0].TransactionID != second {
		t.Fatalf("next changes = %+v, want only %s", next.Changes, second)
	}
}
