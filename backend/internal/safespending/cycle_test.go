package safespending

import (
	"fmt"
	"math"
	"slices"
	"testing"

	"github.com/simhozebs/net-worth-estimator/backend/internal/domain"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

func TestNov20ActiveCycleKeepsNov30PaymentProgress(t *testing.T) {
	model, settings := novemberForecastFixture()
	model.Checkpoints = append(model.Checkpoints, types.Checkpoint{AccountID: "card-b", Balance: -2615.01, ObservedAt: domain.DayCloseUnix("2026-11-19")})
	prior := BuildAtCut(model, settings, domain.DayCloseUnix("2026-11-17"))
	active := BuildAtCut(model, settings, domain.DayCloseUnix("2026-11-20"))

	if prior.CycleStart != "2026-10-20" || prior.CycleEnd != "2026-11-19" ||
		active.CycleStart != "2026-11-20" || active.CycleEnd != "2026-12-19" {
		t.Fatalf("active cycle dates = %s → %s, want prior Oct 20–Nov 19 and active Nov 20–Dec 19",
			active.CycleStart, active.CycleEnd)
	}
	if active.Payday == nil || *active.Payday != "2026-11-30" {
		t.Fatalf("actual next income = %v, want 2026-11-30", active.Payday)
	}
	if active.CycleFundingPayday == nil || *active.CycleFundingPayday != "2026-12-30" {
		t.Fatalf("cycle funding payday = %v, want 2026-12-30", active.CycleFundingPayday)
	}
	if active.PayoffDate != "2026-11-30" || active.PaymentPeriodStart != prior.PaymentPeriodStart {
		t.Fatalf("payment window moved: payoff %q start %q", active.PayoffDate, active.PaymentPeriodStart)
	}
	assertMoney(t, active.StatementReserve, *prior.StatementReserve)
	assertMoney(t, active.PrePaydayBills, *prior.PrePaydayBills)
	assertMoney(t, active.PaidByPayday, *prior.PaidByPayday)
	assertMoney(t, active.UnpaidByPayday, *prior.UnpaidByPayday)
	if len(active.Bills) != len(prior.Bills) {
		t.Fatalf("payment ledger bills changed: %d vs %d", len(active.Bills), len(prior.Bills))
	}
	// The displayed budget follows the active cycle's funding paycheck, not
	// the upcoming payment progress.
	if *active.IncomeFunded == *prior.IncomeFunded {
		t.Fatalf("cycle budget did not follow the active cycle: %.2f", *active.IncomeFunded)
	}
}

func TestCycleWithoutIncomeLeavesFundingPaydayAndAmountsUnknown(t *testing.T) {
	model, settings := paydayFixture()
	settings.IncomeScheduleIDs = nil
	s := BuildAtCut(model, settings, stamp(paydayCut))
	if s.CycleFundingPayday != nil {
		t.Fatalf("cycle funding payday = %v, want nil without income", *s.CycleFundingPayday)
	}
	if s.IncomeFunded != nil || s.SavingsAllowance != nil || s.FundingRoom != nil {
		t.Fatalf("missing income synthesized a cycle amount: %v %v %v",
			s.IncomeFunded, s.SavingsAllowance, s.FundingRoom)
	}
	if s.PrePaydayRoom == nil {
		t.Fatal("missing income erased the independently known cash checkpoint")
	}
}

func TestCycleAmountsSurviveMissingCashEvidence(t *testing.T) {
	model, settings := novemberForecastFixture()
	checkpoints := make([]types.Checkpoint, 0, len(model.Checkpoints))
	for _, cp := range model.Checkpoints {
		if cp.AccountID != "checking" {
			checkpoints = append(checkpoints, cp)
		}
	}
	model.Checkpoints = checkpoints
	s := BuildAtCut(model, settings, domain.DayCloseUnix("2026-11-17"))
	if s.CheckingAvailable != nil || s.FundingRoom != nil {
		t.Fatalf("missing cash evidence produced a cushion: %v %v", s.CheckingAvailable, s.FundingRoom)
	}
	if s.IncomeFunded == nil || s.SavingsAllowance == nil {
		t.Fatalf("missing cash evidence erased paycheck-funded amounts: %v %v", s.IncomeFunded, s.SavingsAllowance)
	}
	assertMoney(t, s.IncomeFunded, 4559.09)
	assertMoney(t, s.SavingsAllowance, 4059.09)
}

func TestMissingPayoffKeepsCashTotalsAndProvenZero(t *testing.T) {
	model, settings := novemberForecastFixture()
	checkpoints := make([]types.Checkpoint, 0, len(model.Checkpoints))
	for _, cp := range model.Checkpoints {
		if cp.AccountID == "checking" {
			cp.Balance, cp.AvailableBalance = 91.08, nil
		}
		checkpoints = append(checkpoints, cp)
	}
	model.Checkpoints = checkpoints
	for i := range model.Transactions {
		if model.Transactions[i].SourceAccountID != nil {
			model.Transactions[i].Amount.Resolver = "unavailable"
		}
	}
	s := BuildAtCut(model, settings, domain.DayCloseUnix("2026-11-17"))
	if s.IncomeFunded != nil || s.SavingsAllowance != nil {
		t.Fatalf("incomplete dues exposed a cycle amount: %v %v", s.IncomeFunded, s.SavingsAllowance)
	}
	if s.PrePaydayBills == nil {
		t.Fatal("missing payoff erased the recurring total")
	}
	assertMoney(t, s.PrePaydayRoom, 0)
}

func TestLinkedSettlementReducesCycleBudgetOnce(t *testing.T) {
	model, settings := paydayFixture()
	model.Schedules[0].StartDate = "2026-11-15"
	unsettled := BuildAtCut(model, settings, stamp("2026-11-14T12:00:00Z"))
	if unsettled.IncomeFunded == nil {
		t.Fatal("unsettled cycle budget unknown")
	}
	settlement := payment("rent-settled", 250, "2026-11-14T10:00:00Z")
	settlement.Claim = &types.TransactionClaim{ScheduleID: "rent", OccurrenceDate: "2026-11-15"}
	model.Transactions = append(model.Transactions, settlement)
	settled := BuildAtCut(model, settings, stamp("2026-11-14T12:00:00Z"))
	if settled.IncomeFunded == nil {
		t.Fatal("settled cycle budget unknown")
	}
	if *settled.IncomeFunded != *unsettled.IncomeFunded+250 {
		t.Fatalf("settlement changed the budget by %.2f, want 250 once",
			*settled.IncomeFunded-*unsettled.IncomeFunded)
	}
	if len(settled.Bills) != len(unsettled.Bills) {
		t.Fatal("linked settlement changed the obligation ledger size")
	}
}

func TestPendingChargesThatMissedCloseFundTheActiveCycle(t *testing.T) {
	cut := domain.DayCloseUnix("2026-11-20")
	build := func(withPending bool) types.SafeSpendingSummary {
		model, settings := paydayFixture()
		model.Checkpoints = append(model.Checkpoints,
			types.Checkpoint{AccountID: "card-a", Balance: -500, ObservedAt: domain.DayCloseUnix("2026-11-19")},
			types.Checkpoint{AccountID: "card-b", Balance: -150, ObservedAt: domain.DayCloseUnix("2026-11-19")},
		)
		model.Schedules[0].StartDate = "2026-12-02"
		model.Schedules[0].Amount = fixed(10)
		model.Schedules[0].EndDate = ptr("2026-12-02")
		settings.TransactionIDs = append(settings.TransactionIDs, model.Schedules[0].ID)
		if withPending {
			model.Transactions = append(model.Transactions,
				pricedPendingCharge("hold-1", 24.82, "2026-11-17T12:00:00Z"),
				pricedPendingCharge("hold-2", 13.27, "2026-11-18T12:00:00Z"),
				pricedPendingCharge("hold-3", 8.58, "2026-11-18T12:00:00Z"),
				pricedPendingCharge("hold-4", 42.86, "2026-11-19T12:00:00Z"),
			)
		}
		return BuildAtCut(model, settings, cut)
	}
	base := build(false)
	withHolds := build(true)
	if base.CycleFundingPayday == nil || *base.CycleFundingPayday != "2026-12-30" {
		t.Fatalf("cycle funding payday = %v, want 2026-12-30", base.CycleFundingPayday)
	}
	if base.IncomeFunded == nil || withHolds.IncomeFunded == nil {
		t.Fatalf("cycle budget unknown: %v %v", base.IncomeFunded, withHolds.IncomeFunded)
	}
	if got := *base.IncomeFunded - *withHolds.IncomeFunded; math.Abs(got-89.53) > 0.005 {
		t.Fatalf("pending charges changed the cycle budget by %.2f, want 89.53 once", got)
	}
}

func TestPayoffDateDifferentFromSelectedPayday(t *testing.T) {
	model, settings := novemberForecastFixture()
	settings.PaydayDay = 18
	s := BuildAtCut(model, settings, domain.DayCloseUnix("2026-11-17"))
	if s.CycleFundingPayday == nil || *s.CycleFundingPayday != "2026-12-30" {
		t.Fatalf("cycle funding payday = %v, want 2026-12-30", s.CycleFundingPayday)
	}
	if s.IncomeFunded == nil || s.SavingsAllowance == nil {
		t.Fatal("payoff on the configured date was dropped when the payday differs")
	}
}

func TestPostedEarlierPaycheckRaisesCashWithoutRaisingCycleCushion(t *testing.T) {
	model, settings := paydayFixture()
	settings.AccountIDs = []string{}
	cut := stamp("2026-11-27T12:00:00Z")
	before := BuildAtCut(model, settings, cut)
	if before.CycleFundingPayday == nil || *before.CycleFundingPayday != "2026-12-30" {
		t.Fatalf("cycle funding payday = %v, want 2026-12-30", before.CycleFundingPayday)
	}

	receipt := payment("november-salary", 400, "2026-11-27T09:00:00Z")
	receipt.SourceAccountID = nil
	receipt.Destinations = []string{"checking"}
	receipt.Claim = &types.TransactionClaim{ScheduleID: "salary", OccurrenceDate: "2026-11-30"}
	model.Transactions = append(model.Transactions, receipt)
	after := BuildAtCut(model, settings, cut)

	assertMoney(t, after.CheckingAvailable, *before.CheckingAvailable+400)
	assertMoney(t, after.FundingRoom, *before.FundingRoom)
	if after.CycleFundingPayday == nil || *after.CycleFundingPayday != "2026-12-30" {
		t.Fatalf("posted earlier paycheck moved cycle funding payday: %v", after.CycleFundingPayday)
	}
	if after.Payday == nil || *after.Payday != "2026-12-30" {
		t.Fatalf("actual next payday = %v, want 2026-12-30", after.Payday)
	}
}

func TestEarlierPostedPaycheckKeepsDatedForecastBoundary(t *testing.T) {
	model, settings := paydayFixture()
	model.Checkpoints = append(model.Checkpoints,
		types.Checkpoint{AccountID: "card-a", Balance: 0, ObservedAt: domain.DayCloseUnix("2026-11-19")},
		types.Checkpoint{AccountID: "card-b", Balance: 0, ObservedAt: domain.DayCloseUnix("2026-11-19")},
	)
	cut := stamp("2026-11-27T12:00:00Z")
	before := BuildAtCut(model, settings, cut)

	receipt := payment("november-salary", 400, "2026-11-27T09:00:00Z")
	receipt.SourceAccountID = nil
	receipt.Destinations = []string{"checking"}
	receipt.Claim = &types.TransactionClaim{ScheduleID: "salary", OccurrenceDate: "2026-11-30"}
	model.Transactions = append(model.Transactions, receipt)
	after := BuildAtCut(model, settings, cut)

	assertMoney(t, after.StatementReserve, *before.StatementReserve)
	assertMoney(t, after.PrePaydayRoom, *before.PrePaydayRoom+400)
	assertMoney(t, after.PostIncomeRoom, *before.PostIncomeRoom)
}

func TestEarlyPostedCycleFundingPaycheckKeepsFundingDateAndUsesActualAmount(t *testing.T) {
	for _, actual := range []float64{7449.65, 7000} {
		t.Run(fmt.Sprintf("actual %.2f", actual), func(t *testing.T) {
			model, settings := novemberForecastFixture()
			cut := stamp("2026-11-18T12:00:00Z")
			before := BuildAtCut(model, settings, cut)
			if before.CycleFundingPayday == nil || *before.CycleFundingPayday != "2026-11-30" {
				t.Fatalf("cycle funding payday = %v, want 2026-11-30", before.CycleFundingPayday)
			}

			receipt := payment("november-salary", actual, "2026-11-18T09:00:00Z")
			receipt.SourceAccountID = nil
			receipt.Destinations = []string{"checking"}
			receipt.Claim = &types.TransactionClaim{ScheduleID: "salary", OccurrenceDate: "2026-11-30"}
			model.Transactions = append(model.Transactions, receipt)
			after := BuildAtCut(model, settings, cut)

			assertMoney(t, after.CheckingAvailable, *before.CheckingAvailable+actual)
			if after.CycleFundingPayday == nil || *after.CycleFundingPayday != "2026-11-30" {
				t.Fatalf("early settlement moved cycle funding payday: %v", after.CycleFundingPayday)
			}
			if after.Payday == nil || *after.Payday != "2026-12-30" {
				t.Fatalf("actual next payday = %v, want 2026-12-30", after.Payday)
			}
			assertMoney(t, after.IncomeFunded, math.Round((*before.IncomeFunded+actual-7449.65)*100)/100)
			assertMoney(t, after.FundingRoom, math.Round((*before.FundingRoom+actual-7449.65)*100)/100)
			assertMoney(t, after.NextCycleIncome, *before.NextCycleIncome)
		})
	}
}

func TestEarlyPostedFollowingPaycheckDoesNotRaiseCarryover(t *testing.T) {
	model, settings := paydayFixture()
	settings.AccountIDs = []string{}
	cut := stamp("2026-12-15T12:00:00Z")
	before := BuildAtCut(model, settings, cut)

	receipt := payment("january-salary", 400, "2026-12-15T09:00:00Z")
	receipt.SourceAccountID = nil
	receipt.Destinations = []string{"checking"}
	receipt.Claim = &types.TransactionClaim{ScheduleID: "salary", OccurrenceDate: "2027-01-30"}
	model.Transactions = append(model.Transactions, receipt)
	after := BuildAtCut(model, settings, cut)

	assertMoney(t, after.CheckingAvailable, *before.CheckingAvailable+400)
	assertMoney(t, after.FundingRoom, *before.FundingRoom)
	assertMoney(t, after.NextCycleIncome, *before.NextCycleIncome)
	assertMoney(t, after.NextCycleDiscretionary, *before.NextCycleDiscretionary)
}

func TestUnrelatedPostedCashIsNotCycleIncome(t *testing.T) {
	for _, tc := range []struct {
		name   string
		source *string
		dest   string
		delta  float64
	}{
		{name: "refund", dest: "checking", delta: 400},
		{name: "transfer", source: ptr("checking"), dest: "card-a", delta: -400},
	} {
		t.Run(tc.name, func(t *testing.T) {
			model, settings := paydayFixture()
			settings.AccountIDs = []string{}
			cut := stamp("2026-11-27T12:00:00Z")
			before := BuildAtCut(model, settings, cut)

			receipt := payment("merchant-"+tc.name, 400, "2026-11-27T09:00:00Z")
			receipt.SourceAccountID = tc.source
			receipt.Destinations = []string{tc.dest}
			model.Transactions = append(model.Transactions, receipt)
			after := BuildAtCut(model, settings, cut)

			assertMoney(t, after.CheckingAvailable, *before.CheckingAvailable+tc.delta)
			assertMoney(t, after.FundingRoom, *before.FundingRoom+tc.delta)
		})
	}
}

func TestOlderPaycheckOccurrenceRemainsCashCarryover(t *testing.T) {
	model, settings := paydayFixture()
	settings.AccountIDs = []string{}
	model.Schedules[1].StartDate = "2026-10-30"
	cut := stamp("2026-11-27T12:00:00Z")
	before := BuildAtCut(model, settings, cut)

	receipt := payment("october-salary", 400, "2026-11-15T09:00:00Z")
	receipt.SourceAccountID = nil
	receipt.Destinations = []string{"checking"}
	receipt.Claim = &types.TransactionClaim{ScheduleID: "salary", OccurrenceDate: "2026-10-30"}
	model.Transactions = append(model.Transactions, receipt)
	after := BuildAtCut(model, settings, cut)

	assertMoney(t, after.CheckingAvailable, *before.CheckingAvailable+400)
	assertMoney(t, after.FundingRoom, *before.FundingRoom+400)
}

func TestPostedEarlierPaycheckOffsetsPriorCommitmentsWithoutSurplus(t *testing.T) {
	for _, priorBill := range []float64{300, 500} {
		t.Run(fmt.Sprintf("prior bill %.2f", priorBill), func(t *testing.T) {
			model, settings := paydayFixture()
			settings.AccountIDs = []string{}
			settings.CycleStartDay = 10
			early := model.Schedules[1]
			early.ID, early.StartDate, early.EndDate = "early-salary", "2026-11-15", ptr("2026-11-15")
			model.Schedules[1].StartDate = "2026-12-30"
			model.Schedules = append(model.Schedules, early)
			settings.IncomeScheduleIDs = append(settings.IncomeScheduleIDs, early.ID)
			prior := bill("prior-commitment", "2026-11-05", priorBill)
			model.Schedules = append(model.Schedules, prior)
			settings.TransactionIDs = append(settings.TransactionIDs, prior.ID)
			cut := stamp("2026-11-16T12:00:00Z")
			before := BuildAtCut(model, settings, cut)

			receipt := payment("early-salary-receipt", 400, "2026-11-15T09:00:00Z")
			receipt.SourceAccountID = nil
			receipt.Destinations = []string{"checking"}
			receipt.Claim = &types.TransactionClaim{ScheduleID: early.ID, OccurrenceDate: early.StartDate}
			model.Transactions = append(model.Transactions, receipt)
			after := BuildAtCut(model, settings, cut)

			assertMoney(t, after.CheckingAvailable, *before.CheckingAvailable+400)
			assertMoney(t, before.FundingRoom, *before.CheckingAvailable+*before.IncomeFunded-priorBill)
			assertMoney(t, after.FundingRoom, *before.FundingRoom+min(priorBill, 400))
		})
	}
}

func TestUnknownPostedCycleFundingAmountKeepsCashAndDateButWithholdsBudget(t *testing.T) {
	model, settings := novemberForecastFixture()
	model.Checkpoints[0] = types.Checkpoint{
		AccountID: "checking", Balance: 7841.65, ObservedAt: stamp("2026-11-18T10:00:00Z"),
	}
	receipt := payment("november-salary", 7449.65, "2026-11-18T09:00:00Z")
	receipt.SourceAccountID = nil
	receipt.Destinations = []string{"checking"}
	receipt.Amount.Resolver = "unavailable"
	receipt.Claim = &types.TransactionClaim{ScheduleID: "salary", OccurrenceDate: "2026-11-30"}
	model.Transactions = append(model.Transactions, receipt)

	s := BuildAtCut(model, settings, stamp("2026-11-18T12:00:00Z"))
	assertMoney(t, s.CheckingAvailable, 7841.65)
	if s.CycleFundingPayday == nil || *s.CycleFundingPayday != "2026-11-30" {
		t.Fatalf("cycle funding payday = %v, want 2026-11-30", s.CycleFundingPayday)
	}
	if s.Payday == nil || *s.Payday != "2026-12-30" {
		t.Fatalf("actual next payday = %v, want 2026-12-30", s.Payday)
	}
	if s.IncomeFunded != nil || s.FundingRoom != nil || !slices.Contains(s.Reasons, ReasonIncomeUnavailable) {
		t.Fatalf("unknown posted amount produced a cycle budget: %+v", s)
	}
}

func TestPostedCycleIncomeOutsideSelectedCashLeavesCushionUnknown(t *testing.T) {
	model, settings := paydayFixture()
	settings.AccountIDs = []string{}
	model.Accounts = append(model.Accounts, types.Account{ID: "savings", Kind: types.AccountKindCash, Enabled: true})
	receipt := payment("november-salary", 400, "2026-11-27T09:00:00Z")
	receipt.SourceAccountID = nil
	receipt.Destinations = []string{"savings"}
	receipt.Claim = &types.TransactionClaim{ScheduleID: "salary", OccurrenceDate: "2026-11-30"}
	model.Transactions = append(model.Transactions, receipt)

	s := BuildAtCut(model, settings, stamp("2026-11-27T12:00:00Z"))
	assertMoney(t, s.CheckingAvailable, 900)
	if s.FundingRoom != nil || !slices.Contains(s.Reasons, ReasonIncomeUnavailable) {
		t.Fatalf("non-selected receipt produced a selected-cash cushion: %+v", s)
	}
}

func TestCashCushionCannotReduceIncomeFundedBudget(t *testing.T) {
	const (
		checkingAvailable = 1797.13
		received          = 7423.63
		incomeFunded      = 2919.43
	)
	st := &cutState{
		s:        &types.SafeSpendingSummary{CheckingAvailable: money(checkingAvailable), Reasons: []string{}},
		settings: &types.SafeSpendingSettings{},
		reconciliation: incomeReconciliation{
			additional: []*incomeReceipt{{transactionID: "embedded-income", amount: received}},
		},
	}
	ledger := cashLedger{}
	ledger.add("2026-12-30", viewCycle, money(incomeFunded), true)
	scope := cycleBudgetScope{start: "2026-11-20", end: "2026-12-19", payoff: "2026-11-30", payday: "2026-12-30", known: true}
	following := cycleBudgetScope{start: "2026-12-20", end: "2027-01-19", payoff: "2026-12-30", payday: "2027-01-30", known: true}

	computeCycleBudget(st, &ledger, nil, scope, following)

	// The receipts exceed observed cash, so there is no extra cash to add.
	assertMoney(t, st.s.IncomeFunded, incomeFunded)
	assertMoney(t, st.s.FundingRoom, incomeFunded)
	assertMoney(t, st.s.NextCycleCarryover, incomeFunded)
}
