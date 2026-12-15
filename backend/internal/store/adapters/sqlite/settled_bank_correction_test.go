package sqlite

import (
	"testing"

	"github.com/simhozebs/net-worth-estimator/backend/internal/store"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

func settledCorrectionFacts(description, amount string, posted int64) types.TransactionFacts {
	return types.TransactionFacts{Description: description, Amount: amount, Currency: "USD", PostedTime: posted}
}

func seedSettledBank(t *testing.T, s *sqliteStore, account string) string {
	t.Helper()
	seedAccount(t, s, account)
	seed := bankSeedTransaction("Grocer", account, "100.00", false)
	seedFacts := settledCorrectionFacts("GROCER", "-100.00", seed.PostedTime)
	applyDirectives(t, s, []store.BankDirective{{
		Upsert: &store.BankUpsert{Transaction: seed, Keys: bankKeys(store.ProviderSimpleFIN, "bridge-"+account, "txn1"), Facts: &seedFacts},
	}})
	rows, err := s.LoadBankTransactions()
	if err != nil || len(rows) != 1 {
		t.Fatalf("seed bank rows = %+v err %v", rows, err)
	}
	return rows[0].Transaction.ID
}

func correctionUpsert(account, amount string, posted int64, facts types.TransactionFacts, keys []store.BankKey) store.BankDirective {
	return store.BankDirective{Upsert: &store.BankUpsert{
		Transaction: types.Transaction{
			Name:            "Grocer",
			Source:          store.SourceBankSync,
			SourceAccountID: &account,
			Amount:          types.TransactionAmountResolution{Resolver: "expression", Config: map[string]any{"expression": amount}, Inputs: map[string]types.AmountInputBinding{}},
			PostedTime:      posted,
			TransactionTime: 1785628800,
			Enabled:         true,
		},
		Keys:  keys,
		Facts: &facts,
	}}
}

func publishCleanProjection(t *testing.T, s *sqliteStore) (id string, revision int64) {
	t.Helper()
	state, err := s.GetProjectionState()
	if err != nil {
		t.Fatal(err)
	}
	ok, err := s.SaveDeterministicProjection(store.DeterministicProjectionWrite{StateID: state.ID, Revision: state.Revision, EvaluationsJSON: `{}`})
	if err != nil || !ok {
		t.Fatalf("publish = %v %v", ok, err)
	}
	state, err = s.GetProjectionState()
	if err != nil {
		t.Fatal(err)
	}
	return state.ID, state.Revision
}

// Owner category and enabled survive a bank correction (finding 008 D2-N1).
func TestSettledCorrectionPreservesOwnerCategoryAndEnabled(t *testing.T) {
	s := openSQLiteStore(t)
	account := "checking"
	id := seedSettledBank(t, s, account)
	keys := bankKeys(store.ProviderSimpleFIN, "bridge-"+account, "txn1")

	userCategory := types.CategoryMedicalCare
	if _, err := s.SetUserTransactionCategory(id, &userCategory); err != nil {
		t.Fatal(err)
	}
	// Owner disables the row; a bank correction must not re-enable it.
	if _, err := s.UpdateTransaction(types.Transaction{
		ID: id, Name: "Grocer", SourceAccountID: &account,
		Amount:     types.TransactionAmountResolution{Resolver: "expression", Config: map[string]any{"expression": "100.00"}, Inputs: map[string]types.AmountInputBinding{}},
		PostedTime: 1785628800, TransactionTime: 1785628800, Enabled: false, Source: store.SourceBankSync,
	}); err != nil {
		t.Fatal(err)
	}
	// Find stored id again (UpdateTransaction returns row).
	id = mustBankTransactionID(t, s)

	facts := settledCorrectionFacts("GROCER", "-125.00", 1785628800)
	summary, err := s.ApplySync(nil, []store.BankDirective{correctionUpsert(account, "125.00", 1785628800, facts, keys)})
	if err != nil {
		t.Fatal(err)
	}
	_ = summary
	cats, err := s.LoadTransactionCategories([]string{id})
	if err != nil {
		t.Fatal(err)
	}
	if cats[id].Category != types.CategoryMedicalCare || cats[id].Source != types.CategorySourceUser {
		t.Fatalf("owner category lost: %+v", cats[id])
	}
	rows, err := s.LoadModel()
	if err != nil {
		t.Fatal(err)
	}
	for _, transaction := range rows.Transactions {
		if transaction.ID == id {
			if transaction.Enabled {
				t.Fatalf("owner-disabled row re-enabled: %+v", transaction)
			}
			if expression, _ := transaction.Amount.Config["expression"].(string); expression != "125.00" {
				t.Fatalf("bank amount correction did not land: %+v", transaction.Amount)
			}
		}
	}
}

// An applied correction dirties projection (finding 008 D2-N1).
func TestAppliedSettledCorrectionDirtiesProjection(t *testing.T) {
	s := openSQLiteStore(t)
	account := "checking"
	id := seedSettledBank(t, s, account)
	_ = id
	stateID, cleanRevision := publishCleanProjection(t, s)

	facts := settledCorrectionFacts("GROCER", "-125.00", 1785628800)
	if _, err := s.ApplySync(nil, []store.BankDirective{correctionUpsert(account, "125.00", 1785628800, facts, bankKeys(store.ProviderSimpleFIN, "bridge-"+account, "txn1"))}); err != nil {
		t.Fatal(err)
	}
	after, err := s.GetProjectionState()
	if err != nil {
		t.Fatal(err)
	}
	if !after.Dirty || after.Revision != cleanRevision+1 {
		t.Fatalf("applied correction did not dirty projection: clean %d after %+v", cleanRevision, after)
	}
	if _, _, served, err := s.ReadDeterministicProjection(stateID, cleanRevision); err != nil || served {
		t.Fatalf("stale projection served after correction: served=%v err=%v", served, err)
	}
}

// Unchanged re-delivery after an owner edit is a true no-op: no settled
// update counted and no projection dirty (finding 008 D2-F1/D2-N1).
func TestUnchangedRedeliveryAfterOwnerEditDoesNotDirty(t *testing.T) {
	s := openSQLiteStore(t)
	account := "checking"
	id := seedSettledBank(t, s, account)
	keys := bankKeys(store.ProviderSimpleFIN, "bridge-"+account, "txn1")

	// Seed the last bank-delivered facts, then let the owner edit.
	facts := settledCorrectionFacts("GROCER", "-100.00", 1785628800)
	if _, err := s.ApplySync(nil, []store.BankDirective{{Observe: &store.BankObservation{Keys: keys, Facts: facts}}}); err != nil {
		t.Fatal(err)
	}
	// Owner edits a bank-owned field and a category.
	if _, err := s.UpdateTransaction(types.Transaction{
		ID: id, Name: "Owner renamed", SourceAccountID: &account,
		Amount:     types.TransactionAmountResolution{Resolver: "expression", Config: map[string]any{"expression": "999.00"}, Inputs: map[string]types.AmountInputBinding{}},
		PostedTime: 1785628800, TransactionTime: 1785628800, Enabled: true, Source: store.SourceBankSync,
	}); err != nil {
		t.Fatal(err)
	}
	id = mustBankTransactionID(t, s)

	_, cleanRevision := publishCleanProjection(t, s)
	// Re-deliver the exact last bank facts (unchanged vs stored facts), though
	// the stored row is owner-edited.
	summary, err := s.ApplySync(nil, []store.BankDirective{correctionUpsert(account, "100.00", 1785628800, facts, keys)})
	if err != nil {
		t.Fatal(err)
	}
	if summary.SettledUpdated != 0 || summary.PendingUpdated != 0 {
		t.Fatalf("unchanged re-delivery counted update: %+v", summary)
	}
	after, err := s.GetProjectionState()
	if err != nil {
		t.Fatal(err)
	}
	if after.Dirty || after.Revision != cleanRevision {
		t.Fatalf("unchanged re-delivery dirtied projection: clean %d after %+v", cleanRevision, after)
	}
	// The owner edit stands.
	rows, err := s.LoadModel()
	if err != nil {
		t.Fatal(err)
	}
	for _, transaction := range rows.Transactions {
		if transaction.ID == id {
			if expression, _ := transaction.Amount.Config["expression"].(string); expression != "999.00" {
				t.Fatalf("unchanged re-delivery overwrote owner amount: %+v", transaction.Amount)
			}
		}
	}
}
