package safespending

import (
	"testing"

	"github.com/simhozebs/net-worth-estimator/backend/internal/cardstatements"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

func deriveStatements(model *types.FinancialModel, settings *types.SafeSpendingSettings, cut int64) []types.DerivedStatement {
	return cardstatements.DeriveStatements(model, settings, StatementEvidence(model, settings, cut))
}

func TestDeriveStatementsFromCheckpointsAndTerms(t *testing.T) {
	card := types.Account{ID: "card", Name: "Card", Kind: types.AccountKindCreditCard, Enabled: true, StatementClosingDay: intDay(31)}
	model := &types.FinancialModel{
		Accounts: []types.Account{card},
		Checkpoints: []types.Checkpoint{
			{AccountID: card.ID, Balance: -100.30, ObservedAt: mustDayClose(t, "2026-09-30")},
			{AccountID: card.ID, Balance: -250, ObservedAt: mustDayClose(t, "2026-10-31")},
		},
		PaymentTerms: []types.PaymentTerms{{AccountID: card.ID, MinimumFixed: 25, DueDay: 20}},
	}
	cut := mustDayClose(t, "2026-11-20")
	statements := deriveStatements(model, nil, cut)

	byClose := map[string]types.DerivedStatement{}
	for _, statement := range statements {
		byClose[statement.ClosingDate] = statement
		if statement.ID != types.DerivedStatementID(card.ID, statement.ClosingDate) {
			t.Fatalf("id = %q, want derived identity", statement.ID)
		}
		if statement.Currency != "USD" {
			t.Fatalf("currency = %q, want USD", statement.Currency)
		}
	}

	sep := byClose["2026-09-30"]
	if sep.Balance == nil || *sep.Balance != 100.30 || sep.Kind != "closed" {
		t.Fatalf("september statement = %+v, want 100.30 closed", sep)
	}
	if sep.DueDate == nil || *sep.DueDate != "2026-10-20" {
		t.Fatalf("september due date = %v, want 2026-10-20", sep.DueDate)
	}

	oct := byClose["2026-10-31"]
	if oct.Balance == nil || *oct.Balance != 250 || oct.Kind != "closed" {
		t.Fatalf("october statement = %+v, want 250 closed", oct)
	}
	if oct.DueDate == nil || *oct.DueDate != "2026-11-20" {
		t.Fatalf("october due date = %v, want 2026-11-20", oct.DueDate)
	}

	open := byClose["2026-11-30"]
	if open.Kind != "estimated" || open.Balance == nil {
		t.Fatalf("open statement = %+v, want estimated with an amount", open)
	}

	// A payment posting after the September close must not reduce the billed
	// amount recorded at that close: the observation is authoritative.
	payment := types.Transaction{
		ID: "pay", SourceAccountID: ptr("checking"), Destinations: []string{card.ID},
		Amount: fixed(60.20), PostedTime: mustDayClose(t, "2026-10-05"),
		TransactionTime: mustDayClose(t, "2026-10-05"), Enabled: true,
	}
	model.Accounts = append(model.Accounts, types.Account{ID: "checking", Kind: types.AccountKindCash, Enabled: true})
	model.Transactions = []types.Transaction{payment}
	again := deriveStatements(model, nil, cut)
	for _, statement := range again {
		if statement.ClosingDate == "2026-09-30" && (statement.Balance == nil || *statement.Balance != 100.30) {
			t.Fatalf("billed amount changed after a later payment: %+v", statement)
		}
	}
}

func TestDeriveStatementsMarksUnknownAndNullDueDate(t *testing.T) {
	card := types.Account{ID: "card", Name: "Card", Kind: types.AccountKindCreditCard, Enabled: true, StatementClosingDay: intDay(19)}
	model := &types.FinancialModel{Accounts: []types.Account{card}}
	// A split routing in the open period leaves the estimate unknown under
	// nearest-observation pricing; an open period with no activity prices 0.
	at := stamp("2026-11-20T12:00:00Z")
	model.Transactions = []types.Transaction{{
		ID: "split", SourceAccountID: ptr("card"), Destinations: []string{"card", "other"},
		Amount: fixed(10), TransactionTime: at, PostedTime: at, Enabled: true, Source: "banksync",
	}}
	statements := deriveStatements(model, nil, mustDayClose(t, "2026-11-20"))
	if len(statements) == 0 {
		t.Fatal("expected at least one enumerated close")
	}
	for _, statement := range statements {
		if statement.Kind != "unknown" || statement.Balance != nil {
			t.Fatalf("unobserved statement = %+v, want unknown with null balance", statement)
		}
		if statement.DueDate != nil {
			t.Fatalf("unobserved statement has invented due date %v", statement.DueDate)
		}
	}
}

func TestDeriveStatementsSkipsNonCardAccounts(t *testing.T) {
	model := &types.FinancialModel{Accounts: []types.Account{
		{ID: "cash", Kind: types.AccountKindCash, Enabled: true},
		{ID: "card", Kind: types.AccountKindCreditCard, Enabled: true, StatementClosingDay: intDay(19)},
	}}
	statements := deriveStatements(model, nil, mustDayClose(t, "2026-11-20"))
	for _, statement := range statements {
		if statement.AccountID != "card" {
			t.Fatalf("derived statement for non-card account: %+v", statement)
		}
	}
}
