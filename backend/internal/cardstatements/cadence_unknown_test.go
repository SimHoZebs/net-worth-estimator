package cardstatements

import (
	"testing"

	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

func TestUnknownClosingDayYieldsNoStatements(t *testing.T) {
	model := &types.FinancialModel{
		Accounts:    []types.Account{{ID: "card", Name: "Card", Kind: types.AccountKindCreditCard, Enabled: true, StatementClosingDay: nil}},
		Checkpoints: []types.Checkpoint{{AccountID: "card", Balance: -100, ObservedAt: 1700000000}},
	}
	stmts := DeriveStatements(model, &types.SafeSpendingSettings{}, &fakeEvidence{cut: 1700000000, cashAsOf: "2023-11-14"})
	if len(stmts) != 0 {
		t.Fatalf("unknown closing day produced %d statements, want 0", len(stmts))
	}
}

func TestClosingDayKnown(t *testing.T) {
	d := 15
	day, ok := ClosingDay(types.Account{Kind: types.AccountKindCreditCard, StatementClosingDay: &d})
	if !ok || day != 15 {
		t.Fatalf("ClosingDay=%d,%v want 15,true", day, ok)
	}
	if _, ok := ClosingDay(types.Account{Kind: types.AccountKindCreditCard, StatementClosingDay: nil}); ok {
		t.Fatal("nil closing day must be unknown")
	}
}
