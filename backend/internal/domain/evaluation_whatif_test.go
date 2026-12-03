package domain

import (
	"encoding/json"
	"testing"

	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

func establishedTransaction(t *testing.T, id, date, amount string, inflow bool) types.Transaction {
	source := "cash"
	transaction := types.Transaction{ID: id, Name: id, SourceAccountID: &source, Enabled: true,
		PostedTime: mustMidnightUnix(t, date), TransactionTime: mustMidnightUnix(t, date),
		Amount: types.TransactionAmountResolution{Resolver: "expression", Config: map[string]any{"expression": amount}}}
	if inflow {
		transaction.SourceAccountID = nil
		transaction.Destinations = []string{"cash"}
	}
	return transaction
}

func TestWhatIfDetectsBranchFundingGap(t *testing.T) {
	floor := 0.0
	model := &types.FinancialModel{
		Accounts: []types.Account{{ID: "cash", Name: "Cash", Kind: types.AccountKindCash, MinBalance: &floor, Enabled: true, Display: types.PassthroughDisplay("cash", "Cash")}},
		Transactions: []types.Transaction{
			establishedTransaction(t, "bill", "2026-02-05", "900", false),
		},
		Checkpoints: []types.Checkpoint{{AccountID: "cash", Balance: 1000, ObservedAt: mustDayCloseUnix(t, "2026-02-01")}},
	}
	settings := &types.ProjectionRuntimeSettings{FallbackProjectionStartDate: "2026-02-01", HorizonYears: 1}
	path, _, err := ProjectRawFinancialModel(model, settings, types.ModelOverrides{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	bigSpend := establishedTransaction(t, "big-spend", "2026-02-03", "800", false)
	parsed, err := parseWhatIfConfig(map[string]any{"addedTransactions": configList(t, bigSpend)})
	if err != nil {
		t.Fatal(err)
	}
	ctx := &EvaluationContext{Path: path}
	result, err := evaluateWhatIf(ctx, parsed)
	if err != nil {
		t.Fatal(err)
	}
	whatif := result.(*WhatIfPathResult)
	if whatif.AllFunded {
		t.Fatalf("what-if reported all funded despite branch shortfall: %+v", whatif)
	}
	if whatif.FirstUnfulfilledDate == nil || *whatif.FirstUnfulfilledDate != "2026-02-05" {
		t.Fatalf("first unfulfilled = %v, want 2026-02-05", whatif.FirstUnfulfilledDate)
	}
}

func configList(t *testing.T, transactions ...types.Transaction) []any {
	t.Helper()
	raw, err := json.Marshal(transactions)
	if err != nil {
		t.Fatal(err)
	}
	var out []any
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	return out
}
