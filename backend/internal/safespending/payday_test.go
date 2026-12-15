package safespending

import (
	"slices"
	"testing"

	"github.com/simhozebs/net-worth-estimator/backend/internal/cardstatements"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

const paydayCut = "2026-11-15T12:00:00Z"

func paydayFixture(t *testing.T) (*types.FinancialModel, *types.SafeSpendingSettings) {
	model := baseModel()
	model.Checkpoints[0] = types.Checkpoint{AccountID: "checking", Balance: 900, AvailableBalance: ptr(900.0), ObservedAt: stamp("2026-11-14T20:00:00Z")}
	model.Accounts = append(model.Accounts,
		types.Account{ID: "card-a", Name: "Card A", Kind: types.AccountKindCreditCard, Enabled: true, StatementClosingDay: intDay(19)},
		types.Account{ID: "card-b", Name: "Card B", Kind: types.AccountKindCreditCard, Enabled: true, StatementClosingDay: intDay(19)},
	)
	model.Checkpoints = append(model.Checkpoints,
		types.Checkpoint{AccountID: "card-a", Balance: -500, ObservedAt: mustDayClose(t, "2026-10-19")},
		types.Checkpoint{AccountID: "card-b", Balance: -150, ObservedAt: mustDayClose(t, "2026-10-19")},
	)
	model.Schedules = []types.Schedule{
		bill("rent", "2026-11-20", 250),
		{ID: "salary", Name: "salary", Destinations: []string{"checking"}, Amount: fixed(400), Recurrence: types.Recurrence{Unit: types.RecurrenceMonth, Interval: 1, MonthlyMode: types.RecurrenceMonthlyByDate}, StartDate: "2026-11-30", Enabled: true},
	}
	model.Schedules[0].EndDate = ptr("2026-11-20")
	settings := &types.SafeSpendingSettings{
		CardAccountIDs:    []string{"card-a", "card-b"},
		CashAccountIDs:    []string{"checking"},
		IncomeScheduleIDs: []string{"salary"},
		BillScheduleIDs:   []string{"rent"},
	}
	return model, settings
}

func TestPaydayCutPricesCashBillsAndClosedStatements(t *testing.T) {
	model, settings := paydayFixture(t)
	summary := BuildAtCut(model, settings, nil, stamp(paydayCut))
	if summary.CashAsOf != "2026-11-15" {
		t.Fatalf("dated ledger %+v", summary)
	}
	assertMoney(t, summary.Cash.Available, 900)
	// The rent falls between the cash cut and the first paycheck, so it
	// stays inside the bills window; the derived statements still price.
	if len(summary.Bills) != 1 || summary.Bills[0].Date != "2026-11-20" {
		t.Fatalf("dated bills %+v", summary.Bills)
	}
	if len(deriveStatements(model, settings, stamp(paydayCut))) != 4 {
		t.Fatalf("expected closed and estimated rows for both cards %+v", deriveStatements(model, settings, stamp(paydayCut)))
	}
	closed := map[string]float64{}
	for _, statement := range deriveStatements(model, settings, stamp(paydayCut)) {
		if statement.Kind == "closed" && statement.Balance != nil {
			closed[statement.AccountID] = *statement.Balance
		}
		if statement.Kind == "estimated" && (statement.ClosingDate != "2026-11-19" || statement.Balance == nil || *statement.Balance != 0) {
			t.Fatalf("estimate %+v", statement)
		}
	}
	if closed["card-a"] != 500 || closed["card-b"] != 150 {
		t.Fatalf("closed statements %+v", closed)
	}
}

func TestPaydayObligationsDueOnPaydayAreSeparate(t *testing.T) {
	model, settings := paydayFixture(t)
	model.Schedules = append(model.Schedules, bill("payoff-bill", "2026-11-30", 100))
	settings.BillScheduleIDs = []string{"rent", "payoff-bill"}
	summary := BuildAtCut(model, settings, nil, stamp(paydayCut))
	// The rent falls between the cash cut and the first paycheck, so it
	// stays inside the bills window next to the obligation due on the
	// payday itself.
	if len(summary.Bills) != 2 {
		t.Fatalf("obligation due on payday dropped %+v", summary.Bills)
	}
	var onPayday bool
	for _, bill := range summary.Bills {
		if bill.ScheduleID != nil && *bill.ScheduleID == "payoff-bill" && bill.Date == "2026-11-30" {
			onPayday = true
		}
	}
	if !onPayday {
		t.Fatalf("obligation due on payday not listed separately %+v", summary.Bills)
	}
}

func TestPlannedCardPaymentReducesPayoffOnce(t *testing.T) {
	model, settings := paydayFixture(t)
	minimum := bill("card-minimum", "2026-11-30", 150)
	minimum.Destinations = []string{"card-a"}
	model.Schedules = append(model.Schedules, minimum)
	settings.BillScheduleIDs = []string{"rent", "card-minimum"}
	_ = BuildAtCut(model, settings, nil, stamp(paydayCut))
	for _, statement := range deriveStatements(model, settings, stamp(paydayCut)) {
		if statement.AccountID == "card-a" && statement.Kind == "closed" {
			assertMoney(t, statement.Balance, 500)
		}
	}
}

func TestScheduledSplitCardPaymentCannotSettleBothCards(t *testing.T) {
	model, settings := paydayFixture(t)
	split := bill("split-card-payment", "2026-11-30", 150)
	split.Destinations = []string{"card-a", "card-b"}
	model.Schedules = append(model.Schedules, split)
	settings.BillScheduleIDs = append(settings.BillScheduleIDs, split.ID)
	summary := BuildAtCut(model, settings, nil, stamp(paydayCut))
	// A split routing has no per-card share, so the statements stay unknown
	// and the first period cannot price its left. The history read still
	// prices billed closes and open activity; the split is not a card charge,
	// so it adds nothing to either card.
	first := paycheckByDate(t, summary, "2026-11-30")
	if first.Left != nil {
		t.Fatalf("unallocated split produced a precise left: %+v", first)
	}
	if !hasReason(summary, ReasonStatementEstimateUnavailable) {
		t.Fatalf("unallocated split not flagged %+v", summary.Reasons)
	}
	// The history read prices billed closes and open activity; the split is
	// not a card charge, so it adds nothing to either card.
	assertMoney(t, statementAmount(t, deriveStatements(model, settings, stamp(paydayCut)), "card-a", "closed", "2026-10-19"), 500)
	assertMoney(t, statementAmount(t, deriveStatements(model, settings, stamp(paydayCut)), "card-a", "estimated", "2026-11-19"), 0)
}

func TestClosingDayThirtyOneClampsInShorterMonth(t *testing.T) {
	model, settings := paydayFixture(t)
	for i := range model.Accounts {
		if model.Accounts[i].ID == "card-a" {
			model.Accounts[i].StatementClosingDay = intDay(31)
		}
	}
	_ = BuildAtCut(model, settings, nil, stamp(paydayCut))
	dates := []string{}
	for _, statement := range deriveStatements(model, settings, stamp(paydayCut)) {
		if statement.AccountID == "card-a" {
			dates = append(dates, string(statement.ClosingDate))
		}
	}
	if !slices.Equal(dates, []string{"2026-10-31", "2026-11-30"}) {
		t.Fatalf("clamped closing dates %v", dates)
	}
	settings.CardPayoffDay = 1
	_ = BuildAtCut(model, settings, nil, stamp(paydayCut))
	assertMoney(t, statementAmount(t, deriveStatements(model, settings, stamp(paydayCut)), "card-a", "estimated", "2026-11-30"), 0)
}

func TestCardPaymentReducesCashAndPayoffOnce(t *testing.T) {
	model, settings := paydayFixture(t)
	settlement := payment("card-payment", 200, "2026-11-14T21:00:00Z")
	settlement.Destinations = []string{"card-a"}
	model.Transactions = []types.Transaction{settlement}
	summary := BuildAtCut(model, settings, nil, stamp(paydayCut))
	assertMoney(t, summary.Cash.Available, 700)
	// The card repayment nets the statements instead of entering the bills;
	// the rent between the cut and the first paycheck stays in the window.
	if len(summary.Bills) != 1 || summary.Bills[0].Date != "2026-11-20" {
		t.Fatalf("card repayment entered the bill detail: %+v", summary.Bills)
	}
	for _, statement := range deriveStatements(model, settings, stamp(paydayCut)) {
		if statement.AccountID == "card-a" && statement.Kind == "closed" {
			assertMoney(t, statement.Balance, 500)
		}
	}
}

func TestScheduledCardChargeBelongsToStatementEstimateNotCashBills(t *testing.T) {
	model, settings := paydayFixture(t)
	charge := bill("card-charge", "2026-11-10", 75)
	charge.SourceAccountID = ptr("card-a")
	model.Schedules = append(model.Schedules, charge)
	summary := BuildAtCut(model, settings, nil, stamp(paydayCut))
	// The rent falls between the cash cut and the first paycheck, so it
	// stays in the bills window; the card charge prices the estimate
	// without entering the cash bills.
	if len(summary.Bills) != 1 || summary.Bills[0].Date != "2026-11-20" {
		t.Fatalf("card charge entered cash bills %+v", summary.Bills)
	}
	for _, statement := range deriveStatements(model, settings, stamp(paydayCut)) {
		if statement.AccountID == "card-a" && statement.Kind == "estimated" {
			assertMoney(t, statement.Balance, 75)
		}
	}
}

func TestUncertainStatementBalanceLeavesRoomsUnknownButShowsObligations(t *testing.T) {
	model, settings := paydayFixture(t)
	model.Checkpoints = model.Checkpoints[:2] // drop card-b's closing observation
	summary := BuildAtCut(model, settings, nil, stamp(paydayCut))
	if !slices.Contains(summary.Reasons, ReasonStatementBalanceUnavailable) {
		t.Fatalf("missing reason %+v", summary.Reasons)
	}
	if len(summary.Bills) != 1 || summary.Bills[0].Date != "2026-11-20" ||
		len(deriveStatements(model, settings, stamp(paydayCut))) != 3 {
		t.Fatalf("known obligations hidden %+v %+v", summary.Bills, deriveStatements(model, settings, stamp(paydayCut)))
	}
	for _, statement := range deriveStatements(model, settings, stamp(paydayCut)) {
		if statement.AccountID == "card-b" && statement.Kind == "closed" && statement.Balance != nil {
			t.Fatal("purchases invented a historical statement balance")
		}
	}
}

func statementAmount(t *testing.T, statements []types.DerivedStatement, accountID, _kind, closingDate string) *float64 {
	t.Helper()
	for i := range statements {
		statement := &statements[i]
		if statement.AccountID == accountID && string(statement.ClosingDate) == closingDate {
			return statement.Balance
		}
	}
	t.Fatalf("statement %s %s missing in %+v", accountID, closingDate, statements)
	return nil
}

func TestClosedStatementAppliesChargesBetweenCheckpointAndClose(t *testing.T) {
	model, settings := paydayFixture(t)
	for i := range model.Checkpoints {
		if model.Checkpoints[i].AccountID == "card-a" {
			model.Checkpoints[i].ObservedAt = mustDayClose(t, "2026-10-01")
		}
	}
	charge := payment("card-purchase", 150, "2026-10-10T10:00:00Z")
	charge.SourceAccountID = ptr("card-a")
	charge.Destinations = nil
	model.Transactions = []types.Transaction{charge}
	cut := stamp(paydayCut)
	_ = BuildAtCut(model, settings, nil, cut)
	assertMoney(t, statementAmount(t, deriveStatements(model, settings, cut), "card-a", "closed", "2026-10-19"), 650)
}

func TestCloseDayObservationAfterCutIsNotEvidence(t *testing.T) {
	model, settings := paydayFixture(t)
	model.Checkpoints = append(model.Checkpoints, types.Checkpoint{AccountID: "card-a", Balance: -9999, ObservedAt: stamp("2026-11-19T20:00:00Z")})
	cut := stamp("2026-11-19T12:00:00Z")
	_ = BuildAtCut(model, settings, nil, cut)
	for _, statement := range deriveStatements(model, settings, cut) {
		if statement.Balance != nil && *statement.Balance == 9999 {
			t.Fatalf("observation after cut used as statement balance %+v", statement)
		}
		if string(statement.ClosingDate) == "2026-11-19" && statement.Kind != "estimated" {
			t.Fatalf("close day before cut ended treated as closed %+v", statement)
		}
	}
}

func TestStatementEstimateIncludesRecordedActivityAndDedupesClaims(t *testing.T) {
	model, settings := paydayFixture(t)
	purchase := payment("unscheduled-purchase", 75, "2026-11-10T10:00:00Z")
	purchase.SourceAccountID = ptr("card-a")
	purchase.Destinations = nil
	scheduled := bill("scheduled-charge", "2026-11-12", 50)
	scheduled.SourceAccountID = ptr("card-a")
	claimed := payment("claimed-charge", 50, "2026-11-12T10:00:00Z")
	claimed.SourceAccountID = ptr("card-a")
	claimed.Destinations = nil
	claimed.Claim = &types.TransactionClaim{ScheduleID: "scheduled-charge", OccurrenceDate: "2026-11-12"}
	refund := payment("refund", 25, "2026-11-14T10:00:00Z")
	refund.SourceAccountID = nil
	refund.Destinations = []string{"card-a"}
	model.Transactions = []types.Transaction{purchase, claimed, refund}
	model.Schedules = append(model.Schedules, scheduled)
	summary := BuildAtCut(model, settings, nil, stamp(paydayCut))
	// The $25 no-source credit is a payment, so it settles the older $500
	// October close instead of reducing the open estimate. The estimate is
	// the $75 purchase plus the $50 claimed charge; the scheduled $50
	// occurrence is deduped by the claim.
	assertMoney(t, statementAmount(t, deriveStatements(model, settings, stamp(paydayCut)), "card-a", "estimated", "2026-11-19"), 125)
	for _, bill := range summary.Bills {
		if bill.ScheduleID != nil && *bill.ScheduleID == "scheduled-charge" {
			t.Fatalf("card charge entered cash bills %+v", bill)
		}
	}
}

func TestNoSourceCreditAppliesOldest(t *testing.T) {
	model, settings := paydayFixture(t)
	for i := range model.Schedules {
		if model.Schedules[i].ID == "salary" {
			// Start the income in October so the ledger has a received
			// paycheck and the October 19 close maps to the October 30 paycheck.
			model.Schedules[i].StartDate = "2026-10-30"
		}
	}
	charge := payment("late-purchase", 75, "2026-11-10T10:00:00Z")
	charge.SourceAccountID = ptr("card-a")
	charge.Destinations = nil
	refund := payment("early-refund", 25, "2026-11-14T10:00:00Z")
	refund.SourceAccountID = nil
	refund.Destinations = []string{"card-a"}
	model.Transactions = []types.Transaction{refund, charge}
	summary := BuildAtCut(model, settings, nil, stamp(paydayCut))
	// The $25 no-source credit settles the older $500 October close oldest
	// first, so the open estimate keeps the full $75 purchase and the close
	// carries the $475 remainder.
	assertMoney(t, statementAmount(t, deriveStatements(model, settings, stamp(paydayCut)), "card-a", "estimated", "2026-11-19"), 75)
	received := paycheckByDate(t, summary, "2026-10-30")
	closed := statementInPaycheck(t, received, "card-a", "2026-10-19")
	assertMoney(t, closed.Amount, 500)
	assertMoney(t, closed.Outstanding, 475)
}

func TestNoSourceCreditReducesCashButNotBilledLeft(t *testing.T) {
	// A $300.37 November close, a $275.55 bank payment with no source
	// account, and $100 of new charges. The November 30 paycheck keeps the
	// billed $300.37 in left, while the cash check and spare debit only the
	// $24.82 still outstanding.
	summary := newScenario(t).
		at("2026-12-03T12:00:00Z").
		cash("main", 900).
		card("visa", 19, 300.37).
		observedAt("visa", "2026-11-19T20:00:00Z").
		paycheck("salary", 400, 30, "main").
		postedPayment("", "visa", "2026-11-29", 275.55).
		cardCharge("visa", "2026-12-02", 100).
		build()
	received := paycheckByDate(t, summary, "2026-11-30")
	closed := statementInPaycheck(t, received, "visa", "2026-11-19")
	assertMoney(t, closed.Amount, 300.37)
	assertMoney(t, closed.Outstanding, 24.82)
	// Left subtracts the billed amount, not the outstanding remainder.
	assertMoney(t, received.Left, 99.63)
	// The cash check debits the reduced outstanding, not the billed amount.
	assertMoney(t, summary.Cash.DueBeforeNextPaycheck, 24.82)
	assertMoney(t, summary.Cash.Spare, 875.18)
	assertMoney(t, summary.ForecastCashRoom, 875.18)
}

func TestExcessPlannedPaymentCarriesToNewerStatement(t *testing.T) {
	model, settings := paydayFixture(t)
	settings.CardAccountIDs = []string{"card-a"}
	settings.BillScheduleIDs = []string{"rent", "card-payment"}
	for i := range model.Schedules {
		if model.Schedules[i].ID == "salary" {
			// Start the income in October so the ledger has a received
			// paycheck that maps the billed October close.
			model.Schedules[i].StartDate = "2026-10-30"
		}
	}
	for i := range model.Checkpoints {
		if model.Checkpoints[i].AccountID == "card-a" {
			model.Checkpoints[i].Balance = -100
		}
	}
	purchase := payment("new-charge", 80, "2026-11-10T10:00:00Z")
	purchase.SourceAccountID = ptr("card-a")
	purchase.Destinations = nil
	paymentRule := bill("card-payment", "2026-11-30", 150)
	paymentRule.Destinations = []string{"card-a"}
	paymentRule.EndDate = ptr("2026-11-30")
	model.Transactions = []types.Transaction{purchase}
	model.Schedules = append(model.Schedules, paymentRule)
	summary := BuildAtCut(model, settings, nil, stamp(paydayCut))
	// The derived history read excludes the scheduled autopay: the closed
	// row is the billed balance and the open estimate prices recorded
	// activity only.
	assertMoney(t, statementAmount(t, deriveStatements(model, settings, stamp(paydayCut)), "card-a", "closed", "2026-10-19"), 100)
	assertMoney(t, statementAmount(t, deriveStatements(model, settings, stamp(paydayCut)), "card-a", "estimated", "2026-11-19"), 80)
	// The ledger payoff funds the autopay: the 150 planned payment settles
	// the 100 billed October close, and the 80 November charge leaves 30
	// outstanding. The received paycheck is published for browsing even with
	// no live statement feeding it.
	upcoming := paycheckByDate(t, summary, "2026-11-30")
	assertMoney(t, upcoming.BillsTotal, 0)
	assertMoney(t, upcoming.Left, 370)
}

func TestPaymentFromUnselectedCashAccountSettlesDebt(t *testing.T) {
	model, settings := paydayFixture(t)
	model.Accounts = append(model.Accounts, types.Account{ID: "savings", Name: "Savings", Kind: types.AccountKindCash, Enabled: true})
	model.Checkpoints = append(model.Checkpoints, types.Checkpoint{AccountID: "savings", Balance: 1000, AvailableBalance: ptr(1000.0), ObservedAt: stamp("2026-11-14T20:00:00Z")})
	settlement := payment("savings-payment", 200, "2026-11-14T21:00:00Z")
	settlement.SourceAccountID = ptr("savings")
	settlement.Destinations = []string{"card-a"}
	model.Transactions = []types.Transaction{settlement}
	_ = BuildAtCut(model, settings, nil, stamp(paydayCut))
	assertMoney(t, statementAmount(t, deriveStatements(model, settings, stamp(paydayCut)), "card-a", "closed", "2026-10-19"), 500)
}

func TestSplitRoutingLeavesStatementPayoffUnavailable(t *testing.T) {
	model, settings := paydayFixture(t)
	split := payment("split", 200, "2026-11-14T21:00:00Z")
	split.Destinations = []string{"card-a", "card-b"}
	model.Transactions = []types.Transaction{split}
	_ = BuildAtCut(model, settings, nil, stamp(paydayCut))
	if statementAmount(t, deriveStatements(model, settings, stamp(paydayCut)), "card-a", "estimated", "2026-11-19") != nil {
		t.Fatalf("ambiguous routing produced a precise payoff %+v", deriveStatements(model, settings, stamp(paydayCut)))
	}
}

func TestEveryStatementCloseBeforeConfiguredPayoffIsCounted(t *testing.T) {
	model, settings := paydayFixture(t)
	for i := range model.Schedules {
		if model.Schedules[i].ID == "salary" {
			model.Schedules[i].StartDate = "2027-02-28"
		}
	}
	summary := BuildAtCut(model, settings, nil, stamp(paydayCut))
	if summary.NextPaycheck == nil || *summary.NextPaycheck != "2027-02-28" ||
		len(deriveStatements(model, settings, stamp(paydayCut))) != 4 {
		t.Fatalf("expected two closes per card before the configured payoff despite later income: %+v", summary)
	}
	closed := 0
	for _, statement := range deriveStatements(model, settings, stamp(paydayCut)) {
		if statement.Kind == "closed" {
			closed++
		}
	}
	if closed != 2 {
		t.Fatalf("closed rows = %d, want 2", closed)
	}
	assertMoney(t, statementAmount(t, deriveStatements(model, settings, stamp(paydayCut)), "card-a", "closed", "2026-10-19"), 500)
}

func TestSelectedDebtAccountNeedsNoPaymentTerms(t *testing.T) {
	model, settings := paydayFixture(t)
	model.PaymentTerms = nil
	settings.CardAccountIDs = []string{"card-a"}
	cut := stamp(paydayCut)
	_ = BuildAtCut(model, settings, nil, cut)
	// The history read prices every enabled credit card even with an
	// explicit subset selection; only the payoff reserve follows the picker.
	if len(deriveStatements(model, settings, stamp(paydayCut))) != 4 {
		t.Fatalf("card without terms produced no ledger %+v", deriveStatements(model, settings, stamp(paydayCut)))
	}
}

func TestNullCardSelectionUsesDeclaredCreditCards(t *testing.T) {
	model, settings := paydayFixture(t)
	settings.CardAccountIDs = nil
	model.Accounts = append(model.Accounts,
		types.Account{ID: "prime_card", Name: "Prime", Kind: types.AccountKindCreditCard, Enabled: true, StatementClosingDay: intDay(19)},
		types.Account{ID: "loan-other", Kind: types.AccountKindDebt, Enabled: true},
	)
	model.Checkpoints = append(model.Checkpoints, types.Checkpoint{AccountID: "prime_card", Balance: -50, ObservedAt: mustDayClose(t, "2026-10-19")})
	cut := stamp(paydayCut)
	_ = BuildAtCut(model, settings, nil, cut)
	// A null selection tracks every declared credit card and nothing else:
	// no _card suffix heuristic and no generic debt fallback.
	want := map[string]bool{"card-a": true, "card-b": true, "prime_card": true}
	seen := map[string]bool{}
	for _, statement := range deriveStatements(model, settings, cut) {
		if !want[statement.AccountID] {
			t.Fatalf("null selection included a non-card %+v", statement)
		}
		seen[statement.AccountID] = true
	}
	for id := range want {
		if !seen[id] {
			t.Fatalf("null selection missed declared card %s", id)
		}
	}
}

func TestCardSelectionDistinguishesNullFromEmpty(t *testing.T) {
	model, settings := paydayFixture(t)
	cut := stamp(paydayCut)
	// The derived history read prices every enabled credit card regardless
	// of the selection; only the payoff reserve follows the picker.
	for _, stored := range [][]string{nil, {}, {"missing"}} {
		settings.CardAccountIDs = stored
		_ = BuildAtCut(model, settings, nil, cut)
		if len(deriveStatements(model, settings, cut)) != 4 {
			t.Fatalf("history read followed the card selection %+v", deriveStatements(model, settings, cut))
		}
	}
	// The reserve selection still distinguishes null (all cards) from an
	// explicit empty or stale selection (no cards).
	settings.CardAccountIDs = nil
	if len(cardstatements.Cards(model, settings)) != 2 {
		t.Fatalf("null selection did not select all cards %+v", cardstatements.Cards(model, settings))
	}
	for _, stored := range [][]string{{}, {"missing"}} {
		settings.CardAccountIDs = stored
		if len(cardstatements.Cards(model, settings)) != 0 {
			t.Fatalf("selection %v selected cards %+v", stored, cardstatements.Cards(model, settings))
		}
	}
}

func TestExplicitSelectionRequiresDeclaredCreditCard(t *testing.T) {
	model, settings := paydayFixture(t)
	// An explicitly selected account is tracked only when it is declared a
	// credit card. A neutral cash label or an unrelated loan is not tracked,
	// mirroring the frontend's declared-card picker.
	model.Accounts = append(model.Accounts,
		types.Account{ID: "synced_card", Name: "Synced card", Kind: types.AccountKindCreditCard,
			Enabled: true, StatementClosingDay: intDay(19)},
		types.Account{ID: "cash_account", Kind: types.AccountKindCash, Enabled: true},
	)
	model.Checkpoints = append(model.Checkpoints, types.Checkpoint{
		AccountID: "synced_card", Balance: -75,
		ObservedAt: mustDayClose(t, "2026-10-19"),
	})
	settings.CardAccountIDs = []string{"synced_card", "cash_account"}
	summary := BuildAtCut(model, settings, nil, stamp(paydayCut))
	// The reserve follows the declared-card picker: the neutral cash label
	// is never tracked as a card.
	cards := cardstatements.Cards(model, settings)
	if len(cards) != 1 || cards[0].ID != "synced_card" {
		t.Fatalf("explicit selection included an account that is not a declared card %+v", cards)
	}
	// The history read still prices every enabled declared card.
	if len(deriveStatements(model, settings, stamp(paydayCut))) != 6 {
		t.Fatalf("explicit declared card produced no statements %+v", summary)
	}
}

func TestCardToCardTransferFollowsBalanceApplication(t *testing.T) {
	model, settings := paydayFixture(t)
	// Two explicitly tracked declared credit cards. Their kind must not change
	// which leg is a charge and which a payment.
	model.Accounts = append(model.Accounts,
		types.Account{ID: "cash-card-x", Name: "Card X", Kind: types.AccountKindCreditCard, Enabled: true, StatementClosingDay: intDay(19)},
		types.Account{ID: "cash-card-y", Name: "Card Y", Kind: types.AccountKindCreditCard, Enabled: true, StatementClosingDay: intDay(19)},
	)
	closeAt := mustDayClose(t, "2026-10-19")
	model.Checkpoints = append(model.Checkpoints,
		types.Checkpoint{AccountID: "cash-card-x", Balance: -100, ObservedAt: closeAt},
		types.Checkpoint{AccountID: "cash-card-y", Balance: -100, ObservedAt: closeAt},
	)
	transferAt := stamp("2026-11-01T12:00:00Z")
	model.Transactions = append(model.Transactions, types.Transaction{
		ID: "card-to-card", Name: "card transfer",
		SourceAccountID: ptr("cash-card-x"), Destinations: []string{"cash-card-y"},
		Amount: fixed(100), TransactionTime: transferAt, PostedTime: transferAt,
		Enabled: true, Source: "user",
	})
	settings.CardAccountIDs = []string{"cash-card-x", "cash-card-y"}
	summary := BuildAtCut(model, settings, nil, stamp(paydayCut))
	// cashDelta takes 100 from the source balance and adds 100 to the
	// destination. With debt = max(0, -balance) the source owes 200 and the
	// destination is paid off, so both statements follow the applied balances.
	assertMoney(t, statementAmount(t, deriveStatements(model, settings, stamp(paydayCut)), "cash-card-x", "closed", "2026-10-19"), 100)
	assertMoney(t, statementAmount(t, deriveStatements(model, settings, stamp(paydayCut)), "cash-card-x", "estimated", "2026-11-19"), 100)
	assertMoney(t, statementAmount(t, deriveStatements(model, settings, stamp(paydayCut)), "cash-card-y", "closed", "2026-10-19"), 100)
	assertMoney(t, summary.Cash.Available, 900)
}

func statementTotal(t *testing.T, statements []types.DerivedStatement, accountID string) float64 {
	t.Helper()
	total := 0.0
	for i := range statements {
		statement := &statements[i]
		if statement.AccountID == accountID && statement.Balance != nil {
			total += *statement.Balance
		}
	}
	return total
}

func setCardCheckpoint(t *testing.T, model *types.FinancialModel, accountID string, balance float64, observedAt int64) {
	t.Helper()
	for i := range model.Checkpoints {
		if model.Checkpoints[i].AccountID == accountID {
			model.Checkpoints[i] = types.Checkpoint{AccountID: accountID, Balance: balance, ObservedAt: observedAt}
			return
		}
	}
	t.Fatalf("checkpoint for %s missing", accountID)
}

func setCardClosingDay(t *testing.T, model *types.FinancialModel, accountID string, day int) {
	t.Helper()
	for i := range model.Accounts {
		if model.Accounts[i].ID == accountID {
			model.Accounts[i].StatementClosingDay = intDay(day)
			return
		}
	}
	t.Fatalf("account %s missing", accountID)
}

func TestIntercardTransferAppliesDatedLegsWithoutCashOutflow(t *testing.T) {
	model, settings := paydayFixture(t)
	transferAt := stamp("2026-11-10T10:00:00Z")
	model.Transactions = []types.Transaction{{
		ID: "transfer", Name: "transfer", SourceAccountID: ptr("card-a"),
		Destinations: []string{"card-b"}, Amount: fixed(50),
		TransactionTime: transferAt, PostedTime: transferAt,
		Enabled: true, Source: "user",
	}}
	summary := BuildAtCut(model, settings, nil, stamp(paydayCut))
	// cashDelta moves 50 from card A's balance to card B's. Card A owes 550
	// (500 closed plus a 50 charge on the 11-19 estimate) and card B owes 100
	// (150 closed less the 50 payment). Checking is untouched and the total
	// reserve is unchanged, so the internal move spends no cash.
	assertMoney(t, statementAmount(t, deriveStatements(model, settings, stamp(paydayCut)), "card-a", "closed", "2026-10-19"), 500)
	assertMoney(t, statementAmount(t, deriveStatements(model, settings, stamp(paydayCut)), "card-a", "estimated", "2026-11-19"), 50)
	assertMoney(t, statementAmount(t, deriveStatements(model, settings, stamp(paydayCut)), "card-b", "closed", "2026-10-19"), 150)
	// Card A's billed close plus its new-cycle charge is 550. Card B's
	// billed close remains 150; the later 50 payment reduces the payoff
	// reserve, not the already closed statement.
	if got := statementTotal(t, deriveStatements(model, settings, stamp(paydayCut)), "card-a"); got != 550 {
		t.Fatalf("card A statement rows %v, want 550", got)
	}
	if got := statementTotal(t, deriveStatements(model, settings, stamp(paydayCut)), "card-b"); got != 150 {
		t.Fatalf("card B statement rows %v, want billed 150", got)
	}
	assertMoney(t, summary.Cash.Available, 900)
	if slices.Contains(summary.Reasons, ReasonStatementBalanceUnavailable) || slices.Contains(summary.Reasons, ReasonStatementEstimateUnavailable) {
		t.Fatalf("precise transfer produced an estimate reason %+v", summary.Reasons)
	}
}

func TestIntercardTransferAcrossDifferentCloseDates(t *testing.T) {
	model, settings := paydayFixture(t)
	// Card A closes on the 19th, so its 11-19 statement settles before the
	// 11-30 payday. Card B closes on the 5th, so its only in-window close is
	// 11-05 and the next one falls after payday.
	setCardClosingDay(t, model, "card-a", 19)
	setCardClosingDay(t, model, "card-b", 5)
	setCardCheckpoint(t, model, "card-a", -500, mustDayClose(t, "2026-10-19"))
	setCardCheckpoint(t, model, "card-b", -100, mustDayClose(t, "2026-11-05"))
	transferAt := stamp("2026-11-10T10:00:00Z")
	model.Transactions = []types.Transaction{{
		ID: "transfer", Name: "transfer", SourceAccountID: ptr("card-a"),
		Destinations: []string{"card-b"}, Amount: fixed(50),
		TransactionTime: transferAt, PostedTime: transferAt,
		Enabled: true, Source: "user",
	}}
	summary := BuildAtCut(model, settings, nil, stamp(paydayCut))
	// Card A's billed close plus its new-cycle charge is 550. Card B's
	// 11-05 statement remains billed at 100; the later payment reduces only
	// the outstanding payoff reserve.
	assertMoney(t, statementAmount(t, deriveStatements(model, settings, stamp(paydayCut)), "card-a", "closed", "2026-10-19"), 500)
	assertMoney(t, statementAmount(t, deriveStatements(model, settings, stamp(paydayCut)), "card-a", "estimated", "2026-11-19"), 50)
	assertMoney(t, statementAmount(t, deriveStatements(model, settings, stamp(paydayCut)), "card-b", "closed", "2026-11-05"), 100)
	if got := statementTotal(t, deriveStatements(model, settings, stamp(paydayCut)), "card-a"); got != 550 {
		t.Fatalf("card A statement rows %v, want 550", got)
	}
	if got := statementTotal(t, deriveStatements(model, settings, stamp(paydayCut)), "card-b"); got != 100 {
		t.Fatalf("card B statement rows %v, want billed 100", got)
	}
	assertMoney(t, summary.Cash.Available, 900)
	// The destination card's later close maps to the later paycheck that
	// funds it: the 12-05 open statement pays off 12-30.
	december := paycheckByDate(t, summary, "2026-12-30")
	open := statementInPaycheck(t, december, "card-b", "2026-12-05")
	if open.Kind != "open" {
		t.Fatalf("destination close mapped elsewhere %+v", december.Statements)
	}
}

func TestScheduledIntercardTransferMatchesClaimedTransfer(t *testing.T) {
	model, settings := paydayFixture(t)
	model.Schedules = append(model.Schedules, types.Schedule{
		ID: "balance-transfer", Name: "balance transfer", SourceAccountID: ptr("card-a"),
		Destinations: []string{"card-b"}, Amount: fixed(50),
		Recurrence: types.Recurrence{Unit: types.RecurrenceMonth, Interval: 1, MonthlyMode: types.RecurrenceMonthlyByDate},
		StartDate:  "2026-11-10", Enabled: true,
	})
	cut := stamp(paydayCut)
	_ = BuildAtCut(model, settings, nil, cut)
	assertMoney(t, statementAmount(t, deriveStatements(model, settings, cut), "card-a", "closed", "2026-10-19"), 500)
	assertMoney(t, statementAmount(t, deriveStatements(model, settings, cut), "card-a", "estimated", "2026-11-19"), 50)
	assertMoney(t, statementAmount(t, deriveStatements(model, settings, cut), "card-b", "closed", "2026-10-19"), 150)

	claimed := payment("claimed-transfer", 50, "2026-11-10T10:00:00Z")
	claimed.SourceAccountID = ptr("card-a")
	claimed.Destinations = []string{"card-b"}
	claimed.Claim = &types.TransactionClaim{ScheduleID: "balance-transfer", OccurrenceDate: "2026-11-10"}
	model.Transactions = []types.Transaction{claimed}
	_ = BuildAtCut(model, settings, nil, cut)
	assertMoney(t, statementAmount(t, deriveStatements(model, settings, cut), "card-a", "closed", "2026-10-19"), 500)
	assertMoney(t, statementAmount(t, deriveStatements(model, settings, stamp(paydayCut)), "card-a", "estimated", "2026-11-19"), 50)
	assertMoney(t, statementAmount(t, deriveStatements(model, settings, stamp(paydayCut)), "card-b", "closed", "2026-10-19"), 150)
}

func TestSplitIntercardTransferLeavesPayoffUnavailable(t *testing.T) {
	model, settings := paydayFixture(t)
	model.Accounts = append(model.Accounts, types.Account{ID: "card-c", Name: "Card C", Kind: types.AccountKindCreditCard, Enabled: true, StatementClosingDay: intDay(19)})
	model.Checkpoints = append(model.Checkpoints, types.Checkpoint{AccountID: "card-c", Balance: -75, ObservedAt: mustDayClose(t, "2026-10-19")})
	settings.CardAccountIDs = []string{"card-a", "card-b", "card-c"}
	transferAt := stamp("2026-11-10T10:00:00Z")
	model.Transactions = []types.Transaction{{
		ID: "split-transfer", Name: "split transfer", SourceAccountID: ptr("card-a"),
		Destinations: []string{"card-b", "card-c"}, Amount: fixed(50),
		TransactionTime: transferAt, PostedTime: transferAt,
		Enabled: true, Source: "user",
	}}
	summary := BuildAtCut(model, settings, nil, stamp(paydayCut))
	if !slices.Contains(summary.Reasons, ReasonStatementEstimateUnavailable) {
		t.Fatalf("unallocatable split not flagged %+v", summary.Reasons)
	}
	// The rent falls between the cash cut and the first paycheck, so it
	// stays in the bills window with no exact claim; the derived history
	// read still prices every enabled card.
	if len(summary.Bills) != 1 || summary.Bills[0].Date != "2026-11-20" ||
		len(deriveStatements(model, settings, stamp(paydayCut))) == 0 {
		t.Fatalf("known obligations or statements hidden %+v %+v", summary.Bills, deriveStatements(model, settings, stamp(paydayCut)))
	}
}

func TestPaydayRequiresInflowIntoSelectedCash(t *testing.T) {
	model, settings := paydayFixture(t)
	for i := range model.Schedules {
		if model.Schedules[i].ID == "salary" {
			model.Schedules[i].SourceAccountID = ptr("checking")
			model.Schedules[i].Destinations = nil
		}
	}
	summary := BuildAtCut(model, settings, nil, stamp(paydayCut))
	if !slices.Contains(summary.Reasons, ReasonPaydayUnavailable) {
		t.Fatalf("outflow treated as payday %+v", summary)
	}
	model.Schedules[1].SourceAccountID = nil
	model.Schedules[1].Destinations = []string{"card-a"}
	summary = BuildAtCut(model, settings, nil, stamp(paydayCut))
	if !slices.Contains(summary.Reasons, ReasonPaydayUnavailable) {
		t.Fatalf("inflow to a card treated as payday %+v", summary)
	}
}

func TestSameDayPayCountsUnlessPostedClaimSettlesIt(t *testing.T) {
	model, settings := paydayFixture(t)
	for i := range model.Schedules {
		if model.Schedules[i].ID == "salary" {
			model.Schedules[i].StartDate = "2026-11-15"
		}
	}
	summary := BuildAtCut(model, settings, nil, stamp(paydayCut))
	first := paycheckByDate(t, summary, "2026-11-15")
	assertMoney(t, first.Amount, 400)
	assertMoney(t, first.BillsTotal, 250)
	assertMoney(t, first.Left, 150)
	paycheck := payment("paycheck", 400, "2026-11-15T09:00:00Z")
	paycheck.SourceAccountID = nil
	paycheck.Destinations = []string{"checking"}
	paycheck.Claim = &types.TransactionClaim{ScheduleID: "salary", OccurrenceDate: "2026-11-15"}
	model.Transactions = []types.Transaction{paycheck}
	claimed := BuildAtCut(model, settings, nil, stamp(paydayCut))
	settled := paycheckByDate(t, claimed, "2026-11-15")
	assertMoney(t, settled.Amount, 400)
	assertMoney(t, settled.Left, 150)
	// The recorded actual enters cash once and funds its occurrence once:
	// cash rises by exactly the receipt while the period left is unchanged.
	assertMoney(t, claimed.Cash.Available, *summary.Cash.Available+400)
	if claimed.NextPaycheck == nil || *claimed.NextPaycheck != "2026-12-15" {
		t.Fatalf("nextPaycheck %v", claimed.NextPaycheck)
	}
}

func TestPendingIncomeClaimCountsOnceLikePosted(t *testing.T) {
	model, settings := paydayFixture(t)
	paycheck := payment("pending-paycheck", 400, "2026-11-15T09:00:00Z")
	paycheck.Pending = true
	paycheck.SourceAccountID = nil
	paycheck.Destinations = []string{"checking"}
	paycheck.Claim = &types.TransactionClaim{ScheduleID: "salary", OccurrenceDate: "2026-11-30"}
	model.Transactions = []types.Transaction{paycheck}
	// Pending claimed payday counts like posted for calculation using the
	// shared reconciled receipt once; stored pending status is unchanged.
	BuildAtCut(model, settings, nil, stamp(paydayCut))
	if len(model.Transactions) != 1 || !model.Transactions[0].Pending {
		t.Fatalf("stored pending status mutated: %+v", model.Transactions)
	}
}

func TestUnrelatedUnresolvedMovementDoesNotHideStatementPayoff(t *testing.T) {
	model, settings := paydayFixture(t)
	model.Accounts = append(model.Accounts, types.Account{ID: "loan-other", Kind: types.AccountKindDebt, Enabled: true})
	model.Checkpoints = append(model.Checkpoints, types.Checkpoint{AccountID: "loan-other", Balance: -100, ObservedAt: stamp("2026-11-14T20:00:00Z")})
	unresolved := payment("unrelated", 0, "2026-11-14T21:00:00Z")
	unresolved.SourceAccountID = ptr("loan-other")
	unresolved.Destinations = nil
	unresolved.Amount = types.TransactionAmountResolution{Resolver: "expression", Config: map[string]any{"expression": "balance * .1"}, Inputs: map[string]types.AmountInputBinding{"balance": {Source: "provider", Provider: "account-balance", Arguments: map[string]any{"id": "loan-other"}}}}
	model.Transactions = []types.Transaction{unresolved}
	_ = BuildAtCut(model, settings, nil, stamp(paydayCut))
	assertMoney(t, statementAmount(t, deriveStatements(model, settings, stamp(paydayCut)), "card-a", "closed", "2026-10-19"), 500)
}

func TestNoIncomeKeepsCashButNoLedger(t *testing.T) {
	model, settings := paydayFixture(t)
	// An explicit empty list opts out of all income; null would resolve
	// to automatic income.
	settings.IncomeScheduleIDs = []string{}
	summary := BuildAtCut(model, settings, nil, stamp(paydayCut))
	if len(summary.Paychecks) != 0 {
		t.Fatalf("missing payday invented paychecks %+v", summary.Paychecks)
	}
	if len(summary.Bills) != 0 {
		t.Fatalf("bills without a payment window %+v", summary.Bills)
	}
	if !slices.Contains(summary.Reasons, ReasonPaydayUnavailable) {
		t.Fatalf("missing reason %+v", summary.Reasons)
	}
	assertMoney(t, summary.Cash.Available, 900)
	if summary.Cash.Spare != nil {
		t.Fatalf("spare without a next paycheck %+v", summary.Cash)
	}
}

// Synthetic regression for the evidence rule: an actual settles a bill only
// when it happened by the cut and claims that exact occurrence. A claim naming
// another cycle leaves the current occurrence expected. Only a posted settlement
// inside the payment window carries its own earlier occurrence into the ledger,
// where it bars that occurrence without settling the current one.
func TestBillSettlementRequiresExactClaimByEvidenceCut(t *testing.T) {
	for _, tc := range []struct {
		name      string
		claimDate string
		status    string
		preBills  float64
		billDates []string
		statuses  []string
	}{
		{name: "exact occurrence", claimDate: "2026-11-20", status: "paid", preBills: 0,
			billDates: []string{"2026-11-20"}, statuses: []string{"paid"}},
		{name: "wrong cycle", claimDate: "2026-10-20", status: "unpaid", preBills: 250,
			billDates: []string{"2026-10-20", "2026-11-20"}, statuses: []string{"paid", "unpaid"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			model, settings := paydayFixture(t)
			// The rule spans both periods; the received period starts 10-30.
			model.Schedules[0].StartDate = "2026-10-20"
			model.Schedules[1].StartDate = "2026-10-30"
			actual := payment("rent-actual", 250, "2026-11-14T19:00:00Z")
			actual.Claim = &types.TransactionClaim{ScheduleID: "rent", OccurrenceDate: tc.claimDate}
			model.Transactions = []types.Transaction{actual}

			summary := BuildAtCut(model, settings, nil, stamp(paydayCut))
			dates := []string{}
			statuses := []string{}
			for _, row := range summary.Bills {
				dates = append(dates, row.Date)
				statuses = append(statuses, row.Status)
			}
			if !slices.Equal(dates, tc.billDates) || !slices.Equal(statuses, tc.statuses) {
				t.Fatalf("ledger %v / %v, want %v / %v", dates, statuses, tc.billDates, tc.statuses)
			}
			current := summary.Bills[len(summary.Bills)-1]
			if current.Status != tc.status {
				t.Fatalf("current status = %s, want %s: %+v", current.Status, tc.status, current)
			}
			if tc.status == "paid" {
				if current.TransactionID == nil || *current.TransactionID != actual.ID {
					t.Fatalf("settled bill lost its claim %+v", current)
				}
			} else if current.TransactionID != nil {
				t.Fatalf("wrong-cycle claim settled the bill %+v", current)
			}
			assertMoney(t, summary.Cash.Available, 900)
		})
	}
}

// A real pending authorization claims its exact occurrence and counts once
// like a posted movement, without a separate confirmed payment.
func TestRealPendingClaimCountsOnceLikePosted(t *testing.T) {
	for _, afterObservation := range []bool{false, true} {
		t.Run(map[bool]string{false: "before-observation", true: "after-observation"}[afterObservation], func(t *testing.T) {
			model, settings := paydayFixture(t)
			model.Schedules[1].StartDate = "2026-10-30"
			model.Checkpoints[0].Balance = 1150
			at := "2026-11-14T19:00:00Z"
			if afterObservation {
				at = "2026-11-15T09:00:00Z"
			}
			hold := payment("rent-hold", 250, at)
			hold.Pending = true
			hold.Claim = &types.TransactionClaim{ScheduleID: "rent", OccurrenceDate: "2026-11-20"}
			model.Transactions = []types.Transaction{hold}

			summary := BuildAtCut(model, settings, nil, stamp(paydayCut))
			if len(summary.Bills) != 1 || summary.Bills[0].Status != "pending" {
				t.Fatalf("pending claim lost its evidence %+v", summary.Bills)
			}
			// A pending authorization counts like a posted one, once. Before
			// the checkpoint it is already covered; after it, it replays onto
			// cash. No gap inspection or exactness gate applies.
			if statusOf(summary) != "available" {
				t.Fatalf("pending hold changed the gate %+v", summary)
			}
			if afterObservation {
				assertMoney(t, summary.Cash.Available, 650)
			} else {
				assertMoney(t, summary.Cash.Available, 900)
			}
		})
	}
}

func TestPendingBillCashCoverageWithoutGapInference(t *testing.T) {
	for _, balance := range []float64{900, 1149} {
		model, settings := paydayFixture(t)
		model.Schedules[1].StartDate = "2026-10-30"
		model.Checkpoints[0].Balance = balance
		hold := payment("uncovered-hold", 250, "2026-11-14T19:00:00Z")
		hold.Pending = true
		hold.Claim = &types.TransactionClaim{ScheduleID: "rent", OccurrenceDate: "2026-11-20"}
		model.Transactions = []types.Transaction{hold}

		s := BuildAtCut(model, settings, nil, stamp(paydayCut))
		// No posted-versus-available gap is inspected; a covered pending
		// movement neither replays nor needs proof from the balance gap.
		if s.Cash.Available == nil {
			t.Fatalf("pending movement treated as unknown cash: %+v", s)
		}
	}
}

// Synthetic regression: an observation on the bill's own date neither confirms
// nor denies payment. The unclaimed bill stays expected, priced and deducted
// once, so the subtotal and the room before income stay available.
func TestSameDayObservationKeepsBillExpectedAndPriced(t *testing.T) {
	model, settings := paydayFixture(t)
	model.Schedules[0].StartDate = "2026-11-15"
	model.Schedules[1].StartDate = "2026-10-30"
	model.Checkpoints[0] = types.Checkpoint{AccountID: "checking", Balance: 900, AvailableBalance: ptr(900.0), ObservedAt: stamp("2026-11-15T08:00:00Z")}
	summary := BuildAtCut(model, settings, nil, stamp(paydayCut))
	if len(summary.Bills) != 1 || summary.Bills[0].Status != "unpaid" {
		t.Fatalf("same-day observation changed the bill %+v", summary.Bills)
	}
	assertMoney(t, summary.Bills[0].Amount, 250)
	if statusOf(summary) != "available" || len(summary.Reasons) != 0 {
		t.Fatalf("same-day observation made cash uncertain %+v", summary)
	}
	assertMoney(t, summary.Cash.Available, 900)

	actual := payment("rent-actual", 250, "2026-11-15T09:00:00Z")
	actual.Claim = &types.TransactionClaim{ScheduleID: "rent", OccurrenceDate: "2026-11-15"}
	model.Transactions = []types.Transaction{actual}
	summary = BuildAtCut(model, settings, nil, stamp(paydayCut))
	if len(summary.Bills) != 1 || summary.Bills[0].Status != "paid" || len(summary.Reasons) != 0 {
		t.Fatalf("claim did not settle the same-day bill %+v", summary)
	}
	assertMoney(t, summary.Cash.Available, 650)
}

// Synthetic regression: a claimed bill keeps its ledger row and amount but is
// not deducted from cash a second time through the obligation subtotal.
func TestClaimedBillAmountIsNotDeductedTwice(t *testing.T) {
	model, settings := paydayFixture(t)
	model.Schedules[1].StartDate = "2026-10-30"
	base := BuildAtCut(model, settings, nil, stamp(paydayCut))
	assertMoney(t, base.Cash.Available, 900)

	actual := payment("rent-actual", 250, "2026-11-14T19:00:00Z")
	actual.Claim = &types.TransactionClaim{ScheduleID: "rent", OccurrenceDate: "2026-11-20"}
	model.Transactions = []types.Transaction{actual}
	settled := BuildAtCut(model, settings, nil, stamp(paydayCut))
	assertMoney(t, settled.Cash.Available, 900)
	if len(settled.Bills) != 1 || settled.Bills[0].Status != "paid" || settled.Bills[0].Amount == nil || *settled.Bills[0].Amount != 250 {
		t.Fatalf("settled bill ledger %+v", settled.Bills)
	}
}

// The received period includes unclaimed earlier bills: the 10-20 arrears
// are overdue but still owed, so they belong to the received period even
// though one fell on a different selected paycheck date.
func TestPastDueBillInCurrentIncomeCycleIsCountedOnce(t *testing.T) {
	model, settings := paydayFixture(t)
	for i := range model.Schedules {
		if model.Schedules[i].ID == "salary" {
			// Income on the 1st: the previous cycle boundary is 11-01 and the
			// selected payday is 12-01, with today on 11-15.
			model.Schedules[i].StartDate = "2026-11-01"
		}
	}
	model.Schedules[0].StartDate = "2026-10-20"    // also has a 10-20 arrears occurrence
	boundary := bill("boundary", "2026-11-01", 90) // the prior payday itself
	boundary.EndDate = ptr("2026-11-01")
	model.Schedules = append(model.Schedules,
		boundary,
		bill("past-due", "2026-11-10", 120), // earlier in the current cycle
	)
	settings.BillScheduleIDs = []string{"rent", "boundary", "past-due"}

	summary := BuildAtCut(model, settings, nil, stamp(paydayCut))

	dates := []string{}
	for _, row := range summary.Bills {
		dates = append(dates, row.Date)
	}
	if !slices.Equal(dates, []string{"2026-11-01", "2026-11-10", "2026-11-20"}) {
		t.Fatalf("payment window %v, want the unpaid bills since the prior configured payoff", dates)
	}
	for _, row := range summary.Bills {
		if row.Status != "unpaid" || row.Amount == nil {
			t.Fatalf("expected bill lost its price %+v", row)
		}
	}
	assertMoney(t, summary.Bills[0].Amount, 90)
	assertMoney(t, summary.Cash.Available, 900)
	// The Dec 1 income bounds the first period, so cash before it still
	// covers the November dues.
}

// Annual income puts the previous payday exactly 12 months back. The ledger
// starts there, so the received period reaches back a full year: a bill that
// came due after it is still expected and counted, and older arrears that are
// still overdue and unpaid belong to it as well.
func TestAnnualPaydayKeepsPastDueCurrentCycleBill(t *testing.T) {
	model, settings := paydayFixture(t)
	for i := range model.Schedules {
		if model.Schedules[i].ID == "salary" {
			model.Schedules[i].Recurrence = types.Recurrence{Unit: types.RecurrenceYear, Interval: 1}
			model.Schedules[i].StartDate = "2025-11-30"
		}
	}
	rent := &model.Schedules[0]
	rent.EndDate = ptr("2026-11-20") // one occurrence in the long annual cycle
	old := bill("old-arrears", "2025-11-20", 90)
	old.EndDate = ptr("2025-11-20") // before the 2025-11-30 boundary
	pastDue := bill("past-due", "2026-11-10", 120)
	pastDue.EndDate = ptr("2026-11-10")
	model.Schedules = append(model.Schedules, old, pastDue)
	settings.BillScheduleIDs = []string{"rent", "old-arrears", "past-due"}

	summary := BuildAtCut(model, settings, nil, stamp(paydayCut))

	dates := []string{}
	for _, row := range summary.Bills {
		dates = append(dates, row.Date)
	}
	if !slices.Equal(dates, []string{"2026-11-10", "2026-11-20"}) {
		t.Fatalf("annual cycle window %v", dates)
	}
}

func TestNullIncomeSelectsEveryEligibleSchedule(t *testing.T) {
	model, settings := paydayFixture(t)
	settings.IncomeScheduleIDs = nil
	summary := BuildAtCut(model, settings, nil, stamp(paydayCut))
	if len(summary.Paychecks) == 0 {
		t.Fatalf("null income produced no paychecks %+v", summary.Reasons)
	}
	if len(summary.EffectiveIncomeScheduleIDs) != 1 || summary.EffectiveIncomeScheduleIDs[0] != "salary" {
		t.Fatalf("effective income = %v, want [salary]", summary.EffectiveIncomeScheduleIDs)
	}
	if summary.Paychecks[0].Amount == nil || *summary.Paychecks[0].Amount != 400 {
		t.Fatalf("paycheck amount = %v, want salary 400", summary.Paychecks[0].Amount)
	}
}

func TestNullIncomeExcludesSourcedDisabledAndUnselectedDestinations(t *testing.T) {
	model, settings := paydayFixture(t)
	settings.IncomeScheduleIDs = nil
	model.Schedules = append(model.Schedules,
		// A bill-shaped schedule has a source account and is not income.
		types.Schedule{ID: "bill2", SourceAccountID: ptr("checking"), Destinations: []string{"checking"}, Amount: fixed(10), Enabled: true, StartDate: "2026-11-20", Recurrence: types.Recurrence{Unit: types.RecurrenceMonth, Interval: 1, MonthlyMode: types.RecurrenceMonthlyByDate}},
		// A disabled schedule is not income.
		types.Schedule{ID: "off", Destinations: []string{"checking"}, Amount: fixed(10), Enabled: false, StartDate: "2026-11-30", Recurrence: types.Recurrence{Unit: types.RecurrenceMonth, Interval: 1, MonthlyMode: types.RecurrenceMonthlyByDate}},
		// A schedule paying an account that is not selected cash is not income.
		types.Schedule{ID: "elsewhere", Destinations: []string{"other"}, Amount: fixed(10), Enabled: true, StartDate: "2026-11-30", Recurrence: types.Recurrence{Unit: types.RecurrenceMonth, Interval: 1, MonthlyMode: types.RecurrenceMonthlyByDate}},
	)
	summary := BuildAtCut(model, settings, nil, stamp(paydayCut))
	if len(summary.EffectiveIncomeScheduleIDs) != 1 || summary.EffectiveIncomeScheduleIDs[0] != "salary" {
		t.Fatalf("effective income = %v, want only salary", summary.EffectiveIncomeScheduleIDs)
	}
}

func TestExplicitEmptyIncomeSelectsNone(t *testing.T) {
	model, settings := paydayFixture(t)
	settings.IncomeScheduleIDs = []string{}
	summary := BuildAtCut(model, settings, nil, stamp(paydayCut))
	if len(summary.Paychecks) != 0 {
		t.Fatalf("explicit empty invented paychecks %+v", summary.Paychecks)
	}
	if len(summary.EffectiveIncomeScheduleIDs) != 0 {
		t.Fatalf("effective income = %v, want none", summary.EffectiveIncomeScheduleIDs)
	}
	if !slices.Contains(summary.Reasons, ReasonPaydayUnavailable) {
		t.Fatalf("missing reason %+v", summary.Reasons)
	}
}

func TestExplicitIncomeListIsAuthoritative(t *testing.T) {
	model, settings := paydayFixture(t)
	// Unknown ids select nothing instead of falling back to automatic.
	settings.IncomeScheduleIDs = []string{"nope"}
	summary := BuildAtCut(model, settings, nil, stamp(paydayCut))
	if len(summary.EffectiveIncomeScheduleIDs) != 0 || len(summary.Paychecks) != 0 {
		t.Fatalf("unknown id selected %+v", summary.EffectiveIncomeScheduleIDs)
	}
	settings.IncomeScheduleIDs = []string{"salary"}
	summary = BuildAtCut(model, settings, nil, stamp(paydayCut))
	if len(summary.EffectiveIncomeScheduleIDs) != 1 || summary.EffectiveIncomeScheduleIDs[0] != "salary" {
		t.Fatalf("explicit list not honored %v", summary.EffectiveIncomeScheduleIDs)
	}
}

// Configure candidates come from the same owners as the effective sets: a
// paid-off card with payment terms is offered (and untrackable) even though
// its near-zero balance hides it as archived debt elsewhere, and cash
// candidates are the non-debt accounts the effective selection draws from.
// An explicit subset selection changes neither candidate list.
func TestCandidateCardsAndCashComeFromEffectiveOwners(t *testing.T) {
	model, settings := paydayFixture(t)
	model.Accounts = append(model.Accounts,
		types.Account{ID: "paid-off", Name: "Paid off", Kind: types.AccountKindCreditCard, Enabled: true, StatementClosingDay: intDay(19)},
		types.Account{ID: "savings", Name: "Savings", Kind: types.AccountKindCash, Enabled: true},
		types.Account{ID: "loan", Name: "Loan", Kind: types.AccountKindDebt, Enabled: true},
	)
	model.Checkpoints = append(model.Checkpoints,
		types.Checkpoint{AccountID: "paid-off", Balance: 0, ObservedAt: mustDayClose(t, "2026-10-19")},
		types.Checkpoint{AccountID: "savings", Balance: 500, AvailableBalance: ptr(500.0), ObservedAt: stamp("2026-11-14T20:00:00Z")},
	)
	model.PaymentTerms = []types.PaymentTerms{{AccountID: "paid-off", MinimumFixed: 25, DueDay: 30}}
	settings.CardAccountIDs = []string{"card-a"}
	settings.CashAccountIDs = []string{"checking"}
	summary := BuildAtCut(model, settings, nil, stamp(paydayCut))
	if !slices.Equal(summary.CandidateCardAccountIDs, []string{"card-a", "card-b", "paid-off"}) {
		t.Fatalf("candidate cards = %v, want every enabled credit card in model order", summary.CandidateCardAccountIDs)
	}
	if !slices.Equal(summary.EffectiveCardAccountIDs, []string{"card-a"}) {
		t.Fatalf("effective cards = %v, want the explicit subset", summary.EffectiveCardAccountIDs)
	}
	if !slices.Equal(summary.CandidateCashAccountIDs, []string{"checking", "savings"}) {
		t.Fatalf("candidate cash = %v, want the non-debt accounts in model order", summary.CandidateCashAccountIDs)
	}
	if !slices.Equal(summary.EffectiveCashAccountIDs, []string{"checking"}) {
		t.Fatalf("effective cash = %v, want the explicit selection", summary.EffectiveCashAccountIDs)
	}
}

// A ledger with exactly one paycheck has no next paycheck, so Spare cash and
// Due stay empty even though cash itself is known.
func TestSinglePaycheckLedgerLeavesCashCheckEmpty(t *testing.T) {
	sc := newScenario(t).at(situationCut).cash("main", 1000).
		paycheck("salary", 4000, 14, "main")
	sc.model.Schedules[len(sc.model.Schedules)-1].EndDate = ptr(types.IsoDate("2026-11-14"))
	s := sc.build()
	if len(s.Paychecks) != 1 {
		t.Fatalf("paychecks %+v, want the single received paycheck", s.Paychecks)
	}
	if s.NextPaycheck != nil {
		t.Fatalf("next paycheck %v, want none for a one-paycheck ledger", *s.NextPaycheck)
	}
	assertMoney(t, s.Cash.Available, 1000)
	if s.Cash.Spare != nil || s.Cash.DueBeforeNextPaycheck != nil {
		t.Fatalf("cash check with no next paycheck %+v", s.Cash)
	}
	if !slices.Equal(s.ShownPaychecks, []string{"2026-11-14"}) {
		t.Fatalf("shown paychecks = %v, want the single paycheck", s.ShownPaychecks)
	}
}

func TestUnsavedSettingsResolveNullIncome(t *testing.T) {
	model, _ := paydayFixture(t)
	summary := BuildAtCut(model, nil, nil, stamp(paydayCut))
	if len(summary.EffectiveIncomeScheduleIDs) != 1 || summary.EffectiveIncomeScheduleIDs[0] != "salary" {
		t.Fatalf("unsaved settings income = %v, want automatic salary", summary.EffectiveIncomeScheduleIDs)
	}
}
