package domain

import (
	"testing"

	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

func evidenceCashAccount(id, name string) types.Account {
	floor := 0.0
	return types.Account{ID: id, Name: name, Kind: types.AccountKindCash, MinBalance: &floor, Enabled: true, Display: types.PassthroughDisplay(id, name)}
}

func evidenceOneTime(t *testing.T, id, name, date, amount string, source *string, destinations []string) types.Transaction {
	return types.Transaction{ID: id, Name: name, SourceAccountID: source, Destinations: destinations, Enabled: true,
		PostedTime: mustMidnightUnix(t, date), TransactionTime: mustMidnightUnix(t, date),
		Amount: types.TransactionAmountResolution{Resolver: "expression", Config: map[string]any{"expression": amount}}}
}

// The server-owned funding-gap evidence matches what the client derivation
// produces for the same projection: funding account, month-window opening,
// rounded required, available, and unfulfilled amounts, and the ordered
// in-window ledger. The frontend contract test captures the client oracle
// for this same scenario.
func TestFundingGapEvidenceMatchesClientDerivation(t *testing.T) {
	cash := "checking"
	model := &types.FinancialModel{
		Accounts: []types.Account{evidenceCashAccount(cash, "Cash")},
		Transactions: []types.Transaction{
			evidenceOneTime(t, "salary", "Salary", "2026-02-05", "500", nil, []string{cash}),
			evidenceOneTime(t, "bill", "Bill", "2026-02-06", "300", &cash, nil),
			evidenceOneTime(t, "bigbill", "Big bill", "2026-02-07", "1500", &cash, nil),
		},
		Checkpoints: []types.Checkpoint{{AccountID: cash, Balance: 1000, ObservedAt: mustDayCloseUnix(t, "2026-01-31")}},
	}
	settings := &types.ProjectionRuntimeSettings{FallbackProjectionStartDate: "2026-02-01", HorizonYears: 1}
	_, result, err := ProjectCore(model, settings, types.ModelOverrides{}, nil, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.TransactionEvents) != 3 {
		t.Fatalf("events = %d, want 3", len(result.TransactionEvents))
	}
	var failure *types.TransactionEventWire
	for index := range result.TransactionEvents {
		if result.TransactionEvents[index].Origin.TransactionID == "bigbill" {
			failure = &result.TransactionEvents[index]
		} else if result.TransactionEvents[index].FundingGap != nil {
			t.Fatalf("unexpected evidence on funded event %s", result.TransactionEvents[index].Origin.TransactionID)
		}
	}
	if failure == nil {
		t.Fatal("missing bigbill event")
	}
	if failure.Fulfillment == nil || failure.Fulfillment.UnfulfilledAmount != 300 {
		t.Fatalf("fulfillment = %+v, want unfulfilled 300", failure.Fulfillment)
	}
	evidence := failure.FundingGap
	if evidence == nil {
		t.Fatal("missing funding gap evidence")
	}
	if evidence.FundingAccountID != cash || evidence.FundingAccountName != "Cash" {
		t.Fatalf("funding account = %s %s, want checking Cash", evidence.FundingAccountID, evidence.FundingAccountName)
	}
	if evidence.OpeningBalance != 1000 || evidence.RequiredAmount != 1500 || evidence.AvailableAmount != 1200 || evidence.UnfulfilledAmount != 300 {
		t.Fatalf("evidence amounts = %+v, want opening 1000 required 1500 available 1200 unfulfilled 300", evidence)
	}
	if evidence.WindowStartDate != "2026-02-01" {
		t.Fatalf("window start = %s, want 2026-02-01", evidence.WindowStartDate)
	}
	if len(evidence.Entries) != 2 {
		t.Fatalf("entries = %+v, want salary and bill", evidence.Entries)
	}
	salary, bill := evidence.Entries[0], evidence.Entries[1]
	if salary.ID != "projected-salary-2026-02-05-0" {
		t.Fatalf("salary entry id = %s", salary.ID)
	}
	if bill.ID != "projected-bill-2026-02-06-1" {
		t.Fatalf("bill entry id = %s", bill.ID)
	}
	if salary.TransactionID != "salary" || salary.Date != "2026-02-05" || salary.Name != "Salary" || salary.Amount != 500 || salary.Flow != "income" || salary.IconKind != "income" || salary.CounterpartAccountName != nil {
		t.Fatalf("salary entry = %+v", salary)
	}
	if bill.TransactionID != "bill" || bill.Date != "2026-02-06" || bill.Name != "Bill" || bill.Amount != -300 || bill.Flow != "expense" || bill.IconKind != "other" || bill.CounterpartAccountName != nil {
		t.Fatalf("bill entry = %+v", bill)
	}
	ids := map[string]bool{}
	for _, entry := range evidence.Entries {
		if entry.ID == "" || ids[entry.ID] {
			t.Fatalf("entry ids not unique: %+v", evidence.Entries)
		}
		ids[entry.ID] = true
	}
}

// Transfers in the window name their counterparty account for the inspector.
func TestFundingGapEvidenceNamesTransferCounterparty(t *testing.T) {
	cash, savings := "checking", "savings"
	model := &types.FinancialModel{
		Accounts: []types.Account{evidenceCashAccount(cash, "Cash"), evidenceCashAccount(savings, "Savings")},
		Transactions: []types.Transaction{
			evidenceOneTime(t, "move", "Move to savings", "2026-02-05", "200", &cash, []string{savings}),
			evidenceOneTime(t, "bigbill", "Big bill", "2026-02-06", "1500", &cash, nil),
		},
		Checkpoints: []types.Checkpoint{{AccountID: cash, Balance: 1000, ObservedAt: mustDayCloseUnix(t, "2026-01-31")}},
	}
	settings := &types.ProjectionRuntimeSettings{FallbackProjectionStartDate: "2026-02-01", HorizonYears: 1}
	_, result, err := ProjectCore(model, settings, types.ModelOverrides{}, nil, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	var failure *types.TransactionEventWire
	for index := range result.TransactionEvents {
		if result.TransactionEvents[index].Origin.TransactionID == "bigbill" {
			failure = &result.TransactionEvents[index]
		}
	}
	if failure == nil || failure.FundingGap == nil {
		t.Fatalf("missing evidence: %+v", failure)
	}
	evidence := failure.FundingGap
	if evidence.OpeningBalance != 1000 || evidence.RequiredAmount != 1500 || evidence.AvailableAmount != 800 || evidence.UnfulfilledAmount != 700 {
		t.Fatalf("evidence amounts = %+v, want opening 1000 required 1500 available 800 unfulfilled 700", evidence)
	}
	if len(evidence.Entries) != 1 {
		t.Fatalf("entries = %+v, want the transfer only", evidence.Entries)
	}
	entry := evidence.Entries[0]
	if entry.TransactionID != "move" || entry.Amount != -200 || entry.Flow != "transfer" {
		t.Fatalf("transfer entry = %+v", entry)
	}
	if entry.CounterpartAccountName == nil || *entry.CounterpartAccountName != "Savings" {
		t.Fatalf("transfer counterparty = %+v, want Savings", entry.CounterpartAccountName)
	}
}

// A later same-day deposit is excluded from the failed payment's ledger,
// while an earlier movement stays.
func TestFundingGapEvidenceExcludesLaterDeposits(t *testing.T) {
	cash := "checking"
	salary := evidenceOneTime(t, "salary", "Salary", "2026-02-05", "500", nil, []string{cash})
	salary.TransactionTime = mustMidnightUnix(t, "2026-02-05")
	bigbill := evidenceOneTime(t, "bigbill", "Big bill", "2026-02-06", "2000", &cash, nil)
	bigbill.TransactionTime = mustMidnightUnix(t, "2026-02-06")
	late := evidenceOneTime(t, "late", "Late income", "2026-02-06", "10000", nil, []string{cash})
	late.TransactionTime = mustMidnightUnix(t, "2026-02-06") + 3600
	model := &types.FinancialModel{
		Accounts:     []types.Account{evidenceCashAccount(cash, "Cash")},
		Transactions: []types.Transaction{salary, bigbill, late},
		Checkpoints:  []types.Checkpoint{{AccountID: cash, Balance: 1000, ObservedAt: mustDayCloseUnix(t, "2026-01-31")}},
	}
	settings := &types.ProjectionRuntimeSettings{FallbackProjectionStartDate: "2026-02-01", HorizonYears: 1}
	_, result, err := ProjectCore(model, settings, types.ModelOverrides{}, nil, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	var failure *types.TransactionEventWire
	for index := range result.TransactionEvents {
		if result.TransactionEvents[index].Origin.TransactionID == "bigbill" {
			failure = &result.TransactionEvents[index]
		}
	}
	if failure == nil || failure.FundingGap == nil {
		t.Fatalf("missing evidence: %+v", failure)
	}
	evidence := failure.FundingGap
	if evidence.AvailableAmount != 1500 || evidence.UnfulfilledAmount != 500 {
		t.Fatalf("evidence amounts = %+v, want available 1500 unfulfilled 500", evidence)
	}
	if len(evidence.Entries) != 1 || evidence.Entries[0].TransactionID != "salary" {
		t.Fatalf("entries = %+v, want the salary only", evidence.Entries)
	}
}

// A bank row applies on its posted day: the ledger carries the posted day
// even when the occurred day differs.
func TestFundingGapEvidenceUsesPostedDayForBankRows(t *testing.T) {
	cash := "checking"
	charge := types.Transaction{ID: "charge", Name: "Corner Store", SourceAccountID: &cash, Enabled: true, Source: "banksync",
		PostedTime: mustMidnightUnix(t, "2026-02-06") + 12*3600, TransactionTime: mustMidnightUnix(t, "2026-02-04") + 12*3600,
		Amount: types.TransactionAmountResolution{Resolver: "expression", Config: map[string]any{"expression": "50"}}}
	bigbill := evidenceOneTime(t, "bigbill", "Big bill", "2026-02-12", "1500", &cash, nil)
	model := &types.FinancialModel{
		Accounts:     []types.Account{evidenceCashAccount(cash, "Cash")},
		Transactions: []types.Transaction{charge, bigbill},
		Checkpoints:  []types.Checkpoint{{AccountID: cash, Balance: 1000, ObservedAt: mustDayCloseUnix(t, "2026-02-01")}},
	}
	settings := &types.ProjectionRuntimeSettings{FallbackProjectionStartDate: "2026-02-10", HorizonYears: 1}
	_, result, err := ProjectCore(model, settings, types.ModelOverrides{}, nil, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	var failure *types.TransactionEventWire
	for index := range result.TransactionEvents {
		if result.TransactionEvents[index].Origin.TransactionID == "bigbill" {
			failure = &result.TransactionEvents[index]
		}
	}
	if failure == nil || failure.FundingGap == nil {
		t.Fatalf("missing evidence: %+v", failure)
	}
	evidence := failure.FundingGap
	if evidence.OpeningBalance != 950 || evidence.AvailableAmount != 950 || evidence.UnfulfilledAmount != 550 {
		t.Fatalf("evidence amounts = %+v, want opening 950 available 950 unfulfilled 550", evidence)
	}
	if len(evidence.Entries) != 1 {
		t.Fatalf("entries = %+v, want the posted-day charge only", evidence.Entries)
	}
	entry := evidence.Entries[0]
	if entry.ID != "recorded-charge" || entry.Date != "2026-02-06" || entry.Amount != -50 {
		t.Fatalf("recorded entry = %+v", entry)
	}
}
func TestFundingGapEvidenceIncludesRecordedActuals(t *testing.T) {
	cash := "checking"
	model := &types.FinancialModel{
		Accounts: []types.Account{evidenceCashAccount(cash, "Cash")},
		Transactions: []types.Transaction{
			evidenceOneTime(t, "bill", "Bill", "2026-02-05", "100", &cash, nil),
			evidenceOneTime(t, "bigbill", "Big bill", "2026-02-12", "1500", &cash, nil),
		},
		Checkpoints: []types.Checkpoint{{AccountID: cash, Balance: 1000, ObservedAt: mustDayCloseUnix(t, "2026-02-01")}},
	}
	settings := &types.ProjectionRuntimeSettings{FallbackProjectionStartDate: "2026-02-10", HorizonYears: 1}
	_, result, err := ProjectCore(model, settings, types.ModelOverrides{}, nil, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	var failure *types.TransactionEventWire
	for index := range result.TransactionEvents {
		if result.TransactionEvents[index].Origin.TransactionID == "bigbill" {
			failure = &result.TransactionEvents[index]
		}
	}
	if failure == nil || failure.FundingGap == nil {
		t.Fatalf("missing evidence: %+v", failure)
	}
	evidence := failure.FundingGap
	if evidence.OpeningBalance != 900 || evidence.RequiredAmount != 1500 || evidence.AvailableAmount != 900 || evidence.UnfulfilledAmount != 600 {
		t.Fatalf("evidence amounts = %+v, want opening 900 required 1500 available 900 unfulfilled 600", evidence)
	}
	if len(evidence.Entries) != 1 {
		t.Fatalf("entries = %+v, want the recorded bill only", evidence.Entries)
	}
	entry := evidence.Entries[0]
	if entry.ID != "recorded-bill" || entry.TransactionID != "bill" || entry.Date != "2026-02-05" || entry.Amount != -100 {
		t.Fatalf("recorded entry = %+v", entry)
	}
}

// The icon kind follows the transaction's category group (leaves resolve
// to their group) and falls back to the served flow.
func TestFundingLedgerIconKind(t *testing.T) {
	cases := []struct {
		category string
		flow     string
		want     string
	}{
		{"FOOD_AND_DRINK_GROCERIES", "expense", "groceries"},
		{"FOOD_AND_DRINK", "expense", "groceries"},
		{"RENT_AND_UTILITIES_PHONE", "expense", "housing"},
		{"RENT_AND_UTILITIES", "expense", "housing"},
		{"HOME_IMPROVEMENT", "expense", "repair"},
		{"GOVERNMENT_AND_NON_PROFIT_TAXES_AND_GOVERNMENT_FEES", "expense", "tax"},
		{"GOVERNMENT_AND_NON_PROFIT", "expense", "tax"},
		{"TRANSFER_IN_ACCOUNT_TRANSFER", "expense", "transfer"},
		{"TRANSFER_OUT_PAYMENTS_TO_PEOPLE", "income", "transfer"},
		{"INCOME", "expense", "income"},
		{"TRAVEL", "expense", "other"},
		{"FUTURE_CATEGORY", "expense", "other"},
		{"", "expense", "other"},
		{"", "income", "income"},
		{"", "transfer", "transfer"},
	}
	for _, tc := range cases {
		if got := FundingLedgerIconKind(tc.category, tc.flow); got != tc.want {
			t.Fatalf("FundingLedgerIconKind(%q, %q) = %q, want %q", tc.category, tc.flow, got, tc.want)
		}
	}
}
