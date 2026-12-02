package safespending

import (
	"testing"

	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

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
	sc.model.Accounts = append(sc.model.Accounts, types.Account{ID: "ghost", Name: "Ghost", Kind: types.AccountKindCreditCard, Enabled: true, StatementClosingDay: 19})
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
	// The received paycheck has no live statement feeding it, so only the
	// upcoming left is published.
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
	assertMoney(t, unlinked.StillToPayThisPeriod, 0)

	linked := newScenario(t).at(situationCut).cash("main", 1000).paycheck("salary", 4000, 30, "main").
		observedAt("main", "2026-11-14T20:00:00Z").
		billOnce("old", "2026-10-15", 120, "main").
		pendingPayment("main", "", "2026-11-16T09:00:00Z", 120, claim("old", "2026-10-15")).build()
	if len(linked.Bills) != 1 || linked.Bills[0].Status != "pending" {
		t.Fatalf("linked overdue bill missing %+v", linked.Bills)
	}
	assertMoney(t, linked.StillToPayThisPeriod, 120)
	assertMoney(t, linked.Cash.Spare, 880)
}

// The savings goal applies once per paycheck: with a $500 goal and no other
// dues, every priced paycheck leaves paycheck minus goal.
func TestLedgerSavingsGoalAppliesPerPaycheck(t *testing.T) {
	s := newScenario(t).at(situationCut).cash("main", 1000).paycheck("salary", 4000, 30, "main").
		settings(func(s *types.SafeSpendingSettings) { s.SavingsTarget = 500 }).build()
	// The received paycheck has no live statement feeding it, so only the
	// upcoming left is published, reduced by its own goal.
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
	s := BuildAtCut(model, settings, stamp(paydayCut))
	first := paycheckByDate(t, s, "2026-11-30")
	assertMoney(t, first.Left, 400)
	// Pre-ledger payoffs ($500 + $150) are due before the 11-30 next
	// paycheck, and the rent between the cut and the first paycheck joins
	// them in the cash check with no exact claim.
	assertMoney(t, s.Cash.Available, 900)
	if s.Cash.NextPaycheck == nil || *s.Cash.NextPaycheck != "2026-11-30" {
		t.Fatalf("cash nextPaycheck %v", s.Cash.NextPaycheck)
	}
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
		settings(func(s *types.SafeSpendingSettings) { s.SavingsTarget = 500 })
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

// A card with no balance observation at all leaves the left of the paycheck
// its statements map to null, naming the missing balance.
func TestLedgerCardWithoutObservationLeavesLeftNull(t *testing.T) {
	sc := newScenario(t).at(situationCut).cash("main", 1000).paycheck("salary", 4000, 30, "main")
	sc.model.Accounts = append(sc.model.Accounts, types.Account{ID: "ghost", Name: "Ghost", Kind: types.AccountKindCreditCard, Enabled: true, StatementClosingDay: 19})
	sc.cardIDs = append(sc.cardIDs, "ghost")
	s := sc.build()
	if !hasReason(s, ReasonStatementBalanceUnavailable) {
		t.Fatalf("missing statement-balance-unavailable %+v", s.Reasons)
	}
	received := paycheckByDate(t, s, "2026-10-30")
	if received.Left != nil {
		t.Fatalf("unknown statement left a precise left %+v", received.Left)
	}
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
		settings(func(s *types.SafeSpendingSettings) { s.SavingsTarget = 500 })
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
		settings(func(s *types.SafeSpendingSettings) { s.SavingsTarget = 500 })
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
