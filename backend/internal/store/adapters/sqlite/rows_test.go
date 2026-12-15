package sqlite

import (
	"strings"
	"testing"

	"github.com/simhozebs/net-worth-estimator/backend/internal/store"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

func testTransactionFixture(id string) types.Transaction {
	source := "checking"
	return types.Transaction{
		ID:              id,
		Name:            "Transaction " + id,
		SourceAccountID: &source,
		Amount:          types.TransactionAmountResolution{Resolver: "expression", Config: map[string]any{"expression": "10"}, Inputs: map[string]types.AmountInputBinding{}},
		PostedTime:      1782950400, TransactionTime: 1782950400,
		Enabled: true,
	}
}

func testRuleFixture(id string) types.Schedule {
	return types.Schedule{
		ID:         id,
		Name:       "Rule " + id,
		Amount:     types.TransactionAmountResolution{Resolver: "expression", Config: map[string]any{"expression": "10"}, Inputs: map[string]types.AmountInputBinding{}},
		Recurrence: types.Recurrence{Unit: types.RecurrenceMonth, Interval: 1, MonthlyMode: types.RecurrenceMonthlyByDate},
		StartDate:  "2026-01-01",
		Enabled:    true,
	}
}

func TestRowAccountCRUD(t *testing.T) {
	st := openTestStore(t)
	created, err := st.CreateAccount(types.Account{ID: "checking", Name: "Checking", Enabled: true})
	if err != nil {
		t.Fatalf("create account: %v", err)
	}
	if created.ID != "checking" {
		t.Fatalf("account id = %q", created.ID)
	}
	generated, err := st.CreateAccount(types.Account{Name: "Generated", Enabled: true})
	if err != nil {
		t.Fatalf("create generated account: %v", err)
	}
	if generated.ID == "" {
		t.Fatal("generated account has no id")
	}
	if _, err := st.CreateAccount(types.Account{ID: "checking", Name: "Dupe"}); !store.IsIDConflict(err) {
		t.Fatalf("duplicate account err = %v, want id-conflict", err)
	}
	updated, err := st.UpdateAccount(types.Account{ID: "checking", Name: "Renamed", Enabled: false})
	if err != nil || updated.Name != "Renamed" || updated.Enabled {
		t.Fatalf("update account = %+v, err %v", updated, err)
	}
	if _, err := st.UpdateAccount(types.Account{ID: "missing", Name: "Missing"}); !store.IsNotFound(err) {
		t.Fatalf("update missing err = %v, want not-found", err)
	}
	if err := st.MoveAccount(generated.ID, "checking"); err != nil {
		t.Fatalf("move account: %v", err)
	}
	loaded, err := st.LoadModel()
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if len(loaded.Accounts) != 2 || loaded.Accounts[0].ID != generated.ID || loaded.Accounts[1].ID != "checking" {
		t.Fatalf("account order = %+v", loaded.Accounts)
	}
	if err := st.MoveAccount("ghost", ""); !store.IsNotFound(err) {
		t.Fatalf("move missing err = %v, want not-found", err)
	}
	if err := st.MoveAccount("checking", "ghost"); !store.IsNotFound(err) {
		t.Fatalf("move before missing err = %v, want not-found", err)
	}
	if err := st.DeleteAccount(generated.ID); err != nil {
		t.Fatalf("delete account: %v", err)
	}
	if err := st.DeleteAccount(generated.ID); !store.IsNotFound(err) {
		t.Fatalf("delete missing err = %v, want not-found", err)
	}
	// A released ID is claimable again.
	if _, err := st.CreateAccount(types.Account{ID: generated.ID, Name: "Reclaimed"}); err != nil {
		t.Fatalf("reclaim id: %v", err)
	}
}

func TestRowIDRegistrySpansTables(t *testing.T) {
	st := openTestStore(t)
	const shared = "01900000-0000-7000-8000-000000000020"
	seedAccount(t, st, "checking")
	if _, err := st.CreateAccount(types.Account{ID: shared, Name: "Account"}); err != nil {
		t.Fatalf("create account: %v", err)
	}
	if _, err := st.CreateTransaction(testTransactionFixture(shared)); !store.IsIDConflict(err) {
		t.Fatalf("transaction over account id err = %v, want id-conflict", err)
	}
	if _, err := st.CreateSchedule(testRuleFixture(shared)); !store.IsIDConflict(err) {
		t.Fatalf("rule over account id err = %v, want id-conflict", err)
	}
	if _, err := st.CreateEvaluation(store.EvaluationUpdate{Type: "netWorthThreshold", InstanceID: shared, Name: "Eval"}); !store.IsIDConflict(err) {
		t.Fatalf("evaluation over account id err = %v, want id-conflict", err)
	}
	if err := st.DeleteAccount(shared); err != nil {
		t.Fatalf("delete account: %v", err)
	}
	if _, err := st.CreateTransaction(testTransactionFixture(shared)); err != nil {
		t.Fatalf("transaction over released id: %v", err)
	}
}

func TestRowTransactionRuleCheckpointCRUD(t *testing.T) {
	st := openTestStore(t)
	if _, err := st.CreateAccount(types.Account{ID: "checking", Name: "Checking", Enabled: true}); err != nil {
		t.Fatalf("create account: %v", err)
	}
	if _, err := st.CreateTransaction(testTransactionFixture("")); err != nil {
		t.Fatalf("create generated transaction: %v", err)
	}
	rule, err := st.CreateSchedule(testRuleFixture("rent"))
	if err != nil {
		t.Fatalf("create rule: %v", err)
	}
	rule.Priority = 9
	if _, err := st.UpdateSchedule(rule); err != nil {
		t.Fatalf("update rule: %v", err)
	}
	saved, err := st.SaveCheckpoint(types.Checkpoint{AccountID: "checking", Balance: 100, ObservedAt: 1785974399})
	if err != nil || saved.Source != store.SourceUser {
		t.Fatalf("save checkpoint = %+v, err %v", saved, err)
	}
	saved, err = st.SaveCheckpoint(types.Checkpoint{AccountID: "checking", Balance: 150, ObservedAt: 1785974399})
	if err != nil || saved.Balance != 150 {
		t.Fatalf("upsert checkpoint = %+v, err %v", saved, err)
	}
	if err := st.DeleteCheckpointAt("checking", 1785974399); err != nil {
		t.Fatalf("delete checkpoint: %v", err)
	}
	if err := st.DeleteCheckpointAt("checking", 1785974399); !store.IsNotFound(err) || !strings.Contains(err.Error(), "checking/1785974399") {
		t.Fatalf("delete missing checkpoint err = %v, want not-found with account/instant", err)
	}
	terms := types.PaymentTerms{AccountID: "checking", MinimumFixed: 25, DueDay: 10}
	if _, err := st.SavePaymentTerms(terms); err != nil {
		t.Fatalf("save terms: %v", err)
	}
	if err := st.DeletePaymentTerms("checking"); err != nil {
		t.Fatalf("delete terms: %v", err)
	}
	if err := st.DeleteSchedule("rent"); err != nil {
		t.Fatalf("delete rule: %v", err)
	}
	loaded, err := st.LoadModel()
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if len(loaded.Checkpoints) != 0 || len(loaded.Schedules) != 0 || len(loaded.PaymentTerms) != 0 {
		t.Fatalf("residual rows: %+v", loaded)
	}
	if len(loaded.Transactions) != 1 {
		t.Fatalf("transactions = %+v, want the generated one", loaded.Transactions)
	}
}

func TestRowEvaluationCRUD(t *testing.T) {
	st := openTestStore(t)
	created, err := st.CreateEvaluation(store.EvaluationUpdate{Type: "netWorthThreshold", Name: "Target", Enabled: true, Config: map[string]any{"target": 100}})
	if err != nil || created.InstanceID == "" {
		t.Fatalf("create evaluation = %+v, err %v", created, err)
	}
	if _, err := st.CreateEvaluation(store.EvaluationUpdate{Type: "bogus", Name: "Bogus"}); err == nil {
		t.Fatal("expected unknown evaluation type to fail")
	}
	created.Name = "Renamed"
	if _, err := st.UpdateEvaluation(created); err != nil {
		t.Fatalf("update evaluation: %v", err)
	}
	second, err := st.CreateEvaluation(store.EvaluationUpdate{Type: "netWorthThreshold", Name: "Second"})
	if err != nil {
		t.Fatalf("create second: %v", err)
	}
	if err := st.MoveEvaluation("netWorthThreshold", second.InstanceID, created.InstanceID); err != nil {
		t.Fatalf("move evaluation: %v", err)
	}
	loaded, err := st.LoadModel()
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	got := loaded.Evaluations.Rows[types.EvaluationTypeNetWorthThreshold]
	if len(got) != 2 || got[0].InstanceID != second.InstanceID || got[1].Name != "Renamed" {
		t.Fatalf("evaluation order = %+v", got)
	}
	if err := st.DeleteEvaluation(created.InstanceID); err != nil {
		t.Fatalf("delete evaluation: %v", err)
	}
	if err := st.DeleteEvaluation(created.InstanceID); !store.IsNotFound(err) {
		t.Fatalf("delete missing err = %v, want not-found", err)
	}
}

func TestAccountLinksCRUD(t *testing.T) {
	st := openTestStore(t)
	if _, err := st.CreateAccount(types.Account{ID: "checking", Name: "Checking"}); err != nil {
		t.Fatalf("create account: %v", err)
	}
	if _, err := st.CreateAccount(types.Account{ID: "other", Name: "Other"}); err != nil {
		t.Fatalf("create other: %v", err)
	}
	if _, err := st.SaveAccountLink(store.AccountLink{BridgeAccountID: "b9", ModelAccountID: "ghost"}); !store.IsAccountMissing(err) {
		t.Fatalf("link missing account err = %v, want account-missing", err)
	}
	saved, err := st.SaveAccountLink(store.AccountLink{BridgeAccountID: "b1", ModelAccountID: "checking", BridgeName: "College", Currency: "USD"})
	if err != nil || saved.Origin != store.LinkOriginManual {
		t.Fatalf("save link = %+v, err %v", saved, err)
	}
	if _, err := st.SaveAccountLink(store.AccountLink{BridgeAccountID: "b2", ModelAccountID: "checking"}); !store.IsIDConflict(err) {
		t.Fatalf("double-link err = %v, want id-conflict", err)
	}
	links, err := st.ListAccountLinks()
	if err != nil || len(links) != 1 {
		t.Fatalf("links = %+v, err %v", links, err)
	}
	if err := st.DeleteAccountLink("b1"); err != nil {
		t.Fatalf("delete link: %v", err)
	}
	if err := st.DeleteAccountLink("b1"); !store.IsNotFound(err) {
		t.Fatalf("delete missing link err = %v, want not-found", err)
	}
}

func TestProvisionSyncAccounts(t *testing.T) {
	st := openTestStore(t)
	if _, err := st.CreateAccount(types.Account{ID: "checking", Name: "Checking"}); err != nil {
		t.Fatalf("create account: %v", err)
	}
	if _, err := st.SaveAccountLink(store.AccountLink{BridgeAccountID: "bridge-checking", ModelAccountID: "checking", BridgeName: "Old"}); err != nil {
		t.Fatalf("save link: %v", err)
	}
	resolved, provisioned, stale, err := st.ProvisionSyncAccounts([]store.SyncProvision{
		{BridgeID: "bridge-checking", Name: "College", Currency: "USD"},
		{BridgeID: "bridge-new", Name: "New Card", Currency: "USD"},
	})
	if err != nil {
		t.Fatalf("provision: %v", err)
	}
	if provisioned != 1 {
		t.Fatalf("provisioned = %d, want 1", provisioned)
	}
	newID := resolved["bridge-new"]
	loaded, err := st.LoadModel()
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	found := false
	for _, account := range loaded.Accounts {
		// Provisioning infers kind; an ambiguous name stays cash.
		if account.ID == newID && account.Name == "New Card" && account.Kind == types.AccountKindCash {
			found = true
		}
	}
	if !found {
		t.Fatalf("provisioned account missing or mislabeled: %+v", loaded.Accounts)
	}
	links, err := st.ListAccountLinks()
	if err != nil || len(links) != 2 {
		t.Fatalf("links = %+v, err %v", links, err)
	}
	// Re-running is idempotent: links resolve, nothing new is created.
	_, provisioned, stale, err = st.ProvisionSyncAccounts([]store.SyncProvision{
		{BridgeID: "bridge-new", Name: "Renamed Card", Currency: "USD"},
	})
	if err != nil || provisioned != 0 {
		t.Fatalf("re-provision = %d, err %v", provisioned, err)
	}
	links, err = st.ListAccountLinks()
	if err != nil {
		t.Fatalf("links: %v", err)
	}
	for _, link := range links {
		if link.BridgeAccountID == "bridge-new" && link.BridgeName != "Renamed Card" {
			t.Fatalf("snapshot not refreshed: %+v", link)
		}
	}
	if len(stale) != 0 {
		t.Fatalf("stale links = %v, want none", stale)
	}
}

func TestProvisionStoresInstitutionOnLink(t *testing.T) {
	st := openTestStore(t)
	_, _, _, err := st.ProvisionSyncAccounts([]store.SyncProvision{
		{BridgeID: "bridge-chase", Name: "Checking 8472", Institution: "Chase", Currency: "USD"},
	})
	if err != nil {
		t.Fatalf("provision: %v", err)
	}
	links, err := st.ListAccountLinks()
	if err != nil || len(links) != 1 {
		t.Fatalf("links = %+v, err %v", links, err)
	}
	if links[0].Institution != "Chase" || links[0].BridgeName != "Checking 8472" {
		t.Fatalf("link = %+v, want institution Chase and bridge name", links[0])
	}
	// A later sync that reports no institution keeps the stored bank
	// name instead of wiping it.
	if _, _, _, err := st.ProvisionSyncAccounts([]store.SyncProvision{
		{BridgeID: "bridge-chase", Name: "Checking 8472", Currency: "USD"},
	}); err != nil {
		t.Fatalf("re-provision: %v", err)
	}
	links, err = st.ListAccountLinks()
	if err != nil {
		t.Fatalf("links: %v", err)
	}
	if links[0].Institution != "Chase" {
		t.Fatalf("institution wiped by empty sync: %+v", links[0])
	}
	// A moved bank name does update on a later sync.
	if _, _, _, err := st.ProvisionSyncAccounts([]store.SyncProvision{
		{BridgeID: "bridge-chase", Name: "Checking 8472", Institution: "JPMorgan Chase", Currency: "USD"},
	}); err != nil {
		t.Fatalf("re-provision renamed: %v", err)
	}
	links, err = st.ListAccountLinks()
	if err != nil {
		t.Fatalf("links: %v", err)
	}
	if links[0].Institution != "JPMorgan Chase" {
		t.Fatalf("institution not refreshed: %+v", links[0])
	}
}

func TestProvisionReportsStaleLinks(t *testing.T) {
	st := openSQLiteStore(t)
	if _, err := st.CreateAccount(types.Account{ID: "checking", Name: "Checking"}); err != nil {
		t.Fatalf("create account: %v", err)
	}
	if _, err := st.SaveAccountLink(store.AccountLink{BridgeAccountID: "bridge-checking", ModelAccountID: "checking", BridgeName: "College"}); err != nil {
		t.Fatalf("save link: %v", err)
	}
	execSyncSetup(t, st, []string{
		`DELETE FROM account_displays WHERE account_id = 'checking' AND user_id = ?`,
		`DELETE FROM accounts WHERE id = 'checking' AND user_id = ?`,
		`DELETE FROM entity_ids WHERE id = 'checking' AND user_id = ?`,
	})
	resolved, provisioned, stale, err := st.ProvisionSyncAccounts([]store.SyncProvision{
		{BridgeID: "bridge-checking", Name: "College", Currency: "USD"},
	})
	if err != nil {
		t.Fatalf("provision: %v", err)
	}
	if provisioned != 0 {
		t.Fatalf("provisioned = %d, want 0 (link exists, account gone)", provisioned)
	}
	if len(resolved) != 0 {
		t.Fatalf("resolved = %v, want nothing for a deleted account", resolved)
	}
	if len(stale) != 1 || stale[0] != "bridge-checking" {
		t.Fatalf("stale = %v, want [bridge-checking]", stale)
	}
	// Recreating the account under its ID resumes flow through the kept link.
	if _, err := st.CreateAccount(types.Account{ID: "checking", Name: "Checking"}); err != nil {
		t.Fatalf("recreate account: %v", err)
	}
	resolved, _, stale, err = st.ProvisionSyncAccounts([]store.SyncProvision{
		{BridgeID: "bridge-checking", Name: "College", Currency: "USD"},
	})
	if err != nil || resolved["bridge-checking"] != "checking" || len(stale) != 0 {
		t.Fatalf("relink resolved = %v stale = %v err %v", resolved, stale, err)
	}
}

func TestProvisionInfersKindOnlyForNewAccounts(t *testing.T) {
	st := openTestStore(t)
	if _, err := st.CreateAccount(types.Account{ID: "seed", Name: "Seed"}); err != nil {
		t.Fatalf("seed account: %v", err)
	}
	resolved, provisioned, _, err := st.ProvisionSyncAccounts([]store.SyncProvision{
		{BridgeID: "bridge-card", Name: "Amazon Prime Rewards Visa Signature (4001)", Institution: "Chase Bank", Currency: "USD"},
		{BridgeID: "bridge-loan", Name: "SoFi Student Loan Refinance (3456)", Institution: "SoFi", Currency: "USD"},
		{BridgeID: "bridge-ira", Name: "ROTH IRA (4982)", Institution: "Fidelity Investments", Currency: "USD"},
		{BridgeID: "bridge-checking", Name: "CHASE COLLEGE (9506)", Institution: "Chase Bank", Currency: "USD"},
	})
	if err != nil {
		t.Fatalf("provision: %v", err)
	}
	if provisioned != 4 {
		t.Fatalf("provisioned = %d, want 4", provisioned)
	}
	loaded, err := st.LoadModel()
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	kinds := map[string]types.AccountKind{}
	for _, account := range loaded.Accounts {
		kinds[account.ID] = account.Kind
	}
	if got := kinds[resolved["bridge-card"]]; got != types.AccountKindCreditCard {
		t.Fatalf("card kind = %q, want credit_card", got)
	}
	if got := kinds[resolved["bridge-loan"]]; got != types.AccountKindDebt {
		t.Fatalf("loan kind = %q, want debt", got)
	}
	if got := kinds[resolved["bridge-ira"]]; got != types.AccountKindInvestment {
		t.Fatalf("ira kind = %q, want investment", got)
	}
	if got := kinds[resolved["bridge-checking"]]; got != types.AccountKindCash {
		t.Fatalf("checking kind = %q, want cash", got)
	}

	// An existing account's kind is never changed by re-provisioning, even
	// when the bridge name later suggests another kind; user edits stay
	// authoritative.
	var checking types.Account
	for _, account := range loaded.Accounts {
		if account.ID == resolved["bridge-checking"] {
			checking = account
		}
	}
	checking.Kind = types.AccountKindDebt
	if _, err := st.UpdateAccount(checking); err != nil {
		t.Fatalf("set kind: %v", err)
	}
	if _, _, _, err := st.ProvisionSyncAccounts([]store.SyncProvision{
		{BridgeID: "bridge-checking", Name: "CHASE COLLEGE (9506) Credit Card", Institution: "Chase Bank", Currency: "USD"},
	}); err != nil {
		t.Fatalf("re-provision: %v", err)
	}
	loaded, err = st.LoadModel()
	if err != nil {
		t.Fatalf("reload: %v", err)
	}
	for _, account := range loaded.Accounts {
		if account.ID == resolved["bridge-checking"] && account.Kind != types.AccountKindDebt {
			t.Fatalf("existing kind changed: %q", account.Kind)
		}
	}
}
