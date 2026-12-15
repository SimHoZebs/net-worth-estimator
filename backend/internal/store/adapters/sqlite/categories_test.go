package sqlite

import (
	"errors"
	"testing"

	"github.com/simhozebs/net-worth-estimator/backend/internal/store"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

func categoryFacts(description, category string) types.TransactionFacts {
	return types.TransactionFacts{
		Description: description,
		Amount:      "-42.00",
		Currency:    "USD",
		PostedTime:  1785628800,
		Metadata:    map[string]string{"category": category},
	}
}

func categoryUpsertDirective(transaction types.Transaction, provider, account, bankTransactionID string, facts types.TransactionFacts) store.BankDirective {
	return store.BankDirective{Upsert: &store.BankUpsert{
		Transaction: transaction,
		Keys:        bankKeys(provider, account, bankTransactionID),
		Facts:       &facts,
	}}
}

func loadedCategory(t *testing.T, s *sqliteStore, transactionID string) types.TransactionCategory {
	t.Helper()
	items, err := s.LoadTransactionCategories([]string{transactionID})
	if err != nil {
		t.Fatal(err)
	}
	return items[transactionID]
}

func TestBankCategoryStoresOnFirstUpsertWithFacts(t *testing.T) {
	s := openSQLiteStore(t)
	seedAccount(t, s, "checking")
	facts := categoryFacts("WHOLE FOODS MARKET", "FOOD_AND_DRINK_GROCERIES")
	applyDirectives(t, s, []store.BankDirective{
		categoryUpsertDirective(bankSeedTransaction("WHOLE FOODS MARKET", "checking", "42.00", false), store.ProviderSimpleFIN, "bridge", "food", facts),
	})
	rows, err := s.LoadBankTransactions()
	if err != nil || len(rows) != 1 {
		t.Fatalf("bank=%+v err=%v", rows, err)
	}
	id := rows[0].Transaction.ID
	got := loadedCategory(t, s, id)
	if got.Category != types.CategoryFoodAndDrinkGroceries || got.Source != types.CategorySourceBank || got.Producer != store.ProviderSimpleFIN {
		t.Fatalf("category=%+v", got)
	}
	var raw string
	if err := s.db.QueryRow(`SELECT facts_json FROM transaction_source_facts WHERE transaction_id = ? AND user_id = ?`, id).Scan(&raw); err != nil {
		t.Fatalf("first upsert did not retain facts: %v", err)
	}
}

func TestUserCategoryWinsAndResetRestoresBankValue(t *testing.T) {
	s := openSQLiteStore(t)
	seedAccount(t, s, "checking")
	applyDirectives(t, s, []store.BankDirective{
		categoryUpsertDirective(bankSeedTransaction("WHOLE FOODS", "checking", "42.00", false), store.ProviderSimpleFIN, "bridge", "food", categoryFacts("WHOLE FOODS", "FOOD_AND_DRINK_GROCERIES")),
	})
	id := mustBankTransactionID(t, s)
	userCategory := types.CategoryMedicalCare
	if _, err := s.SetUserTransactionCategory(id, &userCategory); err != nil {
		t.Fatal(err)
	}
	// A later bank refresh with another supported value must not replace the
	// owner's choice.
	applyDirectives(t, s, []store.BankDirective{
		categoryUpsertDirective(bankSeedTransaction("WHOLE FOODS", "checking", "48.00", false), store.ProviderSimpleFIN, "bridge", "food", categoryFacts("WHOLE FOODS", "GENERAL_MERCHANDISE_GENERAL_SHOPPING")),
	})
	if got := loadedCategory(t, s, id); got.Category != types.CategoryMedicalCare || got.Source != types.CategorySourceUser {
		t.Fatalf("user category lost: %+v", got)
	}
	if _, err := s.SetUserTransactionCategory(id, nil); err != nil {
		t.Fatal(err)
	}
	if got := loadedCategory(t, s, id); got.Category != types.CategoryGeneralMerchandiseGeneralShopping || got.Source != types.CategorySourceBank {
		t.Fatalf("reset did not restore bank value: %+v", got)
	}
}

func TestResetWithoutBankValueClearsTheAssignment(t *testing.T) {
	s := openSQLiteStore(t)
	seedAccount(t, s, "checking")
	applyDirectives(t, s, []store.BankDirective{
		categoryUpsertDirective(bankSeedTransaction("LOCAL SHOP", "checking", "10.00", false), store.ProviderSimpleFIN, "bridge", "shop", categoryFacts("LOCAL SHOP", "UNKNOWN_PROVIDER_VALUE")),
	})
	id := mustBankTransactionID(t, s)
	userCategory := types.CategoryGeneralMerchandiseGeneralShopping
	if _, err := s.SetUserTransactionCategory(id, &userCategory); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetUserTransactionCategory(id, nil); err != nil {
		t.Fatal(err)
	}
	if got := loadedCategory(t, s, id); got.Category != "" || got.Source != "" {
		t.Fatalf("reset kept a category: %+v", got)
	}
}

func TestCategoryBatchNeverReplacesBankOrUser(t *testing.T) {
	s := openSQLiteStore(t)
	seedAccount(t, s, "checking")
	applyDirectives(t, s, []store.BankDirective{
		categoryUpsertDirective(bankSeedTransaction("LOCAL SHOP", "checking", "10.00", false), store.ProviderSimpleFIN, "bridge", "shop", categoryFacts("LOCAL SHOP", "UNKNOWN_PROVIDER_VALUE")),
	})
	id := mustBankTransactionID(t, s)
	candidates, err := s.ListTransactionCategoryCandidates(1)
	if err != nil || len(candidates) != 1 {
		t.Fatalf("candidates=%+v err=%v", candidates, err)
	}
	batch := categoryBatchFor(t, candidates, "keyword-v5", types.TransactionCategoryOutcomeAssigned)
	recordCategoryBatch(t, s, batch)
	if got := loadedCategory(t, s, id); got.Category != types.CategoryTravel || got.Source != types.CategorySourceInferred {
		t.Fatalf("inferred category=%+v", got)
	}
	// A bank assignment that appears before publication keeps precedence.
	if err := withRowTx(s.db, func(tx *userTx) error {
		return writeTransactionCategory(tx, id, types.CategoryGeneralMerchandiseGeneralShopping, types.CategorySourceBank, store.ProviderSimpleFIN)
	}); err != nil {
		t.Fatal(err)
	}
	recordCategoryBatch(t, s, batch)
	if got := loadedCategory(t, s, id); got.Category != types.CategoryGeneralMerchandiseGeneralShopping || got.Source != types.CategorySourceBank {
		t.Fatalf("inferred replaced bank: %+v", got)
	}
	userCategory := types.CategoryMedicalCare
	if _, err := s.SetUserTransactionCategory(id, &userCategory); err != nil {
		t.Fatal(err)
	}
	recordCategoryBatch(t, s, batch)
	if got := loadedCategory(t, s, id); got.Source != types.CategorySourceUser || got.Category != types.CategoryMedicalCare {
		t.Fatalf("inferred replaced user: %+v", got)
	}
}

func TestCategoryCandidatesSkipCategorizedVoidAndUserRows(t *testing.T) {
	s := openSQLiteStore(t)
	seedAccount(t, s, "checking")
	applyDirectives(t, s, []store.BankDirective{
		categoryUpsertDirective(bankSeedTransaction("PENDING HOLD", "checking", "12.00", true), store.ProviderSimpleFIN, "bridge", "pending", categoryFacts("PENDING HOLD", "")),
		categoryUpsertDirective(bankSeedTransaction("SETTLED SHOP", "checking", "20.00", false), store.ProviderSimpleFIN, "bridge", "settled", categoryFacts("SETTLED SHOP", "GENERAL_MERCHANDISE_GENERAL_SHOPPING")),
	})
	candidates, err := s.ListTransactionCategoryCandidates(10)
	if err != nil || len(candidates) != 1 {
		t.Fatalf("candidates=%+v err=%v", candidates, err)
	}
	if candidates[0].Name != "PENDING HOLD" || candidates[0].Direction != "out" {
		t.Fatalf("candidate=%+v", candidates[0])
	}
}

func TestDeletingTransactionRemovesItsCategory(t *testing.T) {
	s := openSQLiteStore(t)
	seedAccount(t, s, "checking")
	applyDirectives(t, s, []store.BankDirective{
		categoryUpsertDirective(bankSeedTransaction("WHOLE FOODS", "checking", "42.00", false), store.ProviderSimpleFIN, "bridge", "food", categoryFacts("WHOLE FOODS", "FOOD_AND_DRINK_GROCERIES")),
	})
	id := mustBankTransactionID(t, s)
	if err := s.DeleteTransaction(id); err != nil {
		t.Fatal(err)
	}
	var count int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM transaction_categories WHERE transaction_id = ? AND user_id = ?`, id).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("category rows=%d", count)
	}
}

func TestCategoryAssignmentsStayUserScoped(t *testing.T) {
	d := openSharedTestDatabase(t)
	a, b := privateTestPlan(t, d, "a"), privateTestPlan(t, d, "b")
	seedAccount(t, a, "checking")
	seedAccount(t, b, "checking")
	facts := categoryFacts("WHOLE FOODS", "FOOD_AND_DRINK_GROCERIES")
	applyDirectives(t, a, []store.BankDirective{
		categoryUpsertDirective(bankSeedTransaction("WHOLE FOODS", "checking", "42.00", false), store.ProviderSimpleFIN, "bridge-a", "food", facts),
	})
	applyDirectives(t, b, []store.BankDirective{
		categoryUpsertDirective(bankSeedTransaction("WHOLE FOODS", "checking", "42.00", false), store.ProviderSimpleFIN, "bridge-b", "food", facts),
	})
	idA, idB := mustBankTransactionID(t, a), mustBankTransactionID(t, b)
	userCategory := types.CategoryMedicalCare
	if _, err := a.SetUserTransactionCategory(idA, &userCategory); err != nil {
		t.Fatal(err)
	}
	if got := loadedCategory(t, a, idA); got.Category != types.CategoryMedicalCare {
		t.Fatalf("a=%+v", got)
	}
	if got := loadedCategory(t, b, idB); got.Category != types.CategoryFoodAndDrinkGroceries {
		t.Fatalf("b changed: %+v", got)
	}
	if _, err := b.SetUserTransactionCategory(idA, &userCategory); !store.IsNotFound(err) {
		t.Fatalf("cross-user write=%v", err)
	}
}

func TestUserCategoryRejectsGroupKeysAndAcceptsLeaves(t *testing.T) {
	s := openSQLiteStore(t)
	seedAccount(t, s, "checking")
	applyDirectives(t, s, []store.BankDirective{
		categoryUpsertDirective(bankSeedTransaction("LOCAL SHOP", "checking", "10.00", false), store.ProviderSimpleFIN, "bridge", "shop", categoryFacts("LOCAL SHOP", "UNKNOWN_PROVIDER_VALUE")),
	})
	id := mustBankTransactionID(t, s)
	for _, group := range []string{types.CategoryFoodAndDrink, types.CategoryTransferOut} {
		value := group
		if _, err := s.SetUserTransactionCategory(id, &value); err == nil {
			t.Fatalf("user assignment accepted group key %q", group)
		}
	}
	leaf := types.CategoryFoodAndDrinkGroceries
	if _, err := s.SetUserTransactionCategory(id, &leaf); err != nil {
		t.Fatal(err)
	}
	if got := loadedCategory(t, s, id); got.Category != leaf || got.Source != types.CategorySourceUser {
		t.Fatalf("leaf user assignment=%+v", got)
	}
	leafless := types.CategoryIncome
	if _, err := s.SetUserTransactionCategory(id, &leafless); err != nil {
		t.Fatal(err)
	}
	travel := types.CategoryTravel
	if _, err := s.SetUserTransactionCategory(id, &travel); err != nil {
		t.Fatal(err)
	}
}

func TestCategoryBatchAcceptsLeafAndGroupHintAssignments(t *testing.T) {
	s := openSQLiteStore(t)
	seedAccount(t, s, "checking")
	applyDirectives(t, s, []store.BankDirective{
		categoryUpsertDirective(bankSeedTransaction("LOCAL SHOP", "checking", "10.00", false), store.ProviderSimpleFIN, "bridge", "shop", categoryFacts("LOCAL SHOP", "UNKNOWN_PROVIDER_VALUE")),
	})
	id := mustBankTransactionID(t, s)
	candidates, err := s.ListTransactionCategoryCandidates(1)
	if err != nil || len(candidates) != 1 {
		t.Fatalf("candidates=%+v err=%v", candidates, err)
	}
	// A leaf inferred assignment is accepted.
	batch := categoryBatchFor(t, candidates, "keyword-v5", types.TransactionCategoryOutcomeAssigned)
	batch.Evaluations[0].Category = types.CategoryTransportationGas
	recordCategoryBatch(t, s, batch)
	if got := loadedCategory(t, s, id); got.Category != types.CategoryTransportationGas || got.Source != types.CategorySourceInferred {
		t.Fatalf("leaf inferred=%+v", got)
	}
	// A group inferred hint is also accepted by the batch path.
	if _, err := s.db.Exec(`DELETE FROM transaction_categories WHERE transaction_id = ? AND user_id = ?`, id); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`DELETE FROM category_evaluations WHERE transaction_id = ? AND user_id = ?`, id); err != nil {
		t.Fatal(err)
	}
	batch = categoryBatchFor(t, candidates, "keyword-v5", types.TransactionCategoryOutcomeAssigned)
	batch.Evaluations[0].Category = types.CategoryTransportation
	recordCategoryBatch(t, s, batch)
	if got := loadedCategory(t, s, id); got.Category != types.CategoryTransportation || got.Source != types.CategorySourceInferred {
		t.Fatalf("group hint inferred=%+v", got)
	}
}

// seedInflowCategoryTransaction seeds one bank row with no source account,
// which is the inflow direction for category purposes.
func seedInflowCategoryTransaction(t *testing.T, s *sqliteStore, name, bridgeID string, facts types.TransactionFacts) string {
	t.Helper()
	transaction := bankSeedTransaction(name, "checking", "42.00", false)
	transaction.SourceAccountID = nil
	transaction.Destinations = []string{"checking"}
	applyDirectives(t, s, []store.BankDirective{
		categoryUpsertDirective(transaction, store.ProviderSimpleFIN, "bridge", bridgeID, facts),
	})
	return mustBankTransactionID(t, s)
}

func TestUserCategoryRejectsBankFeesOnInflowAndAcceptsOnOutflow(t *testing.T) {
	for _, tc := range []struct {
		name string
		leaf string
	}{
		{"Interest: $42.00", types.CategoryBankFeesInterestCharged},
		{"LATE FEE", types.CategoryBankFeesCharges},
		{"ANNUAL MEMBERSHIP FEE", types.CategoryBankFeesCharges},
	} {
		t.Run("inflow "+tc.name, func(t *testing.T) {
			s := openSQLiteStore(t)
			seedAccount(t, s, "checking")
			facts := categoryFacts(tc.name, "")
			facts.Amount = "42.00"
			id := seedInflowCategoryTransaction(t, s, tc.name, "fee-in", facts)
			leaf := tc.leaf
			if _, err := s.SetUserTransactionCategory(id, &leaf); !errors.Is(err, store.ErrCategoryDirectionInvalid) {
				t.Fatalf("inflow user assign = %v, want direction rejection", err)
			}
			if got := loadedCategory(t, s, id); got.Category != "" || got.Source != "" {
				t.Fatalf("rejected inflow assign was stored: %+v", got)
			}
		})
	}
	s := openSQLiteStore(t)
	seedAccount(t, s, "checking")
	applyDirectives(t, s, []store.BankDirective{
		categoryUpsertDirective(bankSeedTransaction("ANNUAL MEMBERSHIP FEE", "checking", "42.00", false), store.ProviderSimpleFIN, "bridge", "fee-out", categoryFacts("ANNUAL MEMBERSHIP FEE", "")),
	})
	id := mustBankTransactionID(t, s)
	leaf := types.CategoryBankFeesCharges
	if _, err := s.SetUserTransactionCategory(id, &leaf); err != nil {
		t.Fatal(err)
	}
	if got := loadedCategory(t, s, id); got.Category != leaf || got.Source != types.CategorySourceUser {
		t.Fatalf("outflow user assign=%+v", got)
	}
}

func TestBankCategoryRejectsBankFeesOnInflowAndAcceptsOnOutflow(t *testing.T) {
	for _, tc := range []struct {
		name     string
		category string
		inflow   bool
	}{
		{"Interest: $42.00", types.CategoryBankFeesInterestCharged, true},
		{"LATE FEE", types.CategoryBankFeesCharges, true},
		{"ANNUAL MEMBERSHIP FEE", types.CategoryBankFeesCharges, true},
		{"ANNUAL MEMBERSHIP FEE", types.CategoryBankFeesCharges, false},
		{"LATE FEE", types.CategoryBankFeesCharges, false},
	} {
		name := tc.name
		if tc.inflow {
			name += " inflow"
		} else {
			name += " outflow"
		}
		t.Run(name, func(t *testing.T) {
			s := openSQLiteStore(t)
			seedAccount(t, s, "checking")
			facts := categoryFacts(tc.name, tc.category)
			var id string
			if tc.inflow {
				facts.Amount = "42.00"
				id = seedInflowCategoryTransaction(t, s, tc.name, "bank-fee", facts)
			} else {
				applyDirectives(t, s, []store.BankDirective{
					categoryUpsertDirective(bankSeedTransaction(tc.name, "checking", "42.00", false), store.ProviderSimpleFIN, "bridge", "bank-fee", facts),
				})
				id = mustBankTransactionID(t, s)
			}
			got := loadedCategory(t, s, id)
			if tc.inflow {
				if got.Category != "" || got.Source != "" {
					t.Fatalf("inflow bank fee hint was stored: %+v", got)
				}
				return
			}
			if got.Category != tc.category || got.Source != types.CategorySourceBank {
				t.Fatalf("outflow bank fee hint=%+v, want %q bank", got, tc.category)
			}
		})
	}
}

func TestCategoryBatchRejectsBankFeesOnInflowAndAcceptsOnOutflow(t *testing.T) {
	for _, tc := range []struct {
		name string
		leaf string
	}{
		{"Interest: $42.00", types.CategoryBankFeesInterestCharged},
		{"LATE FEE", types.CategoryBankFeesCharges},
		{"ANNUAL MEMBERSHIP FEE", types.CategoryBankFeesCharges},
	} {
		t.Run("inflow "+tc.name, func(t *testing.T) {
			s := openSQLiteStore(t)
			seedAccount(t, s, "checking")
			id := seedCategoryTransaction(t, s, tc.name, "batch-fee-in", 100, categoryFacts(tc.name, ""))
			if _, err := s.db.Exec(`UPDATE transactions SET source_account_id = NULL WHERE id = ? AND user_id = ?`, id); err != nil {
				t.Fatal(err)
			}
			candidates, err := s.ListTransactionCategoryCandidates(1)
			if err != nil || len(candidates) != 1 || candidates[0].Direction != "in" {
				t.Fatalf("candidates=%+v err=%v", candidates, err)
			}
			batch := categoryBatchFor(t, candidates, "keyword-v5", types.TransactionCategoryOutcomeAssigned)
			batch.Evaluations[0].Category = tc.leaf
			if err := s.RecordTransactionCategoryBatch(batch); !errors.Is(err, store.ErrCategoryDirectionInvalid) {
				t.Fatalf("inflow batch = %v, want direction rejection", err)
			}
			if got := loadedCategory(t, s, id); got.Category != "" || got.Source != "" {
				t.Fatalf("rejected inflow batch was stored: %+v", got)
			}
		})
	}
	s := openSQLiteStore(t)
	seedAccount(t, s, "checking")
	id := seedCategoryTransaction(t, s, "ANNUAL MEMBERSHIP FEE", "batch-fee-out", 100, categoryFacts("ANNUAL MEMBERSHIP FEE", ""))
	candidates, err := s.ListTransactionCategoryCandidates(1)
	if err != nil || len(candidates) != 1 || candidates[0].Direction != "out" {
		t.Fatalf("candidates=%+v err=%v", candidates, err)
	}
	batch := categoryBatchFor(t, candidates, "keyword-v5", types.TransactionCategoryOutcomeAssigned)
	batch.Evaluations[0].Category = types.CategoryBankFeesCharges
	recordCategoryBatch(t, s, batch)
	if got := loadedCategory(t, s, id); got.Category != types.CategoryBankFeesCharges || got.Source != types.CategorySourceInferred {
		t.Fatalf("outflow batch=%+v", got)
	}
}

func mustBankTransactionID(t *testing.T, s *sqliteStore) string {
	t.Helper()
	rows, err := s.LoadBankTransactions()
	if err != nil || len(rows) != 1 {
		t.Fatalf("bank=%+v err=%v", rows, err)
	}
	return rows[0].Transaction.ID
}
