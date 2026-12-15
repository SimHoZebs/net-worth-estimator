package sqlite

import (
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/simhozebs/net-worth-estimator/backend/internal/domain"
	"github.com/simhozebs/net-worth-estimator/backend/internal/store"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

func kindSourceOf(account types.Account) string {
	if account.KindSource == nil {
		return ""
	}
	return *account.KindSource
}

func classificationForAccount(t *testing.T, s *sqliteStore, accountID string) types.AccountClassification {
	t.Helper()
	row := s.db.QueryRow(`SELECT `+classificationColumns+` FROM account_classifications WHERE model_account_id = ? AND user_id = ?`, accountID)
	c, err := scanClassificationRow(row.Scan)
	if err != nil {
		t.Fatalf("load classification for %s: %v", accountID, err)
	}
	return c
}

func classificationCount(t *testing.T, s *sqliteStore) int {
	t.Helper()
	var count int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM account_classifications WHERE user_id = ?`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	return count
}

func initClassificationModel(t *testing.T, s store.Store) {
	t.Helper()
	if err := s.InitializeModel(); err != nil {
		t.Fatal(err)
	}
}

func accountByID(t *testing.T, s store.Store, id string) types.Account {
	t.Helper()
	model, err := s.LoadModel()
	if err != nil {
		t.Fatal(err)
	}
	if model == nil {
		t.Fatalf("model absent while looking for %s", id)
	}
	for _, account := range model.Accounts {
		if account.ID == id {
			return account
		}
	}
	t.Fatalf("account %s missing from %+v", id, model.Accounts)
	return types.Account{}
}

// provisionClassificationCard provisions one credit-card bridge account and
// returns its model account id.
func provisionClassificationCard(t *testing.T, s store.Store, bridgeID, name string) string {
	t.Helper()
	resolved, provisioned, _, err := s.ProvisionSyncAccounts([]store.SyncProvision{
		{BridgeID: bridgeID, Name: name, Institution: "Chase Bank", Currency: "USD"},
	})
	if err != nil {
		t.Fatalf("provision: %v", err)
	}
	if provisioned != 1 {
		t.Fatalf("provisioned = %d, want 1", provisioned)
	}
	return resolved[bridgeID]
}

func TestProvisioningWritesClassificationLogAndNotice(t *testing.T) {
	s := openSQLiteStore(t)
	initClassificationModel(t, s)
	resolved, provisioned, _, err := s.ProvisionSyncAccounts([]store.SyncProvision{
		{BridgeID: "bridge-card", Name: "Amazon Prime Rewards Visa Signature (4001)", Institution: "Chase Bank", Currency: "USD"},
		{BridgeID: "bridge-checking", Name: "Total Checking", Institution: "XYZ Bank", Currency: "USD"},
		{BridgeID: "bridge-loan", Name: "Auto Loan", Institution: "XYZ Bank", Currency: "USD"},
	})
	if err != nil {
		t.Fatalf("provision: %v", err)
	}
	if provisioned != 3 {
		t.Fatalf("provisioned = %d, want 3", provisioned)
	}

	cardID := resolved["bridge-card"]
	card := accountByID(t, s, cardID)
	if card.Kind != types.AccountKindCreditCard || kindSourceOf(card) != types.KindSourceSystem {
		t.Fatalf("card = %+v, want credit_card/system", card)
	}
	c := classificationForAccount(t, s, cardID)
	if c.BridgeAccountID != "bridge-card" || c.ToKind != types.AccountKindCreditCard || c.FromKind != nil ||
		c.Actor != types.AccountClassificationActorSystem || c.RuleVersion == "" ||
		c.Outcome != types.AccountClassificationActive || len(c.Signals) == 0 || c.SyncBatchID == "" {
		t.Fatalf("classification = %+v", c)
	}
	// Every provisioned kind is logged, but only credit cards notify.
	for bridgeID, accountID := range resolved {
		other := classificationForAccount(t, s, accountID)
		if other.SyncBatchID != c.SyncBatchID {
			t.Fatalf("%s batch = %q, want shared %q", bridgeID, other.SyncBatchID, c.SyncBatchID)
		}
	}

	batches, err := s.ListAccountClassificationNotices()
	if err != nil {
		t.Fatal(err)
	}
	if len(batches) != 1 || len(batches[0].Notices) != 1 {
		t.Fatalf("batches = %+v, want one batch with the card notice", batches)
	}
	notice := batches[0].Notices[0]
	if notice.ClassificationID != c.ID || notice.AccountID != cardID ||
		notice.AccountName != card.Name || notice.AccountKind != types.AccountKindCreditCard ||
		notice.Enabled != card.Enabled || len(notice.Reasons) == 0 {
		t.Fatalf("notice = %+v, want joined name/kind/enabled from %+v", notice, card)
	}
	if (notice.Color == nil) != (card.Color == nil) ||
		(notice.Color != nil && *notice.Color != *card.Color) {
		t.Fatalf("notice color = %v, want account color %v", notice.Color, card.Color)
	}

	// Re-syncing the same bridge account creates no duplicate log row.
	if _, provisioned, _, err := s.ProvisionSyncAccounts([]store.SyncProvision{
		{BridgeID: "bridge-card", Name: "Amazon Prime Rewards Visa Signature (4001)", Institution: "Chase Bank", Currency: "USD"},
	}); err != nil || provisioned != 0 {
		t.Fatalf("re-provision = %d, err %v", provisioned, err)
	}
	if got := classificationCount(t, s); got != 3 {
		t.Fatalf("classifications = %d, want 3", got)
	}
}

func TestManualAccountIsOwnerWithNoClassification(t *testing.T) {
	s := openSQLiteStore(t)
	initClassificationModel(t, s)
	created, err := s.CreateAccount(types.Account{ID: "manual", Name: "Manual Card", Kind: types.AccountKindCreditCard, Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	if kindSourceOf(created) != "" && kindSourceOf(created) != types.KindSourceOwner {
		t.Fatalf("created source = %q", kindSourceOf(created))
	}
	loaded := accountByID(t, s, "manual")
	if kindSourceOf(loaded) != types.KindSourceOwner {
		t.Fatalf("manual source = %q, want owner", kindSourceOf(loaded))
	}
	if got := classificationCount(t, s); got != 0 {
		t.Fatalf("classifications = %d, want 0", got)
	}
	batches, err := s.ListAccountClassificationNotices()
	if err != nil || len(batches) != 0 {
		t.Fatalf("batches = %+v, err %v, want none", batches, err)
	}
}

func TestDismissClassificationIsIdempotent(t *testing.T) {
	s := openSQLiteStore(t)
	initClassificationModel(t, s)
	cardID := provisionClassificationCard(t, s, "bridge-card", "Travel Rewards Card")
	c := classificationForAccount(t, s, cardID)

	dismissed, err := s.DismissAccountClassification(c.ID)
	if err != nil {
		t.Fatal(err)
	}
	if dismissed.DismissedAt == nil || dismissed.Outcome != types.AccountClassificationActive {
		t.Fatalf("dismissed = %+v", dismissed)
	}
	again, err := s.DismissAccountClassification(c.ID)
	if err != nil {
		t.Fatal(err)
	}
	if again.DismissedAt == nil || *again.DismissedAt != *dismissed.DismissedAt {
		t.Fatalf("retry = %+v, want same dismissed_at %v", again, dismissed.DismissedAt)
	}
	batches, err := s.ListAccountClassificationNotices()
	if err != nil || len(batches) != 0 {
		t.Fatalf("batches after dismiss = %+v, err %v, want none", batches, err)
	}
}

func TestDismissClassificationBatch(t *testing.T) {
	s := openSQLiteStore(t)
	initClassificationModel(t, s)
	resolved, _, _, err := s.ProvisionSyncAccounts([]store.SyncProvision{
		{BridgeID: "card-a", Name: "Travel Rewards Card", Institution: "Chase Bank", Currency: "USD"},
		{BridgeID: "card-b", Name: "Sapphire Preferred", Institution: "Chase Bank", Currency: "USD"},
	})
	if err != nil {
		t.Fatal(err)
	}
	batches, err := s.ListAccountClassificationNotices()
	if err != nil || len(batches) != 1 || len(batches[0].Notices) != 2 {
		t.Fatalf("batches = %+v, err %v, want one batch of two", batches, err)
	}
	batchID := batches[0].SyncBatchID
	dismissed, err := s.DismissAccountClassificationBatch(batchID)
	if err != nil || len(dismissed) != 2 {
		t.Fatalf("dismissed = %+v, err %v, want 2", dismissed, err)
	}
	again, err := s.DismissAccountClassificationBatch(batchID)
	if err != nil || len(again) != 0 {
		t.Fatalf("retry dismissed = %+v, err %v, want none", again, err)
	}
	_ = resolved
	batches, err = s.ListAccountClassificationNotices()
	if err != nil || len(batches) != 0 {
		t.Fatalf("batches after batch dismiss = %+v, err %v", batches, err)
	}
}

func TestDismissBatchLeavesNonNoticeRowsUntouched(t *testing.T) {
	s := openSQLiteStore(t)
	initClassificationModel(t, s)
	resolved, _, _, err := s.ProvisionSyncAccounts([]store.SyncProvision{
		{BridgeID: "bridge-card", Name: "Travel Rewards Card", Institution: "Chase Bank", Currency: "USD"},
		{BridgeID: "bridge-cash", Name: "Total Checking", Institution: "XYZ Bank", Currency: "USD"},
	})
	if err != nil {
		t.Fatal(err)
	}
	card := classificationForAccount(t, s, resolved["bridge-card"])
	cash := classificationForAccount(t, s, resolved["bridge-cash"])
	if card.SyncBatchID != cash.SyncBatchID {
		t.Fatalf("batches differ: %q vs %q", card.SyncBatchID, cash.SyncBatchID)
	}
	dismissed, err := s.DismissAccountClassificationBatch(card.SyncBatchID)
	if err != nil || len(dismissed) != 1 || dismissed[0].ID != card.ID {
		t.Fatalf("dismissed = %+v, err %v, want only the card notice", dismissed, err)
	}
	if after := classificationForAccount(t, s, resolved["bridge-cash"]); after.DismissedAt != nil {
		t.Fatalf("cash log dismissed_at = %v, want untouched", after.DismissedAt)
	}
}

func TestRevertClassificationHappyPathAndRetry(t *testing.T) {
	s := openSQLiteStore(t)
	initClassificationModel(t, s)
	cardID := provisionClassificationCard(t, s, "bridge-card", "Travel Rewards Card")
	c := classificationForAccount(t, s, cardID)

	reverted, err := s.RevertAccountClassification(c.ID, "owner")
	if err != nil {
		t.Fatal(err)
	}
	if reverted.Outcome != types.AccountClassificationReverted ||
		reverted.OutcomeKind == nil || *reverted.OutcomeKind != types.AccountKindCash ||
		reverted.OutcomeAt == nil {
		t.Fatalf("reverted = %+v", reverted)
	}
	account := accountByID(t, s, cardID)
	if account.Kind != types.AccountKindCash || kindSourceOf(account) != types.KindSourceOwner {
		t.Fatalf("account after revert = %+v, want cash/owner", account)
	}
	batches, err := s.ListAccountClassificationNotices()
	if err != nil || len(batches) != 0 {
		t.Fatalf("batches after revert = %+v, err %v, want none", batches, err)
	}

	// Retry is idempotent success with the original outcome recorded.
	retry, err := s.RevertAccountClassification(c.ID, "owner")
	if err != nil {
		t.Fatalf("retry: %v", err)
	}
	if retry.Outcome != types.AccountClassificationReverted || *retry.OutcomeAt != *reverted.OutcomeAt {
		t.Fatalf("retry = %+v, want original outcome", retry)
	}
}

func TestRevertClassificationStaleAfterOwnerChangeRefuses(t *testing.T) {
	s := openSQLiteStore(t)
	initClassificationModel(t, s)
	cardID := provisionClassificationCard(t, s, "bridge-card", "Travel Rewards Card")
	c := classificationForAccount(t, s, cardID)

	// The owner changes the kind first through an ordinary account write.
	account := accountByID(t, s, cardID)
	account.Kind = types.AccountKindInvestment
	account.KindSource = nil
	if _, err := s.UpdateAccount(account); err != nil {
		t.Fatal(err)
	}

	if _, err := s.RevertAccountClassification(c.ID, "owner"); !errors.Is(err, store.ErrAccountClassificationConflict) {
		t.Fatalf("stale revert err = %v, want conflict", err)
	}
	after := accountByID(t, s, cardID)
	if after.Kind != types.AccountKindInvestment || kindSourceOf(after) != types.KindSourceOwner {
		t.Fatalf("account changed by refused revert: %+v", after)
	}
}

func TestOwnerKindChangeClosesClassificationCorrected(t *testing.T) {
	s := openSQLiteStore(t)
	initClassificationModel(t, s)
	cardID := provisionClassificationCard(t, s, "bridge-card", "Travel Rewards Card")

	account := accountByID(t, s, cardID)
	account.Kind = types.AccountKindCash
	account.KindSource = nil
	if _, err := s.UpdateAccount(account); err != nil {
		t.Fatal(err)
	}
	c := classificationForAccount(t, s, cardID)
	if c.Outcome != types.AccountClassificationCorrected || c.OutcomeKind == nil ||
		*c.OutcomeKind != types.AccountKindCash || c.OutcomeActor != "owner" {
		t.Fatalf("classification = %+v, want corrected/cash/owner", c)
	}
	loaded := accountByID(t, s, cardID)
	if kindSourceOf(loaded) != types.KindSourceOwner {
		t.Fatalf("source = %q, want owner", kindSourceOf(loaded))
	}
}

func TestSameKindWritePreservesSystemProvenance(t *testing.T) {
	s := openSQLiteStore(t)
	initClassificationModel(t, s)
	cardID := provisionClassificationCard(t, s, "bridge-card", "Travel Rewards Card")

	account := accountByID(t, s, cardID)
	account.Name = "Renamed Card"
	account.KindSource = nil
	if _, err := s.UpdateAccount(account); err != nil {
		t.Fatal(err)
	}
	loaded := accountByID(t, s, cardID)
	if kindSourceOf(loaded) != types.KindSourceSystem {
		t.Fatalf("source = %q, want system preserved", kindSourceOf(loaded))
	}
	c := classificationForAccount(t, s, cardID)
	if c.Outcome != types.AccountClassificationActive {
		t.Fatalf("outcome = %q, want active", c.Outcome)
	}
	batches, err := s.ListAccountClassificationNotices()
	if err != nil || len(batches) != 1 || batches[0].Notices[0].AccountName != "Renamed Card" {
		t.Fatalf("batches = %+v, err %v", batches, err)
	}
}

func TestSupersedeCarriesProvenanceAndClosesClassification(t *testing.T) {
	s := openSQLiteStore(t)
	initClassificationModel(t, s)
	syncedID := provisionClassificationCard(t, s, "bridge-card", "Travel Rewards Card")
	if _, err := s.CreateAccount(types.Account{ID: "manual", Name: "My Card", Kind: types.AccountKindCash, Enabled: true}); err != nil {
		t.Fatal(err)
	}

	result, err := s.SupersedeAccount("manual", syncedID, "bridge-card")
	if err != nil {
		t.Fatal(err)
	}
	if !result.Persisted {
		t.Fatalf("supersede not persisted: %+v", result.Issues)
	}
	account := accountByID(t, s, syncedID)
	if account.Name != "My Card" || account.Kind != types.AccountKindCash || kindSourceOf(account) != types.KindSourceOwner {
		t.Fatalf("synced after supersede = %+v, want manual profile owner", account)
	}
	c := classificationForAccount(t, s, syncedID)
	if c.Outcome != types.AccountClassificationSuperseded || c.OutcomeKind == nil ||
		*c.OutcomeKind != types.AccountKindCash {
		t.Fatalf("classification = %+v, want superseded/cash", c)
	}
	batches, err := s.ListAccountClassificationNotices()
	if err != nil || len(batches) != 0 {
		t.Fatalf("batches after supersede = %+v, err %v, want none", batches, err)
	}
}

func TestClassificationUserIsolation(t *testing.T) {
	db, err := SetupDatabase(filepath.Join(t.TempDir(), "classification-isolation.db"))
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
	initClassificationModel(t, alice)
	cardID := provisionClassificationCard(t, alice, "bridge-card", "Travel Rewards Card")
	aliceStore := alice.(*sqliteStore)
	c := classificationForAccount(t, aliceStore, cardID)

	batches, err := bob.ListAccountClassificationNotices()
	if err != nil || len(batches) != 0 {
		t.Fatalf("bob batches = %+v, err %v, want none", batches, err)
	}
	if _, err := bob.DismissAccountClassification(c.ID); !store.IsNotFound(err) {
		t.Fatalf("bob dismiss err = %v, want not found", err)
	}
	if _, err := bob.RevertAccountClassification(c.ID, "owner"); !store.IsNotFound(err) {
		t.Fatalf("bob revert err = %v, want not found", err)
	}
	if dismissed, err := bob.DismissAccountClassificationBatch(c.SyncBatchID); err != nil || len(dismissed) != 0 {
		t.Fatalf("bob batch dismiss = %+v, err %v, want none", dismissed, err)
	}
	// Alice's classification is untouched by bob's attempts.
	batches, err = alice.ListAccountClassificationNotices()
	if err != nil || len(batches) != 1 {
		t.Fatalf("alice batches = %+v, err %v, want one", batches, err)
	}
}

func TestInsertAccountForcesOwnerProvenance(t *testing.T) {
	s := openSQLiteStore(t)
	initClassificationModel(t, s)
	system := types.KindSourceSystem
	if _, err := s.CreateAccount(types.Account{
		ID: "forged", Name: "Forged", Kind: types.AccountKindCreditCard, Enabled: true, KindSource: &system,
	}); err != nil {
		t.Fatal(err)
	}
	loaded := accountByID(t, s, "forged")
	if kindSourceOf(loaded) != types.KindSourceOwner {
		t.Fatalf("source = %q, want owner forced over authored system", kindSourceOf(loaded))
	}
	if got := classificationCount(t, s); got != 0 {
		t.Fatalf("classifications = %d, want 0 (no log backs a forged system)", got)
	}
}

func TestSaveLoanCreateDefaultsOwnerProvenance(t *testing.T) {
	s := openSQLiteStore(t)
	initClassificationModel(t, s)
	if _, err := s.CreateAccount(types.Account{ID: "cash", Name: "cash", Kind: "cash", Enabled: true}); err != nil {
		t.Fatal(err)
	}
	bundle, err := domain.BuildLoan("principal", "interest", "charge", "payment", types.LoanTerms{Name: "Loan", Principal: 1000, ObservedAt: 1783987199, AnnualRate: 0.12, InterestFrequency: "monthly", InterestStartDate: "2026-08-13", Payment: 50, PaymentFrequency: "monthly", PaymentStartDate: "2026-08-13", FundingAccountID: "cash", Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.SaveLoan(bundle, true); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"principal", "interest"} {
		if got := kindSourceOf(accountByID(t, s, id)); got != types.KindSourceOwner {
			t.Fatalf("%s source = %q, want owner", id, got)
		}
	}
}

func TestRevertClearsStatementClosingDay(t *testing.T) {
	s := openSQLiteStore(t)
	initClassificationModel(t, s)
	cardID := provisionClassificationCard(t, s, "bridge-card", "Travel Rewards Card")
	c := classificationForAccount(t, s, cardID)

	account := accountByID(t, s, cardID)
	day := 15
	owner := types.ClosingDaySourceOwner
	account.StatementClosingDay = &day
	account.StatementClosingDaySource = &owner
	if _, err := s.UpdateAccount(account); err != nil {
		t.Fatal(err)
	}
	if loaded := accountByID(t, s, cardID); loaded.StatementClosingDay == nil || *loaded.StatementClosingDay != 15 {
		t.Fatalf("setup day = %+v, want 15", loaded.StatementClosingDay)
	}

	if _, err := s.RevertAccountClassification(c.ID, "owner"); err != nil {
		t.Fatal(err)
	}
	loaded := accountByID(t, s, cardID)
	if loaded.Kind != types.AccountKindCash || loaded.StatementClosingDay != nil || loaded.StatementClosingDaySource != nil {
		t.Fatalf("after revert = %+v, want cash with day and closing source cleared", loaded)
	}
}

func TestRevertAfterDismissStillWorks(t *testing.T) {
	s := openSQLiteStore(t)
	initClassificationModel(t, s)
	cardID := provisionClassificationCard(t, s, "bridge-card", "Travel Rewards Card")
	c := classificationForAccount(t, s, cardID)

	if _, err := s.DismissAccountClassification(c.ID); err != nil {
		t.Fatal(err)
	}
	reverted, err := s.RevertAccountClassification(c.ID, "owner")
	if err != nil {
		t.Fatal(err)
	}
	if reverted.Outcome != types.AccountClassificationReverted || reverted.DismissedAt == nil {
		t.Fatalf("reverted = %+v, want reverted with dismissal retained", reverted)
	}
	if loaded := accountByID(t, s, cardID); loaded.Kind != types.AccountKindCash {
		t.Fatalf("kind = %q, want cash", loaded.Kind)
	}
}

func TestRevertRetryAfterAccountDeletionIsIdempotent(t *testing.T) {
	s := openSQLiteStore(t)
	initClassificationModel(t, s)
	cardID := provisionClassificationCard(t, s, "bridge-card", "Travel Rewards Card")
	c := classificationForAccount(t, s, cardID)

	reverted, err := s.RevertAccountClassification(c.ID, "owner")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`DELETE FROM account_displays WHERE account_id = ? AND user_id = ?`, cardID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`DELETE FROM accounts WHERE id = ? AND user_id = ?`, cardID); err != nil {
		t.Fatal(err)
	}
	retry, err := s.RevertAccountClassification(c.ID, "owner")
	if err != nil {
		t.Fatalf("retry after deletion: %v", err)
	}
	if retry.Outcome != types.AccountClassificationReverted || retry.OutcomeAt == nil || *retry.OutcomeAt != *reverted.OutcomeAt {
		t.Fatalf("retry = %+v, want recorded revert outcome", retry)
	}
}

func TestClassificationNoticesNewestBatchFirst(t *testing.T) {
	s := openSQLiteStore(t)
	initClassificationModel(t, s)
	firstID := provisionClassificationCard(t, s, "bridge-first", "Travel Rewards Card")
	time.Sleep(10 * time.Millisecond)
	secondID := provisionClassificationCard(t, s, "bridge-second", "Sapphire Preferred")

	batches, err := s.ListAccountClassificationNotices()
	if err != nil {
		t.Fatal(err)
	}
	if len(batches) != 2 {
		t.Fatalf("batches = %+v, want two batches", batches)
	}
	if len(batches[0].Notices) != 1 || batches[0].Notices[0].AccountID != secondID {
		t.Fatalf("newest batch first = %+v, want second card (%s) first", batches[0], secondID)
	}
	if len(batches[1].Notices) != 1 || batches[1].Notices[0].AccountID != firstID {
		t.Fatalf("oldest batch second = %+v, want first card (%s)", batches[1], firstID)
	}
}
