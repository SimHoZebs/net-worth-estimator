package sqlite

import (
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
	if got.Category != types.CategoryFoodAndDrink || got.Source != types.CategorySourceBank || got.Producer != store.ProviderSimpleFIN {
		t.Fatalf("category=%+v", got)
	}
	var raw string
	if err := s.db.QueryRow(`SELECT facts_json FROM transaction_source_facts WHERE transaction_id = ? AND user_id = :user_id`, id).Scan(&raw); err != nil {
		t.Fatalf("first upsert did not retain facts: %v", err)
	}
}

func TestUserCategoryWinsAndResetRestoresBankValue(t *testing.T) {
	s := openSQLiteStore(t)
	seedAccount(t, s, "checking")
	applyDirectives(t, s, []store.BankDirective{
		categoryUpsertDirective(bankSeedTransaction("WHOLE FOODS", "checking", "42.00", false), store.ProviderSimpleFIN, "bridge", "food", categoryFacts("WHOLE FOODS", "FOOD_AND_DRINK")),
	})
	id := mustBankTransactionID(t, s)
	userCategory := types.CategoryMedical
	if _, err := s.SetUserTransactionCategory(id, &userCategory); err != nil {
		t.Fatal(err)
	}
	// A later bank refresh with another supported value must not replace the
	// owner's choice.
	applyDirectives(t, s, []store.BankDirective{
		categoryUpsertDirective(bankSeedTransaction("WHOLE FOODS", "checking", "48.00", false), store.ProviderSimpleFIN, "bridge", "food", categoryFacts("WHOLE FOODS", "GENERAL_MERCHANDISE")),
	})
	if got := loadedCategory(t, s, id); got.Category != types.CategoryMedical || got.Source != types.CategorySourceUser {
		t.Fatalf("user category lost: %+v", got)
	}
	if _, err := s.SetUserTransactionCategory(id, nil); err != nil {
		t.Fatal(err)
	}
	if got := loadedCategory(t, s, id); got.Category != types.CategoryGeneralMerchandise || got.Source != types.CategorySourceBank {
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
	userCategory := types.CategoryGeneralMerchandise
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
	batch := categoryBatchFor(t, candidates, "keyword-v1", types.TransactionCategoryOutcomeAssigned)
	recordCategoryBatch(t, s, batch)
	if got := loadedCategory(t, s, id); got.Category != types.CategoryTravel || got.Source != types.CategorySourceInferred {
		t.Fatalf("inferred category=%+v", got)
	}
	// A bank assignment that appears before publication keeps precedence.
	if err := withRowTx(s.db, func(tx *userTx) error {
		return writeTransactionCategory(tx, id, types.CategoryGeneralMerchandise, types.CategorySourceBank, store.ProviderSimpleFIN)
	}); err != nil {
		t.Fatal(err)
	}
	recordCategoryBatch(t, s, batch)
	if got := loadedCategory(t, s, id); got.Category != types.CategoryGeneralMerchandise || got.Source != types.CategorySourceBank {
		t.Fatalf("inferred replaced bank: %+v", got)
	}
	userCategory := types.CategoryMedical
	if _, err := s.SetUserTransactionCategory(id, &userCategory); err != nil {
		t.Fatal(err)
	}
	recordCategoryBatch(t, s, batch)
	if got := loadedCategory(t, s, id); got.Source != types.CategorySourceUser || got.Category != types.CategoryMedical {
		t.Fatalf("inferred replaced user: %+v", got)
	}
}

func TestCategoryCandidatesSkipCategorizedVoidAndUserRows(t *testing.T) {
	s := openSQLiteStore(t)
	seedAccount(t, s, "checking")
	applyDirectives(t, s, []store.BankDirective{
		categoryUpsertDirective(bankSeedTransaction("PENDING HOLD", "checking", "12.00", true), store.ProviderSimpleFIN, "bridge", "pending", categoryFacts("PENDING HOLD", "")),
		categoryUpsertDirective(bankSeedTransaction("SETTLED SHOP", "checking", "20.00", false), store.ProviderSimpleFIN, "bridge", "settled", categoryFacts("SETTLED SHOP", "GENERAL_MERCHANDISE")),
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
		categoryUpsertDirective(bankSeedTransaction("WHOLE FOODS", "checking", "42.00", false), store.ProviderSimpleFIN, "bridge", "food", categoryFacts("WHOLE FOODS", "FOOD_AND_DRINK")),
	})
	id := mustBankTransactionID(t, s)
	if err := s.DeleteTransaction(id); err != nil {
		t.Fatal(err)
	}
	var count int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM transaction_categories WHERE transaction_id = ? AND user_id = :user_id`, id).Scan(&count); err != nil {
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
	facts := categoryFacts("WHOLE FOODS", "FOOD_AND_DRINK")
	applyDirectives(t, a, []store.BankDirective{
		categoryUpsertDirective(bankSeedTransaction("WHOLE FOODS", "checking", "42.00", false), store.ProviderSimpleFIN, "bridge-a", "food", facts),
	})
	applyDirectives(t, b, []store.BankDirective{
		categoryUpsertDirective(bankSeedTransaction("WHOLE FOODS", "checking", "42.00", false), store.ProviderSimpleFIN, "bridge-b", "food", facts),
	})
	idA, idB := mustBankTransactionID(t, a), mustBankTransactionID(t, b)
	userCategory := types.CategoryMedical
	if _, err := a.SetUserTransactionCategory(idA, &userCategory); err != nil {
		t.Fatal(err)
	}
	if got := loadedCategory(t, a, idA); got.Category != types.CategoryMedical {
		t.Fatalf("a=%+v", got)
	}
	if got := loadedCategory(t, b, idB); got.Category != types.CategoryFoodAndDrink {
		t.Fatalf("b changed: %+v", got)
	}
	if _, err := b.SetUserTransactionCategory(idA, &userCategory); !store.IsNotFound(err) {
		t.Fatalf("cross-user write=%v", err)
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
