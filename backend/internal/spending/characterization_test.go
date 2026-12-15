package spending

import (
	"testing"
	"time"

	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

// Characterization tests ported from the frontend safeSpendingActivity
// suite (safeSpendingActivity.test.ts). Each case pins one selection
// behavior of the former frontend filter; the backend selection must
// reproduce it through the Activity it serves for the received period.
// Amounts are supplied resolved here, so these cases pin selection only.

const (
	checkingID  = "checking"
	savingsID   = "savings"
	cardID      = "card"
	otherCardID = "other-card"
)

func dayInstant(t *testing.T, day string) int64 {
	t.Helper()
	at, err := time.Parse("2006-01-02", day)
	if err != nil {
		t.Fatal(err)
	}
	return at.Unix()
}

func stamp(t *testing.T, ts string) int64 {
	t.Helper()
	at, err := time.Parse(time.RFC3339, ts)
	if err != nil {
		t.Fatal(err)
	}
	return at.Unix()
}

func strPtr(value string) *string { return &value }

func baseRow(t *testing.T, id, day string) Row {
	at := dayInstant(t, day)
	return Row{
		Transaction: types.Transaction{
			ID:              id,
			Name:            id,
			SourceAccountID: strPtr(cardID),
			Enabled:         true,
			TransactionTime: at,
			PostedTime:      at,
		},
		Amount:      10,
		AmountKnown: true,
	}
}

func (r Row) from(id string) Row    { r.Transaction.SourceAccountID = strPtr(id); return r }
func (r Row) fromNil() Row          { r.Transaction.SourceAccountID = nil; return r }
func (r Row) to(id string) Row      { r.Transaction.Destinations = []string{id}; return r }
func (r Row) amt(v float64) Row     { r.Amount = v; return r }
func (r Row) unknownAmt() Row       { r.AmountKnown = false; return r }
func (r Row) cat(c, src string) Row { r.Category = c; r.CategorySource = src; return r }
func (r Row) named(name string) Row { r.Transaction.Name = name; return r }
func (r Row) pending() Row          { r.Transaction.Pending = true; r.Transaction.Enabled = false; return r }
func (r Row) projected() Row        { r.Transaction.Source = "projected"; return r }
func (r Row) disabled() Row         { r.Transaction.Enabled = false; return r }
func (r Row) voided() Row           { r.Transaction.Void = true; r.Transaction.Enabled = false; return r }
func (r Row) claimed(schedule, occurrence string) Row {
	r.Transaction.Claim = &types.TransactionClaim{ScheduleID: schedule, OccurrenceDate: occurrence}
	return r
}
func (r Row) at(t *testing.T, ts string) Row {
	at := stamp(t, ts)
	r.Transaction.TransactionTime = at
	r.Transaction.PostedTime = at
	return r
}

func fixtureAccounts() []types.Account {
	return []types.Account{
		{ID: checkingID, Name: "Checking", Kind: types.AccountKindCash, Enabled: true},
		{ID: savingsID, Name: "Savings", Kind: types.AccountKindCash, Enabled: true},
		{ID: cardID, Name: "Test card", Kind: types.AccountKindCreditCard, Enabled: true},
		{ID: otherCardID, Name: "Other card", Kind: types.AccountKindCreditCard, Enabled: true},
	}
}

func fixtureSummary(t *testing.T) types.SafeSpendingSummary {
	t.Helper()
	return types.SafeSpendingSummary{
		PeriodStart:             "2026-10-30",
		CashAsOf:                "2026-11-30",
		EffectiveCashAccountIDs: []string{checkingID},
		EffectiveCardAccountIDs: []string{cardID},
		Paychecks: []types.SafeSpendingPaycheck{{
			Date: "2026-11-30",
			Statements: []types.SafeSpendingPaycheckStatement{
				{CardAccountID: cardID, Start: "2026-11-01", Close: "2026-11-19", Kind: "open"},
			},
		}},
	}
}

func buildReview(t *testing.T, input Input) types.SpendingReview {
	t.Helper()
	if input.Accounts == nil {
		input.Accounts = fixtureAccounts()
	}
	if input.Summary.CashAsOf == "" {
		input.Summary = fixtureSummary(t)
	}
	review, err := Build(input)
	if err != nil {
		t.Fatal(err)
	}
	return review
}

func activity(t *testing.T, rows []Row, mutate func(*Input)) types.SpendingActivity {
	t.Helper()
	input := Input{Rows: rows, Summary: fixtureSummary(t)}
	if mutate != nil {
		mutate(&input)
	}
	return buildReview(t, input).Activity
}

func idsOf(rows []types.SpendingActivityRow) []string {
	ids := make([]string, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.TransactionID)
	}
	return ids
}

func findID(rows []types.SpendingActivityRow, id string) *types.SpendingActivityRow {
	for i := range rows {
		if rows[i].TransactionID == id {
			return &rows[i]
		}
	}
	return nil
}

func equalIDs(t *testing.T, got []string, want ...string) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("ids = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("ids = %v, want %v", got, want)
		}
	}
}

func containsID(ids []string, id string) bool {
	for _, candidate := range ids {
		if candidate == id {
			return true
		}
	}
	return false
}

func transferLink(legA, legB string) types.TransferLink {
	return types.TransferLink{LegA: legA, LegB: legB, Actor: "owner", CreatedAt: 1, FindingID: "finding-" + legA + "-" + legB}
}

func TestCharacterizationWindowsCardOnOpenStatementAndCashOnPeriodStart(t *testing.T) {
	result := activity(t, []Row{
		baseRow(t, "before-open", "2026-10-31"),
		baseRow(t, "open-start", "2026-11-01"),
		baseRow(t, "open-end", "2026-11-30"),
		baseRow(t, "after-cut", "2026-12-01"),
		baseRow(t, "cash", "2026-10-30").from(checkingID),
		baseRow(t, "unselected-cash", "2026-11-15").from(savingsID),
		baseRow(t, "unselected-card", "2026-11-15").from(otherCardID),
	}, nil)
	equalIDs(t, idsOf(result.Spending), "open-end", "open-start", "cash")
	if result.Count != 3 {
		t.Fatalf("count = %d, want 3", result.Count)
	}
	if result.Total == nil || *result.Total != 30 {
		t.Fatalf("total = %v, want 30", result.Total)
	}

	earlierCut := activity(t, []Row{
		baseRow(t, "at-cut", "2026-11-15"),
		baseRow(t, "after-cut", "2026-11-16"),
	}, func(input *Input) { input.Summary.CashAsOf = "2026-11-15" })
	equalIDs(t, idsOf(earlierCut.Spending), "at-cut")
}

func TestCharacterizationSameDayInstantsAndUntimed(t *testing.T) {
	// The frontend "untimed" row carried a startDate with no
	// transactionTime. In backend terms that is the posted-time fallback
	// day: zero transaction time falls back to the posted stamp. A row
	// with both stamps zero has no day at all and never counts.
	untimed := baseRow(t, "untimed", "2026-11-15")
	untimed.Transaction.TransactionTime = 0
	noStamps := baseRow(t, "no-stamps", "2026-11-15")
	noStamps.Transaction.TransactionTime = 0
	noStamps.Transaction.PostedTime = 0
	result := activity(t, []Row{
		baseRow(t, "posted-late", "2026-11-15").at(t, "2026-11-15T23:59:00Z"),
		baseRow(t, "pending-late", "2026-11-15").at(t, "2026-11-15T23:58:00Z").pending(),
		baseRow(t, "next-day-posted", "2026-11-15").at(t, "2026-11-16T00:00:00Z"),
		baseRow(t, "next-day-pending", "2026-11-15").at(t, "2026-11-16T00:01:00Z").pending(),
		untimed,
		noStamps,
	}, func(input *Input) { input.Summary.CashAsOf = "2026-11-15" })
	equalIDs(t, idsOf(result.Spending), "posted-late", "pending-late", "untimed")
}

func TestCharacterizationTransactionTimeDayForOpenStatementStart(t *testing.T) {
	result := activity(t, []Row{
		baseRow(t, "instant-before-open", "2026-11-01").at(t, "2026-10-31T23:59:00Z"),
		baseRow(t, "instant-at-open", "2026-11-01").at(t, "2026-11-01T00:00:00Z"),
	}, nil)
	equalIDs(t, idsOf(result.Spending), "instant-at-open")
}

func TestCharacterizationCashPaymentsStartAtPeriodStart(t *testing.T) {
	result := activity(t, []Row{
		baseRow(t, "before-open-purchase", "2026-10-31"),
		baseRow(t, "open-start-purchase", "2026-11-01"),
		baseRow(t, "open-end-purchase", "2026-11-19"),
		baseRow(t, "period-start-payment", "2026-10-30").from(checkingID).to(cardID),
	}, nil)
	equalIDs(t, idsOf(result.Spending), "open-end-purchase", "open-start-purchase")
	equalIDs(t, idsOf(result.CashPayments), "period-start-payment")
	if result.Count != 3 {
		t.Fatalf("count = %d, want 3", result.Count)
	}
}

func TestCharacterizationFallbackToPeriodStartWithoutOpenStatement(t *testing.T) {
	result := activity(t, []Row{
		baseRow(t, "fallback-in", "2026-10-30").from(otherCardID),
		baseRow(t, "fallback-out", "2026-10-29").from(otherCardID),
	}, func(input *Input) {
		input.Summary.EffectiveCardAccountIDs = []string{cardID, otherCardID}
	})
	if !containsID(idsOf(result.Spending), "fallback-in") {
		t.Fatalf("spending %v should contain fallback-in", idsOf(result.Spending))
	}
	if containsID(idsOf(result.Spending), "fallback-out") {
		t.Fatalf("spending %v should not contain fallback-out", idsOf(result.Spending))
	}
}

func TestCharacterizationPendingIncludedVoidDisabledProjectedExcludedScheduleOmitted(t *testing.T) {
	result := activity(t, []Row{
		baseRow(t, "pending-disabled", "2026-11-10").pending(),
		baseRow(t, "void", "2026-11-10").voided(),
		baseRow(t, "disabled", "2026-11-10").disabled(),
		baseRow(t, "excluded", "2026-11-10").disabled(),
		baseRow(t, "projected", "2026-11-10").projected(),
		baseRow(t, "pending-after-cut", "2026-12-01").pending(),
	}, func(input *Input) {
		// A schedule owns no recorded row; occurrences never reach selection.
		input.Schedules = []types.Schedule{{ID: "schedule", Name: "schedule", Enabled: true}}
	})
	equalIDs(t, idsOf(result.Spending), "pending-disabled")
	row := findID(result.Spending, "pending-disabled")
	if row == nil || !row.Pending {
		t.Fatalf("pending row = %+v, want pending", row)
	}
	if result.Count != 1 {
		t.Fatalf("count = %d, want 1", result.Count)
	}
	if result.Total == nil || *result.Total != 10 {
		t.Fatalf("total = %v, want 10", result.Total)
	}
	if len(result.ByCard) != 1 || result.ByCard[0].ID != cardID || result.ByCard[0].Name != "Test card" ||
		result.ByCard[0].Amount == nil || *result.ByCard[0].Amount != 10 {
		t.Fatalf("byCard = %+v", result.ByCard)
	}
}

func TestCharacterizationIncomeOmittedRefundsAsCredits(t *testing.T) {
	result := activity(t, []Row{
		baseRow(t, "salary", "2026-11-10").fromNil().to(checkingID).cat(types.CategoryIncome, types.CategorySourceUser),
		baseRow(t, "uncategorized-incoming", "2026-11-10").fromNil().to(checkingID),
		baseRow(t, "refund", "2026-11-10").fromNil().to(cardID).amt(20).cat(types.CategoryFoodAndDrink, types.CategorySourceInferred),
		baseRow(t, "purchase", "2026-11-10").amt(50),
	}, nil)
	equalIDs(t, idsOf(result.Spending), "purchase", "refund")
	refund := findID(result.Spending, "refund")
	if refund == nil || refund.Direction != "in" || refund.SpendingAmount != -20 {
		t.Fatalf("refund = %+v, want in/-20", refund)
	}
	if result.Total == nil || *result.Total != 30 {
		t.Fatalf("total = %v, want 30", result.Total)
	}
}

func TestCharacterizationRefundCategoriesByGroup(t *testing.T) {
	incoming := func(id, category string) Row {
		return baseRow(t, id, "2026-11-10").fromNil().to(checkingID).cat(category, types.CategorySourceInferred)
	}
	result := activity(t, []Row{
		incoming("food-group", types.CategoryFoodAndDrink),
		incoming("groceries-leaf", types.CategoryFoodAndDrinkGroceries),
		incoming("dining-leaf", types.CategoryFoodAndDrinkDiningOut),
		incoming("transportation-group", types.CategoryTransportation),
		incoming("transit-leaf", types.CategoryTransportationPublicTransit),
		incoming("income-group", types.CategoryIncome),
		incoming("transfer-group", types.CategoryTransferIn),
		incoming("transfer-leaf", types.CategoryTransferInAccountTransfer),
		incoming("from-people-leaf", types.CategoryTransferInFromPeople),
	}, nil)
	ids := idsOf(result.Spending)
	for _, want := range []string{"food-group", "groceries-leaf", "dining-leaf", "transportation-group", "transit-leaf"} {
		if !containsID(ids, want) {
			t.Fatalf("spending %v should contain %s", ids, want)
		}
	}
	for _, unwanted := range []string{"income-group", "transfer-group", "transfer-leaf", "from-people-leaf"} {
		if containsID(ids, unwanted) {
			t.Fatalf("spending %v should not contain %s", ids, unwanted)
		}
	}
}

func TestCharacterizationTransfersOnlyExplicitRoutesOrConfirmedLinks(t *testing.T) {
	result := activity(t, []Row{
		baseRow(t, "explicit-payment", "2026-11-10").from(checkingID).to(cardID).amt(80),
		baseRow(t, "linked-payment", "2026-11-10").from(checkingID).amt(100),
		baseRow(t, "linked-card-leg", "2026-11-10").fromNil().to(cardID).amt(100),
		baseRow(t, "Payment to card", "2026-11-10").from(checkingID).amt(25),
	}, func(input *Input) {
		input.TransferLinks = []types.TransferLink{transferLink("linked-payment", "linked-card-leg")}
	})
	equalIDs(t, idsOf(result.Spending), "Payment to card")
	equalIDs(t, idsOf(result.CashPayments), "explicit-payment", "linked-payment")
	for _, row := range result.CashPayments {
		if row.Flow != "transfer" {
			t.Fatalf("cash payment flow = %q, want transfer", row.Flow)
		}
	}
	if result.CashPaymentsTotal == nil || *result.CashPaymentsTotal != 180 {
		t.Fatalf("cashPaymentsTotal = %v, want 180", result.CashPaymentsTotal)
	}
}

func TestCharacterizationDeduplicatesOverlappingSelectionsAndTransferLegs(t *testing.T) {
	result := activity(t, []Row{
		baseRow(t, "shared-purchase", "2026-11-10").from(checkingID).amt(40),
		baseRow(t, "payment", "2026-11-10").from(checkingID).amt(90),
		baseRow(t, "card-leg", "2026-11-10").fromNil().to(cardID).amt(90),
	}, func(input *Input) {
		input.Summary.EffectiveCardAccountIDs = []string{checkingID, checkingID}
		input.Summary.EffectiveCashAccountIDs = []string{checkingID, checkingID}
		input.TransferLinks = []types.TransferLink{transferLink("payment", "card-leg")}
	})
	equalIDs(t, idsOf(result.Spending), "shared-purchase")
	equalIDs(t, idsOf(result.CashPayments), "payment")
	if result.Total == nil || *result.Total != 40 {
		t.Fatalf("total = %v, want 40", result.Total)
	}
	if result.CashPaymentsTotal == nil || *result.CashPaymentsTotal != 90 {
		t.Fatalf("cashPaymentsTotal = %v, want 90", result.CashPaymentsTotal)
	}
	if result.Count != 2 {
		t.Fatalf("count = %d, want 2", result.Count)
	}
}

func TestCharacterizationUnknownAmountsStayUnknown(t *testing.T) {
	result := activity(t, []Row{
		baseRow(t, "known-card", "2026-11-10").amt(10),
		baseRow(t, "unknown-cash", "2026-11-10").from(checkingID).amt(0).unknownAmt(),
		baseRow(t, "unknown-payment", "2026-11-10").from(checkingID).to(cardID).amt(0).unknownAmt(),
	}, nil)
	if result.Total != nil {
		t.Fatalf("total = %v, want null", *result.Total)
	}
	if len(result.ByCard) != 1 || result.ByCard[0].Amount == nil || *result.ByCard[0].Amount != 10 {
		t.Fatalf("byCard = %+v, want card 10", result.ByCard)
	}
	if result.CashPaymentsTotal != nil {
		t.Fatalf("cashPaymentsTotal = %v, want null", *result.CashPaymentsTotal)
	}

	unknownCard := activity(t, []Row{
		baseRow(t, "calculated-card", "2026-11-10").amt(0).unknownAmt(),
	}, nil)
	if unknownCard.Total != nil {
		t.Fatalf("unknown card total = %v, want null", *unknownCard.Total)
	}
	if len(unknownCard.ByCard) != 1 || unknownCard.ByCard[0].Amount != nil {
		t.Fatalf("unknown byCard = %+v, want null amount", unknownCard.ByCard)
	}
}

func TestCharacterizationSameDayChronologyAndStableTies(t *testing.T) {
	// The frontend also sorts oldest-first on request; the server always
	// serves newest-first and clients may reverse by sortDate locally.
	result := activity(t, []Row{
		baseRow(t, "noon", "2026-11-10").at(t, "2026-11-10T12:00:00Z"),
		baseRow(t, "morning", "2026-11-10").at(t, "2026-11-10T09:00:00Z"),
		baseRow(t, "evening", "2026-11-10").at(t, "2026-11-10T15:00:00Z"),
		baseRow(t, "untimed", "2026-11-10"),
		baseRow(t, "tie-b", "2026-11-10").at(t, "2026-11-10T12:00:00Z"),
		baseRow(t, "tie-a", "2026-11-10").at(t, "2026-11-10T12:00:00Z"),
	}, nil)
	equalIDs(t, idsOf(result.Spending), "evening", "noon", "tie-a", "tie-b", "morning", "untimed")
}
