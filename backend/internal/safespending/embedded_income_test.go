package safespending

import (
	"fmt"
	"reflect"
	"testing"

	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

func embeddedIncomeFixture() (*types.FinancialModel, *types.SafeSpendingSettings, types.Transaction) {
	model := &types.FinancialModel{
		Accounts: []types.Account{{ID: "checking", Name: "Checking", Kind: types.AccountKindCash, Enabled: true}},
		Checkpoints: []types.Checkpoint{{
			AccountID: "checking", Balance: 345.33, AvailableBalance: ptr(7768.96), ObservedAt: stamp("2026-11-28T15:49:00Z"),
		}},
		Schedules: []types.Schedule{
			{ID: "funding", Name: "Selected funding schedule", Destinations: []string{"checking"}, Amount: fixed(7458.34), Recurrence: types.Recurrence{Unit: types.RecurrenceMonth, Interval: 1, MonthlyMode: types.RecurrenceMonthlyByDate}, StartDate: "2026-11-30", Enabled: true},
			{ID: "commitments", Name: "Cycle commitments", SourceAccountID: ptr("checking"), Amount: fixed(5845.45), Recurrence: types.Recurrence{Unit: types.RecurrenceMonth, Interval: 1, MonthlyMode: types.RecurrenceMonthlyByDate}, StartDate: "2026-12-01", EndDate: ptr("2026-12-01"), Enabled: true},
		},
	}
	settings := &types.SafeSpendingSettings{
		SpendingAccountIDs: []string{"checking"}, IncomeScheduleIDs: []string{"funding"},
		TransactionIDs: []string{"commitments"}, AccountIDs: []string{},
	}
	tx := types.Transaction{
		ID: "pending-income", Name: "Unrelated bank descriptor", Source: "banksync", Destinations: []string{"checking"},
		Amount: fixed(7423.63), TransactionTime: stamp("2026-11-28T12:00:00Z"), Enabled: false, Pending: true,
	}
	historical := types.Transaction{
		ID: "historical-income", Name: "Prior payroll", Source: "banksync", Destinations: []string{"checking"},
		Amount: fixed(500), TransactionTime: stamp("2026-11-01T12:00:00Z"), PostedTime: stamp("2026-11-01T12:00:00Z"), Enabled: true,
	}
	model.Transactions = []types.Transaction{tx, historical}
	return model, settings, tx
}

func embeddedIncomeCategories(tx types.Transaction) map[string]types.TransactionCategory {
	return map[string]types.TransactionCategory{
		tx.ID:               {TransactionID: tx.ID, Category: types.CategoryIncome, Source: types.CategorySourceBank},
		"historical-income": {TransactionID: "historical-income", Category: types.CategoryIncome, Source: types.CategorySourceBank},
	}
}

func TestPendingEmbeddedIncomeReducesCycleCushionWithoutChangingCheckingOrBudget(t *testing.T) {
	model, settings, tx := embeddedIncomeFixture()
	cut := stamp("2026-11-28T16:00:00Z")
	before := BuildAtCut(model, settings, cut)
	after := BuildAtCutWithTransactionCategories(model, settings, cut, embeddedIncomeCategories(tx))

	assertMoney(t, before.CheckingAvailable, 7768.96)
	assertMoney(t, before.IncomeFunded, 1612.89)
	assertMoney(t, before.FundingRoom, 9381.85)
	assertMoney(t, after.CheckingAvailable, 7768.96)
	assertMoney(t, after.IncomeFunded, 1612.89)
	assertMoney(t, after.FundingRoom, 1958.22)
	assertMoney(t, after.NextCycleCarryover, 1958.22)
	assertMoney(t, after.ExpectedPay, 7458.34)
	if after.Payday == nil || *after.Payday != "2026-11-30" ||
		after.CycleFundingPayday == nil || *after.CycleFundingPayday != "2026-12-30" {
		t.Fatalf("income dates changed: payday=%v funding=%v", after.Payday, after.CycleFundingPayday)
	}
	if model.Transactions[0].Enabled || !model.Transactions[0].Pending || model.Transactions[0].Claim != nil {
		t.Fatalf("summary mutated pending bank evidence: %+v", model.Transactions[0])
	}
}

func TestEmbeddedIncomeCategoryIDsExcludeHistoricalSettledRows(t *testing.T) {
	model, settings, tx := embeddedIncomeFixture()
	cut := stamp("2026-11-28T16:00:00Z")
	if got := EmbeddedIncomeCategoryIDs(model, settings, cut); !reflect.DeepEqual(got, []string{tx.ID}) {
		t.Fatalf("pending category IDs = %v, want only %s", got, tx.ID)
	}

	tx.Pending = false
	tx.Enabled = true
	tx.PostedTime = stamp("2026-11-30T09:00:00Z")
	model.Transactions[0] = tx
	model.Checkpoints[0] = types.Checkpoint{
		AccountID: "checking", Balance: 7768.96, AvailableBalance: ptr(7768.96), ObservedAt: stamp("2026-11-30T10:00:00Z"),
	}
	if got := EmbeddedIncomeCategoryIDs(model, settings, stamp("2026-11-30T11:00:00Z")); !reflect.DeepEqual(got, []string{tx.ID}) {
		t.Fatalf("posted category IDs = %v, want only active-cycle %s", got, tx.ID)
	}
}

func TestPendingClaimedEmbeddedIncomeRemainsCycleReceipt(t *testing.T) {
	model, settings, tx := embeddedIncomeFixture()
	tx.Claim = &types.TransactionClaim{ScheduleID: "funding", OccurrenceDate: "2026-11-30"}
	model.Transactions[0] = tx
	summary := BuildAtCutWithTransactionCategories(model, settings, stamp("2026-11-28T16:00:00Z"), embeddedIncomeCategories(tx))

	assertMoney(t, summary.CheckingAvailable, 7768.96)
	assertMoney(t, summary.IncomeFunded, 1612.89)
	assertMoney(t, summary.FundingRoom, 1958.22)
	assertMoney(t, summary.NextCycleCarryover, 1958.22)
}

func TestPostedUnclaimedIncomeKeepsCushionAfterFreshCheckpoint(t *testing.T) {
	model, settings, tx := embeddedIncomeFixture()
	pending := BuildAtCutWithTransactionCategories(model, settings, stamp("2026-11-28T16:00:00Z"), embeddedIncomeCategories(tx))
	assertMoney(t, pending.FundingRoom, 1958.22)

	tx.Pending = false
	tx.Enabled = true
	tx.PostedTime = stamp("2026-11-30T09:00:00Z")
	model.Transactions[0] = tx
	model.Checkpoints[0] = types.Checkpoint{
		AccountID: "checking", Balance: 7768.96, AvailableBalance: ptr(7768.96), ObservedAt: stamp("2026-11-30T10:00:00Z"),
	}
	summary := BuildAtCutWithTransactionCategories(model, settings, stamp("2026-11-30T11:00:00Z"), embeddedIncomeCategories(tx))

	assertMoney(t, summary.CheckingAvailable, 7768.96)
	assertMoney(t, summary.IncomeFunded, 1612.89)
	assertMoney(t, summary.FundingRoom, 1958.22)
	assertMoney(t, summary.NextCycleCarryover, 1958.22)
}

func TestEmbeddedIncomeRequiresUniqueExactSelectedAvailableEvidence(t *testing.T) {
	for _, test := range []struct {
		name     string
		category string
		prepare  func(*types.FinancialModel)
	}{
		{name: "missing category"},
		{name: "refund category", category: types.CategoryGeneralMerchandise},
		{name: "transfer category", category: types.CategoryTransferIn},
		{name: "internal transfer route", category: types.CategoryIncome, prepare: func(m *types.FinancialModel) {
			m.Transactions[0].SourceAccountID = ptr("checking")
		}},
		{name: "split destination", category: types.CategoryIncome, prepare: func(m *types.FinancialModel) {
			m.Transactions[0].Destinations = []string{"checking", "savings"}
		}},
		{name: "unselected destination", category: types.CategoryIncome, prepare: func(m *types.FinancialModel) {
			m.Accounts = append(m.Accounts, types.Account{ID: "savings", Name: "Savings", Kind: types.AccountKindCash, Enabled: true})
			m.Transactions[0].Destinations = []string{"savings"}
		}},
		{name: "posted basis", category: types.CategoryIncome, prepare: func(m *types.FinancialModel) {
			m.Accounts[0].DisplayBasis = types.DisplayBasisPosted
		}},
		{name: "gap differs by one cent", category: types.CategoryIncome, prepare: func(m *types.FinancialModel) {
			m.Checkpoints[0].AvailableBalance = ptr(7768.95)
		}},
		{name: "occurred before active cycle", category: types.CategoryIncome, prepare: func(m *types.FinancialModel) {
			m.Transactions[0].TransactionTime = stamp("2026-11-19T12:00:00Z")
		}},
		{name: "unknown amount", category: types.CategoryIncome, prepare: func(m *types.FinancialModel) {
			m.Transactions[0].Amount.Resolver = "unavailable"
		}},
		{name: "ambiguous second income", category: types.CategoryIncome, prepare: func(m *types.FinancialModel) {
			second := m.Transactions[0]
			second.ID = "second-pending-income"
			m.Transactions = append(m.Transactions, second)
		}},
		{name: "occurred after checkpoint", category: types.CategoryIncome, prepare: func(m *types.FinancialModel) {
			m.Checkpoints[0].ObservedAt = stamp("2026-11-28T11:00:00Z")
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			model, settings, _ := embeddedIncomeFixture()
			if test.prepare != nil {
				test.prepare(model)
			}
			categories := map[string]types.TransactionCategory{}
			if test.category != "" {
				for _, row := range model.Transactions {
					categories[row.ID] = types.TransactionCategory{TransactionID: row.ID, Category: test.category, Source: types.CategorySourceBank}
				}
			}
			cut := stamp("2026-11-28T16:00:00Z")
			before := BuildAtCut(model, settings, cut)
			after := BuildAtCutWithTransactionCategories(model, settings, cut, categories)
			if !reflect.DeepEqual(before, after) {
				t.Fatalf("unproven embedded income changed summary: before=%+v after=%+v", before, after)
			}
		})
	}
}

func TestEmbeddedIncomeSettlementAppliesAndDeductsOnce(t *testing.T) {
	for _, claimed := range []bool{false, true} {
		for _, postedAt := range []string{"2026-11-28T14:00:00Z", "2026-11-28T16:30:00Z"} {
			name := "unclaimed"
			if claimed {
				name = "claimed"
			}
			t.Run(name+" posted "+postedAt, func(t *testing.T) {
				model, settings, tx := embeddedIncomeFixture()
				tx.Pending = false
				tx.Enabled = true
				tx.PostedTime = stamp(postedAt)
				if claimed {
					tx.Claim = &types.TransactionClaim{ScheduleID: "funding", OccurrenceDate: "2026-11-30"}
				}
				model.Transactions[0] = tx
				summary := BuildAtCutWithTransactionCategories(model, settings, stamp("2026-11-28T17:00:00Z"), embeddedIncomeCategories(tx))

				assertMoney(t, summary.CheckingAvailable, 7768.96)
				assertMoney(t, summary.IncomeFunded, 1612.89)
				assertMoney(t, summary.FundingRoom, 1958.22)
				assertMoney(t, summary.NextCycleCarryover, 1958.22)
				if len(summary.Baselines) != 1 {
					t.Fatalf("baselines = %+v", summary.Baselines)
				}
				assertMoney(t, summary.Baselines[0].PostedBalance, 345.33)
				assertMoney(t, summary.Baselines[0].AvailableBalance, 7768.96)
			})
		}
	}
}

func TestStaleCheckpointSettlementKeepsReplayAndCorrectsAvailableOnce(t *testing.T) {
	model, settings, tx := embeddedIncomeFixture()
	tx.Pending = false
	tx.Enabled = true
	tx.PostedTime = stamp("2026-11-28T16:30:00Z")
	model.Transactions[0] = tx
	state := cashEvidenceWithCategories(model, settings, stamp("2026-11-28T17:00:00Z"), embeddedIncomeCategories(tx))

	assertMoney(t, ptr(state.balances["checking"]), 7768.96)
	assertMoney(t, state.s.CheckingAvailable, 7768.96)
	if len(state.s.Baselines) != 1 {
		t.Fatalf("baselines = %+v", state.s.Baselines)
	}
	assertMoney(t, state.s.Baselines[0].PostedBalance, 345.33)
	assertMoney(t, state.s.Baselines[0].AvailableBalance, 7768.96)
}

func TestEmbeddedIncomeSettlementWinnerSupersedesPendingDuplicate(t *testing.T) {
	for _, claimed := range []bool{false, true} {
		t.Run(fmt.Sprintf("claimed=%t", claimed), func(t *testing.T) {
			model, settings, pending := embeddedIncomeFixture()
			if claimed {
				pending.Claim = &types.TransactionClaim{ScheduleID: "funding", OccurrenceDate: "2026-11-30"}
			}
			model.Transactions[0] = pending
			settled := pending
			settled.ID = "settled-income"
			settled.Pending = false
			settled.Enabled = true
			settled.PostedTime = stamp("2026-11-28T16:30:00Z")
			model.Transactions = append(model.Transactions, settled)
			categories := embeddedIncomeCategories(pending)
			categories[settled.ID] = types.TransactionCategory{TransactionID: settled.ID, Category: types.CategoryIncome, Source: types.CategorySourceBank}
			summary := BuildAtCutWithTransactionCategories(model, settings, stamp("2026-11-28T17:00:00Z"), categories)

			assertMoney(t, summary.CheckingAvailable, 7768.96)
			assertMoney(t, summary.IncomeFunded, 1612.89)
			assertMoney(t, summary.FundingRoom, 1958.22)
			assertMoney(t, summary.NextCycleCarryover, 1958.22)
		})
	}
}

func TestMultipleEmbeddedIncomeSettlementsLeaveCashUnknown(t *testing.T) {
	for _, keepPending := range []bool{false, true} {
		t.Run(fmt.Sprintf("pending=%t", keepPending), func(t *testing.T) {
			model, settings, pending := embeddedIncomeFixture()
			categories := embeddedIncomeCategories(pending)
			if !keepPending {
				model.Transactions = model.Transactions[1:]
			}
			for i := 1; i <= 2; i++ {
				settled := pending
				settled.ID = fmt.Sprintf("settled-income-%d", i)
				settled.Pending = false
				settled.Enabled = true
				settled.PostedTime = stamp("2026-11-28T16:30:00Z") + int64(i)
				model.Transactions = append(model.Transactions, settled)
				categories[settled.ID] = types.TransactionCategory{TransactionID: settled.ID, Category: types.CategoryIncome}
			}
			summary := BuildAtCutWithTransactionCategories(model, settings, stamp("2026-11-28T17:00:00Z"), categories)
			if summary.CheckingAvailable != nil || summary.FundingRoom != nil || summary.NextCycleCarryover != nil {
				t.Fatal("ambiguous posted receipts produced exact cash-dependent totals")
			}
			assertMoney(t, summary.IncomeFunded, 1612.89)
			assertMoney(t, summary.Baselines[0].PostedBalance, 345.33)
			assertMoney(t, summary.Baselines[0].AvailableBalance, 7768.96)
		})
	}
}

func TestEmbeddedIncomeDoesNotUseAnotherAccountsBalanceGap(t *testing.T) {
	model, settings, tx := embeddedIncomeFixture()
	model.Accounts = append(model.Accounts, types.Account{ID: "savings", Name: "Savings", Kind: types.AccountKindCash, Enabled: true})
	model.Checkpoints = append(model.Checkpoints, types.Checkpoint{
		AccountID: "savings", Balance: 0, AvailableBalance: ptr(7423.63), ObservedAt: stamp("2026-11-28T15:49:00Z"),
	})
	model.Checkpoints[0].Balance, model.Checkpoints[0].AvailableBalance = 0, ptr(100.0)
	settings.SpendingAccountIDs = append(settings.SpendingAccountIDs, "savings")
	cut := stamp("2026-11-28T16:00:00Z")
	before := BuildAtCut(model, settings, cut)
	after := BuildAtCutWithTransactionCategories(model, settings, cut, embeddedIncomeCategories(tx))
	if !reflect.DeepEqual(before, after) {
		t.Fatalf("another account's gap changed the cushion: before=%+v after=%+v", before, after)
	}
}

func TestEmbeddedIncomePreservesEarlierCycleDeficits(t *testing.T) {
	for _, priorBill := range []float64{1000, 10000, 20000} {
		t.Run(fmt.Sprintf("prior bill %.2f", priorBill), func(t *testing.T) {
			model, settings, tx := embeddedIncomeFixture()
			prior := bill("prior-commitment", "2026-11-19", priorBill)
			prior.EndDate = ptr("2026-11-19")
			model.Schedules = append(model.Schedules, prior)
			settings.TransactionIDs = append(settings.TransactionIDs, prior.ID)
			cut := stamp("2026-11-28T16:00:00Z")
			before := BuildAtCut(model, settings, cut)
			summary := BuildAtCutWithTransactionCategories(model, settings, cut, embeddedIncomeCategories(tx))
			priorDeficit := min(0.0, 7458.34-priorBill)

			assertMoney(t, before.FundingRoom, *money(9381.85 + priorDeficit))
			assertMoney(t, summary.CheckingAvailable, 7768.96)
			assertMoney(t, summary.IncomeFunded, 1612.89)
			assertMoney(t, summary.FundingRoom, *money(1958.22 + priorDeficit))
			assertMoney(t, summary.NextCycleCarryover, *money(1958.22 + priorDeficit))
		})
	}
}
