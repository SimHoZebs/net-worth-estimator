package sqlite

import (
	"testing"

	"github.com/simhozebs/net-worth-estimator/backend/internal/domain"
	"github.com/simhozebs/net-worth-estimator/backend/internal/store"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

func claimCodes(model *types.FinancialModel) map[string]bool {
	codes := map[string]bool{}
	for _, issue := range domain.ValidateFinancialModel(model) {
		codes[issue.Code] = true
	}
	return codes
}

// TestClaimedPendingVanishReleasesOccurrenceForReclaim proves the full
// finding-010 chain: a claimed pending hold stays pending; when the bank
// authorization vanishes it voids; its claim no longer counts as duplicate;
// the scheduled occurrence returns; and the occurrence can be reclaimed both
// manually and by auto-claim.
func TestClaimedPendingVanishReleasesOccurrenceForReclaim(t *testing.T) {
	database := openSQLiteStore(t)
	seedAccount(t, database, "prime_card")
	checking := "prime_card"
	account := checking

	if _, err := database.CreateSchedule(autoClaimSchedule("rent", account)); err != nil {
		t.Fatalf("create schedule: %v", err)
	}

	// Claimed pending hold on the scheduled 2026-02-01 occurrence.
	pending := types.Transaction{
		Name:            "Rent",
		Source:          store.SourceBankSync,
		SourceAccountID: &checking,
		Amount:          autoClaimAmount("1000"),
		PostedTime:      0,
		TransactionTime: autoClaimNoon("2026-02-01"),
		Enabled:         false,
		Pending:         true,
	}
	applyDirectives(t, database, []store.BankDirective{{Upsert: &store.BankUpsert{
		Transaction: pending,
		Keys:        bankKeys(store.ProviderSimpleFIN, "bridge-prime", "hold1"),
	}}})

	loaded, err := database.LoadModel()
	if err != nil || len(loaded.Transactions) != 1 {
		t.Fatalf("rows = %+v, err %v", loaded, err)
	}
	holdID := loaded.Transactions[0].ID

	if _, err := database.SetTransactionClaims([]types.TransactionClaimUpdate{{
		TransactionID: holdID,
		Claim:         types.TransactionClaim{ScheduleID: "rent", OccurrenceDate: "2026-02-01"},
	}}); err != nil {
		t.Fatalf("claim pending hold: %v", err)
	}

	claimedModel, err := database.LoadModel()
	if err != nil {
		t.Fatal(err)
	}
	claimedRow := claimedModel.Transactions[0]
	if !claimedRow.Pending || !claimedRow.Enabled || claimedRow.PostedTime != 0 {
		t.Fatalf("claimed hold = %+v, want pending enabled with no posted time", claimedRow)
	}
	if claimedRow.Claim == nil || claimedRow.Claim.OccurrenceDate != "2026-02-01" {
		t.Fatalf("claim lost: %+v", claimedRow)
	}
	// Baseline: no duplicate while claimed; occurrence suppressed.
	if codes := claimCodes(claimedModel); codes["transaction.claim.duplicate"] {
		t.Fatalf("claimed pending hold flagged duplicate: %+v", claimedModel.Transactions)
	}

	// The bank authorization vanishes.
	if _, err := database.ApplySync(nil, []store.BankDirective{{Void: holdID}}); err != nil {
		t.Fatalf("void vanished hold: %v", err)
	}
	voidedModel, err := database.LoadModel()
	if err != nil {
		t.Fatal(err)
	}
	var voided types.Transaction
	for _, transaction := range voidedModel.Transactions {
		if transaction.ID == holdID {
			voided = transaction
		}
	}
	if !voided.Void || voided.Enabled || voided.Pending {
		t.Fatalf("vanished claimed hold = %+v, want void disabled", voided)
	}
	if voided.Claim == nil {
		t.Fatalf("void dropped the claim: %+v", voided)
	}
	// Did not post -> occurrence expected -> no duplicate on the stale claim.
	if codes := claimCodes(voidedModel); codes["transaction.claim.duplicate"] {
		t.Fatalf("void claimed hold flagged duplicate: %+v", voidedModel.Transactions)
	}
	resolved, err := domain.ResolveOccurrences(voidedModel.Schedules, voidedModel.Transactions, "2026-01-25", "2026-02-05", true)
	if err != nil {
		t.Fatalf("resolve occurrences: %v", err)
	}
	if len(resolved.ByDate["2026-02-01"]) == 0 {
		t.Fatalf("occurrence not expected after void: %+v", resolved.ByDate)
	}

	// Manual reclaim is allowed on a fresh row for the same occurrence.
	manual, err := database.CreateTransaction(types.Transaction{
		Name:            "Rent",
		SourceAccountID: &checking,
		Amount:          autoClaimAmount("1000"),
		PostedTime:      autoClaimNoon("2026-02-01"),
		TransactionTime: autoClaimNoon("2026-02-01"),
		Enabled:         true,
	})
	if err != nil {
		t.Fatalf("create manual reclaim: %v", err)
	}
	if _, err := database.SetTransactionClaims([]types.TransactionClaimUpdate{{
		TransactionID: manual.ID,
		Claim:         types.TransactionClaim{ScheduleID: "rent", OccurrenceDate: "2026-02-01"},
	}}); err != nil {
		t.Fatalf("manual reclaim: %v", err)
	}
	afterManual, err := database.LoadModel()
	if err != nil {
		t.Fatal(err)
	}
	if codes := claimCodes(afterManual); codes["transaction.claim.duplicate"] {
		t.Fatalf("manual reclaim flagged duplicate: %+v", afterManual.Transactions)
	}
}

// TestClaimedPendingVanishAllowsAutoClaimReclaim proves auto-claim can
// reclaim the released occurrence after the claimed hold voids.
func TestClaimedPendingVanishAllowsAutoClaimReclaim(t *testing.T) {
	database := openSQLiteStore(t)
	seedAccount(t, database, "prime_card")
	checking := "prime_card"
	account := checking

	if _, err := database.CreateSchedule(autoClaimSchedule("rent", account)); err != nil {
		t.Fatalf("create schedule: %v", err)
	}

	pending := types.Transaction{
		Name:            "Rent",
		Source:          store.SourceBankSync,
		SourceAccountID: &checking,
		Amount:          autoClaimAmount("1000"),
		PostedTime:      0,
		TransactionTime: autoClaimNoon("2026-02-01"),
		Enabled:         false,
		Pending:         true,
	}
	applyDirectives(t, database, []store.BankDirective{{Upsert: &store.BankUpsert{
		Transaction: pending,
		Keys:        bankKeys(store.ProviderSimpleFIN, "bridge-prime", "hold1"),
	}}})
	loaded, err := database.LoadModel()
	if err != nil || len(loaded.Transactions) != 1 {
		t.Fatalf("rows = %+v, err %v", loaded, err)
	}
	holdID := loaded.Transactions[0].ID
	if _, err := database.SetTransactionClaims([]types.TransactionClaimUpdate{{
		TransactionID: holdID,
		Claim:         types.TransactionClaim{ScheduleID: "rent", OccurrenceDate: "2026-02-01"},
	}}); err != nil {
		t.Fatalf("claim pending hold: %v", err)
	}

	// The claimed hold vanishes; then a fresh matching bank row arrives.
	if _, err := database.ApplySync(nil, []store.BankDirective{{Void: holdID}}); err != nil {
		t.Fatalf("void vanished hold: %v", err)
	}
	fresh := types.Transaction{
		Name:            "Rent",
		Source:          store.SourceBankSync,
		SourceAccountID: &checking,
		Amount:          autoClaimAmount("1000"),
		PostedTime:      0,
		TransactionTime: autoClaimNoon("2026-02-01"),
		Enabled:         false,
		Pending:         true,
	}
	if _, err := database.ApplySync(nil, []store.BankDirective{{Upsert: &store.BankUpsert{
		Transaction: fresh,
		Keys:        bankKeys(store.ProviderSimpleFIN, "bridge-prime", "hold2"),
	}}}); err != nil {
		t.Fatalf("fresh row sync: %v", err)
	}

	afterSweep, err := database.LoadModel()
	if err != nil {
		t.Fatal(err)
	}
	reclaimed := 0
	for _, transaction := range afterSweep.Transactions {
		if transaction.Claim != nil && transaction.Claim.ScheduleID == "rent" && transaction.Claim.OccurrenceDate == "2026-02-01" && !transaction.Void && transaction.Enabled {
			reclaimed++
		}
	}
	if reclaimed != 1 {
		t.Fatalf("claimed occurrences after auto-claim = %d, want exactly one reclaim (not on the void row); transactions %+v", reclaimed, afterSweep.Transactions)
	}
	if codes := claimCodes(afterSweep); codes["transaction.claim.duplicate"] {
		t.Fatalf("after auto-claim flagged duplicate: %+v", afterSweep.Transactions)
	}
}
