package sqlite

import (
	"errors"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/simhozebs/net-worth-estimator/backend/internal/domain"
	"github.com/simhozebs/net-worth-estimator/backend/internal/store"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

func revisionOf(t *testing.T, s store.Store) string {
	t.Helper()
	revision, err := s.ModelRevision()
	if err != nil {
		t.Fatal(err)
	}
	return revision
}

func rawRevisionCounter(t *testing.T, s *sqliteStore) int64 {
	t.Helper()
	var counter int64
	if err := s.db.QueryRow(`SELECT revision FROM model_revisions WHERE user_id = ?`).Scan(&counter); err != nil {
		t.Fatal(err)
	}
	return counter
}

func TestModelRevisionAbsentThenPresent(t *testing.T) {
	s := openSQLiteStore(t)
	if revision := revisionOf(t, s); revision != `""` {
		t.Fatalf("absent model revision = %q, want quoted empty", revision)
	}
	transactions, revision, err := s.ListTransactions("")
	if err != nil || revision != `""` || transactions == nil || len(transactions) != 0 {
		t.Fatalf("absent narrow read = %+v %q %v", transactions, revision, err)
	}
	if err := s.InitializeModel(); err != nil {
		t.Fatal(err)
	}
	if revision := revisionOf(t, s); revision != `"r1"` {
		t.Fatalf("initialized model revision = %q, want r1", revision)
	}
	// Re-initializing a present model changes nothing.
	if err := s.InitializeModel(); err != nil {
		t.Fatal(err)
	}
	if revision := revisionOf(t, s); revision != `"r1"` {
		t.Fatalf("reinitialized model revision = %q, want r1", revision)
	}
}

func TestModelRevisionBumpsOnModelWritesOnly(t *testing.T) {
	s := openSQLiteStore(t)
	seedAccount(t, s, "checking")

	bump := func(name string, write func() error) {
		t.Helper()
		before := revisionOf(t, s)
		if err := write(); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if after := revisionOf(t, s); after == before {
			t.Fatalf("%s did not bump the revision (%s)", name, before)
		}
	}
	charge := types.Transaction{
		ID: uuid.NewString(), Name: "Groceries", SourceAccountID: ptr("checking"),
		Amount:          types.TransactionAmountResolution{Resolver: "expression", Config: map[string]any{"expression": "42.10"}, Inputs: map[string]types.AmountInputBinding{}},
		PostedTime:      1785628800,
		TransactionTime: 1785628800,
		Enabled:         true,
	}
	bump("create transaction", func() error { _, err := s.CreateTransaction(charge); return err })
	bump("save checkpoint", func() error {
		_, err := s.SaveCheckpoint(types.Checkpoint{AccountID: "checking", Balance: 100, ObservedAt: 1785628800})
		return err
	})
	rule := testRuleFixture("rent-rule")
	rule.SourceAccountID = ptr("checking")
	bump("create schedule", func() error { _, err := s.CreateSchedule(rule); return err })
	bump("claim occurrence", func() error {
		_, err := s.SetTransactionClaims([]types.TransactionClaimUpdate{{
			TransactionID: charge.ID,
			Claim:         types.TransactionClaim{ScheduleID: "rent-rule", OccurrenceDate: "2026-08-01"},
		}})
		return err
	})
	var evaluationID string
	bump("create evaluation", func() error {
		created, err := s.CreateEvaluation(store.EvaluationUpdate{Type: "netWorthThreshold", Name: "Goal", Enabled: true, Config: map[string]any{}})
		evaluationID = created.InstanceID
		return err
	})
	bump("save payment terms", func() error {
		_, err := s.SavePaymentTerms(types.PaymentTerms{AccountID: "checking", MinimumFixed: 25, DueDay: 10})
		return err
	})
	purchase := types.PlannedPurchase{
		ID: uuid.NewString(), Name: "Laptop", FundingAccountID: ptr("checking"),
		Cost: 2400, EarliestDate: "2026-11-26", Enabled: true,
	}
	bump("create planned purchase", func() error { _, err := s.CreatePlannedPurchase(purchase); return err })
	bump("create account", func() error {
		_, err := s.CreateAccount(types.Account{ID: "savings", Name: "Savings", Enabled: true})
		return err
	})
	bump("save loan", func() error {
		bundle, err := domain.BuildLoan(
			"loan-principal", "loan-interest", "01900000-0000-7000-8000-0000000000aa", "01900000-0000-7000-8000-0000000000ab",
			types.LoanTerms{
				Name: "Loan", Principal: 1000, AccruedInterest: 20, ObservedAt: 1769903999, RecordBalances: true,
				AnnualRate: 0.03, InterestFrequency: types.FrequencyMonthly, InterestStartDate: "2026-02-01",
				Payment: 50, PaymentFrequency: types.FrequencyMonthly, PaymentStartDate: "2026-02-01", FundingAccountID: "checking", Enabled: true,
			},
		)
		if err != nil {
			return err
		}
		_, err = s.SaveLoan(bundle, true)
		return err
	})
	bump("import model", func() error {
		model, err := s.LoadModel()
		if err != nil {
			return err
		}
		_, err = s.ImportModel(model)
		return err
	})

	unchanged := func(name string, write func() error) {
		t.Helper()
		before := revisionOf(t, s)
		if err := write(); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if after := revisionOf(t, s); after != before {
			t.Fatalf("%s bumped the revision (%s -> %s)", name, before, after)
		}
	}
	unchanged("create preset", func() error {
		_, err := s.CreateAmountPreset(types.AmountPreset{Name: "test-preset", Label: "Test", Amount: types.TransactionAmountResolution{Resolver: "expression", Config: map[string]any{"expression": "1"}}})
		return err
	})
	unchanged("pin evaluation", func() error {
		_, err := s.SetPinnedEvaluations([]string{evaluationID})
		return err
	})
	unchanged("save account link", func() error {
		_, err := s.SaveAccountLink(store.AccountLink{BridgeAccountID: "bridge-checking", ModelAccountID: "checking", BridgeName: "Checking"})
		return err
	})
	unchanged("save safe spending settings", func() error {
		settings, err := s.GetSafeSpendingSettings()
		if err != nil {
			return err
		}
		if settings == nil {
			settings = &types.SafeSpendingSettings{CardPayoffDay: 30}
		}
		settings.CashAccountIDs = []string{"checking"}
		return s.SetSafeSpendingSettings(*settings)
	})
	unchanged("save statement allocation", func() error {
		_, err := s.SaveStatementAllocation(types.StatementAllocation{
			StatementID:   types.DerivedStatementID("checking", "2026-08-01"),
			TransactionID: charge.ID,
			Amount:        10,
			State:         "confirmed",
		})
		return err
	})
	unchanged("set financial profile", func() error {
		// The financial profile is a settings-style document outside the
		// canonical model (like safe-spending settings), so it never bumps.
		return s.SetFinancialProfile(types.FinancialProfile{MonthlySavingsGoal: 100})
	})
	unchanged("categorize transaction", func() error {
		_, err := s.SetUserTransactionCategory(charge.ID, ptr(types.CategoryMedicalCare))
		return err
	})
}

func ptr[T any](value T) *T { return &value }

func TestModelRevisionUserIsolation(t *testing.T) {
	db, err := SetupDatabase(filepath.Join(t.TempDir(), "isolation.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	alice, err := db.EnsureUser("alice", "https://issuer.test", "alice")
	if err != nil {
		t.Fatal(err)
	}
	bob, err := db.EnsureUser("bob", "https://issuer.test", "bob")
	if err != nil {
		t.Fatal(err)
	}
	if revisionOf(t, bob) != `""` {
		t.Fatal("bob starts absent")
	}
	seedAccount(t, alice, "checking")
	seedAccount(t, alice, "savings")
	if revisionOf(t, bob) != `""` {
		t.Fatal("alice's writes bumped bob")
	}
	aliceRevision := revisionOf(t, alice)
	seedAccount(t, bob, "checking")
	if revisionOf(t, alice) != aliceRevision {
		t.Fatal("bob's write bumped alice")
	}
	if revisionOf(t, bob) == `""` {
		t.Fatalf("bob revision = %q, want his own counter", revisionOf(t, bob))
	}
	// Identical write sequences may land on the same counter value by
	// coincidence; isolation means each user moves only on their own
	// writes, shown above.
	bobRevision := revisionOf(t, bob)
	seedAccount(t, bob, "extra")
	if revisionOf(t, alice) != aliceRevision || revisionOf(t, bob) == bobRevision {
		t.Fatal("counters are not independent")
	}
}

func TestModelRevisionUserDeletionCascadeLeavesNoRow(t *testing.T) {
	db, err := SetupDatabase(filepath.Join(t.TempDir(), "delete-user.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	storeForUser, err := db.EnsureUser("alice", "https://issuer.test", "alice")
	if err != nil {
		t.Fatal(err)
	}
	seedAccount(t, storeForUser, "checking")
	if _, err := storeForUser.CreateTransaction(types.Transaction{
		ID: uuid.NewString(), Name: "Groceries", SourceAccountID: ptr("checking"),
		Amount:          types.TransactionAmountResolution{Resolver: "expression", Config: map[string]any{"expression": "42.10"}, Inputs: map[string]types.AmountInputBinding{}},
		PostedTime:      1785628800,
		TransactionTime: 1785628800,
		Enabled:         true,
	}); err != nil {
		t.Fatal(err)
	}
	// Child-table cascade deletes fire the revision triggers while the
	// user row is being deleted; the counter must neither resurrect a row
	// for the dying user nor fail the delete.
	if _, err := db.SQL().Exec(`DELETE FROM users WHERE id = 'alice'`); err != nil {
		t.Fatalf("delete user: %v", err)
	}
	var leftovers int
	if err := db.SQL().QueryRow(`SELECT COUNT(*) FROM model_revisions WHERE user_id = 'alice'`).Scan(&leftovers); err != nil {
		t.Fatal(err)
	}
	if leftovers != 0 {
		t.Fatalf("orphan revision rows = %d, want 0", leftovers)
	}
}

func TestModelRevisionStaleTriggerBodyFailsClosed(t *testing.T) {
	path := filepath.Join(t.TempDir(), "stale.db")
	db, err := SetupDatabase(path)
	if err != nil {
		t.Fatal(err)
	}
	// A body that still mentions model_revisions but is not the canonical
	// definition setup creates must fail current-schema validation.
	if _, err := db.SQL().Exec(`DROP TRIGGER model_revision_accounts_insert;
		CREATE TRIGGER model_revision_accounts_insert AFTER INSERT ON accounts BEGIN
			INSERT INTO model_revisions(user_id, revision) VALUES (NEW.user_id, 1)
			ON CONFLICT(user_id) DO UPDATE SET revision = revision + 2;
		END`); err != nil {
		t.Fatal(err)
	}
	db.Close()
	if _, err := SetupDatabase(path); err == nil || !errors.Is(err, ErrSetupRequired) {
		t.Fatalf("stale trigger body opened: err = %v, want ErrSetupRequired", err)
	}
	if _, err := OpenDatabase(path); err == nil || !errors.Is(err, ErrSetupRequired) {
		t.Fatalf("stale trigger body opened via OpenDatabase: err = %v, want ErrSetupRequired", err)
	}
}

func TestModelRevisionCascadeDeleteMovesCounter(t *testing.T) {
	s := openSQLiteStore(t)
	seedAccount(t, s, "checking")
	charge := types.Transaction{
		ID: uuid.NewString(), Name: "Groceries", SourceAccountID: ptr("checking"),
		Amount:          types.TransactionAmountResolution{Resolver: "expression", Config: map[string]any{"expression": "42.10"}, Inputs: map[string]types.AmountInputBinding{}},
		PostedTime:      1785628800,
		TransactionTime: 1785628800,
		Enabled:         true,
	}
	if _, err := s.CreateTransaction(charge); err != nil {
		t.Fatal(err)
	}
	before := rawRevisionCounter(t, s)
	// One explicit delete of the parent row: the transaction trigger and
	// the transaction_sim cascade trigger both fire under the store's
	// foreign_keys pragma, so the counter moves twice.
	if _, err := s.db.Exec(`DELETE FROM transactions WHERE id = ?`, charge.ID); err != nil {
		t.Fatal(err)
	}
	if after := rawRevisionCounter(t, s); after != before+2 {
		t.Fatalf("cascade delete moved counter %d -> %d, want +2 (parent and sim triggers)", before, after)
	}
}

func TestModelRevisionSyncNoopRedelivery(t *testing.T) {
	s := openSQLiteStore(t)
	seedAccount(t, s, "checking")
	seedAccount(t, s, "savings")

	available := 90.0
	checkpoint := store.SyncCheckpoint{AccountID: "checking", Balance: 100, AvailableBalance: &available, Source: store.SourceBankSync, Provider: store.ProviderSimpleFIN, ObservedAt: 1785974399}
	if _, err := s.ApplySync([]store.SyncCheckpoint{checkpoint}, nil); err != nil {
		t.Fatal(err)
	}
	revision := revisionOf(t, s)

	second, err := s.ApplySync([]store.SyncCheckpoint{checkpoint}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if second.CheckpointsUpdated != 0 || second.CheckpointsSkipped != 1 {
		t.Fatalf("identical checkpoint refresh summary = %+v, want one skipped match", second)
	}
	if after := revisionOf(t, s); after != revision {
		t.Fatalf("identical checkpoint re-delivery bumped revision %s -> %s", revision, after)
	}

	// Same posted balance with a changed available figure is a real change.
	changedAvailable := 95.0
	checkpoint.AvailableBalance = &changedAvailable
	if _, err := s.ApplySync([]store.SyncCheckpoint{checkpoint}, nil); err != nil {
		t.Fatal(err)
	}
	if after := revisionOf(t, s); after == revision {
		t.Fatal("changed available balance did not bump the revision")
	}
	model, err := s.LoadModel()
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, cp := range model.Checkpoints {
		if cp.AccountID == "checking" && cp.AvailableBalance != nil && *cp.AvailableBalance == 95 {
			found = true
		}
	}
	if !found {
		t.Fatalf("available balance change was lost: %+v", model.Checkpoints)
	}

	// Bank directives: an identical upsert re-delivery counts nothing and
	// moves no revision.
	upsert := bankUpsertDirective(bankSeedTransaction("Corner Store", "checking", "42.10", true), store.ProviderSimpleFIN, "bridge-checking", "pend1")
	if first := applyDirectives(t, s, []store.BankDirective{upsert}); first.PendingInserted != 1 {
		t.Fatalf("seed directive = %+v", first)
	}
	revision = revisionOf(t, s)
	again := applyDirectives(t, s, []store.BankDirective{upsert, upsert})
	if again.PendingUpdated != 0 || again.PendingInserted != 0 {
		t.Fatalf("identical re-delivery summary = %+v, want no applied work", again)
	}
	if after := revisionOf(t, s); after != revision {
		t.Fatalf("identical directive re-delivery bumped revision %s -> %s", revision, after)
	}
	changed := bankUpsertDirective(bankSeedTransaction("Corner Store updated", "checking", "42.10", true), store.ProviderSimpleFIN, "bridge-checking", "pend1")
	if updated := applyDirectives(t, s, []store.BankDirective{changed}); updated.PendingUpdated != 1 {
		t.Fatalf("changed directive summary = %+v", updated)
	}
	if after := revisionOf(t, s); after == revision {
		t.Fatal("changed directive did not bump the revision")
	}
}

func TestNarrowReadsMatchLoadModel(t *testing.T) {
	s := openSQLiteStore(t)
	seedAccount(t, s, "checking")
	seedAccount(t, s, "savings")
	checking := "checking"
	savings := "savings"
	charge := types.Transaction{
		ID: uuid.NewString(), Name: "Groceries", SourceAccountID: &checking, Destinations: []string{savings},
		Amount:          types.TransactionAmountResolution{Resolver: "expression", Config: map[string]any{"expression": "42.10"}, Inputs: map[string]types.AmountInputBinding{}},
		PostedTime:      1785628800,
		TransactionTime: 1785628800,
		Enabled:         true,
	}
	if _, err := s.CreateTransaction(charge); err != nil {
		t.Fatal(err)
	}
	rule := testRuleFixture("rent-rule")
	rule.SourceAccountID = &checking
	rule.Destinations = []string{savings}
	if _, err := s.CreateSchedule(rule); err != nil {
		t.Fatal(err)
	}
	day1 := time.Date(2026, 8, 1, 12, 0, 0, 0, time.UTC).Unix()
	day2 := time.Date(2026, 8, 3, 12, 0, 0, 0, time.UTC).Unix()
	if _, err := s.SaveCheckpoint(types.Checkpoint{AccountID: "checking", Balance: 100, ObservedAt: day1}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SaveCheckpoint(types.Checkpoint{AccountID: "savings", Balance: 7, ObservedAt: day2}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SavePaymentTerms(types.PaymentTerms{AccountID: "checking", MinimumFixed: 25, DueDay: 10}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreatePlannedPurchase(types.PlannedPurchase{ID: uuid.NewString(), Name: "Laptop", FundingAccountID: &checking, Cost: 10, EarliestDate: "2026-11-26", Enabled: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateEvaluation(store.EvaluationUpdate{Type: "netWorthThreshold", Name: "Goal", Enabled: true, Config: map[string]any{"target": 100}}); err != nil {
		t.Fatal(err)
	}

	model, modelRevisionText, err := s.LoadModelWithRevision()
	if err != nil || model == nil {
		t.Fatalf("load model: %+v %v", model, err)
	}

	transactions, revision, err := s.ListTransactions("savings")
	if err != nil || revision != modelRevisionText || !reflect.DeepEqual(transactions, model.Transactions) {
		t.Fatalf("transactions (destination filter) = %+v %q want revision %q model %+v err %v", transactions, revision, modelRevisionText, model.Transactions, err)
	}
	transactions, _, err = s.ListTransactions("nowhere")
	if err != nil || len(transactions) != 0 {
		t.Fatalf("transactions (no match) = %+v %v", transactions, err)
	}
	schedules, revision, err := s.ListSchedules("checking")
	if err != nil || revision != modelRevisionText || !reflect.DeepEqual(schedules, model.Schedules) {
		t.Fatalf("schedules = %+v %q want %+v err %v", schedules, revision, model.Schedules, err)
	}
	gotRule, revision, err := s.GetSchedule("rent-rule")
	if err != nil || revision != modelRevisionText || !reflect.DeepEqual(gotRule, model.Schedules[0]) {
		t.Fatalf("get schedule = %+v %q want %+v err %v", gotRule, revision, model.Schedules[0], err)
	}
	if _, _, err := s.GetSchedule("missing"); !store.IsNotFound(err) {
		t.Fatalf("missing schedule err = %v, want store.NotFound", err)
	}
	checkpoints, revision, err := s.ListCheckpoints("checking", "2026-08-01", "2026-08-02")
	if err != nil || revision != modelRevisionText || len(checkpoints) != 1 || !reflect.DeepEqual(checkpoints[0], model.Checkpoints[0]) {
		t.Fatalf("checkpoints window = %+v %q want first of %+v err %v", checkpoints, revision, model.Checkpoints, err)
	}
	purchases, revision, err := s.ListPlannedPurchases()
	if err != nil || revision != modelRevisionText || !reflect.DeepEqual(purchases, model.PlannedPurchases) {
		t.Fatalf("purchases = %+v want %+v err %v", purchases, model.PlannedPurchases, err)
	}
	terms, revision, err := s.ListPaymentTerms()
	if err != nil || revision != modelRevisionText || !reflect.DeepEqual(terms, model.PaymentTerms) {
		t.Fatalf("terms = %+v want %+v err %v", terms, model.PaymentTerms, err)
	}
	tables, revision, err := s.ListEvaluations()
	if err != nil || revision != modelRevisionText || !reflect.DeepEqual(tables, model.Evaluations) {
		t.Fatalf("evaluations = %+v want %+v err %v", tables, model.Evaluations, err)
	}
	catalog, revision, err := s.ListTransactionCatalog()
	if err != nil || revision != modelRevisionText || len(catalog) != 2 ||
		catalog[0].Kind != "schedule" || catalog[0].ID != "rent-rule" ||
		catalog[1].Kind != "transaction" || catalog[1].ID != charge.ID {
		t.Fatalf("catalog = %+v %q err %v", catalog, revision, err)
	}
}
