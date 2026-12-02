package domain

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

// statementSuggestionsGoldenPath is the single shared fixture consumed by the
// frontend production-path queue test. It lives in the frontend tree so the
// browser test can import it without crossing the bundler root; this test
// pins its bytes to the production StatementPaymentSuggestions output, so a
// change on either side fails loudly. Regenerate with UPDATE_GOLDEN=1 after
// reviewing the production diff.
var statementSuggestionsGoldenPath = filepath.Join("..", "..", "..", "frontend", "src", "components", "activity", "testdata", "statement-suggestions-golden.json")

type statementSuggestionsGolden struct {
	TransactionID string                             `json:"transactionId"`
	Matches       []types.StatementPaymentSuggestion `json:"matches"`
}

func TestStatementPaymentSuggestionsGolden(t *testing.T) {
	checking, card := "checking", "card"
	posted := statementTestTime(t, "2026-10-25")
	earlier := statementTestTime(t, "2026-10-10")
	model := &types.FinancialModel{
		Accounts: []types.Account{
			{ID: checking, Kind: types.AccountKindCash, Enabled: true},
			{ID: card, Kind: types.AccountKindCreditCard, Enabled: true},
		},
		Transactions: []types.Transaction{
			// Direct card payment covering exactly the remaining balance.
			{ID: "pay-1", Name: "Card payment", SourceAccountID: &checking, Destinations: []string{card},
				Amount: statementTestAmount("275.55"), PostedTime: posted, TransactionTime: posted, Enabled: true},
			// Earlier payment behind the confirmed allocation below.
			{ID: "pay-0", Name: "Card payment", SourceAccountID: &checking, Destinations: []string{card},
				Amount: statementTestAmount("724.45"), PostedTime: earlier, TransactionTime: earlier, Enabled: true},
		},
	}
	balance := 1000.0
	due := "2026-11-10"
	statement := types.DerivedStatement{
		ID: types.DerivedStatementID(card, "2026-10-19"), AccountID: card,
		ClosingDate: "2026-10-19", DueDate: &due, Balance: &balance,
		Kind: "closed", Currency: DefaultCardStatementCurrency,
	}
	reads := []types.StatementAllocationRead{{
		Statement: statement,
		Allocations: []types.StatementAllocation{
			{ID: "alloc-0", StatementID: statement.ID, TransactionID: "pay-0", Amount: 724.45, State: "confirmed"},
		},
		Allocated: 724.45, Remaining: 275.55,
	}}
	matches, canonicalID := StatementPaymentSuggestions(model, nil, "pay-1", reads, map[string]string{})
	if canonicalID != "pay-1" {
		t.Fatalf("canonical = %q, want pay-1", canonicalID)
	}
	if len(matches) != 1 {
		t.Fatalf("matches = %+v, want one", matches)
	}
	payload, err := json.MarshalIndent(map[string]any{"transactionId": "pay-1", "matches": matches}, "", "\t")
	if err != nil {
		t.Fatal(err)
	}
	payload = append(payload, '\n')
	if os.Getenv("UPDATE_GOLDEN") == "1" {
		if err := os.MkdirAll(filepath.Dir(statementSuggestionsGoldenPath), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(statementSuggestionsGoldenPath, payload, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(statementSuggestionsGoldenPath)
	if err != nil {
		t.Fatalf("read golden: %v (regenerate with UPDATE_GOLDEN=1)", err)
	}
	if string(payload) != string(want) {
		t.Fatalf("production output differs from %s; review the diff and regenerate with UPDATE_GOLDEN=1", statementSuggestionsGoldenPath)
	}
}
