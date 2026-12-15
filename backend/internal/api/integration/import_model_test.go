package integration

import (
	"bytes"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/simhozebs/net-worth-estimator/backend/internal/api/internal/apierror"
	"github.com/simhozebs/net-worth-estimator/backend/internal/store"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

func importTestModel() types.FinancialModel {
	return types.FinancialModel{
		Accounts: []types.Account{
			{ID: "checking", Name: "Checking", Kind: types.AccountKindCash, Enabled: true, Display: types.PassthroughDisplay("checking", "Checking")},
			{ID: "savings", Name: "Savings", Kind: types.AccountKindCash, Enabled: true, Display: types.PassthroughDisplay("savings", "Savings")},
		},
		Checkpoints: []types.Checkpoint{},
		Transactions: []types.Transaction{{
			ID: "01900000-0000-7000-8000-000000000001", Name: "Rent", SourceAccountID: ptr("checking"),
			Destinations: []string{"savings"},
			Amount: types.TransactionAmountResolution{
				Resolver: "expression",
				Config:   map[string]any{"expression": "100"},
				Inputs:   map[string]types.AmountInputBinding{},
			},
			PostedTime:      1785542400,
			TransactionTime: 1785542400,
			Enabled:         true,
			Source:          "simplefin",
			Pending:         true,
			ExecutionOrder:  7,
		}},
		Schedules: []types.Schedule{
			{
				ID: "01900000-0000-7000-8000-000000000003", Name: "Salary", Destinations: []string{"checking"},
				Amount:     types.TransactionAmountResolution{Resolver: "expression", Config: map[string]any{"expression": "100"}, Inputs: map[string]types.AmountInputBinding{}},
				Recurrence: types.Recurrence{Unit: types.RecurrenceMonth, Interval: 1, MonthlyMode: types.RecurrenceMonthlyByDate}, StartDate: "2026-01-01", Priority: 1, Enabled: true,
			},
			{
				ID: "01900000-0000-7000-8000-000000000004", Name: "Gym", Destinations: []string{"checking"},
				Amount:     types.TransactionAmountResolution{Resolver: "expression", Config: map[string]any{"expression": "40"}, Inputs: map[string]types.AmountInputBinding{}},
				Recurrence: types.Recurrence{Unit: types.RecurrenceMonth, Interval: 1, MonthlyMode: types.RecurrenceMonthlyByDate}, StartDate: "2026-02-01", Priority: 2, Enabled: true,
			},
		},
		Evaluations: types.EmptyEvaluationTables(),
	}
}

func importRequest(t *testing.T, handler http.Handler, body any) writeResult[struct{}] {
	t.Helper()
	payload, err := json.Marshal(body)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	response := doRowRequest(t, handler, http.MethodPost, "/v1/model/import", string(payload))
	if response.Code != http.StatusOK {
		t.Fatalf("import status = %d, body %s", response.Code, response.Body.String())
	}
	var result struct {
		Value    struct{}                     `json:"value"`
		Issues   []types.ModelValidationIssue `json:"issues"`
		Saved    bool                         `json:"saved"`
		Revision string                       `json:"revision"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatalf("decode import: %v", err)
	}
	return writeResult[struct{}]{Result: result.Value, Issues: result.Issues, Saved: result.Saved, Revision: result.Revision}
}

func TestImportModelMergesReviewedDocument(t *testing.T) {
	database := openAPIStore(t)
	seed := importTestModel()
	if _, err := database.ImportModel(&seed); err != nil {
		t.Fatalf("seed import: %v", err)
	}
	handler := New(database, Config{})

	document := importTestModel()
	document.Transactions[0].Name = "Rent revised"
	document.Transactions = append(document.Transactions, types.Transaction{
		ID: "01900000-0000-7000-8000-000000000002", Name: "Food", SourceAccountID: ptr("checking"),
		Destinations: []string{"savings"},
		Amount: types.TransactionAmountResolution{
			Resolver: "expression",
			Config:   map[string]any{"expression": "25"},
			Inputs:   map[string]types.AmountInputBinding{},
		},
		PostedTime: 1785628800, TransactionTime: 1785628800, Enabled: true,
	})
	document.Schedules[0].Name = "Salary revised"
	document.Schedules[0], document.Schedules[1] = document.Schedules[1], document.Schedules[0]
	document.Schedules[0].Priority, document.Schedules[1].Priority = 1, 2

	result := importRequest(t, handler, map[string]any{"model": document})
	if !result.Saved {
		t.Fatalf("import issues = %+v", result.Issues)
	}
	stored, err := database.LoadModel()
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if len(stored.Transactions) != 2 {
		t.Fatalf("transactions = %+v, want the reviewed rows", stored.Transactions)
	}
	rent := stored.Transactions[0]
	if rent.Name != "Rent revised" {
		t.Fatalf("name = %q, want the document value", rent.Name)
	}
	if rent.Source != "user" || rent.ExecutionOrder != 7 {
		t.Fatalf("lifecycle = source %q order %d, want stored values", rent.Source, rent.ExecutionOrder)
	}
	if stored.Transactions[1].ID != "01900000-0000-7000-8000-000000000002" {
		t.Fatalf("second transaction = %+v, want the new row", stored.Transactions[1])
	}
	if len(stored.Schedules) != 2 || stored.Schedules[0].ID != "01900000-0000-7000-8000-000000000004" || stored.Schedules[0].Name != "Gym" {
		t.Fatalf("schedules = %+v, want the document order", stored.Schedules)
	}
	if stored.Schedules[1].Name != "Salary revised" {
		t.Fatalf("schedule name = %q, want the document value", stored.Schedules[1].Name)
	}
}

func TestImportModelReleasesClaimsBeforeDeletingSchedule(t *testing.T) {
	database := openAPIStore(t)
	seed := importTestModel()
	seed.Transactions[0].Claim = &types.TransactionClaim{
		ScheduleID:     seed.Schedules[0].ID,
		OccurrenceDate: "2026-01-01",
	}
	if _, err := database.ImportModel(&seed); err != nil {
		t.Fatalf("seed import: %v", err)
	}
	handler := New(database, Config{})

	document := importTestModel()
	document.Transactions[0].Claim = nil
	document.Schedules = document.Schedules[1:]
	result := importRequest(t, handler, map[string]any{"model": document})
	if !result.Saved {
		t.Fatalf("import issues = %+v", result.Issues)
	}
	stored, err := database.LoadModel()
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if len(stored.Schedules) != 1 || stored.Schedules[0].ID != seed.Schedules[1].ID {
		t.Fatalf("schedules = %+v, want the removed schedule gone", stored.Schedules)
	}
	if stored.Transactions[0].Claim != nil {
		t.Fatalf("claim = %+v, want the document's release", stored.Transactions[0].Claim)
	}
}

func TestImportModelCreatesClaimedOccurrenceOnEmptyServer(t *testing.T) {
	database := openAPIStore(t)
	handler := New(database, Config{})
	document := importTestModel()
	document.Transactions[0].Claim = &types.TransactionClaim{
		ScheduleID:     document.Schedules[0].ID,
		OccurrenceDate: "2026-01-01",
	}
	result := importRequest(t, handler, map[string]any{"model": document})
	if !result.Saved {
		t.Fatalf("import issues = %+v", result.Issues)
	}
	stored, err := database.LoadModel()
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if stored == nil || len(stored.Transactions) != 1 || stored.Transactions[0].Claim == nil {
		t.Fatalf("transactions = %+v, want the claimed occurrence", stored)
	}
}

func TestImportModelRejectsInvalidDocumentWithoutWriting(t *testing.T) {
	database := openAPIStore(t)
	seed := importTestModel()
	if _, err := database.ImportModel(&seed); err != nil {
		t.Fatalf("seed import: %v", err)
	}
	handler := New(database, Config{})

	document := importTestModel()
	document.Transactions[0].Destinations = []string{"missing"}
	result := importRequest(t, handler, map[string]any{"model": document})
	if result.Saved {
		t.Fatal("invalid import reported saved")
	}
	if len(result.Issues) == 0 {
		t.Fatal("invalid import reported no issues")
	}
	stored, err := database.LoadModel()
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if stored.Transactions[0].Destinations[0] != "savings" {
		t.Fatalf("stored destinations = %+v, want the original row", stored.Transactions[0].Destinations)
	}
}

func evaluationInstanceIDs[T any](rows []types.EvaluationInstance[T]) []string {
	ids := make([]string, len(rows))
	for index, row := range rows {
		ids[index] = row.InstanceID
	}
	return ids
}

// TestImportModelRestoresEvaluationOrder pins that an incremental import
// restores each evaluation kind's document order: a document that reorders
// instances within a kind stores that order, and re-importing the same
// document (a no-op reorder) leaves positions unchanged.
func TestImportModelRestoresEvaluationOrder(t *testing.T) {
	database := openAPIStore(t)
	seed := importTestModel()
	fiConfig := map[string]any{
		"minimumNetWorth": 0.0, "annualExpenseTarget": 0.0, "annualExpenseGrowthRate": 0.0,
		"withdrawalRate": 0.0, "evaluationYears": 1.0, "requiredConfidence": 0.5,
		"sources": []any{}, "continuingTransactionIds": []any{}, "principalPolicy": "allow-drawdown",
	}
	seed.Evaluations.Rows[types.EvaluationTypeFinancialIndependence] = []types.EvaluationInstance[types.JsonValue]{
		{InstanceID: "fi-first", Name: "FI first", Enabled: true, Config: fiConfig},
		{InstanceID: "fi-second", Name: "FI second", Enabled: true, Config: fiConfig},
	}
	seed.Evaluations.Rows[types.EvaluationTypeNetWorthThreshold] = []types.EvaluationInstance[types.JsonValue]{
		{InstanceID: "threshold-first", Name: "Threshold first", Enabled: true, Config: map[string]any{"target": 100.0}},
		{InstanceID: "threshold-second", Name: "Threshold second", Enabled: true, Config: map[string]any{"target": 200.0}},
	}
	seed.Evaluations.Rows[types.EvaluationTypeAccountBalance] = []types.EvaluationInstance[types.JsonValue]{
		{InstanceID: "balance-first", Name: "Balance first", Enabled: true, Config: map[string]any{"accountId": "checking", "target": 10.0}},
		{InstanceID: "balance-second", Name: "Balance second", Enabled: true, Config: map[string]any{"accountId": "checking", "target": 20.0}},
	}
	seed.Evaluations.Rows[types.EvaluationTypeTransactionFulfillment] = []types.EvaluationInstance[types.JsonValue]{
		{InstanceID: "fulfillment-first", Name: "Fulfillment first", Enabled: true, Config: map[string]any{"transactionIds": []any{seed.Transactions[0].ID}}},
		{InstanceID: "fulfillment-second", Name: "Fulfillment second", Enabled: true, Config: map[string]any{"transactionIds": []any{seed.Transactions[0].ID}}},
	}
	seed.Evaluations.Rows[types.EvaluationTypeCycleFulfillment] = []types.EvaluationInstance[types.JsonValue]{
		{InstanceID: "cycle-first", Name: "Cycle first", Enabled: true, Config: map[string]any{"accountIds": []any{"checking"}, "statementDay": 15.0, "budget": 100.0}},
		{InstanceID: "cycle-second", Name: "Cycle second", Enabled: true, Config: map[string]any{"accountIds": []any{"checking"}, "statementDay": 15.0, "budget": 200.0}},
	}
	if _, err := database.ImportModel(&seed); err != nil {
		t.Fatalf("seed import: %v", err)
	}
	handler := New(database, Config{})

	document := importTestModel()
	document.Evaluations.Rows[types.EvaluationTypeFinancialIndependence] = []types.EvaluationInstance[types.JsonValue]{seed.Evaluations.Rows[types.EvaluationTypeFinancialIndependence][1], seed.Evaluations.Rows[types.EvaluationTypeFinancialIndependence][0]}
	document.Evaluations.Rows[types.EvaluationTypeNetWorthThreshold] = []types.EvaluationInstance[types.JsonValue]{seed.Evaluations.Rows[types.EvaluationTypeNetWorthThreshold][1], seed.Evaluations.Rows[types.EvaluationTypeNetWorthThreshold][0]}
	document.Evaluations.Rows[types.EvaluationTypeAccountBalance] = []types.EvaluationInstance[types.JsonValue]{seed.Evaluations.Rows[types.EvaluationTypeAccountBalance][1], seed.Evaluations.Rows[types.EvaluationTypeAccountBalance][0]}
	document.Evaluations.Rows[types.EvaluationTypeTransactionFulfillment] = []types.EvaluationInstance[types.JsonValue]{seed.Evaluations.Rows[types.EvaluationTypeTransactionFulfillment][1], seed.Evaluations.Rows[types.EvaluationTypeTransactionFulfillment][0]}
	document.Evaluations.Rows[types.EvaluationTypeCycleFulfillment] = []types.EvaluationInstance[types.JsonValue]{seed.Evaluations.Rows[types.EvaluationTypeCycleFulfillment][1], seed.Evaluations.Rows[types.EvaluationTypeCycleFulfillment][0]}

	assertDocumentOrder := func(stage string) {
		t.Helper()
		stored, err := database.LoadModel()
		if err != nil {
			t.Fatalf("%s load: %v", stage, err)
		}
		checks := []struct {
			kind string
			got  []string
			want []string
		}{
			{"financialIndependence", evaluationInstanceIDs(stored.Evaluations.Rows[types.EvaluationTypeFinancialIndependence]), []string{"fi-second", "fi-first"}},
			{"netWorthThreshold", evaluationInstanceIDs(stored.Evaluations.Rows[types.EvaluationTypeNetWorthThreshold]), []string{"threshold-second", "threshold-first"}},
			{"accountBalance", evaluationInstanceIDs(stored.Evaluations.Rows[types.EvaluationTypeAccountBalance]), []string{"balance-second", "balance-first"}},
			{"transactionFulfillment", evaluationInstanceIDs(stored.Evaluations.Rows[types.EvaluationTypeTransactionFulfillment]), []string{"fulfillment-second", "fulfillment-first"}},
			{"cycleFulfillment", evaluationInstanceIDs(stored.Evaluations.Rows[types.EvaluationTypeCycleFulfillment]), []string{"cycle-second", "cycle-first"}},
		}
		for _, check := range checks {
			if !slices.Equal(check.got, check.want) {
				t.Errorf("%s %s order = %v, want the document order %v", stage, check.kind, check.got, check.want)
			}
		}
	}

	result := importRequest(t, handler, map[string]any{"model": document})
	if !result.Saved {
		t.Fatalf("import issues = %+v", result.Issues)
	}
	assertDocumentOrder("reordered import")

	// A no-op reorder leaves positions unchanged.
	result = importRequest(t, handler, map[string]any{"model": document})
	if !result.Saved {
		t.Fatalf("no-op import issues = %+v", result.Issues)
	}
	assertDocumentOrder("no-op import")
}

// TestImportModelAcceptsFractionalEvaluationYears pins that the per-kind
// config schema never rejects a shape the FI parser accepts: the parser
// truncates any finite evaluationYears number, so a fractional value
// must pass the HTTP boundary and save.
func TestImportModelAcceptsFractionalEvaluationYears(t *testing.T) {
	database := openAPIStore(t)
	handler := New(database, Config{})

	document := importTestModel()
	document.Evaluations.Rows[types.EvaluationTypeFinancialIndependence] = []types.EvaluationInstance[types.JsonValue]{{
		InstanceID: "fi-fractional", Name: "FI fractional", Enabled: true,
		Config: map[string]any{
			"minimumNetWorth": 0.0, "annualExpenseTarget": 0.0, "annualExpenseGrowthRate": 0.0,
			"withdrawalRate": 0.04, "evaluationYears": 2.7, "requiredConfidence": 0.5,
			"sources": []any{}, "continuingTransactionIds": []any{}, "principalPolicy": "allow-drawdown",
		},
	}}

	result := importRequest(t, handler, map[string]any{"model": document})
	if !result.Saved {
		t.Fatalf("fractional evaluationYears import issues = %+v", result.Issues)
	}
	stored, err := database.LoadModel()
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	rows := stored.Evaluations.Rows[types.EvaluationTypeFinancialIndependence]
	if len(rows) != 1 {
		t.Fatalf("stored FI rows = %+v, want the imported instance", rows)
	}
	config, ok := rows[0].Config.(map[string]any)
	if !ok || config["evaluationYears"] != 2.7 {
		t.Fatalf("stored FI config = %+v, want fractional evaluationYears preserved raw", rows[0].Config)
	}
}

// TestImportModelPreservesIdenticalSyncCheckpoint pins the 064
// provenance rule: importing a document whose checkpoint is
// byte-identical to the stored banksync row (balance and available
// balance) leaves the sync row sync-owned, so a later sync at the same
// instant still updates it; a changed balance makes the owner row win.
func TestImportModelPreservesIdenticalSyncCheckpoint(t *testing.T) {
	database := openAPIStore(t)
	seed := importTestModel()
	if _, err := database.ImportModel(&seed); err != nil {
		t.Fatalf("seed import: %v", err)
	}
	const instant = int64(1785542400)
	available := 90.0
	summary, err := database.ApplySync([]store.SyncCheckpoint{{
		AccountID: "checking", Balance: 100, AvailableBalance: &available,
		Source: store.SourceBankSync, Provider: store.ProviderSimpleFIN, ObservedAt: instant,
	}}, nil)
	if err != nil || summary.CheckpointsInserted != 1 {
		t.Fatalf("seed sync checkpoint: %+v, %v", summary, err)
	}
	handler := New(database, Config{})

	stored, err := database.LoadModel()
	if err != nil {
		t.Fatal(err)
	}
	result := importRequest(t, handler, map[string]any{"model": *stored})
	if !result.Saved {
		t.Fatalf("identical import issues = %+v", result.Issues)
	}
	after, err := database.LoadModel()
	if err != nil {
		t.Fatal(err)
	}
	if len(after.Checkpoints) != 1 {
		t.Fatalf("checkpoints = %+v, want the sync row", after.Checkpoints)
	}
	cp := after.Checkpoints[0]
	if cp.Source != store.SourceBankSync || cp.Balance != 100 || cp.AvailableBalance == nil || *cp.AvailableBalance != 90 {
		t.Fatalf("checkpoint after identical import = %+v, want banksync 100/90", cp)
	}

	// The row is still sync-owned by the same provider: a same-instant
	// sync refresh updates it instead of being skipped.
	refreshed := 95.0
	summary, err = database.ApplySync([]store.SyncCheckpoint{{
		AccountID: "checking", Balance: 110, AvailableBalance: &refreshed,
		Source: store.SourceBankSync, Provider: store.ProviderSimpleFIN, ObservedAt: instant,
	}}, nil)
	if err != nil || summary.CheckpointsUpdated != 1 {
		t.Fatalf("same-instant sync after import: %+v, %v", summary, err)
	}

	// A genuinely differing balance makes the owner checkpoint win and
	// clears the bank available balance.
	document, err := database.LoadModel()
	if err != nil {
		t.Fatal(err)
	}
	document.Checkpoints[0].Balance = 50
	result = importRequest(t, handler, map[string]any{"model": *document})
	if !result.Saved {
		t.Fatalf("changed-balance import issues = %+v", result.Issues)
	}
	after, err = database.LoadModel()
	if err != nil {
		t.Fatal(err)
	}
	cp = after.Checkpoints[0]
	if cp.Source != store.SourceUser || cp.Balance != 50 || cp.AvailableBalance != nil {
		t.Fatalf("checkpoint after changed import = %+v, want owner 50 with no available balance", cp)
	}
}

// failingImportStore injects a store failure into the reviewed import.
type failingImportStore struct {
	store.Store
}

func (failingImportStore) ImportReviewedModel(current, next *types.FinancialModel) error {
	return errors.New("injected store failure")
}

// TestImportModelStoreErrorIs500Not422 pins the 065 error mapping: a
// store failure during the import transaction is a 500, never the
// validation 422 reserved for invalid documents. The body carries only
// the generic internal-error message (finding 039); the full store
// error goes to the log.
func TestImportModelStoreErrorIs500Not422(t *testing.T) {
	var logs bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })

	database := openAPIStore(t)
	seed := importTestModel()
	if _, err := database.ImportModel(&seed); err != nil {
		t.Fatalf("seed import: %v", err)
	}
	handler := New(failingImportStore{Store: database}, Config{})
	payload, err := json.Marshal(map[string]any{"model": importTestModel()})
	if err != nil {
		t.Fatal(err)
	}
	response := doRowRequest(t, handler, http.MethodPost, "/v1/model/import", string(payload))
	if response.Code != http.StatusInternalServerError {
		t.Fatalf("store failure status = %d, want 500, body %s", response.Code, response.Body.String())
	}
	body := response.Body.String()
	if strings.Contains(body, "injected store failure") {
		t.Fatalf("500 body leaked the raw store error: %s", body)
	}
	var problem struct {
		Detail string `json:"detail"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &problem); err != nil {
		t.Fatalf("decode 500 problem: %v, body %s", err, body)
	}
	if problem.Detail != apierror.GenericMessage {
		t.Fatalf("500 detail = %q, want generic %q", problem.Detail, apierror.GenericMessage)
	}
	if !strings.Contains(logs.String(), "injected store failure") {
		t.Fatalf("full store error missing from log: %s", logs.String())
	}
}
