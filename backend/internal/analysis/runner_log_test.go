package analysis_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/simhozebs/net-worth-estimator/backend/internal/analysis"
	"github.com/simhozebs/net-worth-estimator/backend/internal/simplefin"
	"github.com/simhozebs/net-worth-estimator/backend/internal/store/adapters/sqlite"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

// Each run logs what it reads anew and what it flagged, by transaction ID
// only, so operators can follow Analysis without the browser.
func TestRunnerLogsChangedAndFlaggedTransactions(t *testing.T) {
	var logs bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })

	database, err := sqlite.SetupDatabase(filepath.Join(t.TempDir(), "app.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	scoped, err := database.EnsureUser("owner", "issuer", "owner")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := scoped.CreateAccount(types.Account{ID: "checking", Name: "Checking", Kind: types.AccountKindCash, Enabled: true}); err != nil {
		t.Fatal(err)
	}
	set := &simplefin.AccountSet{Accounts: []simplefin.Account{{ID: "bank", ConnID: "test-conn", Currency: "USD", Balance: "100", BalanceDate: 1785628800, Transactions: []simplefin.Transaction{{ID: "charge", Description: "KLARNA PAY IN 4", Amount: "-25", Posted: 1785628800}}}}}
	translation, err := simplefin.Translate(set, map[string]string{simplefin.AccountKey("test-conn", "bank"): "checking"}, time.Unix(1785628800, 0))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := scoped.ApplySync(nil, simplefin.Reconcile(translation.Pending, translation.Settled, nil, map[string]bool{"checking": true})); err != nil {
		t.Fatal(err)
	}
	rows, err := scoped.LoadBankTransactions()
	if err != nil || len(rows) != 1 {
		t.Fatalf("rows=%d err=%v", len(rows), err)
	}
	charge := rows[0].Transaction.ID

	runner, err := analysis.NewRunner(database, analysis.BNPL{})
	if err != nil {
		t.Fatal(err)
	}
	if err := runner.RunOnce(context.Background()); err != nil {
		t.Fatal(err)
	}

	byMessage := map[string]map[string]any{}
	for _, line := range strings.Split(strings.TrimSpace(logs.String()), "\n") {
		var entry map[string]any
		if err := json.Unmarshal([]byte(line), &entry); err != nil {
			t.Fatalf("log line %q: %v", line, err)
		}
		byMessage[entry["msg"].(string)] = entry
	}
	started, finished := byMessage["analysis run started"], byMessage["analysis run finished"]
	if started == nil || finished == nil {
		t.Fatalf("logs = %s", logs.String())
	}
	if started["analysis_type"] != "bnpl" || started["change_count"] != float64(1) || started["after_revision"] != float64(0) {
		t.Fatalf("started = %v", started)
	}
	if changed, _ := started["changed_transactions"].([]any); len(changed) != 1 || changed[0] != charge+":added" {
		t.Fatalf("changed_transactions = %v", started["changed_transactions"])
	}
	if flagged, _ := finished["flagged_transactions"].([]any); finished["state"] != "succeeded" || finished["finding_count"] != float64(1) || len(flagged) != 1 || flagged[0] != charge+":bnpl" {
		t.Fatalf("finished = %v", finished)
	}
	// The amount check must be token-aware: a plain "-25" substring also
	// matches inside random UUID segments ("...-257d279bf660") and
	// timestamps ("2026-12-25T..."), which are not leaks. "-25" counts as
	// a leak only as a standalone amount token, as in `"amount":"-25"` or
	// a numeric -25.
	amountToken := regexp.MustCompile(`(^|[^0-9A-Za-z-])-25($|[^0-9A-Za-z])`)
	if strings.Contains(logs.String(), "KLARNA") || amountToken.MatchString(logs.String()) {
		t.Fatalf("logs carry transaction details: %s", logs.String())
	}
}

// supersedingAnalysis changes the saved evidence while it computes, so the
// store supersedes its run instead of publishing.
type supersedingAnalysis struct{ change func() error }

func (supersedingAnalysis) Type() string    { return "superseding" }
func (supersedingAnalysis) Version() string { return "v1" }
func (a supersedingAnalysis) Analyze(context.Context, types.AnalysisSnapshot) ([]types.AnalysisDetection, error) {
	if err := a.change(); err != nil {
		return nil, errors.Join(errors.New("change evidence"), err)
	}
	return nil, nil
}

// The finish line reports the state the store saved: a superseded run logs
// that it was not published rather than claiming it finished.
func TestRunnerLogsSupersededRunAsNotPublished(t *testing.T) {
	var logs bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })

	database, err := sqlite.SetupDatabase(filepath.Join(t.TempDir(), "app.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	scoped, err := database.EnsureUser("owner", "issuer", "owner")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := scoped.CreateAccount(types.Account{ID: "checking", Name: "Checking", Kind: types.AccountKindCash, Enabled: true}); err != nil {
		t.Fatal(err)
	}
	sync := func(transactions ...simplefin.Transaction) error {
		set := &simplefin.AccountSet{Accounts: []simplefin.Account{{ID: "bank", ConnID: "test-conn", Currency: "USD", Balance: "100", BalanceDate: 1785628800, Transactions: transactions}}}
		translation, err := simplefin.Translate(set, map[string]string{simplefin.AccountKey("test-conn", "bank"): "checking"}, time.Unix(1785628800, 0))
		if err != nil {
			return err
		}
		_, err = scoped.ApplySync(nil, simplefin.Reconcile(translation.Pending, translation.Settled, nil, map[string]bool{"checking": true}))
		return err
	}
	first := simplefin.Transaction{ID: "first", Description: "COFFEE", Amount: "-5", Posted: 1785628800}
	if err := sync(first); err != nil {
		t.Fatal(err)
	}
	runner, err := analysis.NewRunner(database, supersedingAnalysis{change: func() error {
		return sync(first, simplefin.Transaction{ID: "second", Description: "TEA", Amount: "-4", Posted: 1785628800})
	}})
	if err != nil {
		t.Fatal(err)
	}
	if err := runner.RunOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(logs.String(), `"msg":"analysis run finished"`) {
		t.Fatalf("superseded run logged as finished: %s", logs.String())
	}
	var entry map[string]any
	for _, line := range strings.Split(strings.TrimSpace(logs.String()), "\n") {
		var candidate map[string]any
		if json.Unmarshal([]byte(line), &candidate) == nil && candidate["msg"] == "analysis run not published" {
			entry = candidate
		}
	}
	if entry == nil || entry["state"] != "superseded" || entry["problem"] != "inputs-changed" {
		t.Fatalf("not-published entry = %v; logs = %s", entry, logs.String())
	}
}
