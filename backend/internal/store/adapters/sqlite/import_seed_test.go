package sqlite

import (
	"context"
	"testing"

	"github.com/simhozebs/net-worth-estimator/backend/internal/store"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

// TestImportModelSeedPreservesSyncedRowsAndOwnerProvenance pins finding
// 037: the seed path now writes rows through the same creation helpers
// as reviewed import, so a reseeded account keeps its detected
// closing-day provenance and a document cannot forge system kind
// provenance. Synced transactions, checkpoints, and their receipts
// survive a reseed whose document omits them, and a preserved account
// keeps its stored system provenance.
func TestImportModelSeedPreservesSyncedRowsAndOwnerProvenance(t *testing.T) {
	s := openSQLiteStore(t)
	closingDay := 15
	detected := types.ClosingDaySourceDetected
	forged := types.KindSourceSystem
	doc := &types.FinancialModel{
		Accounts: []types.Account{{
			ID: "card", Name: "Card", Kind: types.AccountKindCreditCard, Enabled: true,
			StatementClosingDay: &closingDay, StatementClosingDaySource: &detected, KindSource: &forged,
		}},
		Evaluations: types.EmptyEvaluationTables(),
	}
	if _, err := s.ImportModel(doc); err != nil {
		t.Fatalf("seed: %v", err)
	}
	seeded, err := s.LoadModel()
	if err != nil || len(seeded.Accounts) != 1 {
		t.Fatalf("seeded model = %+v, err %v", seeded, err)
	}
	if seeded.Accounts[0].KindSource == nil || *seeded.Accounts[0].KindSource != types.KindSourceOwner {
		t.Fatalf("seeded kind source = %v, want owner (document system must not forge provenance)", seeded.Accounts[0].KindSource)
	}
	if seeded.Accounts[0].StatementClosingDay == nil || *seeded.Accounts[0].StatementClosingDay != 15 ||
		seeded.Accounts[0].StatementClosingDaySource == nil || *seeded.Accounts[0].StatementClosingDaySource != detected {
		t.Fatalf("seeded closing day = %v/%v, want 15/detected", seeded.Accounts[0].StatementClosingDay, seeded.Accounts[0].StatementClosingDaySource)
	}

	// One synced transaction with a receipt, one synced checkpoint on
	// the seeded account, and a system-classified preserved account
	// with its own synced checkpoint.
	applyDirectives(t, s, []store.BankDirective{
		bankUpsertDirective(bankSeedTransaction("Coffee", "card", "25.00", false), store.ProviderSimpleFIN, "bridge-card", "coffee-1"),
	})
	bankRows, err := s.LoadBankTransactions()
	if err != nil || len(bankRows) != 1 {
		t.Fatalf("bank rows = %+v, err %v", bankRows, err)
	}
	syncedTxID := bankRows[0].Transaction.ID
	if _, err := s.CreateReceipt(context.Background(), syncedTxID, "receipt.png", types.ReceiptImage{Bytes: []byte("pixels"), MediaType: "image/png"}); err != nil {
		t.Fatalf("receipt on synced transaction: %v", err)
	}
	if _, err := s.CreateAccount(types.Account{ID: "vault", Name: "Vault", Kind: types.AccountKindCash, Enabled: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`UPDATE accounts SET kind_source = 'system' WHERE id = ? AND user_id = ?`, "vault"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ApplySync([]store.SyncCheckpoint{
		{AccountID: "card", Balance: 777, Source: store.SourceBankSync, Provider: store.ProviderSimpleFIN, ObservedAt: 1785628800},
		{AccountID: "vault", Balance: 555, Source: store.SourceBankSync, Provider: store.ProviderSimpleFIN, ObservedAt: 1785628800},
	}, nil); err != nil {
		t.Fatal(err)
	}

	before, err := s.GetProjectionState()
	if err != nil {
		t.Fatal(err)
	}

	// Reseed from a document that omits every synced row and again
	// claims system kind provenance for the card account.
	reseed, err := s.LoadModel()
	if err != nil {
		t.Fatal(err)
	}
	reseed.Accounts = nil
	for _, account := range seeded.Accounts {
		account.KindSource = &forged
		reseed.Accounts = append(reseed.Accounts, account)
	}
	reseed.Transactions = nil
	reseed.Checkpoints = nil
	if _, err := s.ImportModel(reseed); err != nil {
		t.Fatalf("reseed: %v", err)
	}

	after, err := s.LoadModel()
	if err != nil {
		t.Fatal(err)
	}
	accounts := map[string]types.Account{}
	for _, account := range after.Accounts {
		accounts[account.ID] = account
	}
	card, ok := accounts["card"]
	if !ok {
		t.Fatalf("card account lost on reseed: %+v", after.Accounts)
	}
	if card.StatementClosingDay == nil || *card.StatementClosingDay != 15 ||
		card.StatementClosingDaySource == nil || *card.StatementClosingDaySource != detected {
		t.Fatalf("reseeded closing day = %v/%v, want 15/detected", card.StatementClosingDay, card.StatementClosingDaySource)
	}
	if card.KindSource == nil || *card.KindSource != types.KindSourceOwner {
		t.Fatalf("reseeded kind source = %v, want owner", card.KindSource)
	}
	vault, ok := accounts["vault"]
	if !ok {
		t.Fatalf("preserved vault account lost on reseed: %+v", after.Accounts)
	}
	if vault.KindSource == nil || *vault.KindSource != types.KindSourceSystem {
		t.Fatalf("preserved vault kind source = %v, want stored system", vault.KindSource)
	}

	bankRows, err = s.LoadBankTransactions()
	if err != nil || len(bankRows) != 1 || bankRows[0].Transaction.ID != syncedTxID {
		t.Fatalf("synced transaction lost on reseed: %+v, err %v", bankRows, err)
	}
	syncedCheckpoints := 0
	for _, checkpoint := range after.Checkpoints {
		if checkpoint.Source == store.SourceBankSync {
			syncedCheckpoints++
		}
	}
	if syncedCheckpoints != 2 {
		t.Fatalf("synced checkpoints after reseed = %d (%+v), want both surviving", syncedCheckpoints, after.Checkpoints)
	}
	receipts, err := s.ListReceipts(syncedTxID)
	if err != nil || len(receipts) != 1 {
		t.Fatalf("receipt on synced transaction after reseed = %+v, err %v", receipts, err)
	}

	state, err := s.GetProjectionState()
	if err != nil {
		t.Fatal(err)
	}
	if !state.Dirty || state.Revision != before.Revision+1 {
		t.Fatalf("reseed projection state = %+v, want one dirty bump from revision %d", state, before.Revision)
	}
}
