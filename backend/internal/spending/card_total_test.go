package spending

import (
	"testing"

	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

// CardTotalForAccount must agree with the owner ByCard amount for the
// same input, including the unknown-amount null, and carry the per-card
// window (open statement start, through CashAsOf).
func TestCardTotalMatchesByCard(t *testing.T) {
	rows := []Row{
		baseRow(t, "spend", "2026-11-10").amt(42.50).cat(types.CategoryFoodAndDrinkGroceries, types.CategorySourceUser),
		baseRow(t, "refund", "2026-11-11").fromNil().to(cardID).amt(2.50).cat(types.CategoryFoodAndDrinkGroceries, types.CategorySourceUser),
	}
	input := Input{Rows: rows, Summary: fixtureSummary(t)}
	result := buildReview(t, input)
	if len(result.Activity.ByCard) != 1 || result.Activity.ByCard[0].Amount == nil || *result.Activity.ByCard[0].Amount != 40 {
		t.Fatalf("byCard = %+v, want 40", result.Activity.ByCard)
	}
	total := CardTotalForAccount(input, cardID)
	if total.Amount == nil || *total.Amount != 40 || total.Unavailable {
		t.Fatalf("card total = %+v, want known 40", total)
	}
	// The fixture's open statement for the card starts 2026-11-01.
	if total.PeriodStart != "2026-11-01" {
		t.Fatalf("period start = %q, want open statement start 2026-11-01", total.PeriodStart)
	}
	if total.Through != input.Summary.CashAsOf {
		t.Fatalf("through = %q, want CashAsOf %q", total.Through, input.Summary.CashAsOf)
	}
}

func TestCardTotalUnknownAmountIsUnavailable(t *testing.T) {
	rows := []Row{baseRow(t, "spend", "2026-11-10").unknownAmt()}
	total := CardTotalForAccount(Input{Rows: rows, Summary: fixtureSummary(t)}, cardID)
	if total.Amount != nil || !total.Unavailable {
		t.Fatalf("card total = %+v, want null amount with unavailable true", total)
	}
}

// A card outside the effective set still resolves through the same
// per-card window selection when asked for directly.
func TestCardTotalForUneffectiveCard(t *testing.T) {
	rows := []Row{
		baseRow(t, "other-spend", "2026-11-10").from(otherCardID).amt(7),
	}
	input := Input{Rows: rows, Summary: fixtureSummary(t)}
	total := CardTotalForAccount(input, otherCardID)
	if total.Amount == nil || *total.Amount != 7 || total.Unavailable {
		t.Fatalf("card total = %+v, want known 7", total)
	}
	if total.PeriodStart != input.Summary.PeriodStart {
		t.Fatalf("period start = %q, want fallback %q", total.PeriodStart, input.Summary.PeriodStart)
	}
}

// A merged shared-payoff statement keeps its open February display, so the
// spending review's open-start lookup still finds the card's window start.
func TestOpenStatementStartsFindsMergedOpenStatement(t *testing.T) {
	paychecks := []types.SafeSpendingPaycheck{
		{
			Date: "2026-03-30",
			Statements: []types.SafeSpendingPaycheckStatement{
				{CardAccountID: cardID, Start: "2026-01-29", Close: "2026-02-28", Kind: "open"},
			},
		},
	}
	starts := openStatementStarts(paychecks)
	if starts[cardID] != "2026-01-29" {
		t.Fatalf("open starts = %v, want %s at 2026-01-29", starts, cardID)
	}
}
