package domain

import (
	"testing"

	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

func TestValidateAccountBoundsAcceptsNegativeFloor(t *testing.T) {
	floor := -5000.0
	model := &types.FinancialModel{
		SourcePath: "test",
		Accounts: []types.Account{
			{ID: "loan", Name: "Loan", Kind: types.AccountKindDebt, MinBalance: &floor, Enabled: true},
		},
		Checkpoints:  []types.Checkpoint{},
		Transactions: []types.Transaction{},
		Evaluations:  types.EmptyEvaluationTables(),
	}
	for _, issue := range ValidateFinancialModel(model) {
		if issue.Code == "account.balance.bounds" {
			t.Fatalf("negative floor was rejected: %v", issue)
		}
	}
}

func TestValidateAccountBoundsRejectsInvertedBounds(t *testing.T) {
	floor, ceiling := 10.0, 5.0
	model := &types.FinancialModel{
		SourcePath: "test",
		Accounts: []types.Account{
			{ID: "cash", Name: "Cash", Kind: types.AccountKindCash, MinBalance: &floor, MaxBalance: &ceiling, Enabled: true},
		},
		Checkpoints:  []types.Checkpoint{},
		Transactions: []types.Transaction{},
		Evaluations:  types.EmptyEvaluationTables(),
	}
	found := false
	for _, issue := range ValidateFinancialModel(model) {
		if issue.Code == "account.balance.bounds" {
			found = true
		}
	}
	if !found {
		t.Fatal("inverted bounds produced no account.balance.bounds issue")
	}
}
