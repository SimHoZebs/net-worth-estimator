package domain

import (
	"math"
	"testing"

	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

// The funding assessment reads the simulation's own pre-event balances and
// remaining cap carried on each event. Rows stay the presentation concern:
// funding goldens do not change, and sub-dollar headroom survives rounding.
func TestFundingUsesCarriedPreBalances(t *testing.T) {
	source := "cash"
	floor := 0.0
	bill := func(id, date, amount string) types.Transaction {
		return types.Transaction{ID: id, Name: id, SourceAccountID: &source, Enabled: true,
			PostedTime: mustMidnightUnix(t, date), TransactionTime: mustMidnightUnix(t, date),
			Amount: types.TransactionAmountResolution{Resolver: "expression", Config: map[string]any{"expression": amount}}}
	}
	model := &types.FinancialModel{
		Accounts: []types.Account{{ID: "cash", Name: "Cash", Kind: types.AccountKindCash, MinBalance: &floor, Enabled: true, Display: types.PassthroughDisplay("cash", "Cash")}},
		Transactions: []types.Transaction{
			bill("bill-one", "2026-02-02", "6.49"),
			bill("bill-two", "2026-02-03", "6.49"),
		},
		Checkpoints: []types.Checkpoint{{AccountID: "cash", Balance: 10, ObservedAt: mustDayCloseUnix(t, "2026-02-01")}},
	}
	settings := &types.ProjectionRuntimeSettings{FallbackProjectionStartDate: "2026-02-01", HorizonYears: 1}
	path, result, err := ProjectRawFinancialModel(model, settings, types.ModelOverrides{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(path.TransactionEvents) != 2 {
		t.Fatalf("events = %d, want 2", len(path.TransactionEvents))
	}
	second := path.TransactionEvents[1]
	if second.BalancesBefore == nil {
		t.Fatal("simulation did not carry pre-event balances")
	}
	if diff := math.Abs(second.BalancesBefore["cash"] - 3.51); diff > 1e-9 {
		t.Fatalf("carried headroom = %v, want 3.51", second.BalancesBefore["cash"])
	}
	var public *types.TransactionEventWire
	for index := range result.TransactionEvents {
		if result.TransactionEvents[index].Origin.TransactionID == "bill-two" {
			public = &result.TransactionEvents[index]
		}
	}
	if public == nil {
		t.Fatal("missing public bill-two event")
	}
	if public.Fulfillment == nil || public.Fulfillment.UnfulfilledAmount != 2.98 {
		t.Fatalf("unfulfilled = %+v, want 2.98", public.Fulfillment)
	}
	if public.AvailableAmount == nil || *public.AvailableAmount != 3.51 {
		t.Fatalf("available = %v, want 3.51 (simulation headroom at cents)", public.AvailableAmount)
	}
}

// Carried balances win over row reconstruction: rows that disagree with the
// simulation must not move the assessment.
func TestFundingPrefersCarriedBalancesOverRows(t *testing.T) {
	source := "cash"
	floor := 0.0
	transaction := types.Transaction{ID: "bill", Name: "Bill", SourceAccountID: &source, Enabled: true}
	account := types.Account{ID: source, Name: "Cash", Kind: types.AccountKindCash, MinBalance: &floor, Enabled: true, Display: types.PassthroughDisplay(source, "Cash")}
	event := types.TransactionEvent{
		Date: "2026-02-05", Sequence: 1,
		Origin:          types.TransactionOrigin{TransactionID: transaction.ID},
		RequestedAmount: 6.49, RealizedAmount: 3.51,
		AccountDeltas:  []types.TransactionAccountDelta{{AccountID: source, Delta: -3.51}},
		BalancesBefore: map[string]float64{source: 3.51},
	}
	// A row that would reconstruct 103.51 instead of the carried 3.51.
	row := types.ProjectionRow{
		Date:             event.Date,
		AccountSnapshots: []types.AccountSnapshot{{AccountID: source, Balance: 100}},
	}
	model := types.FinancialModel{Accounts: []types.Account{account}, Transactions: []types.Transaction{transaction}}
	path := &types.ProjectionPath{
		EffectiveModel: model, Rows: []types.ProjectionRow{row},
		TransactionEvents: []types.TransactionEvent{event},
	}
	public := publicTransactionEvents(path)[0]
	if public.AvailableAmount == nil || *public.AvailableAmount != 3.51 {
		t.Fatalf("available = %v, want 3.51 from carried headroom", public.AvailableAmount)
	}
}
