package domain

import (
	"testing"
	"time"

	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

func claimedHoldModel() (*types.FinancialModel, string) {
	account := "checking"
	source := account
	claim := &types.TransactionClaim{ScheduleID: "rent", OccurrenceDate: "2026-03-01"}
	model := &types.FinancialModel{
		Accounts: []types.Account{cashAccount(account)},
		Transactions: []types.Transaction{{
			ID:              "claimed-pending",
			Name:            "Rent",
			SourceAccountID: &source,
			Amount:          expenseAmount("100"),
			TransactionTime: time.Date(2026, time.March, 1, 11, 0, 0, 0, time.UTC).Unix(), // 2026-03-01 UTC
			Enabled:         true,
			Source:          "banksync",
			Pending:         true,
			PostedTime:      0,
			Claim:           claim,
		}},
		Schedules: []types.Schedule{{
			ID: "rent", Name: "Rent", SourceAccountID: &source, Amount: expenseAmount("100"),
			Recurrence: monthlyTestRecurrence(), StartDate: "2026-03-01", Enabled: true,
		}},
		Evaluations: types.EmptyEvaluationTables(),
	}
	return model, account
}

func claimIssueCodes(model *types.FinancialModel) map[string]bool {
	codes := map[string]bool{}
	for _, issue := range ValidateFinancialModel(model) {
		codes[issue.Code] = true
	}
	return codes
}

// TestClaimedPendingHoldParticipatesInProjection proves a claimed pending
// hold with no posted time both validates and executes exactly once in the
// projection, suppressing the scheduled occurrence it claims.
func TestClaimedPendingHoldParticipatesInProjection(t *testing.T) {
	model, account := claimedHoldModel()

	if codes := claimIssueCodes(model); codes["transaction.claim.duplicate"] {
		t.Fatalf("claimed pending hold flagged duplicate: %+v", ValidateFinancialModel(model))
	}
	if model.Transactions[0].PostedTime != 0 {
		t.Fatalf("claimed pending hold carries a posted time: %+v", model.Transactions[0])
	}

	run, err := Simulate(types.SimulationRequest{
		Model: types.SimulationInputs{
			Accounts:     model.Accounts,
			Transactions: model.Transactions,
			Schedules:    model.Schedules,
		},
		InitialState: types.SimulationState{
			Balances:                         map[string]float64{account: 1000},
			LatestRealizedTransactionAmounts: map[string]float64{},
			RealizedTransactionAmountsByYear: map[string]map[string]float64{},
		},
		StartDate: "2026-02-25",
		EndDate:   "2026-03-05",
	})
	if err != nil {
		t.Fatalf("simulate: %v", err)
	}
	rentOnClaimedDay := 0
	for _, event := range run.TransactionAttempts {
		if event.Date != "2026-03-01" {
			continue
		}
		rentOnClaimedDay++
	}
	if rentOnClaimedDay != 1 {
		t.Fatalf("rent events on claimed day = %d, want exactly one (no scheduled duplicate), events %+v", rentOnClaimedDay, run.TransactionAttempts)
	}
	// The claimed pending hold executes like a recorded actual once.
	if got := run.FinalState.Balances[account]; got != 900 {
		t.Fatalf("final balance = %v, want 900 (one 100 rent)", got)
	}
}

// TestVoidClaimedHoldReleasesOccurrence proves a claim on a void row neither
// counts as duplicate in validation nor suppresses the scheduled occurrence.
func TestVoidClaimedHoldReleasesOccurrence(t *testing.T) {
	model, _ := claimedHoldModel()
	model.Transactions[0].Void = true
	model.Transactions[0].Enabled = false
	model.Transactions[0].Pending = false

	if codes := claimIssueCodes(model); codes["transaction.claim.duplicate"] {
		t.Fatalf("void claimed hold flagged duplicate: %+v", ValidateFinancialModel(model))
	}

	resolved, err := ResolveOccurrences(model.Schedules, model.Transactions, "2026-02-25", "2026-03-05", true)
	if err != nil {
		t.Fatalf("resolve occurrences: %v", err)
	}
	// The scheduled occurrence on 2026-03-01 returns after the hold voids.
	if len(resolved.ByDate["2026-03-01"]) == 0 {
		t.Fatalf("scheduled occurrence not released after void: %+v", resolved.ByDate)
	}
}

// TestDisabledClaimedHoldReleasesOccurrence proves a claim on a disabled row
// neither counts as duplicate in validation nor suppresses the occurrence.
func TestDisabledClaimedHoldReleasesOccurrence(t *testing.T) {
	model, _ := claimedHoldModel()
	model.Transactions[0].Enabled = false

	if codes := claimIssueCodes(model); codes["transaction.claim.duplicate"] {
		t.Fatalf("disabled claimed hold flagged duplicate: %+v", ValidateFinancialModel(model))
	}
	resolved, err := ResolveOccurrences(model.Schedules, model.Transactions, "2026-02-25", "2026-03-05", true)
	if err != nil {
		t.Fatalf("resolve occurrences: %v", err)
	}
	if len(resolved.ByDate["2026-03-01"]) == 0 {
		t.Fatalf("scheduled occurrence not released after disabling: %+v", resolved.ByDate)
	}
}

// TestVoidClaimedHoldDoesNotBlockAutoClaim proves a claim on a void row does
// not reserve its occurrence for auto-claim.
func TestVoidClaimedHoldDoesNotBlockAutoClaim(t *testing.T) {
	model, account := claimedHoldModel()
	schedules := model.Schedules

	voided := model.Transactions[0]
	voided.Void = true
	voided.Enabled = false
	voided.Pending = false

	// A fresh matching unclaimed row on the same occurrence.
	fresh := types.Transaction{
		ID:              "fresh",
		Name:            "Rent",
		SourceAccountID: &account,
		Amount:          expenseAmount("100"),
		TransactionTime: time.Date(2026, time.March, 1, 11, 0, 0, 0, time.UTC).Unix(),
		Enabled:         true,
		Source:          "banksync",
	}
	updates := FindAutoClaims([]types.Transaction{voided, fresh}, schedules, nil)
	if len(updates) != 1 || updates[0].TransactionID != "fresh" {
		t.Fatalf("auto-claim after void = %+v, want fresh row claimed", updates)
	}
	if updates[0].Claim.OccurrenceDate != "2026-03-01" {
		t.Fatalf("claimed occurrence = %+v, want 2026-03-01", updates[0].Claim)
	}
}
