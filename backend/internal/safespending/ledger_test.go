package safespending

import (
	"math"
	"slices"
	"testing"

	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

// Two closes can map to the same payoff-day occurrence in short months
// (closing the 28th with payoff the 30th: Feb 28 and Mar 28 both pay off
// Mar 30). Only one statement per card per payoff funds a paycheck, so a
// published historical paycheck never double-subtracts the same payoff, and
// the kept statement is the latest close: its billed balance (700 here, not
// February's 500) is what that payoff pays.
func TestAssignStatementsKeepsLatestCloseForSharedPayoff(t *testing.T) {
	st := &cutState{
		s: &types.SafeSpendingSummary{
			Paychecks: []types.SafeSpendingPaycheck{
				{
					Date:           "2026-03-01",
					PeriodEnd:      "2026-03-31",
					Received:       true,
					Amount:         money(4000),
					BillsTotal:     money(0),
					BillsPaid:      money(0),
					BillsScheduled: money(0),
					SavingsGoal:    0,
					PurchasesTotal: money(0),
				},
			},
		},
	}
	slices := []statementSlice{
		{cardID: "card-a", start: "2026-01-29", close: "2026-02-28", kind: "closed", payoff: "2026-03-30", amount: money(500), outstanding: money(0)},
		{cardID: "card-a", start: "2026-03-01", close: "2026-03-28", kind: "closed", payoff: "2026-03-30", amount: money(700), outstanding: money(700)},
	}
	assignStatements(st, slices)
	if got := len(st.s.Paychecks[0].Statements); got != 1 {
		t.Fatalf("statements = %d, want 1 for the shared payoff", got)
	}
	kept := st.s.Paychecks[0].Statements[0]
	if kept.Close != "2026-03-28" {
		t.Fatalf("kept close = %s, want the latest close 2026-03-28", kept.Close)
	}
	assertMoney(t, kept.Amount, 700)
	deriveLeft(st)
	// Same recomputeLeft path applyPurchases uses for draws.
	assertMoney(t, st.s.Paychecks[0].Left, 3300)
}

// When the latest shared-payoff close is still open, it carries only its own
// period's charges ($400 in March), not the cumulative balance. The merged
// statement aggregates the duplicate closes' amounts ($100 closed February
// plus $400 open March), so left subtracts the same $500 the cash surfaces
// debit for that payoff.
func TestAssignStatementsAggregatesOpenLatestCloseForSharedPayoff(t *testing.T) {
	st := &cutState{
		s: &types.SafeSpendingSummary{
			Paychecks: []types.SafeSpendingPaycheck{
				{
					Date:           "2026-03-01",
					PeriodEnd:      "2026-03-31",
					Received:       true,
					Amount:         money(4000),
					BillsTotal:     money(0),
					BillsPaid:      money(0),
					BillsScheduled: money(0),
					SavingsGoal:    0,
					PurchasesTotal: money(0),
				},
			},
		},
	}
	slices := []statementSlice{
		{cardID: "card-a", start: "2026-01-29", close: "2026-02-28", kind: "closed", payoff: "2026-03-30", amount: money(100), outstanding: money(100)},
		{cardID: "card-a", start: "2026-03-01", close: "2026-03-28", kind: "open", payoff: "2026-03-30", amount: money(400), outstanding: money(400)},
	}
	assignStatements(st, slices)
	if got := len(st.s.Paychecks[0].Statements); got != 1 {
		t.Fatalf("statements = %d, want 1 aggregated statement", got)
	}
	kept := st.s.Paychecks[0].Statements[0]
	if kept.Close != "2026-03-28" || kept.Kind != "open" {
		t.Fatalf("kept statement %+v, want the latest open close", kept)
	}
	assertMoney(t, kept.Amount, 500)
	assertMoney(t, kept.Outstanding, 500)
	deriveLeft(st)
	assertMoney(t, st.s.Paychecks[0].Left, 3500)
}

// End to end through BuildAtCut: a card closing on the 28th with payoff day
// 30 closes Feb 28 ($100 billed) and Mar 28 ($500 billed, after a $400 March
// charge) with both payoffs on Mar 30. Left keeps only the latest close, and
// the cash check and timeline total the same $500 obligation: one due item
// for the Mar 30 payoff, spare and the Mar 30 With cash low each $500 below
// the $10,000 cash.
func TestTwoClosesSharingPayoffAgreeAcrossLeftDueAndTimeline(t *testing.T) {
	s := newScenario(t).at("2026-04-15T12:00:00Z").
		cash("main", 10000).
		card("card-a", 28, 100).
		observedAt("card-a", "2026-02-28T23:59:59Z").
		paycheck("salary", 4000, 30, "main").
		cardCharge("card-a", "2026-03-10", 400).
		build()
	march := paycheckByDate(t, s, "2026-03-30")
	if len(march.Statements) != 1 {
		t.Fatalf("march statements %+v, want only the latest shared-payoff close", march.Statements)
	}
	statement := statementInPaycheck(t, march, "card-a", "2026-03-28")
	assertMoney(t, statement.Amount, 500)
	assertMoney(t, march.Left, 3500)
	assertMoney(t, s.Cash.DueBeforeNextPaycheck, 500)
	assertMoney(t, s.Cash.Spare, 9500)
	if len(s.Cash.DueItems) != 1 {
		t.Fatalf("due items %+v, want the single Mar 30 statement payoff", s.Cash.DueItems)
	}
	item := s.Cash.DueItems[0]
	if item.Kind != "statement" || item.Date != "2026-03-30" || item.CardAccountID != "card-a" {
		t.Fatalf("due item %+v", item)
	}
	assertMoney(t, item.Amount, 500)
	assertMoney(t, march.CashLow, 9500)
	assertMoney(t, s.ForecastCashRoom, 9500)
}

// When the duplicate set contains an open slice (February open plus March
// scheduled at a February cut), the merged statement keeps the open slice's
// kind, start, and close for display in either arrival order, while the
// amounts aggregate. Otherwise the merged scheduled statement would vanish
// from the card, the shown paychecks, and the spending review.
func TestAssignStatementsKeepsOpenDisplayForSharedPayoff(t *testing.T) {
	februaryOpen := statementSlice{cardID: "card-a", start: "2026-01-29", close: "2026-02-28", kind: "open", payoff: "2026-03-30", amount: money(150), outstanding: money(150)}
	marchScheduled := statementSlice{cardID: "card-a", start: "2026-03-01", close: "2026-03-28", kind: "scheduled", payoff: "2026-03-30", amount: money(250), outstanding: money(250)}
	for _, tc := range []struct {
		name   string
		slices []statementSlice
	}{
		{"open then scheduled", []statementSlice{februaryOpen, marchScheduled}},
		{"scheduled then open", []statementSlice{marchScheduled, februaryOpen}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			st := &cutState{
				s: &types.SafeSpendingSummary{
					Paychecks: []types.SafeSpendingPaycheck{
						{
							Date:           "2026-03-01",
							PeriodEnd:      "2026-03-31",
							Received:       true,
							Amount:         money(4000),
							BillsTotal:     money(0),
							BillsPaid:      money(0),
							BillsScheduled: money(0),
							SavingsGoal:    0,
							PurchasesTotal: money(0),
						},
					},
				},
			}
			assignStatements(st, tc.slices)
			if got := len(st.s.Paychecks[0].Statements); got != 1 {
				t.Fatalf("statements = %d, want 1 merged statement", got)
			}
			kept := st.s.Paychecks[0].Statements[0]
			if kept.Kind != "open" || kept.Close != "2026-02-28" || kept.Start != "2026-01-29" {
				t.Fatalf("kept statement %+v, want the open February display", kept)
			}
			assertMoney(t, kept.Amount, 400)
			assertMoney(t, kept.Outstanding, 400)
			deriveLeft(st)
			assertMoney(t, st.s.Paychecks[0].Left, 3600)
		})
	}
}

// The same shared payoff before the March close (cut Mar 15): the March
// close is still open and carries only March charges ($400), while the
// closed February close carries $100. Left must subtract the aggregated
// $500, agreeing with the cash check debiting both closes at the Mar 30
// payoff (due before the Mar 31 paycheck) and with the Feb 28 paycheck's
// With cash low falling by the same $500.
func TestTwoClosesSharingPayoffAgreeBeforeLatestClose(t *testing.T) {
	s := newScenario(t).at("2026-03-15T12:00:00Z").
		cash("main", 10000).
		card("card-a", 28, 100).
		observedAt("card-a", "2026-02-28T23:59:59Z").
		paycheck("salary", 4000, 31, "main").
		cardCharge("card-a", "2026-03-10", 400).
		build()
	february := paycheckByDate(t, s, "2026-02-28")
	if len(february.Statements) != 1 {
		t.Fatalf("february statements %+v, want one aggregated shared-payoff statement", february.Statements)
	}
	statement := statementInPaycheck(t, february, "card-a", "2026-03-28")
	if statement.Kind != "open" {
		t.Fatalf("merged statement kind %+v, want the latest open close", statement)
	}
	assertMoney(t, statement.Amount, 500)
	assertMoney(t, statement.Outstanding, 500)
	assertMoney(t, february.Left, 3500)
	// Both closes debit the cash check at the shared Mar 30 payoff, before
	// the Mar 31 next paycheck.
	assertMoney(t, s.Cash.DueBeforeNextPaycheck, 500)
	assertMoney(t, s.Cash.Spare, 9500)
	dueTotal := 0.0
	for _, item := range s.Cash.DueItems {
		if item.Kind != "statement" || item.Date != "2026-03-30" || item.CardAccountID != "card-a" || item.Amount == nil {
			t.Fatalf("due item %+v, want statement payoffs at 2026-03-30", item)
		}
		dueTotal += *item.Amount
	}
	if dueTotal != 500 {
		t.Fatalf("due items total %.2f, want 500 agreeing with left", dueTotal)
	}
	// The Feb 28 period's dated timeline debits the same $500 at Mar 30.
	assertMoney(t, february.CashLow, 9500)
}

// At a February cut the shared Mar 30 payoff merges the February open
// close ($150 of February charges) with the March scheduled close ($250 of
// scheduled March charges). The merged statement keeps the open February
// display, so the Mar 30 paycheck stays in the shown paychecks and the
// statement remains kind "open" with its February start for the spending
// review's open-start window, while left subtracts the aggregated $400.
func TestTwoClosesSharingPayoffKeepOpenDisplayAtFebruaryCut(t *testing.T) {
	sc := newScenario(t).at("2026-02-15T12:00:00Z").
		cash("main", 10000).
		card("card-a", 28, 100).
		observedAt("card-a", "2026-01-28T23:59:59Z").
		paycheck("salary", 4000, 30, "main").
		cardCharge("card-a", "2026-02-10", 150)
	sc.schedule(types.Schedule{
		ID: "card-sub", Name: "card-sub", SourceAccountID: ptr("card-a"),
		Amount:     fixed(250),
		Recurrence: types.Recurrence{Unit: types.RecurrenceMonth, Interval: 1, MonthlyMode: types.RecurrenceMonthlyByDate},
		StartDate:  "2026-03-10", EndDate: ptr("2026-03-10"), Enabled: true,
	})
	s := sc.build()
	if !slices.Contains(s.ShownPaychecks, "2026-03-30") {
		t.Fatalf("shown paychecks %v, want the Mar 30 payoff paycheck included via its open statement", s.ShownPaychecks)
	}
	march := paycheckByDate(t, s, "2026-03-30")
	if len(march.Statements) != 1 {
		t.Fatalf("march statements %+v, want one merged statement", march.Statements)
	}
	statement := statementInPaycheck(t, march, "card-a", "2026-02-28")
	if statement.Kind != "open" || statement.Start != "2026-01-29" {
		t.Fatalf("merged statement %+v, want kind open with the February start", statement)
	}
	assertMoney(t, statement.Amount, 400)
	assertMoney(t, statement.Outstanding, 400)
	assertMoney(t, march.Left, 3600)
}

// A statement is paid by the latest paycheck on or before its payoff date: a
// paycheck that lands the day before the payoff funds that payoff, and the
// next paycheck does not. Payday on the 29th, payoff day on the 30th: the
// 11-17 close pays off 11-30, funded by the 11-29 paycheck.
func TestLedgerMapsPayoffToLatestPaycheckOnOrBefore(t *testing.T) {
	s := newScenario(t).at(situationCut).cash("main", 1000).
		card("card-a", 17, 0).
		observedAt("card-a", "2026-10-17T23:59:59Z").
		paycheck("salary", 4000, 29, "main").
		cardCharge("card-a", "2026-11-10", 100).
		build()
	funded := paycheckByDate(t, s, "2026-11-29")
	statement := statementInPaycheck(t, funded, "card-a", "2026-11-17")
	assertMoney(t, statement.Amount, 100)
	if statement.PayoffDate != "2026-11-30" {
		t.Fatalf("payoff %+v", statement)
	}
	assertMoney(t, funded.Left, 3900)
	next := paycheckByDate(t, s, "2026-12-29")
	for _, statement := range next.Statements {
		if statement.Close == "2026-11-17" {
			t.Fatalf("later paycheck funds the earlier payoff %+v", statement)
		}
	}
}

// Two cards closing on different days feed different paychecks. Visa closes
// on the 17th (open 11-17, payoff 11-30 → 11-30 paycheck); amex closes on the
// 5th (open 12-05, payoff 12-30 → 12-30 paycheck). Each open statement prices
// its own recorded charge.
func TestLedgerTwoCardsFeedDifferentPaychecks(t *testing.T) {
	s := newScenario(t).at(situationCut).cash("main", 2000).
		card("visa", 17, 0).card("amex", 5, 0).
		observedAt("visa", "2026-10-17T23:59:59Z").observedAt("amex", "2026-11-05T23:59:59Z").
		paycheck("salary", 4000, 30, "main").
		cardCharge("visa", "2026-11-10", 100).
		cardCharge("amex", "2026-11-10", 200).
		build()
	november := paycheckByDate(t, s, "2026-11-30")
	assertMoney(t, statementInPaycheck(t, november, "visa", "2026-11-17").Amount, 100)
	assertMoney(t, november.Left, 3900)
	december := paycheckByDate(t, s, "2026-12-30")
	open := statementInPaycheck(t, december, "amex", "2026-12-05")
	if open.Kind != "open" {
		t.Fatalf("amex statement kind %+v", open)
	}
	assertMoney(t, open.Amount, 200)
	assertMoney(t, december.Left, 3800)
}

// Scheduled card charges dated after the cash cut and inside a future
// statement count as committed card amounts in left before they post. The
// 12-10 card-sub occurrence falls in the 12-17 statement (payoff 12-30), so
// the 12-30 left carries it as a scheduled statement.
func TestLedgerScheduledCardChargesCountInFutureStatement(t *testing.T) {
	sc := newScenario(t).at(situationCut).cash("main", 1000).
		card("card-a", 17, 0).
		observedAt("card-a", "2026-10-17T23:59:59Z").
		paycheck("salary", 4000, 30, "main")
	sc.schedule(types.Schedule{
		ID: "card-sub", Name: "card-sub", SourceAccountID: ptr("card-a"),
		Amount:     fixed(50),
		Recurrence: types.Recurrence{Unit: types.RecurrenceMonth, Interval: 1, MonthlyMode: types.RecurrenceMonthlyByDate},
		StartDate:  "2026-12-10", EndDate: ptr("2026-12-10"), Enabled: true,
	})
	s := sc.build()
	december := paycheckByDate(t, s, "2026-12-30")
	scheduled := statementInPaycheck(t, december, "card-a", "2026-12-17")
	if scheduled.Kind != "scheduled" {
		t.Fatalf("future statement kind %+v", scheduled)
	}
	assertMoney(t, scheduled.Amount, 50)
	assertMoney(t, december.Left, 3950)
	// The open 11-17 statement carries no scheduled charge of its own.
	november := paycheckByDate(t, s, "2026-11-30")
	assertMoney(t, statementInPaycheck(t, november, "card-a", "2026-11-17").Amount, 0)
}

// An unresolvable paycheck amount leaves the dependent left null with a
// reason and never becomes zero. Other paychecks with known amounts still
// price their own left.
func TestLedgerUnknownIncomeLeavesLeftNull(t *testing.T) {
	sc := newScenario(t).at(situationCut).cash("main", 1000)
	sc.schedule(types.Schedule{
		ID: "salary", Name: "salary", Destinations: []string{"main"},
		Amount:     types.TransactionAmountResolution{Resolver: "unavailable", Config: map[string]any{}, Inputs: map[string]types.AmountInputBinding{}},
		Recurrence: types.Recurrence{Unit: types.RecurrenceMonth, Interval: 1, MonthlyMode: types.RecurrenceMonthlyByDate},
		StartDate:  "2026-10-30", Enabled: true,
	})
	s := sc.build()
	if !hasReason(s, ReasonIncomeUnavailable) {
		t.Fatalf("missing income-unavailable %+v", s.Reasons)
	}
	for _, paycheck := range s.Paychecks {
		if paycheck.Amount != nil {
			t.Fatalf("unknown income priced %+v", paycheck)
		}
		if paycheck.Left != nil {
			t.Fatalf("unknown income left a precise left %+v", paycheck)
		}
	}
}

// A statement without evidence leaves the dependent left null with a reason.
// The card without a checkpoint cannot price its billed close, so the
// received period that maps it stays unknown while the cash check still
// reports what it can.
func TestLedgerUnknownStatementLeavesLeftNull(t *testing.T) {
	sc := newScenario(t).at(situationCut).cash("main", 1000).
		paycheck("salary", 4000, 30, "main")
	sc.model.Accounts = append(sc.model.Accounts, types.Account{ID: "ghost", Name: "Ghost", Kind: types.AccountKindCreditCard, Enabled: true, StatementClosingDay: intDay(19)})
	sc.cardIDs = append(sc.cardIDs, "ghost")
	s := sc.build()
	if !hasReason(s, ReasonStatementBalanceUnavailable) && !hasReason(s, ReasonStatementEstimateUnavailable) {
		t.Fatalf("missing statement reason %+v", s.Reasons)
	}
	received := paycheckByDate(t, s, "2026-10-30")
	if received.Left != nil {
		t.Fatalf("unknown statement left a precise left %+v", received)
	}
	assertMoney(t, s.Cash.Available, 1000)
}

// The cash check covers only bills dated before the next paycheck. Rent due
// 11-21 counts; housing due 12-01 belongs to the 11-30 period instead.
func TestLedgerCashCheckExcludesLaterBills(t *testing.T) {
	s := newScenario(t).at(situationCut).cash("main", 1000).paycheck("salary", 4000, 30, "main").
		billOnce("rent", "2026-11-21", 91.08, "main").
		billOnce("housing", "2026-12-01", 3963.57, "main").build()
	assertMoney(t, s.Cash.DueBeforeNextPaycheck, 91.08)
	assertMoney(t, s.Cash.Spare, 908.92)
	// The received paycheck is published for browsing even with no live
	// statement feeding it.
	upcoming := paycheckByDate(t, s, "2026-11-30")
	assertMoney(t, upcoming.BillsTotal, 3963.57)
	assertMoney(t, upcoming.Left, 36.43)
}

// An unlinked bill dated before the received period stays outside the
// ledger, while a pending hold claiming it is linked evidence that stays.
// The 10-15 bill predates the 10-30 received paycheck with no exact claim,
// so it drops out; the pending hold on the same occurrence keeps its row.
func TestLedgerOverdueBillNeedsLinkedEvidence(t *testing.T) {
	unlinked := newScenario(t).at(situationCut).cash("main", 1000).paycheck("salary", 4000, 30, "main").
		observedAt("main", "2026-11-14T20:00:00Z").
		billOnce("old", "2026-10-15", 120, "main").build()
	if len(unlinked.Bills) != 0 {
		t.Fatalf("unlinked overdue bill entered the ledger %+v", unlinked.Bills)
	}

	linked := newScenario(t).at(situationCut).cash("main", 1000).paycheck("salary", 4000, 30, "main").
		observedAt("main", "2026-11-14T20:00:00Z").
		billOnce("old", "2026-10-15", 120, "main").
		pendingPayment("main", "", "2026-11-16T09:00:00Z", 120, claim("old", "2026-10-15")).build()
	if len(linked.Bills) != 1 || linked.Bills[0].Status != "pending" {
		t.Fatalf("linked overdue bill missing %+v", linked.Bills)
	}
	assertMoney(t, linked.Cash.Spare, 880)
}

// The savings goal applies once per paycheck: with a $500 goal and no other
// dues, every priced paycheck leaves paycheck minus goal.
func TestLedgerSavingsGoalAppliesPerPaycheck(t *testing.T) {
	s := newScenario(t).at(situationCut).cash("main", 1000).paycheck("salary", 4000, 30, "main").
		monthlyGoal(500).build()
	// The received paycheck is published for browsing even with no live
	// statement feeding it, reduced by its own goal.
	upcoming := paycheckByDate(t, s, "2026-11-30")
	if upcoming.SavingsGoal != 500 {
		t.Fatalf("savings goal %+v", upcoming)
	}
	assertMoney(t, upcoming.Left, 3500)
}

// A statement whose payoff predates the ledger has no funding paycheck. The
// October closes stay out of the paychecks, but the cash check still covers
// their payoff before the next paycheck. The November opens keep the first
// ledger paycheck published with a fully priced left.
func TestLedgerPreLedgerPayoffsCoveredByCashCheck(t *testing.T) {
	model, settings := paydayFixture(t)
	s := BuildAtCut(model, settings, nil, stamp(paydayCut))
	first := paycheckByDate(t, s, "2026-11-30")
	assertMoney(t, first.Left, 400)
	// Pre-ledger payoffs ($500 + $150) are due before the 11-30 next
	// paycheck, and the rent between the cut and the first paycheck joins
	// them in the cash check with no exact claim.
	assertMoney(t, s.Cash.Available, 900)
	assertMoney(t, s.Cash.DueBeforeNextPaycheck, 900)
	assertMoney(t, s.Cash.Spare, 0)
}

// A received paycheck that still feeds an open statement publishes a fully
// priced left. The card payoff day (15th) falls before the payday (30th): at
// the Nov 10 cut the November 14 open statement pays off Nov 15, inside the
// received Oct 30 period, while the settled October close stays behind it.
func TestLedgerReceivedPaycheckFeedsOpenStatement(t *testing.T) {
	s := newScenario(t).at("2026-11-10T12:00:00Z").cash("main", 1000).
		card("visa", 14, 0).
		observedAt("visa", "2026-10-14T23:59:59Z").
		observedAt("main", "2026-11-09T20:00:00Z").
		paycheck("salary", 4000, 30, "main").
		cardCharge("visa", "2026-11-05", 100).
		billOnce("rent", "2026-11-05", 100, "main").
		settings(func(s *types.SafeSpendingSettings) { s.CardPayoffDay = 15 }).
		build()
	received := paycheckByDate(t, s, "2026-10-30")
	if !received.Received {
		t.Fatalf("received paycheck %+v", received)
	}
	open := statementInPaycheck(t, received, "visa", "2026-11-14")
	if open.Kind != "open" || open.PayoffDate != "2026-11-15" {
		t.Fatalf("open statement %+v", open)
	}
	assertMoney(t, open.Amount, 100)
	assertMoney(t, received.BillsTotal, 100)
	assertMoney(t, received.Left, 3800)
	assertMoney(t, s.Cash.DueBeforeNextPaycheck, 200)
	assertMoney(t, s.Cash.Spare, 800)
	assertMoney(t, s.ForecastCashRoom, 800)
}

// A Nov 25 cut prices the November closes as closed: the paid rent leaves
// nothing due before the next paycheck, the Nov 30 left carries the billed
// closes, and the Dec 30 left carries the new open charges.
func TestLedgerNovember25PricesClosedNovemberStatements(t *testing.T) {
	const main = "main"
	sc := newScenario(t).
		at("2026-11-25").
		cashPostedOnly(main, 392).
		card("card-a", 17, 275.55).
		card("card-b", 19, 0).
		observedAt(main, "2026-11-14T20:00:00Z").
		observedAt("card-a", "2026-11-17T23:59:59Z").
		observedAt("card-b", "2026-10-19T23:59:59Z").
		paycheck("salary", 7449.65, 30, main).
		billOnce("rent", "2026-11-21", 91.08, main).
		billOnce("housing", "2026-12-01", 3963.57, main).
		transaction(types.Transaction{ID: "card-b-spending", Name: "card-b-spending", SourceAccountID: ptr("card-b"), Amount: fixed(2615.01), PostedTime: stamp("2026-11-17T12:00:00Z"), TransactionTime: stamp("2026-11-17T12:00:00Z"), Enabled: true, Source: "banksync"}).
		postedPayment(main, "", "2026-11-21T12:00:00Z", 91.08, claim("rent", "2026-11-21")).
		cardCharge("card-a", "2026-11-22", 180).
		cardCharge("card-b", "2026-11-23", 240).
		monthlyGoal(500)
	s := sc.build()
	if len(s.Reasons) != 0 {
		t.Fatalf("reasons %+v", s.Reasons)
	}
	// The rent settled before the cut, so cash already reflects it and
	// nothing is due before the Nov 30 paycheck.
	assertMoney(t, s.Cash.Available, 300.92)
	if s.Cash.DueBeforeNextPaycheck == nil || *s.Cash.DueBeforeNextPaycheck != 0 {
		t.Fatalf("cash due %+v", s.Cash)
	}
	assertMoney(t, s.Cash.Spare, 300.92)
	november := paycheckByDate(t, s, "2026-11-30")
	assertMoney(t, statementInPaycheck(t, november, "card-a", "2026-11-17").Amount, 275.55)
	assertMoney(t, statementInPaycheck(t, november, "card-b", "2026-11-19").Amount, 2615.01)
	assertMoney(t, november.Left, 95.52)
	december := paycheckByDate(t, s, "2026-12-30")
	assertMoney(t, statementInPaycheck(t, december, "card-a", "2026-12-17").Amount, 180)
	assertMoney(t, statementInPaycheck(t, december, "card-b", "2026-12-19").Amount, 240)
	assertMoney(t, december.Left, 6529.65)
}

// The November 25 cut pins each published paycheck's cash low on the same
// dated timeline that reports the overall guard. Cash available is 300.92
// (392 posted minus the settled 91.08 rent). The Oct 30 window starts at the
// cash cut and has no dated checkpoint, so its low stays the 300.92 opening.
// The Nov 30 window opens after the 11-30 salary +7,449.65 lands before the
// 2,890.56 card payoffs (275.55 + 2,615.01) leaving 4,860.01, then the 12-01
// housing bill −3,963.57 leaves 896.44, the low; it does not enter on the
// carried 300.92. The Dec 30 window opens after the 12-30 salary lands
// before the 420.00 card payoffs (180 + 240) leaving 7,926.09, the low; it
// does not enter on the carried 896.44.
// The 2026-12-05 cut with a paid bill inside the upcoming period pins the
// per-paycheck paid/scheduled split. Cash available = 392 posted - 91.08
// settled rent - 50.00 settled dues = 250.92. Dues $50 settles 12-04 by
// posted payment for its 12-03 occurrence, so the Nov 30 paycheck counts it
// paid while the unpaid housing $3,963.57 stays scheduled: billsPaid $50 +
// billsScheduled $3,963.57 = billsTotal $4,013.57 in cents, and left(11-30) =
// 7,449.65 - 2,890.56 - 4,013.57 - 500 = 45.52. The settled Nov 21 rent
// buckets paid by the same status rule, but its Oct 30 period has no live
// statement and stays omitted. The Jan 10 dues fall in the Dec 30 period
// unpaid, so December is all scheduled: billsPaid $0 + billsScheduled $70 =
// billsTotal $70.
func TestLedgerBillsPaidAndScheduledSplit(t *testing.T) {
	const main = "main"
	sc := newScenario(t).
		at("2026-12-05").
		cashPostedOnly(main, 392).
		card("card-a", 17, 275.55).
		card("card-b", 19, 0).
		observedAt(main, "2026-11-14T20:00:00Z").
		observedAt("card-a", "2026-11-17T23:59:59Z").
		observedAt("card-b", "2026-10-19T23:59:59Z").
		paycheck("salary", 7449.65, 30, main).
		billOnce("rent", "2026-11-21", 91.08, main).
		billOnce("housing", "2026-12-01", 3963.57, main).
		billOnce("dues", "2026-12-03", 50, main).
		billOnce("jan-dues", "2027-01-10", 70, main).
		transaction(types.Transaction{ID: "card-b-spending", Name: "card-b-spending", SourceAccountID: ptr("card-b"), Amount: fixed(2615.01), PostedTime: stamp("2026-11-17T12:00:00Z"), TransactionTime: stamp("2026-11-17T12:00:00Z"), Enabled: true, Source: "banksync"}).
		postedPayment(main, "", "2026-11-21T12:00:00Z", 91.08, claim("rent", "2026-11-21")).
		postedPayment(main, "", "2026-12-04T12:00:00Z", 50, claim("dues", "2026-12-03")).
		cardCharge("card-a", "2026-11-22", 180).
		cardCharge("card-b", "2026-11-23", 240).
		monthlyGoal(500)
	s := sc.build()
	november := paycheckByDate(t, s, "2026-11-30")
	assertMoney(t, november.BillsPaid, 50)
	assertMoney(t, november.BillsScheduled, 3963.57)
	assertMoney(t, november.BillsTotal, 4013.57)
	assertBillsSplit(t, november)
	assertMoney(t, november.Left, 45.52)
	december := paycheckByDate(t, s, "2026-12-30")
	assertMoney(t, december.BillsPaid, 0)
	assertMoney(t, december.BillsScheduled, 70)
	assertMoney(t, december.BillsTotal, 70)
	assertBillsSplit(t, december)
}

// assertBillsSplit pins the split invariant in cents: paid + scheduled
// equals the total exactly.
func assertBillsSplit(t *testing.T, paycheck types.SafeSpendingPaycheck) {
	t.Helper()
	if paycheck.BillsPaid == nil || paycheck.BillsScheduled == nil || paycheck.BillsTotal == nil {
		t.Fatalf("paycheck %s bills split unknown", paycheck.Date)
	}
	paid := int(math.Round(*paycheck.BillsPaid * 100))
	scheduled := int(math.Round(*paycheck.BillsScheduled * 100))
	total := int(math.Round(*paycheck.BillsTotal * 100))
	if paid+scheduled != total {
		t.Fatalf("paycheck %s split %d + %d != %d", paycheck.Date, paid, scheduled, total)
	}
}

// A pending hold counts as paid: its money is held, not spendable. Dues $60
// with a $60 pending hold on its Dec 10 occurrence lands in the Nov 30 paid
// bucket at its full amount while the unpaid housing stays scheduled.
func TestLedgerPendingBillCountsAsPaid(t *testing.T) {
	const main = "main"
	sc := newScenario(t).
		at("2026-12-05").
		cashPostedOnly(main, 392).
		card("card-a", 17, 275.55).
		card("card-b", 19, 0).
		observedAt(main, "2026-11-14T20:00:00Z").
		observedAt("card-a", "2026-11-17T23:59:59Z").
		observedAt("card-b", "2026-10-19T23:59:59Z").
		paycheck("salary", 7449.65, 30, main).
		billOnce("rent", "2026-11-21", 91.08, main).
		billOnce("housing", "2026-12-01", 3963.57, main).
		billOnce("dues", "2026-12-10", 60, main).
		transaction(types.Transaction{ID: "card-b-spending", Name: "card-b-spending", SourceAccountID: ptr("card-b"), Amount: fixed(2615.01), PostedTime: stamp("2026-11-17T12:00:00Z"), TransactionTime: stamp("2026-11-17T12:00:00Z"), Enabled: true, Source: "banksync"}).
		postedPayment(main, "", "2026-11-21T12:00:00Z", 91.08, claim("rent", "2026-11-21")).
		pendingPayment(main, "", "2026-12-04T12:00:00Z", 60, claim("dues", "2026-12-10")).
		cardCharge("card-a", "2026-11-22", 180).
		cardCharge("card-b", "2026-11-23", 240).
		monthlyGoal(500)
	s := sc.build()
	november := paycheckByDate(t, s, "2026-11-30")
	assertMoney(t, november.BillsPaid, 60)
	assertMoney(t, november.BillsScheduled, 3963.57)
	assertMoney(t, november.BillsTotal, 4023.57)
	assertBillsSplit(t, november)
}

func TestLedgerNovember25PaycheckCashLows(t *testing.T) {
	const main = "main"
	sc := newScenario(t).
		at("2026-11-25").
		cashPostedOnly(main, 392).
		card("card-a", 17, 275.55).
		card("card-b", 19, 0).
		observedAt(main, "2026-11-14T20:00:00Z").
		observedAt("card-a", "2026-11-17T23:59:59Z").
		observedAt("card-b", "2026-10-19T23:59:59Z").
		paycheck("salary", 7449.65, 30, main).
		billOnce("rent", "2026-11-21", 91.08, main).
		billOnce("housing", "2026-12-01", 3963.57, main).
		transaction(types.Transaction{ID: "card-b-spending", Name: "card-b-spending", SourceAccountID: ptr("card-b"), Amount: fixed(2615.01), PostedTime: stamp("2026-11-17T12:00:00Z"), TransactionTime: stamp("2026-11-17T12:00:00Z"), Enabled: true, Source: "banksync"}).
		postedPayment(main, "", "2026-11-21T12:00:00Z", 91.08, claim("rent", "2026-11-21")).
		cardCharge("card-a", "2026-11-22", 180).
		cardCharge("card-b", "2026-11-23", 240).
		monthlyGoal(500)
	s := sc.build()
	assertMoney(t, paycheckByDate(t, s, "2026-11-30").CashLow, 896.44)
	assertMoney(t, paycheckByDate(t, s, "2026-12-30").CashLow, 7926.09)
	// The per-period windows partition the dated timeline from the cash cut
	// through the horizon, so with every period known the minimum of the
	// lows equals the overall guard.
	if s.ForecastCashRoom == nil {
		t.Fatalf("guard unknown in %+v", s.Reasons)
	}
	low := *paycheckByDate(t, s, "2026-11-30").CashLow
	for _, paycheck := range s.Paychecks {
		// Browsable history predates the cash cut and carries no forward
		// low; only the received period onward partitions the timeline.
		if paycheck.Date < s.PeriodStart {
			continue
		}
		if paycheck.CashLow == nil {
			t.Fatalf("paycheck %s cash low unknown", paycheck.Date)
		}
		low = min(low, *paycheck.CashLow)
	}
	if low != *s.ForecastCashRoom {
		t.Fatalf("minimum of cash lows %.2f != guard %.2f", low, *s.ForecastCashRoom)
	}
}

// An unpriced bill unknowns every dated balance from its date on. The
// 2027-01-10 bill falls inside the Dec 30 period (2026-12-30..2027-01-29),
// so December's low and every later period's low go unknown while November's
// window, which ends before it, stays fully priced.

// paydayCutClaimedBase is the November 25 shape cut on payday 2026-11-30 with
// the salary occurrence claimed by a recorded deposit. The claim funds the
// paycheck's left at its recorded actual while dropping the inflow from the
// future-only cash timeline, so the Nov 30 window dips on dated checkpoints
// instead of bottoming at the opening:
//
//	cash available = 392 posted - 91.08 settled rent + 7,449.65 claimed salary
//	  = 7,750.57.
//	Nov 30 window [11-30..12-29]: 11-30 payoffs -2,890.56 leave 4,860.01,
//	  then the 12-01 housing bill -3,963.57 leaves 896.44, the low.
//	Dec 30 window [12-30..01-29] opens after the 12-30 salary lands: the
//	  salary +7,449.65 arrives before the 420.00 card payoffs, leaving
//	  7,926.09, the low; it does not enter on the carried 896.44.
func paydayCutClaimedBase(t *testing.T) *scenario {
	t.Helper()
	const main = "main"
	sc := newScenario(t).
		at("2026-11-30").
		cashPostedOnly(main, 392).
		card("card-a", 17, 275.55).
		card("card-b", 19, 0).
		observedAt(main, "2026-11-14T20:00:00Z").
		observedAt("card-a", "2026-11-17T23:59:59Z").
		observedAt("card-b", "2026-10-19T23:59:59Z").
		paycheck("salary", 7449.65, 30, main).
		billOnce("rent", "2026-11-21", 91.08, main).
		billOnce("housing", "2026-12-01", 3963.57, main).
		transaction(types.Transaction{ID: "card-b-spending", Name: "card-b-spending", SourceAccountID: ptr("card-b"), Amount: fixed(2615.01), PostedTime: stamp("2026-11-17T12:00:00Z"), TransactionTime: stamp("2026-11-17T12:00:00Z"), Enabled: true, Source: "banksync"}).
		postedPayment(main, "", "2026-11-21T12:00:00Z", 91.08, claim("rent", "2026-11-21")).
		cardCharge("card-a", "2026-11-22", 180).
		cardCharge("card-b", "2026-11-23", 240).
		monthlyGoal(500)
	salary := payment("salary-deposit", 7449.65, "2026-11-30T12:00:00Z")
	salary.SourceAccountID = nil
	salary.Destinations = []string{main}
	salary.Claim = &types.TransactionClaim{ScheduleID: "salary", OccurrenceDate: "2026-11-30"}
	sc.addTransaction(salary)
	return sc
}

// A later paycheck whose carried entering balance is low but whose
// post-paycheck balances stay high keeps its in-window minimum as With cash:
// the pre-paycheck carried balance is not a candidate, and income on the
// paycheck date lands before the period's own obligations. Cash available is
// 1,000.00; the Nov 30 salary +4,000.00 lands before the Dec 29 dues
// -4,500.00 leaving 500.00 entering Dec 30; the Dec 30 salary +4,000.00
// lands before the Jan 5 housing -1,000.00 leaving 3,500.00, the Dec 30
// low, above both the carried 500.00 and left (4,000.00 - 1,000.00 =
// 3,000.00, no savings goal). Carried cash is positive and the period's
// obligations fall in its window, so With cash >= left.
func TestWithCashForLaterPaycheckExcludesPrePaycheckCarriedBalance(t *testing.T) {
	const main = "main"
	sc := newScenario(t).
		at("2026-11-30").
		cash(main, 1000).
		paycheck("salary", 4000, 30, main).
		billOnce("dues", "2026-12-29", 4500, main).
		billOnce("housing", "2027-01-05", 1000, main).
		monthlyGoal(0)
	s := sc.build()
	november := paycheckByDate(t, s, "2026-11-30")
	december := paycheckByDate(t, s, "2026-12-30")
	// Entering Dec 30 is 1,000 + 4,000 - 4,500 = 500; that carried balance
	// must not cap the later window.
	if november.PeriodEnd != "2026-12-29" {
		t.Fatalf("november period end %s", november.PeriodEnd)
	}
	assertMoney(t, december.CashLow, 3500)
	if december.CashLow == nil || *december.CashLow <= 500 {
		t.Fatalf("cash low %v not above carried entering 500.00", december.CashLow)
	}
	assertMoney(t, december.Left, 3000)
	if december.CashLow == nil || december.Left == nil || *december.CashLow < *december.Left {
		t.Fatalf("cash low %v below left %v", december.CashLow, december.Left)
	}
}

// A placed cash buy debits the dated timeline on its buy date, so the owning
// period's low falls by exactly the cost: the 50.00 buy lands 11-30, the
// 12-01 checkpoint that already set the low drops from 896.44 to 846.44.
func TestLedgerPlacedCashBuyLowersItsPeriodCashLow(t *testing.T) {
	base := paydayCutClaimedBase(t).build()
	assertMoney(t, paycheckByDate(t, base, "2026-11-30").CashLow, 896.44)

	sc := paydayCutClaimedBase(t)
	sc.model.PlannedPurchases = []types.PlannedPurchase{{ID: "gift", Name: "gift", FundingAccountID: ptr("main"), Cost: 50, EarliestDate: "2026-11-30", Enabled: true, Priority: 0}}
	s := sc.build()
	bought := findPurchase(s, "gift")
	if bought.Status != purchaseStatusPlaced {
		t.Fatalf("gift %+v", bought)
	}
	if bought.BuyDate == nil || *bought.BuyDate != "2026-11-30" || bought.PaycheckDate == nil || *bought.PaycheckDate != "2026-11-30" {
		t.Fatalf("gift placement %+v", bought)
	}
	november := paycheckByDate(t, s, "2026-11-30")
	assertMoney(t, november.PurchasesTotal, 50)
	assertMoney(t, november.CashLow, 846.44)
}

// Save-over-time draws reduce left on the paychecks that set money aside but
// never enter the dated timeline: only the covering buy debits it. The 800.00
// set-asides land on Dec 30 and later paychecks (Nov 30 cannot spare 800.00
// from 95.52), so the November and December lows stay exactly where the
// no-purchase baseline put them while December's left carries its draw.
func TestLedgerSetAsideLeavesSettingAsidePeriodsCashLowUnchanged(t *testing.T) {
	sc := paydayCutClaimedBase(t)
	sc.model.PlannedPurchases = []types.PlannedPurchase{{ID: "laptop", Name: "laptop", FundingAccountID: ptr("main"), Cost: 2400, EarliestDate: "2026-11-30", Enabled: true, Priority: 0, SetAsidePerPaycheck: ptr(800.0)}}
	s := sc.build()
	saving := findPurchase(s, "laptop")
	if saving.Status != purchaseStatusSaving && saving.Status != purchaseStatusPlaced {
		t.Fatalf("laptop %+v", saving)
	}
	assertMoney(t, paycheckByDate(t, s, "2026-11-30").CashLow, 896.44)
	assertMoney(t, paycheckByDate(t, s, "2026-12-30").CashLow, 7926.09)
	december := paycheckByDate(t, s, "2026-12-30")
	if got := purchaseOn(s, "laptop", purchaseKindSetAside); got != 2400 {
		t.Fatalf("set-asides total %v", got)
	}
	if len(december.Purchases) != 1 || december.Purchases[0].Amount != 800 || december.Purchases[0].Kind != purchaseKindSetAside {
		t.Fatalf("december purchases %+v", december.Purchases)
	}
	assertMoney(t, december.Left, 5729.65)
}

func TestLedgerUnknownBillNullsCashLowFromItsPeriodOn(t *testing.T) {
	const main = "main"
	sc := newScenario(t).
		at("2026-11-25").
		cashPostedOnly(main, 392).
		card("card-a", 17, 275.55).
		card("card-b", 19, 0).
		observedAt(main, "2026-11-14T20:00:00Z").
		observedAt("card-a", "2026-11-17T23:59:59Z").
		observedAt("card-b", "2026-10-19T23:59:59Z").
		paycheck("salary", 7449.65, 30, main).
		billOnce("rent", "2026-11-21", 91.08, main).
		billOnce("housing", "2026-12-01", 3963.57, main).
		billUnknownAmount("mystery", "2027-01-10", main).
		transaction(types.Transaction{ID: "card-b-spending", Name: "card-b-spending", SourceAccountID: ptr("card-b"), Amount: fixed(2615.01), PostedTime: stamp("2026-11-17T12:00:00Z"), TransactionTime: stamp("2026-11-17T12:00:00Z"), Enabled: true, Source: "banksync"}).
		postedPayment(main, "", "2026-11-21T12:00:00Z", 91.08, claim("rent", "2026-11-21")).
		cardCharge("card-a", "2026-11-22", 180).
		cardCharge("card-b", "2026-11-23", 240).
		monthlyGoal(500)
	s := sc.build()
	// An unpriced event unknowns every balance from its date on, so every
	// paycheck whose window reaches it loses its low while earlier windows
	// stay known. Browsable history predates the cash cut and carries no
	// forward low, so it stays out of this window check.
	for _, paycheck := range s.Paychecks {
		if paycheck.Date < s.PeriodStart {
			continue
		}
		if paycheck.PeriodEnd < "2027-01-10" {
			if paycheck.CashLow == nil {
				t.Fatalf("paycheck %s cash low unknown, want known", paycheck.Date)
			}
			continue
		}
		if paycheck.CashLow != nil {
			t.Fatalf("paycheck %s cash low %.2f, want unknown", paycheck.Date, *paycheck.CashLow)
		}
	}
	assertMoney(t, paycheckByDate(t, s, "2026-11-30").CashLow, 896.44)
}

// A card with no balance observation at all leaves the left of the paycheck
// its statements map to null, naming the missing balance. The bill split
// stays known: only the unknown statement blocks the totals.
func TestLedgerCardWithoutObservationLeavesLeftNull(t *testing.T) {
	sc := newScenario(t).at(situationCut).cash("main", 1000).paycheck("salary", 4000, 30, "main")
	sc.model.Accounts = append(sc.model.Accounts, types.Account{ID: "ghost", Name: "Ghost", Kind: types.AccountKindCreditCard, Enabled: true, StatementClosingDay: intDay(19)})
	sc.cardIDs = append(sc.cardIDs, "ghost")
	s := sc.build()
	if !hasReason(s, ReasonStatementBalanceUnavailable) {
		t.Fatalf("missing statement-balance-unavailable %+v", s.Reasons)
	}
	received := paycheckByDate(t, s, "2026-10-30")
	if received.Left != nil {
		t.Fatalf("unknown statement left a precise left %+v", received.Left)
	}
	assertMoney(t, received.BillsTotal, 0)
	assertMoney(t, received.BillsPaid, 0)
	assertMoney(t, received.BillsScheduled, 0)
	upcoming := paycheckByDate(t, s, "2026-11-30")
	assertMoney(t, upcoming.Left, 4000)
}

// On payday itself the cash check counts the arriving paycheck, like the
// dated timeline does: the 11-30 paycheck lands before that day's payments.
// Spare is cash plus today's paycheck minus the dues.
func TestLedgerPaydayCountsTodaysPaycheckInSpare(t *testing.T) {
	const main = "main"
	sc := newScenario(t).
		at("2026-11-30").
		cashPostedOnly(main, 392).
		card("card-a", 17, 275.55).
		card("card-b", 19, 0).
		observedAt(main, "2026-11-14T20:00:00Z").
		observedAt("card-a", "2026-11-17T23:59:59Z").
		observedAt("card-b", "2026-10-19T23:59:59Z").
		paycheck("salary", 7449.65, 30, main).
		billOnce("rent", "2026-11-21", 91.08, main).
		billOnce("housing", "2026-12-01", 3963.57, main).
		transaction(types.Transaction{ID: "card-b-spending", Name: "card-b-spending", SourceAccountID: ptr("card-b"), Amount: fixed(2615.01), PostedTime: stamp("2026-11-17T12:00:00Z"), TransactionTime: stamp("2026-11-17T12:00:00Z"), Enabled: true, Source: "banksync"}).
		monthlyGoal(500)
	s := sc.build()
	if len(s.Reasons) != 0 {
		t.Fatalf("reasons %+v", s.Reasons)
	}
	assertMoney(t, s.Cash.Available, 392)
	assertMoney(t, s.Cash.PaycheckToday, 7449.65)
	assertMoney(t, s.Cash.DueBeforeNextPaycheck, 6854.13)
	assertMoney(t, s.Cash.Spare, 987.52)
}

// A posted deposit claiming today's paycheck is already in cash, so it is
// not counted again: paycheckToday stays null and spare is computed from
// the cash that includes the deposit, to the same total.
func TestLedgerPostedTodayPaycheckIsNotCountedTwice(t *testing.T) {
	const main = "main"
	sc := newScenario(t).
		at("2026-11-30").
		cashPostedOnly(main, 392).
		card("card-a", 17, 275.55).
		card("card-b", 19, 0).
		observedAt(main, "2026-11-14T20:00:00Z").
		observedAt("card-a", "2026-11-17T23:59:59Z").
		observedAt("card-b", "2026-10-19T23:59:59Z").
		paycheck("salary", 7449.65, 30, main).
		billOnce("rent", "2026-11-21", 91.08, main).
		billOnce("housing", "2026-12-01", 3963.57, main).
		transaction(types.Transaction{ID: "card-b-spending", Name: "card-b-spending", SourceAccountID: ptr("card-b"), Amount: fixed(2615.01), PostedTime: stamp("2026-11-17T12:00:00Z"), TransactionTime: stamp("2026-11-17T12:00:00Z"), Enabled: true, Source: "banksync"}).
		postedPayment("", main, "2026-11-30T09:00:00Z", 7449.65, claim("salary", "2026-11-30")).
		monthlyGoal(500)
	s := sc.build()
	assertMoney(t, s.Cash.Available, 7841.65)
	if s.Cash.PaycheckToday != nil {
		t.Fatalf("claimed paycheck counted twice: %v", *s.Cash.PaycheckToday)
	}
	assertMoney(t, s.Cash.DueBeforeNextPaycheck, 6854.13)
	assertMoney(t, s.Cash.Spare, 987.52)
	if len(s.Paychecks) == 0 || s.Paychecks[0].Amount == nil || *s.Paychecks[0].Amount != 7449.65 {
		t.Fatalf("paycheck lost its recorded actual %+v", s.Paychecks)
	}
}
