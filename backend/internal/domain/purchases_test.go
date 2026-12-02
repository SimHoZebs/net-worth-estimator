package domain

import (
	"context"
	"encoding/json"
	"math"
	"reflect"
	"strconv"
	"testing"

	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

func plannedPurchase(id, date, cost string, priority int) types.PlannedPurchase {
	source := "cash"
	value, _ := strconv.ParseFloat(cost, 64)
	return types.PlannedPurchase{
		ID: id, Name: id, FundingAccountID: &source, Enabled: true,
		EarliestDate: date, Cost: value, Priority: priority,
	}
}

func purchaseRequest(balance float64, items ...any) types.SimulationRequest {
	floor := 0.0
	transactions := []types.Transaction{}
	purchases := []types.PlannedPurchase{}
	for _, item := range items {
		switch row := item.(type) {
		case types.Transaction:
			transactions = append(transactions, row)
		case types.PlannedPurchase:
			purchases = append(purchases, row)
		default:
			panic("unsupported purchase fixture")
		}
	}
	return types.SimulationRequest{
		StartDate: "2026-02-01", EndDate: "2026-03-10", IncludeStartDateEvents: true,
		Model: types.SimulationInputs{
			Accounts:         []types.Account{{ID: "cash", Name: "Cash", Kind: types.AccountKindCash, MinBalance: &floor, Enabled: true, Display: types.PassthroughDisplay("cash", "Cash")}},
			Transactions:     transactions,
			PlannedPurchases: purchases,
		},
		InitialState: types.SimulationState{
			Balances: map[string]float64{"cash": balance}, LatestRealizedTransactionAmounts: map[string]float64{},
			RealizedTransactionAmountsByYear: map[string]map[string]float64{},
		},
	}
}

func establishedTransaction(t *testing.T, id, date, amount string, inflow bool) types.Transaction {
	source := "cash"
	transaction := types.Transaction{ID: id, Name: id, SourceAccountID: &source, Enabled: true,
		PostedTime: mustMidnightUnix(t, date), TransactionTime: mustMidnightUnix(t, date),
		Amount: types.TransactionAmountResolution{Resolver: "expression", Config: map[string]any{"expression": amount}}}
	if inflow {
		transaction.SourceAccountID = nil
		transaction.Destinations = []string{"cash"}
	}
	return transaction
}

func purchaseEvents(run types.SimulationRun) map[string]string {
	out := map[string]string{}
	for _, event := range run.TransactionAttempts {
		for _, purchase := range run.Request.Model.PlannedPurchases {
			if purchase.ID == event.Origin.TransactionID {
				out[purchase.ID] = event.Date
			}
		}
	}
	return out
}

func TestPurchasesProtectFuturePayments(t *testing.T) {
	for _, recurring := range []bool{false, true} {
		t.Run(map[bool]string{false: "one-time", true: "recurring"}[recurring], func(t *testing.T) {
			request := purchaseRequest(1000,
				plannedPurchase("laptop", "2026-02-01", "500", 0),
				plannedPurchase("chair", "2026-02-01", "150", 1),
				establishedTransaction(t, "pay", "2026-02-05", "1000", true),
			)
			rent := establishedTransaction(t, "rent", "2026-02-02", "900", false)
			if recurring {
				end := "2026-02-02"
				request.Model.Schedules = []types.Schedule{{ID: rent.ID, Name: rent.Name,
					SourceAccountID: rent.SourceAccountID, Amount: rent.Amount, Recurrence: monthlyTestRecurrence(),
					StartDate: "2026-02-02", EndDate: &end, Enabled: true}}
			} else {
				request.Model.Transactions = append(request.Model.Transactions, rent)
			}
			before, _ := json.Marshal(request)
			run, err := simulatePurchases(request)
			if err != nil {
				t.Fatal(err)
			}
			want := map[string]string{"laptop": "2026-02-05", "chair": "2026-02-05"}
			if got := purchaseEvents(run); !reflect.DeepEqual(got, want) {
				t.Fatalf("purchases = %v, want %v", got, want)
			}
			if HasFundingGapFrom(simulationPath(&run), request.StartDate) {
				t.Fatal("purchase created a funding gap")
			}
			after, _ := json.Marshal(request)
			if string(before) != string(after) {
				t.Fatal("simulation mutated its input")
			}
		})
	}
}

func TestPurchaseQueueStrictOrderAndWholeItems(t *testing.T) {
	request := purchaseRequest(500,
		plannedPurchase("cheap", "2026-02-01", "100", 1),
		plannedPurchase("expensive", "2026-02-01", "600", 0),
	)
	run, err := simulatePurchases(request)
	if err != nil {
		t.Fatal(err)
	}
	if got := purchaseEvents(run); len(got) != 0 {
		t.Fatalf("blocked queue bought %v", got)
	}
	if run.FinalState.Balances["cash"] != 500 {
		t.Fatal("partial purchase spent money")
	}
	request.Model.PlannedPurchases[0].Priority = 0
	request.Model.PlannedPurchases[1].Priority = 1
	run, err = simulatePurchases(request)
	if err != nil {
		t.Fatal(err)
	}
	if got := purchaseEvents(run); !reflect.DeepEqual(got, map[string]string{"cheap": "2026-02-01"}) {
		t.Fatalf("reordered queue = %v", got)
	}
}

func TestPurchasesExecuteAfterEstablishedSameDayPayments(t *testing.T) {
	request := purchaseRequest(0, plannedPurchase("want", "2026-02-01", "500", 0),
		establishedTransaction(t, "pay", "2026-02-01", "1500", true),
		establishedTransaction(t, "bill", "2026-02-01", "400", false))
	request.Model.Transactions[1].TransactionTime++ // Pay arrives before the one-time bill.
	source := "cash"
	end := request.StartDate
	request.Model.Schedules = []types.Schedule{{ID: "rent", SourceAccountID: &source,
		Amount:     types.TransactionAmountResolution{Resolver: "expression", Config: map[string]any{"expression": "600"}},
		Recurrence: monthlyTestRecurrence(), StartDate: request.StartDate, EndDate: &end, Enabled: true}}
	run, err := simulatePurchases(request)
	if err != nil {
		t.Fatal(err)
	}
	if len(run.TransactionAttempts) != 4 || run.TransactionAttempts[3].Origin.TransactionID != "want" || run.TransactionAttempts[3].RealizedAmount != 500 {
		t.Fatalf("same-day execution = %+v", run.TransactionAttempts)
	}
}

func TestPurchaseDatesAndDisabledItems(t *testing.T) {
	request := purchaseRequest(1000,
		plannedPurchase("disabled", "2026-02-01", "999999", 0),
		plannedPurchase("later", "2026-02-12", "500", 1),
		plannedPurchase("too-late", "2027-01-01", "10", 2),
	)
	request.Model.PlannedPurchases[0].Enabled = false
	request.IncludeStartDateEvents = false
	run, err := simulatePurchases(request)
	if err != nil {
		t.Fatal(err)
	}
	if got := purchaseEvents(run); !reflect.DeepEqual(got, map[string]string{"later": "2026-02-12"}) {
		t.Fatalf("dates = %v", got)
	}
}

func TestPurchaseNeverAppliedAsHistory(t *testing.T) {
	request := purchaseRequest(1000, plannedPurchase("old-wish", "2025-01-01", "500", 0))
	model := types.FinancialModel{Accounts: request.Model.Accounts, Transactions: request.Model.Transactions, PlannedPurchases: request.Model.PlannedPurchases,
		Checkpoints: []types.Checkpoint{{AccountID: "cash", Balance: 1000, ObservedAt: mustDayCloseUnix(t, string(request.StartDate))}}}
	prepared, err := PrepareSimulationRequest(&model, &types.ProjectionRuntimeSettings{FallbackProjectionStartDate: request.StartDate, HorizonYears: 1}, types.ModelOverrides{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(prepared.Request.InitialState.LatestRealizedTransactionAmounts) != 0 {
		t.Fatal("wish applied in recorded history")
	}
	run, err := simulatePurchases(prepared.Request)
	if err != nil {
		t.Fatal(err)
	}
	if got := purchaseEvents(run); got["old-wish"] != "2026-02-01" {
		t.Fatalf("past wish = %v", got)
	}
}

func TestPurchasesRespectAccountFloorAndDoNotPartiallyPurchase(t *testing.T) {
	request := purchaseRequest(1000, plannedPurchase("want", "2026-02-01", "500.01", 0))
	floor := 500.0
	request.Model.Accounts[0].MinBalance = &floor
	run, err := simulatePurchases(request)
	if err != nil {
		t.Fatal(err)
	}
	if len(purchaseEvents(run)) != 0 || run.FinalState.Balances["cash"] != 1000 {
		t.Fatal("purchase breached its floor or partially executed")
	}
}

func TestPurchaseAtCheckpointDoesNotChangeBaselineBands(t *testing.T) {
	request := purchaseRequest(1000, plannedPurchase("wish", "2025-01-01", "500", 0))
	model := types.FinancialModel{Accounts: request.Model.Accounts, Transactions: request.Model.Transactions, PlannedPurchases: request.Model.PlannedPurchases,
		Checkpoints: []types.Checkpoint{{AccountID: "cash", Balance: 1000, ObservedAt: mustDayCloseUnix(t, string(request.StartDate))}}}
	settings := types.ProjectionRuntimeSettings{FallbackProjectionStartDate: request.StartDate, HorizonYears: 1}
	seed := int64(42)
	result, err := StochasticProjection(context.Background(), &model, &settings, types.ModelOverrides{}, types.StochasticConfig{RunCount: 5, Seed: &seed}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Bands) != 1 {
		t.Fatalf("purchase added a baseline date: %+v", result.Bands)
	}
	if result.Bands[0].Date != "2026-02-01" || !result.Bands[0].IsHistorical || result.Bands[0].NetWorth.P10 != 1000 || result.Bands[0].NetWorth.P90 != 1000 {
		t.Fatalf("historical band changed: %+v", result.Bands[0])
	}
}

func TestPurchasesCanResumeAfterExistingGap(t *testing.T) {
	request := purchaseRequest(100,
		plannedPurchase("want", "2026-02-01", "50", 0),
		establishedTransaction(t, "bill", "2026-02-02", "200", false),
		establishedTransaction(t, "pay", "2026-02-03", "1000", true))
	run, err := simulatePurchases(request)
	if err != nil {
		t.Fatal(err)
	}
	if got := purchaseEvents(run); got["want"] != "2026-02-03" {
		t.Fatalf("resume = %v", got)
	}
}

func TestPurchaseProtectsPaymentsBelowReportDisplayThreshold(t *testing.T) {
	request := purchaseRequest(1000,
		plannedPurchase("want", "2026-02-01", "500.01", 0),
		establishedTransaction(t, "bill", "2026-02-02", "500", false),
		establishedTransaction(t, "pay", "2026-02-03", "1000", true))
	run, err := simulatePurchases(request)
	if err != nil {
		t.Fatal(err)
	}
	if got := purchaseEvents(run); got["want"] != "2026-02-03" {
		t.Fatalf("cent-level gap did not defer purchase: %v", got)
	}
}

func TestPurchaseCanResumeAfterSameDayReplenishment(t *testing.T) {
	request := purchaseRequest(100,
		plannedPurchase("want", "2026-02-01", "50", 0),
		establishedTransaction(t, "bill", "2026-02-02", "200", false),
		establishedTransaction(t, "pay", "2026-02-02", "1000", true))
	run, err := simulatePurchases(request)
	if err != nil {
		t.Fatal(err)
	}
	if got := purchaseEvents(run); got["want"] != "2026-02-02" {
		t.Fatalf("same-day replenishment = %v", got)
	}
	if !HasFundingGapFrom(simulationPath(&run), request.StartDate) {
		t.Fatal("pre-existing bill shortfall disappeared")
	}
}

func TestPurchaseValidation(t *testing.T) {
	for _, kind := range []string{"negative", "zero", "nonfinite", "priority", "account", "date", "name", "dependency"} {
		t.Run(kind, func(t *testing.T) {
			request := purchaseRequest(1000, plannedPurchase("want", "2026-02-01", "500", 0))
			purchase := &request.Model.PlannedPurchases[0]
			switch kind {
			case "negative":
				purchase.Cost = -1
			case "zero":
				purchase.Cost = 0
			case "nonfinite":
				purchase.Cost = math.Inf(1)
			case "priority":
				purchase.Priority = -1
			case "account":
				purchase.FundingAccountID = nil
			case "date":
				purchase.EarliestDate = "2026-02-30"
			case "name":
				purchase.Name = ""
			case "dependency":
				bill := establishedTransaction(t, "bill", "2026-02-02", "1", false)
				bill.Amount.Config["expression"] = "x"
				bill.Amount.Inputs = map[string]types.AmountInputBinding{"x": {Source: "provider", Provider: "model-value", Arguments: map[string]any{"id": "want"}}}
				request.Model.Transactions = append(request.Model.Transactions, bill)
			}
			issues := ValidateFinancialModel(&types.FinancialModel{Accounts: request.Model.Accounts, Transactions: request.Model.Transactions, PlannedPurchases: request.Model.PlannedPurchases})
			for _, issue := range issues {
				if issue.Severity == types.SeverityError {
					return
				}
			}
			t.Fatalf("invalid %s purchase accepted: %v", kind, issues)
		})
	}
}

func TestPurchaseProtectsDownstreamTransferAndLaterRecurringBill(t *testing.T) {
	request := purchaseRequest(1000,
		plannedPurchase("want", "2026-02-01", "500", 0),
		establishedTransaction(t, "transfer", "2026-02-02", "900", false),
		establishedTransaction(t, "pay", "2026-02-04", "1000", true))
	floor := 0.0
	request.Model.Accounts = append(request.Model.Accounts, types.Account{ID: "bills", Name: "bills", Kind: types.AccountKindCash, MinBalance: &floor, Enabled: true, Display: types.PassthroughDisplay("bills", "bills")})
	request.Model.Transactions[0].Destinations = []string{"bills"}
	account := "bills"
	end := "2026-02-03"
	request.Model.Schedules = []types.Schedule{{ID: "bill", SourceAccountID: &account,
		Amount:     types.TransactionAmountResolution{Resolver: "expression", Config: map[string]any{"expression": "900"}},
		Recurrence: monthlyTestRecurrence(), StartDate: end, EndDate: &end, Enabled: true}}
	run, err := simulatePurchases(request)
	if err != nil {
		t.Fatal(err)
	}
	if got := purchaseEvents(run); got["want"] != "2026-02-04" {
		t.Fatalf("downstream protection = %v", got)
	}
	if HasFundingGapFrom(simulationPath(&run), request.StartDate) {
		t.Fatal("downstream bill became underfunded")
	}
}

func TestPurchaseUsesCanonicalDestinationLimitDistinction(t *testing.T) {
	request := purchaseRequest(1000,
		plannedPurchase("want", "2026-02-01", "500", 0),
		establishedTransaction(t, "transfer", "2026-02-02", "900", false))
	ceiling := 0.0
	request.Model.Accounts = append(request.Model.Accounts, types.Account{ID: "paid-debt", Name: "paid-debt", Kind: types.AccountKindDebt, MaxBalance: &ceiling, Enabled: true, Display: types.PassthroughDisplay("paid-debt", "paid-debt")})
	request.Model.Transactions[0].Destinations = []string{"paid-debt"}
	run, err := simulatePurchases(request)
	if err != nil {
		t.Fatal(err)
	}
	if got := purchaseEvents(run); got["want"] != request.StartDate {
		t.Fatalf("destination ceiling blocked purchase: %v", got)
	}
}

func TestPurchaseSamplePathsShareDatesAndRespectSampledIncome(t *testing.T) {
	request := purchaseRequest(0, plannedPurchase("want", "2026-02-01", "50", 0))
	end := "2026-03-01"
	request.Model.Schedules = []types.Schedule{{ID: "pay", Destinations: []string{"cash"}, Enabled: true,
		Recurrence: monthlyTestRecurrence(), StartDate: "2026-02-02", EndDate: &end,
		Amount: types.TransactionAmountResolution{Resolver: "expression", Config: map[string]any{"expression": "rate * 12"},
			Inputs: map[string]types.AmountInputBinding{"rate": {Source: "provider", Provider: "occurrence-rate", Arguments: map[string]any{"annualRate": 100.0, "volatility": 1.0}}}},
	}}
	var dates []string
	for _, rate := range []float64{0, 100} {
		request.MonteCarloSample = &types.MonteCarloSample{AnnualRatesByTransactionID: map[string][]float64{"pay": {rate}}}
		run, err := simulatePurchases(request)
		if err != nil {
			t.Fatal(err)
		}
		gotDates := []string{}
		for _, snapshot := range run.Snapshots {
			gotDates = append(gotDates, snapshot.Date)
		}
		if dates == nil {
			dates = gotDates
		} else if !reflect.DeepEqual(dates, gotDates) {
			t.Fatalf("sample grids differ: %v %v", dates, gotDates)
		}
		if (len(purchaseEvents(run)) > 0) != (rate > 0) {
			t.Fatalf("purchase ignored sampled income %v: %v", rate, purchaseEvents(run))
		}
	}
	model := types.FinancialModel{Accounts: request.Model.Accounts, Transactions: request.Model.Transactions, Schedules: request.Model.Schedules, PlannedPurchases: request.Model.PlannedPurchases}
	settings := types.ProjectionRuntimeSettings{FallbackProjectionStartDate: request.StartDate, HorizonYears: 1}
	seed := int64(42)
	config := types.StochasticConfig{RunCount: 10, Seed: &seed}
	first, err := StochasticProjection(context.Background(), &model, &settings, types.ModelOverrides{}, config, nil)
	if err != nil {
		t.Fatal(err)
	}
	second, err := StochasticProjection(context.Background(), &model, &settings, types.ModelOverrides{}, config, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(first, second) {
		t.Fatal("seeded purchase runs differ")
	}
}

func TestPurchaseBranchPreservesSameDayPriority(t *testing.T) {
	wish := plannedPurchase("wish", "2026-02-01", "500", 0)
	schedule := []scheduledPurchase{{purchase: &wish, date: "2026-02-05"}}
	byDate := map[string][]DatedTransactionOccurrence{"2026-02-05": {{Transaction: &types.Transaction{ID: "bill"}, Rule: &types.Schedule{}}}}
	if err := appendScheduledPurchases(byDate, schedule); err != nil {
		t.Fatal(err)
	}
	sortOccurrences(byDate["2026-02-05"])
	if byDate["2026-02-05"][1].Transaction.ID != wish.ID {
		t.Fatal("branch purchase preempted a recurring payment")
	}
}
