package safespending

import (
	"slices"
	"testing"

	"github.com/simhozebs/net-worth-estimator/backend/internal/domain"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

const paydayCut = "2026-11-15T12:00:00Z"

func paydayFixture() (*types.FinancialModel, *types.SafeSpendingSettings) {
	model := baseModel()
	model.Checkpoints[0] = types.Checkpoint{AccountID: "checking", Balance: 900, AvailableBalance: ptr(900.0), ObservedAt: stamp("2026-11-14T20:00:00Z")}
	model.Accounts = append(model.Accounts,
		types.Account{ID: "card-a", Name: "Card A", Kind: types.AccountKindCreditCard, Enabled: true, StatementClosingDay: 19},
		types.Account{ID: "card-b", Name: "Card B", Kind: types.AccountKindCreditCard, Enabled: true, StatementClosingDay: 19},
	)
	model.Checkpoints = append(model.Checkpoints,
		types.Checkpoint{AccountID: "card-a", Balance: -500, ObservedAt: domain.DayCloseUnix("2026-10-19")},
		types.Checkpoint{AccountID: "card-b", Balance: -150, ObservedAt: domain.DayCloseUnix("2026-10-19")},
	)
	model.Schedules = []types.Schedule{
		bill("rent", "2026-11-20", 250),
		{ID: "salary", Name: "salary", Destinations: []string{"checking"}, Amount: fixed(400), Recurrence: types.Recurrence{Unit: types.RecurrenceMonth, Interval: 1, MonthlyMode: types.RecurrenceMonthlyByDate}, StartDate: "2026-11-30", Enabled: true},
	}
	model.Schedules[0].EndDate = ptr("2026-11-20")
	settings := &types.SafeSpendingSettings{
		AccountIDs:         []string{"card-a", "card-b"},
		SpendingAccountIDs: []string{"checking"},
		IncomeScheduleIDs:  []string{"salary"},
		TransactionIDs:     []string{"rent"},
	}
	return model, settings
}

func statementAmount(t *testing.T, summary types.SafeSpendingSummary, accountID, kind, closingDate string) *float64 {
	t.Helper()
	for _, statement := range summary.Statements {
		if statement.AccountID == accountID && statement.Kind == kind && statement.ClosingDate == closingDate {
			return statement.Amount
		}
	}
	t.Fatalf("statement %s %s %s missing in %+v", accountID, kind, closingDate, summary.Statements)
	return nil
}

func statementTotal(t *testing.T, summary types.SafeSpendingSummary, accountID string) float64 {
	t.Helper()
	total := 0.0
	for _, statement := range summary.Statements {
		if statement.AccountID == accountID && statement.Amount != nil {
			total += *statement.Amount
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
			model.Accounts[i].StatementClosingDay = day
			return
		}
	}
	t.Fatalf("account %s missing", accountID)
}

// A missing card observation stays a null statement row. The near-term cash
// read and its dated bill ledger survive the gap.
func TestUncertainStatementKeepsKnownCashAndBills(t *testing.T) {
	model, settings := paydayFixture()
	model.Checkpoints = model.Checkpoints[:2] // drop card-b's closing observation
	summary := BuildAtCut(model, settings, stamp(paydayCut))
	assertMoney(t, summary.CheckingAvailable, 900)
	assertMoney(t, summary.SafeToSpend, 650)
	if len(summary.Bills) != 1 || len(summary.Statements) == 0 {
		t.Fatalf("known obligations hidden %+v %+v", summary.Bills, summary.Statements)
	}
	assertMoney(t, statementAmount(t, summary, "card-a", "closed", "2026-10-19"), 500)
	if statementAmount(t, summary, "card-b", "estimated", "2026-11-19") != nil {
		t.Fatal("purchases invented an unobserved statement balance")
	}
}

func TestClosedStatementAppliesChargesBetweenCheckpointAndClose(t *testing.T) {
	model, settings := paydayFixture()
	for i := range model.Checkpoints {
		if model.Checkpoints[i].AccountID == "card-a" {
			model.Checkpoints[i].ObservedAt = domain.DayCloseUnix("2026-10-01")
		}
	}
	charge := payment("card-purchase", 150, "2026-10-10T10:00:00Z")
	charge.SourceAccountID = ptr("card-a")
	charge.Destinations = nil
	model.Transactions = []types.Transaction{charge}
	summary := BuildAtCut(model, settings, stamp(paydayCut))
	assertMoney(t, statementAmount(t, summary, "card-a", "closed", "2026-10-19"), 650)
}

func TestCloseDayObservationAfterCutIsNotEvidence(t *testing.T) {
	model, settings := paydayFixture()
	model.Checkpoints = append(model.Checkpoints, types.Checkpoint{AccountID: "card-a", Balance: -9999, ObservedAt: stamp("2026-11-19T20:00:00Z")})
	summary := BuildAtCut(model, settings, stamp("2026-11-19T12:00:00Z"))
	for _, statement := range summary.Statements {
		if statement.Amount != nil && *statement.Amount == 9999 {
			t.Fatalf("observation after cut used as statement balance %+v", statement)
		}
		if statement.ClosingDate == "2026-11-19" && statement.Kind != "estimated" {
			t.Fatalf("close day before cut ended treated as closed %+v", statement)
		}
	}
}

func TestStatementEstimateIncludesRecordedActivityAndDedupesClaims(t *testing.T) {
	model, settings := paydayFixture()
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
	summary := BuildAtCut(model, settings, stamp(paydayCut))
	assertMoney(t, statementAmount(t, summary, "card-a", "estimated", "2026-11-19"), 100)
	for _, bill := range summary.Bills {
		if bill.ScheduleID != nil && *bill.ScheduleID == "scheduled-charge" {
			t.Fatalf("card charge entered cash bills %+v", bill)
		}
	}
}

func TestRefundBeforeChargeInUnorderedRowsGivesSameNet(t *testing.T) {
	model, settings := paydayFixture()
	charge := payment("late-purchase", 75, "2026-11-10T10:00:00Z")
	charge.SourceAccountID = ptr("card-a")
	charge.Destinations = nil
	refund := payment("early-refund", 25, "2026-11-14T10:00:00Z")
	refund.SourceAccountID = nil
	refund.Destinations = []string{"card-a"}
	model.Transactions = []types.Transaction{refund, charge}
	summary := BuildAtCut(model, settings, stamp(paydayCut))
	assertMoney(t, statementAmount(t, summary, "card-a", "estimated", "2026-11-19"), 50)
}

func TestPaymentFromUnselectedCashAccountSettlesDebt(t *testing.T) {
	model, settings := paydayFixture()
	model.Accounts = append(model.Accounts, types.Account{ID: "savings", Name: "Savings", Kind: types.AccountKindCash, Enabled: true})
	model.Checkpoints = append(model.Checkpoints, types.Checkpoint{AccountID: "savings", Balance: 1000, AvailableBalance: ptr(1000.0), ObservedAt: stamp("2026-11-14T20:00:00Z")})
	settlement := payment("savings-payment", 200, "2026-11-14T21:00:00Z")
	settlement.SourceAccountID = ptr("savings")
	settlement.Destinations = []string{"card-a"}
	model.Transactions = []types.Transaction{settlement}
	summary := BuildAtCut(model, settings, stamp(paydayCut))
	assertMoney(t, statementAmount(t, summary, "card-a", "closed", "2026-10-19"), 500)
}

func TestSplitRoutingLeavesStatementEstimateUnknown(t *testing.T) {
	model, settings := paydayFixture()
	split := payment("split", 200, "2026-11-14T21:00:00Z")
	split.Destinations = []string{"card-a", "card-b"}
	model.Transactions = []types.Transaction{split}
	summary := BuildAtCut(model, settings, stamp(paydayCut))
	for _, card := range []string{"card-a", "card-b"} {
		if statementAmount(t, summary, card, "estimated", "2026-11-19") != nil {
			t.Fatalf("ambiguous split priced %s estimate %+v", card, summary.Statements)
		}
	}
}

func TestSelectedDebtAccountNeedsNoPaymentTerms(t *testing.T) {
	model, settings := paydayFixture()
	model.PaymentTerms = nil
	settings.AccountIDs = []string{"card-a"}
	summary := BuildAtCut(model, settings, stamp(paydayCut))
	if len(summary.Statements) != 2 {
		t.Fatalf("card without terms produced no ledger %+v", summary.Statements)
	}
	for i := range model.Accounts {
		if model.Accounts[i].ID == "card-a" {
			model.Accounts[i].StatementClosingDay = 0
		}
	}
	summary = BuildAtCut(model, settings, stamp(paydayCut))
	if dates := []string{summary.Statements[0].ClosingDate, summary.Statements[1].ClosingDate}; dates[0] != "2026-10-19" || dates[1] != "2026-11-19" {
		t.Fatalf("default closing day not applied %v", dates)
	}
}

func TestNullCardSelectionUsesDeclaredCreditCards(t *testing.T) {
	model, settings := paydayFixture()
	settings.AccountIDs = nil
	model.Accounts = append(model.Accounts,
		types.Account{ID: "prime_card", Name: "Prime", Kind: types.AccountKindCreditCard, Enabled: true, StatementClosingDay: 19},
		types.Account{ID: "loan-other", Kind: types.AccountKindDebt, Enabled: true},
	)
	model.Checkpoints = append(model.Checkpoints, types.Checkpoint{AccountID: "prime_card", Balance: -50, ObservedAt: domain.DayCloseUnix("2026-10-19")})
	summary := BuildAtCut(model, settings, stamp(paydayCut))
	// A null selection tracks every declared credit card and nothing else:
	// no suffix heuristic and no generic debt fallback.
	want := map[string]bool{"card-a": true, "card-b": true, "prime_card": true}
	seen := map[string]bool{}
	for _, statement := range summary.Statements {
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
	model, settings := paydayFixture()
	settings.AccountIDs = []string{}
	summary := BuildAtCut(model, settings, stamp(paydayCut))
	if len(summary.Statements) != 0 {
		t.Fatalf("empty selection selected all cards %+v", summary.Statements)
	}
	settings.AccountIDs = []string{"missing"}
	summary = BuildAtCut(model, settings, stamp(paydayCut))
	if len(summary.Statements) != 0 {
		t.Fatalf("stale selection selected cards %+v", summary.Statements)
	}
	settings.AccountIDs = nil
	summary = BuildAtCut(model, settings, stamp(paydayCut))
	if len(summary.Statements) != 4 {
		t.Fatalf("null selection did not select all cards %+v", summary.Statements)
	}
}

func TestExplicitSelectionRequiresDeclaredCreditCard(t *testing.T) {
	model, settings := paydayFixture()
	model.Accounts = append(model.Accounts,
		types.Account{ID: "synced_card", Name: "Synced card", Kind: types.AccountKindCreditCard,
			Enabled: true, StatementClosingDay: 19},
		types.Account{ID: "cash_account", Kind: types.AccountKindCash, Enabled: true},
	)
	model.Checkpoints = append(model.Checkpoints, types.Checkpoint{
		AccountID: "synced_card", Balance: -75,
		ObservedAt: domain.DayCloseUnix("2026-10-19"),
	})
	settings.AccountIDs = []string{"synced_card", "cash_account"}
	summary := BuildAtCut(model, settings, stamp(paydayCut))
	if len(summary.Statements) == 0 {
		t.Fatalf("explicit declared card produced no statements %+v", summary)
	}
	for _, statement := range summary.Statements {
		if statement.AccountID != "synced_card" {
			t.Fatalf("explicit selection included an account that is not a declared card %+v", statement)
		}
	}
}

func TestCardToCardTransferFollowsBalanceApplication(t *testing.T) {
	model, settings := paydayFixture()
	model.Accounts = append(model.Accounts,
		types.Account{ID: "cash-card-x", Name: "Card X", Kind: types.AccountKindCreditCard, Enabled: true, StatementClosingDay: 19},
		types.Account{ID: "cash-card-y", Name: "Card Y", Kind: types.AccountKindCreditCard, Enabled: true, StatementClosingDay: 19},
	)
	closeAt := domain.DayCloseUnix("2026-10-19")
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
	settings.AccountIDs = []string{"cash-card-x", "cash-card-y"}
	summary := BuildAtCut(model, settings, stamp(paydayCut))
	// cashDelta moves 100 from the source balance to the destination. With
	// debt = max(0, -balance) the source owes 200 and the destination is paid.
	assertMoney(t, statementAmount(t, summary, "cash-card-x", "closed", "2026-10-19"), 100)
	assertMoney(t, statementAmount(t, summary, "cash-card-x", "estimated", "2026-11-19"), 100)
	assertMoney(t, statementAmount(t, summary, "cash-card-y", "closed", "2026-10-19"), 100)
	assertMoney(t, summary.CheckingAvailable, 900)
}

func TestIntercardTransferAppliesDatedLegsWithoutCashOutflow(t *testing.T) {
	model, settings := paydayFixture()
	transferAt := stamp("2026-11-10T10:00:00Z")
	model.Transactions = []types.Transaction{{
		ID: "transfer", Name: "transfer", SourceAccountID: ptr("card-a"),
		Destinations: []string{"card-b"}, Amount: fixed(50),
		TransactionTime: transferAt, PostedTime: transferAt,
		Enabled: true, Source: "user",
	}}
	summary := BuildAtCut(model, settings, stamp(paydayCut))
	assertMoney(t, statementAmount(t, summary, "card-a", "closed", "2026-10-19"), 500)
	assertMoney(t, statementAmount(t, summary, "card-a", "estimated", "2026-11-19"), 50)
	assertMoney(t, statementAmount(t, summary, "card-b", "closed", "2026-10-19"), 150)
	if got := statementTotal(t, summary, "card-a"); got != 550 {
		t.Fatalf("card A statement rows %v, want 550", got)
	}
	if got := statementTotal(t, summary, "card-b"); got != 150 {
		t.Fatalf("card B statement rows %v, want billed 150", got)
	}
	assertMoney(t, summary.CheckingAvailable, 900)
}

func TestIntercardTransferAcrossDifferentCloseDates(t *testing.T) {
	model, settings := paydayFixture()
	setCardClosingDay(t, model, "card-a", 19)
	setCardClosingDay(t, model, "card-b", 5)
	setCardCheckpoint(t, model, "card-a", -500, domain.DayCloseUnix("2026-10-19"))
	setCardCheckpoint(t, model, "card-b", -100, domain.DayCloseUnix("2026-11-05"))
	transferAt := stamp("2026-11-10T10:00:00Z")
	model.Transactions = []types.Transaction{{
		ID: "transfer", Name: "transfer", SourceAccountID: ptr("card-a"),
		Destinations: []string{"card-b"}, Amount: fixed(50),
		TransactionTime: transferAt, PostedTime: transferAt,
		Enabled: true, Source: "user",
	}}
	summary := BuildAtCut(model, settings, stamp(paydayCut))
	assertMoney(t, statementAmount(t, summary, "card-a", "closed", "2026-10-19"), 500)
	assertMoney(t, statementAmount(t, summary, "card-a", "estimated", "2026-11-19"), 50)
	assertMoney(t, statementAmount(t, summary, "card-b", "closed", "2026-11-05"), 100)
	if got := statementTotal(t, summary, "card-a"); got != 550 {
		t.Fatalf("card A statement rows %v, want 550", got)
	}
	if got := statementTotal(t, summary, "card-b"); got != 100 {
		t.Fatalf("card B statement rows %v, want billed 100", got)
	}
	assertMoney(t, summary.CheckingAvailable, 900)
}

func TestScheduledIntercardTransferMatchesClaimedTransfer(t *testing.T) {
	model, settings := paydayFixture()
	model.Schedules = append(model.Schedules, types.Schedule{
		ID: "balance-transfer", Name: "balance transfer", SourceAccountID: ptr("card-a"),
		Destinations: []string{"card-b"}, Amount: fixed(50),
		Recurrence: types.Recurrence{Unit: types.RecurrenceMonth, Interval: 1, MonthlyMode: types.RecurrenceMonthlyByDate},
		StartDate:  "2026-11-10", Enabled: true,
	})
	projected := BuildAtCut(model, settings, stamp(paydayCut))
	assertMoney(t, statementAmount(t, projected, "card-a", "closed", "2026-10-19"), 500)
	assertMoney(t, statementAmount(t, projected, "card-a", "estimated", "2026-11-19"), 50)
	assertMoney(t, statementAmount(t, projected, "card-b", "closed", "2026-10-19"), 150)

	claimed := payment("claimed-transfer", 50, "2026-11-10T10:00:00Z")
	claimed.SourceAccountID = ptr("card-a")
	claimed.Destinations = []string{"card-b"}
	claimed.Claim = &types.TransactionClaim{ScheduleID: "balance-transfer", OccurrenceDate: "2026-11-10"}
	model.Transactions = []types.Transaction{claimed}
	recorded := BuildAtCut(model, settings, stamp(paydayCut))
	assertMoney(t, statementAmount(t, recorded, "card-a", "closed", "2026-10-19"), 500)
	assertMoney(t, statementAmount(t, recorded, "card-a", "estimated", "2026-11-19"), 50)
	assertMoney(t, statementAmount(t, recorded, "card-b", "closed", "2026-10-19"), 150)
}

func TestSplitIntercardTransferLeavesEstimateUnknownAndKeepsBills(t *testing.T) {
	model, settings := paydayFixture()
	model.Accounts = append(model.Accounts, types.Account{ID: "card-c", Name: "Card C", Kind: types.AccountKindCreditCard, Enabled: true, StatementClosingDay: 19})
	model.Checkpoints = append(model.Checkpoints, types.Checkpoint{AccountID: "card-c", Balance: -75, ObservedAt: domain.DayCloseUnix("2026-10-19")})
	settings.AccountIDs = []string{"card-a", "card-b", "card-c"}
	transferAt := stamp("2026-11-10T10:00:00Z")
	model.Transactions = []types.Transaction{{
		ID: "split-transfer", Name: "split transfer", SourceAccountID: ptr("card-a"),
		Destinations: []string{"card-b", "card-c"}, Amount: fixed(50),
		TransactionTime: transferAt, PostedTime: transferAt,
		Enabled: true, Source: "user",
	}}
	summary := BuildAtCut(model, settings, stamp(paydayCut))
	for _, card := range []string{"card-a", "card-b", "card-c"} {
		if statementAmount(t, summary, card, "estimated", "2026-11-19") != nil {
			t.Fatalf("unallocatable split priced %s estimate %+v", card, summary.Statements)
		}
	}
	if len(summary.Bills) != 1 || len(summary.Statements) == 0 {
		t.Fatalf("known obligations or statements hidden %+v %+v", summary.Bills, summary.Statements)
	}
}

// A posted settlement clears a bill only when it claims that exact occurrence
// by the evidence cut. A claim naming an occurrence outside the near-term
// window leaves the current bill expected.
func TestBillSettlementRequiresExactClaimByEvidenceCut(t *testing.T) {
	for _, tc := range []struct {
		name      string
		claimDate string
		status    string
	}{
		{name: "exact occurrence", claimDate: "2026-11-20", status: "paid"},
		{name: "earlier occurrence", claimDate: "2026-10-20", status: "unpaid"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			model, settings := paydayFixture()
			model.Schedules[0].StartDate = "2026-10-20"
			actual := payment("rent-actual", 250, "2026-11-14T19:00:00Z")
			actual.Claim = &types.TransactionClaim{ScheduleID: "rent", OccurrenceDate: tc.claimDate}
			model.Transactions = []types.Transaction{actual}

			summary := BuildAtCut(model, settings, stamp(paydayCut))
			if len(summary.Bills) != 1 || summary.Bills[0].Date != "2026-11-20" || summary.Bills[0].Status != tc.status {
				t.Fatalf("ledger %+v, want one 11-20 bill with status %s", summary.Bills, tc.status)
			}
			if tc.status == "paid" {
				if summary.Bills[0].TransactionID == nil || *summary.Bills[0].TransactionID != actual.ID {
					t.Fatalf("settled bill lost its claim %+v", summary.Bills[0])
				}
				assertMoney(t, summary.SafeToSpend, 900)
			} else {
				if summary.Bills[0].TransactionID != nil {
					t.Fatalf("wrong-cycle claim settled the bill %+v", summary.Bills[0])
				}
				assertMoney(t, summary.SafeToSpend, 650)
			}
			assertMoney(t, summary.CheckingAvailable, 900)
		})
	}
}

// A real pending authorization claims its exact occurrence without a second
// cash deduction or a confirmed payment. Cash rules gate hold coverage.
func TestRealPendingClaimIsUnconfirmedAndCashRulesOwnTheHold(t *testing.T) {
	for _, afterObservation := range []bool{false, true} {
		t.Run(map[bool]string{false: "before-observation", true: "after-observation"}[afterObservation], func(t *testing.T) {
			model, settings := paydayFixture()
			model.Checkpoints[0].Balance = 1150
			at := "2026-11-14T19:00:00Z"
			if afterObservation {
				at = "2026-11-15T09:00:00Z"
			}
			hold := payment("rent-hold", 250, at)
			hold.Pending = true
			hold.Claim = &types.TransactionClaim{ScheduleID: "rent", OccurrenceDate: "2026-11-20"}
			model.Transactions = []types.Transaction{hold}

			summary := BuildAtCut(model, settings, stamp(paydayCut))
			if len(summary.Bills) != 1 || summary.Bills[0].Status != "pending" {
				t.Fatalf("pending claim lost its evidence %+v", summary.Bills)
			}
			if afterObservation {
				if summary.Status != "uncertain" || summary.CheckingAvailable != nil || summary.SafeToSpend != nil {
					t.Fatalf("uncovered hold wrongly presented as exact %+v", summary)
				}
			} else {
				if summary.Status != "available" {
					t.Fatalf("covered hold changed the gate %+v", summary)
				}
				assertMoney(t, summary.CheckingAvailable, 900)
				assertMoney(t, summary.SafeToSpend, 900)
			}
		})
	}
}

func TestPendingBillWithZeroOrInsufficientObservedHoldGapLeavesCashUnknown(t *testing.T) {
	for _, balance := range []float64{900, 1149} {
		model, settings := paydayFixture()
		model.Checkpoints[0].Balance = balance
		hold := payment("uncovered-hold", 250, "2026-11-14T19:00:00Z")
		hold.Pending = true
		hold.Claim = &types.TransactionClaim{ScheduleID: "rent", OccurrenceDate: "2026-11-20"}
		model.Transactions = []types.Transaction{hold}

		s := BuildAtCut(model, settings, stamp(paydayCut))
		if s.CheckingAvailable != nil || s.SafeToSpend != nil || !slices.Contains(s.Reasons, ReasonPendingHoldCoverageUnknown) {
			t.Fatalf("treated a hold without sufficient gap as free cash: %+v", s)
		}
		if len(s.Bills) != 1 || s.Bills[0].Status != "pending" {
			t.Fatalf("pending bill evidence %+v", s.Bills)
		}
	}
}

// An observation on the bill's own date neither confirms nor denies payment.
// The unclaimed bill stays expected, priced and reserved once.
func TestSameDayObservationKeepsBillExpectedAndPriced(t *testing.T) {
	model, settings := paydayFixture()
	model.Schedules[0].StartDate = "2026-11-15"
	model.Checkpoints[0] = types.Checkpoint{AccountID: "checking", Balance: 900, AvailableBalance: ptr(900.0), ObservedAt: stamp("2026-11-15T08:00:00Z")}
	summary := BuildAtCut(model, settings, stamp(paydayCut))
	if len(summary.Bills) != 1 || summary.Bills[0].Status != "unpaid" {
		t.Fatalf("same-day observation changed the bill %+v", summary.Bills)
	}
	assertMoney(t, summary.Bills[0].Amount, 250)
	if summary.Status != "available" || len(summary.Reasons) != 0 {
		t.Fatalf("same-day observation made the read uncertain %+v", summary)
	}
	assertMoney(t, summary.CheckingAvailable, 900)
	assertMoney(t, summary.SafeToSpend, 650)

	actual := payment("rent-actual", 250, "2026-11-15T09:00:00Z")
	actual.Claim = &types.TransactionClaim{ScheduleID: "rent", OccurrenceDate: "2026-11-15"}
	model.Transactions = []types.Transaction{actual}
	summary = BuildAtCut(model, settings, stamp(paydayCut))
	if len(summary.Bills) != 1 || summary.Bills[0].Status != "paid" || len(summary.Reasons) != 0 {
		t.Fatalf("claim did not settle the same-day bill %+v", summary)
	}
	assertMoney(t, summary.CheckingAvailable, 650)
	assertMoney(t, summary.SafeToSpend, 650)
}

// A claimed bill keeps its ledger row and amount but is not deducted from cash
// a second time through the near-term subtotal.
func TestClaimedBillAmountIsNotDeductedTwice(t *testing.T) {
	model, settings := paydayFixture()
	base := BuildAtCut(model, settings, stamp(paydayCut))
	assertMoney(t, base.CheckingAvailable, 900)
	assertMoney(t, base.SafeToSpend, 650)

	actual := payment("rent-actual", 250, "2026-11-14T19:00:00Z")
	actual.Claim = &types.TransactionClaim{ScheduleID: "rent", OccurrenceDate: "2026-11-20"}
	model.Transactions = []types.Transaction{actual}
	settled := BuildAtCut(model, settings, stamp(paydayCut))
	assertMoney(t, settled.CheckingAvailable, 900)
	assertMoney(t, settled.SafeToSpend, 900)
	if len(settled.Bills) != 1 || settled.Bills[0].Status != "paid" || settled.Bills[0].Amount == nil || *settled.Bills[0].Amount != 250 {
		t.Fatalf("settled bill ledger %+v", settled.Bills)
	}
}
