package sqlite

import (
	"testing"

	"github.com/simhozebs/net-worth-estimator/backend/internal/domain"
	"github.com/simhozebs/net-worth-estimator/backend/internal/store"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

// TestImportReviewedModelPreservesLoanComponents proves a reviewed import
// that touches a loan's interest account does not synthesize a passthrough
// display for it: the component stays display-less under the principal's
// grouped display, so the imported model still validates.
func TestImportReviewedModelPreservesLoanComponents(t *testing.T) {
	database := openTestStore(t)
	if _, err := database.CreateAccount(types.Account{ID: "cash", Name: "Cash", Kind: types.AccountKindCash, Enabled: true}); err != nil {
		t.Fatal(err)
	}
	bundle, err := domain.BuildLoan("principal", "interest", "charge", "payment", types.LoanTerms{Name: "Loan", Principal: 1000, AccruedInterest: 10, ObservedAt: 1783987199, AnnualRate: 0.12, InterestFrequency: "monthly", InterestStartDate: "2026-08-13", Payment: 50, PaymentFrequency: "monthly", PaymentStartDate: "2026-08-13", FundingAccountID: "cash", Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := database.SaveLoan(bundle, true); err != nil {
		t.Fatal(err)
	}
	current, err := database.LoadModel()
	if err != nil {
		t.Fatal(err)
	}
	candidate := *current
	candidate.Accounts = append([]types.Account(nil), current.Accounts...)
	candidate.Schedules = append([]types.Schedule(nil), current.Schedules...)
	for i := range candidate.Accounts {
		if candidate.Accounts[i].ID == "interest" {
			candidate.Accounts[i].Name = "Loan interest renamed"
		}
	}
	for i := range candidate.Schedules {
		if candidate.Schedules[i].ID == "charge" {
			candidate.Schedules[i].Recurrence = types.Recurrence{Unit: types.RecurrenceWeek, Interval: 2, Weekdays: []int{6}}
			candidate.Schedules[i].StartDate = "2026-11-07"
		}
	}
	if err := database.ImportReviewedModel(current, &candidate); err != nil {
		t.Fatalf("reviewed import: %v", err)
	}
	stored, err := database.LoadModel()
	if err != nil {
		t.Fatal(err)
	}
	for _, account := range stored.Accounts {
		if account.ID == "interest" && account.Display != nil {
			t.Fatalf("interest account display = %+v, want nil (claimed component)", account.Display)
		}
	}
	for _, schedule := range stored.Schedules {
		if schedule.ID == "charge" && (schedule.Recurrence.Unit != types.RecurrenceWeek || schedule.Recurrence.Interval != 2) {
			t.Fatalf("charge recurrence = %+v, want biweekly", schedule.Recurrence)
		}
	}
	if _, err := domain.ResolveCurrentPosition(stored, "2026-11-15", types.ModelOverrides{}); err != nil {
		t.Fatalf("imported loan model must validate: %v", err)
	}
}

func loanBundleForImportTest(t *testing.T) types.LoanBundle {
	t.Helper()
	bundle, err := domain.BuildLoan("principal", "interest", "charge", "payment", types.LoanTerms{Name: "Loan", Principal: 1000, AccruedInterest: 10, ObservedAt: 1783987199, AnnualRate: 0.12, InterestFrequency: "monthly", InterestStartDate: "2026-08-13", Payment: 50, PaymentFrequency: "monthly", PaymentStartDate: "2026-08-13", FundingAccountID: "cash", Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	return bundle
}

func TestImportReviewedModelCreatesLoanWithoutInterestDisplay(t *testing.T) {
	database := openSQLiteStore(t)
	bundle := loanBundleForImportTest(t)
	model := &types.FinancialModel{
		Accounts:    append([]types.Account{{ID: "cash", Name: "Cash", Kind: types.AccountKindCash, Enabled: true}}, bundle.Accounts...),
		Schedules:   bundle.Schedules,
		Checkpoints: bundle.Checkpoints,
		Evaluations: types.EmptyEvaluationTables(),
	}
	if err := database.ImportReviewedModel(nil, model); err != nil {
		t.Fatalf("create-into-empty import: %v", err)
	}
	stored, err := database.LoadModel()
	if err != nil {
		t.Fatal(err)
	}
	for _, account := range stored.Accounts {
		if account.ID == "interest" && account.Display != nil {
			t.Fatalf("interest display = %+v, want nil for a claimed component", account.Display)
		}
	}
	if _, err := domain.ResolveCurrentPosition(stored, "2026-08-13", types.ModelOverrides{}); err != nil {
		t.Fatalf("created loan model must validate: %v", err)
	}
}

func TestImportReviewedModelHealsStrayInterestDisplay(t *testing.T) {
	database := openSQLiteStore(t)
	if _, err := database.CreateAccount(types.Account{ID: "cash", Name: "Cash", Kind: types.AccountKindCash, Enabled: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := database.SaveLoan(loanBundleForImportTest(t), true); err != nil {
		t.Fatal(err)
	}
	// Plant the stray passthrough row an older import could leave behind.
	tx, err := database.db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	if err := savePassthroughDisplayTx(tx, "interest", "Loan (Interest)"); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	current, err := database.LoadModel()
	if err != nil {
		t.Fatal(err)
	}
	candidate := *current
	candidate.Accounts = append([]types.Account(nil), current.Accounts...)
	for i := range candidate.Accounts {
		if candidate.Accounts[i].ID == "interest" {
			candidate.Accounts[i].Display = nil
			candidate.Accounts[i].Name = "Loan interest healed"
		}
	}
	if err := database.ImportReviewedModel(current, &candidate); err != nil {
		t.Fatalf("re-import: %v", err)
	}
	stored, err := database.LoadModel()
	if err != nil {
		t.Fatal(err)
	}
	for _, account := range stored.Accounts {
		if account.ID == "interest" && account.Display != nil {
			t.Fatalf("stray interest display survived re-import: %+v", account.Display)
		}
	}
	if _, err := domain.ResolveCurrentPosition(stored, "2026-08-13", types.ModelOverrides{}); err != nil {
		t.Fatalf("healed loan model must validate: %v", err)
	}
}

func TestImportReviewedModelConversionOrdering(t *testing.T) {
	database := openSQLiteStore(t)
	for _, account := range []types.Account{
		{ID: "cash", Name: "Cash", Kind: types.AccountKindCash, Enabled: true},
		{ID: "principal", Name: "Old principal", Kind: types.AccountKindDebt, Enabled: true},
		{ID: "interest", Name: "Old interest", Kind: types.AccountKindDebt, Enabled: true},
	} {
		if _, err := database.CreateAccount(account); err != nil {
			t.Fatal(err)
		}
	}
	current, err := database.LoadModel()
	if err != nil {
		t.Fatal(err)
	}
	bundle := loanBundleForImportTest(t)
	cash := current.Accounts[0]
	// Interest is written before the principal that claims it: the claimed
	// set comes from the candidate model, not from write order.
	candidate := &types.FinancialModel{
		Accounts:    []types.Account{bundle.Accounts[1], bundle.Accounts[0], cash},
		Schedules:   bundle.Schedules,
		Checkpoints: bundle.Checkpoints,
		Evaluations: types.EmptyEvaluationTables(),
	}
	if err := database.ImportReviewedModel(current, candidate); err != nil {
		t.Fatalf("conversion import: %v", err)
	}
	stored, err := database.LoadModel()
	if err != nil {
		t.Fatal(err)
	}
	for _, account := range stored.Accounts {
		if account.ID == "interest" && account.Display != nil {
			t.Fatalf("interest display = %+v, want nil after conversion", account.Display)
		}
		if account.ID == "principal" && (account.Display == nil || len(account.Display.Components) != 2) {
			t.Fatalf("principal display = %+v, want grouped loan display", account.Display)
		}
	}
	if _, err := domain.ResolveCurrentPosition(stored, "2026-08-13", types.ModelOverrides{}); err != nil {
		t.Fatalf("converted loan model must validate: %v", err)
	}
}

// TestImportReviewedModelRollsBackLateFailure is the 065 atomicity
// proof: the reviewed diff runs in one transaction, so a failure late
// in the plan (the evaluation update, after the account update) leaves
// the stored model and the projection revision unchanged. Clearing the
// fault then applies the same diff with a single dirty bump.
func TestImportReviewedModelRollsBackLateFailure(t *testing.T) {
	database := openSQLiteStore(t)
	seed := &types.FinancialModel{
		Accounts: []types.Account{{ID: "checking", Name: "Checking", Kind: types.AccountKindCash, Enabled: true,
			Display: types.PassthroughDisplay("checking", "Checking")}},
		Evaluations: types.EmptyEvaluationTables(),
	}
	seed.Evaluations.Rows[types.EvaluationTypeNetWorthThreshold] = []types.EvaluationInstance[types.JsonValue]{
		{InstanceID: "threshold-first", Name: "Threshold", Enabled: true, Config: map[string]any{"target": 100.0}},
	}
	if _, err := database.ImportModel(seed); err != nil {
		t.Fatalf("seed: %v", err)
	}
	current, err := database.LoadModel()
	if err != nil {
		t.Fatal(err)
	}
	before, err := database.GetProjectionState()
	if err != nil {
		t.Fatal(err)
	}
	published, err := database.SaveDeterministicProjection(store.DeterministicProjectionWrite{
		StateID: before.ID, Revision: before.Revision, EvaluationsJSON: `{}`,
	})
	if err != nil || !published {
		t.Fatalf("publish clean: %v %v", published, err)
	}

	candidate := *current
	candidate.Accounts = append([]types.Account(nil), current.Accounts...)
	candidate.Accounts[0].Name = "Renamed checking"
	candidate.Evaluations = types.EmptyEvaluationTables()
	candidate.Evaluations.Rows[types.EvaluationTypeNetWorthThreshold] = []types.EvaluationInstance[types.JsonValue]{
		{InstanceID: "threshold-first", Name: "Threshold renamed", Enabled: true, Config: map[string]any{"target": 200.0}},
	}

	if _, err := database.db.DB.Exec(`CREATE TRIGGER fail_evaluation_update
		BEFORE UPDATE ON evaluations
		BEGIN SELECT RAISE(ABORT, 'injected late failure'); END`); err != nil {
		t.Fatalf("install trigger: %v", err)
	}
	if err := database.ImportReviewedModel(current, &candidate); err == nil {
		t.Fatal("reviewed import succeeded despite injected late failure")
	}
	stored, err := database.LoadModel()
	if err != nil {
		t.Fatal(err)
	}
	if stored.Accounts[0].Name != "Checking" {
		t.Fatalf("account name = %q, want rolled-back original", stored.Accounts[0].Name)
	}
	rows := stored.Evaluations.Rows[types.EvaluationTypeNetWorthThreshold]
	if len(rows) != 1 || rows[0].Name != "Threshold" {
		t.Fatalf("evaluations changed after rollback: %+v", rows)
	}
	after, err := database.GetProjectionState()
	if err != nil {
		t.Fatal(err)
	}
	if after.Revision != before.Revision || after.Dirty {
		t.Fatalf("projection state changed after rollback: before %+v after %+v", before, after)
	}

	if _, err := database.db.DB.Exec(`DROP TRIGGER fail_evaluation_update`); err != nil {
		t.Fatal(err)
	}
	if err := database.ImportReviewedModel(current, &candidate); err != nil {
		t.Fatalf("reviewed import after fault cleared: %v", err)
	}
	stored, err = database.LoadModel()
	if err != nil {
		t.Fatal(err)
	}
	if stored.Accounts[0].Name != "Renamed checking" {
		t.Fatalf("account name = %q, want imported", stored.Accounts[0].Name)
	}
	rows = stored.Evaluations.Rows[types.EvaluationTypeNetWorthThreshold]
	if len(rows) != 1 || rows[0].Name != "Threshold renamed" {
		t.Fatalf("evaluations not imported: %+v", rows)
	}
	after, err = database.GetProjectionState()
	if err != nil {
		t.Fatal(err)
	}
	if !after.Dirty || after.Revision != before.Revision+1 {
		t.Fatalf("import must bump dirty exactly once: before rev %d after %+v", before.Revision, after)
	}
}
