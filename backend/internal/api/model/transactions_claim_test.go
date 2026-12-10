package model

import (
	"context"
	"strconv"
	"testing"

	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

type claimStoreStub struct {
	modelStore
	model   *types.FinancialModel
	created types.Transaction
}

func (s *claimStoreStub) LoadModel() (*types.FinancialModel, error) { return s.model, nil }

func (s *claimStoreStub) LoadModelWithRevision() (*types.FinancialModel, string, error) {
	return s.model, `"r1"`, nil
}

func (s *claimStoreStub) ModelRevision() (string, error) { return `"r1"`, nil }
func (s *claimStoreStub) CreateTransaction(transaction types.Transaction) (types.Transaction, error) {
	s.created = transaction
	return transaction, nil
}
func (s *claimStoreStub) ListPatternToNewSchedules() ([]types.PatternToNewSchedule, error) {
	return nil, nil
}

func claimTestModel() *types.FinancialModel {
	checking := "checking"
	return &types.FinancialModel{
		Accounts: []types.Account{{ID: checking, Name: "Checking", Kind: types.AccountKindCash, Enabled: true, Display: types.PassthroughDisplay(checking, "Checking")}},
		Schedules: []types.Schedule{{
			ID: "rent", Name: "Rent", SourceAccountID: &checking,
			Amount:     types.TransactionAmountResolution{Resolver: "expression", Config: map[string]any{"expression": "100"}, Inputs: map[string]types.AmountInputBinding{}},
			Recurrence: types.Recurrence{Unit: types.RecurrenceMonth, Interval: 1, MonthlyMode: types.RecurrenceMonthlyByDate},
			StartDate:  "2026-01-01", Enabled: true,
		}},
		Evaluations: types.EmptyEvaluationTables(),
	}
}

func amountPtr(v string) *float64 { f, _ := strconv.ParseFloat(v, 64); return &f }

func claimInput(amount string, stamp int64) *transactionInput {
	checking := "checking"
	return &transactionInput{Body: transactionRecordBody{
		Name:            "Rent",
		SourceAccountID: &checking,
		Amount:          amountInput{Value: amountPtr(amount)},
		Date:            types.IsoDate("2026-02-01"),
		Enabled:         true,
	}}
}

// TestRecordTransactionExcludesVoidAndDisabledClaimsFromAutoClaim proves
// finding-010 F2 on the manual record path: claims on void or disabled rows
// do not reserve their occurrence for auto-claim.
func TestRecordTransactionExcludesVoidAndDisabledClaimsFromAutoClaim(t *testing.T) {
	checking := "checking"
	base := claimTestModel()
	// Stored claims on the same occurrence, on void and disabled rows.
	base.Transactions = []types.Transaction{
		{
			ID: "void-claimed", Name: "Rent", SourceAccountID: &checking,
			Amount:     types.TransactionAmountResolution{Resolver: "expression", Config: map[string]any{"expression": "100"}, Inputs: map[string]types.AmountInputBinding{}},
			PostedTime: 1738368000, TransactionTime: 1738368000, Enabled: false, Void: true, Source: "banksync",
			Claim: &types.TransactionClaim{ScheduleID: "rent", OccurrenceDate: "2026-02-01"},
		},
		{
			ID: "disabled-claimed", Name: "Rent", SourceAccountID: &checking,
			Amount:     types.TransactionAmountResolution{Resolver: "expression", Config: map[string]any{"expression": "100"}, Inputs: map[string]types.AmountInputBinding{}},
			PostedTime: 1738368000, TransactionTime: 1738368000, Enabled: false, Source: "user",
			Claim: &types.TransactionClaim{ScheduleID: "rent", OccurrenceDate: "2026-02-01"},
		},
	}
	stub := &claimStoreStub{model: base}
	h := &handler{store: stub}

	out, err := h.recordTransaction(context.Background(), claimInput("100", 1738368000))
	if err != nil {
		t.Fatalf("recordTransaction: %v", err)
	}
	if !out.Body.Saved {
		t.Fatalf("not saved: %+v issues %+v", out.Body, out.Body.Issues)
	}
	if stub.created.Claim == nil {
		t.Fatalf("auto-claim did not reclaim the released occurrence: %+v", stub.created)
	}
	if stub.created.Claim.ScheduleID != "rent" || stub.created.Claim.OccurrenceDate != "2026-02-01" {
		t.Fatalf("claim = %+v, want rent 2026-02-01", stub.created.Claim)
	}
}

// TestRecordTransactionCountsEnabledClaimAsDuplicate proves an enabled
// claimed row still reserves its occurrence.
func TestRecordTransactionCountsEnabledClaimAsDuplicate(t *testing.T) {
	checking := "checking"
	base := claimTestModel()
	base.Transactions = []types.Transaction{{
		ID: "claimed", Name: "Rent", SourceAccountID: &checking,
		Amount:     types.TransactionAmountResolution{Resolver: "expression", Config: map[string]any{"expression": "100"}, Inputs: map[string]types.AmountInputBinding{}},
		PostedTime: 1738368000, TransactionTime: 1738368000, Enabled: true, Source: "user",
		Claim: &types.TransactionClaim{ScheduleID: "rent", OccurrenceDate: "2026-02-01"},
	}}
	stub := &claimStoreStub{model: base}
	h := &handler{store: stub}

	out, err := h.recordTransaction(context.Background(), claimInput("100", 1738368000))
	if err != nil {
		t.Fatalf("recordTransaction: %v", err)
	}
	if stub.created.Claim != nil {
		t.Fatalf("auto-claim reclaimed an already-claimed occurrence: %+v", stub.created.Claim)
	}
	_ = out
}
