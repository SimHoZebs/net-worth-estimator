package domain

import (
	"testing"
	"time"

	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

// The six lifecycle states every participation surface decides over. The
// matrix tests below pin one expected row per surface, derived from plain
// checkpoint and amount arithmetic (a $100 expense against a $1,000
// checkpoint, a $500 payment against a $500 statement, and so on).
type participationState struct {
	name    string
	pending bool
	void    bool
	enabled bool
	claimed bool
}

var participationStates = []participationState{
	{name: "pending disabled unclaimed", pending: true, enabled: false},
	{name: "pending enabled claimed", pending: true, enabled: true, claimed: true},
	{name: "void disabled", void: true, enabled: false},
	{name: "void enabled", void: true, enabled: true},
	{name: "settled enabled", enabled: true},
	{name: "settled owner-disabled", enabled: false},
}

func participationClaim(state participationState) *types.TransactionClaim {
	if !state.claimed {
		return nil
	}
	return &types.TransactionClaim{ScheduleID: "rent", OccurrenceDate: "2026-03-01"}
}

// Execution: enabled alone decides whether the $100 expense moves the
// $1,000 starting balance. Expected final balances are 1000 minus 100
// exactly for the three enabled states.
func TestExecutionParticipationMatrix(t *testing.T) {
	want := []float64{1000, 900, 1000, 900, 900, 1000}
	for index, state := range participationStates {
		t.Run(state.name, func(t *testing.T) {
			account := "checking"
			source := account
			transaction := types.Transaction{
				ID:              "matrix-tx",
				Name:            "Matrix expense",
				SourceAccountID: &source,
				Amount:          expenseAmount("100"),
				TransactionTime: time.Date(2026, time.March, 1, 11, 0, 0, 0, time.UTC).Unix(),
				Enabled:         state.enabled,
				Source:          "banksync",
				Pending:         state.pending,
				Void:            state.void,
				Claim:           participationClaim(state),
			}
			run, err := Simulate(types.SimulationRequest{
				Model: types.SimulationInputs{
					Accounts:     []types.Account{cashAccount(account)},
					Transactions: []types.Transaction{transaction},
				},
				InitialState: types.SimulationState{
					Balances:                         map[string]float64{account: 1000},
					LatestRealizedTransactionAmounts: map[string]float64{},
					RealizedTransactionAmountsByYear: map[string]map[string]float64{},
				},
				StartDate: "2026-02-25",
				EndDate:   "2026-03-05",
			})
			if err != nil {
				t.Fatalf("simulate: %v", err)
			}
			if got := run.FinalState.Balances[account]; got != want[index] {
				t.Fatalf("final balance = %v, want %v", got, want[index])
			}
		})
	}
}

// Confirmed payment: only a settled enabled $500 payment matches the $500
// statement remainder. Pending, void, and disabled rows never confirm,
// including the pending enabled claimed hold that already executed.
func TestConfirmedPaymentParticipationMatrix(t *testing.T) {
	want := []int{0, 0, 0, 0, 1, 0}
	checking, card := "checking", "card"
	posted := statementTestTime(t, "2026-01-31")
	statement := derivedStatement(t, card, "2026-01-31", 500)
	reads := []types.StatementAllocationRead{{
		Statement:   statement,
		Allocations: []types.StatementAllocation{},
		Allocated:   0,
		Remaining:   500,
	}}
	for index, state := range participationStates {
		t.Run(state.name, func(t *testing.T) {
			transaction := types.Transaction{
				ID:              "payment",
				Name:            "Card payment",
				SourceAccountID: &checking,
				Destinations:    []string{card},
				Amount:          statementTestAmount("500"),
				TransactionTime: posted,
				Enabled:         state.enabled,
				Pending:         state.pending,
				Void:            state.void,
				Claim:           participationClaim(state),
			}
			if !state.pending && !state.void {
				transaction.PostedTime = posted
			}
			model := &types.FinancialModel{
				Accounts: []types.Account{
					{ID: checking, Kind: types.AccountKindCash, Enabled: true},
					{ID: card, Kind: types.AccountKindCreditCard, Enabled: true},
				},
				Transactions: []types.Transaction{transaction},
			}
			matches, _ := StatementPaymentSuggestions(model, nil, "payment", reads, map[string]string{})
			if len(matches) != want[index] {
				t.Fatalf("matches = %+v, want %d", matches, want[index])
			}
			if want[index] == 1 && matches[0].Payment.Amount != 500 {
				t.Fatalf("payment amount = %v, want 500", matches[0].Payment.Amount)
			}
		})
	}
}

// Funding recorded entries: a recorded actual appears in the gap ledger
// when it executed and is not void. That includes the pending enabled
// claimed hold (already executed in the projection) and the settled
// enabled row; every disabled or void row stays out. Amounts are the
// distinct per-state amounts, so inclusion is visible in the ledger sums:
// -20 (state 1) and -50 (state 4).
func TestFundingRecordedParticipationMatrix(t *testing.T) {
	cash := "checking"
	amounts := []string{"10", "20", "30", "40", "50", "60"}
	transactions := make([]types.Transaction, 0, len(participationStates))
	realized := map[string]float64{}
	for index, state := range participationStates {
		id := "state-" + string(rune('0'+index))
		transactions = append(transactions, types.Transaction{
			ID:              id,
			Name:            state.name,
			SourceAccountID: &cash,
			Amount:          expenseAmount(amounts[index]),
			TransactionTime: mustMidnightUnix(t, "2026-02-05"),
			PostedTime:      mustMidnightUnix(t, "2026-02-05"),
			Enabled:         state.enabled,
			Pending:         state.pending,
			Void:            state.void,
			Claim:           participationClaim(state),
		})
		realized[id] = float64((index + 1) * 10)
	}
	model := &types.FinancialModel{
		Accounts:     []types.Account{evidenceCashAccount(cash, "Cash")},
		Transactions: transactions,
	}
	path := &types.ProjectionPath{
		EffectiveModel:      *model,
		ProjectionStartDate: "2026-02-10",
		TransactionEvents: []types.TransactionEvent{{
			Date:            "2026-02-10",
			Sequence:        0,
			Origin:          types.TransactionOrigin{TransactionID: "bigbill"},
			RequestedAmount: 1000,
		}},
	}
	path.ProjectionStartTransactionState.LatestRealizedTransactionAmounts = realized
	failure := &types.TransactionEventWire{
		Date:            "2026-02-10",
		Sequence:        0,
		Origin:          types.TransactionOrigin{TransactionID: "bigbill"},
		RequestedAmount: 1000,
	}
	accountsByID := map[string]types.Account{cash: evidenceCashAccount(cash, "Cash")}
	entries := fundingGapLedgerEntries(path, failure, cash, "2026-02-01", accountsByID, fundingSourcesOf(model))
	if len(entries) != 2 {
		t.Fatalf("recorded entries = %+v, want states 1 and 4 only", entries)
	}
	if entries[0].TransactionID != "state-1" || entries[0].Amount != -20 {
		t.Fatalf("first entry = %+v, want state-1 at -20", entries[0])
	}
	if entries[1].TransactionID != "state-4" || entries[1].Amount != -50 {
		t.Fatalf("second entry = %+v, want state-4 at -50", entries[1])
	}
}

// Claimed-average baseline: claimed actuals are enabled, non-void claimed
// rows. The pending enabled claimed hold counts (state 1, $20 on
// 2026-01-02) alongside the settled enabled claimed row (state 4, $50 on
// 2026-01-05); with exactly those two claims the robust average is their
// mean, $35, never the fallback.
func TestClaimedAverageParticipationMatrix(t *testing.T) {
	amounts := []string{"10", "20", "30", "40", "50", "60"}
	dates := []string{"2026-01-01", "2026-01-02", "2026-01-03", "2026-01-04", "2026-01-05", "2026-01-06"}
	transactions := make([]types.Transaction, 0, len(participationStates))
	for index, state := range participationStates {
		claim := &types.TransactionClaim{ScheduleID: "rent", OccurrenceDate: types.IsoDate(dates[index])}
		if index == 0 {
			claim = nil // pending disabled unclaimed: the one unclaimed state
		}
		transactions = append(transactions, types.Transaction{
			ID:              "claimed-" + string(rune('0'+index)),
			Name:            state.name,
			Amount:          expenseAmount(amounts[index]),
			TransactionTime: mustMidnightUnix(t, dates[index]),
			Enabled:         state.enabled,
			Pending:         state.pending,
			Void:            state.void,
			Claim:           claim,
		})
	}
	claims := ClaimedAmountsBySchedule(transactions)["rent"]
	want := []ClaimedAmount{
		{OccurrenceDate: "2026-01-02", Cents: 2000},
		{OccurrenceDate: "2026-01-05", Cents: 5000},
	}
	if len(claims) != len(want) {
		t.Fatalf("claims = %+v, want %+v", claims, want)
	}
	for index := range want {
		if claims[index] != want[index] {
			t.Fatalf("claims[%d] = %+v, want %+v", index, claims[index], want[index])
		}
	}
	if got := ClaimedAverage(claims, "", 999, DefaultClaimedAverageConfig); got != 35 {
		t.Fatalf("claimed average = %v, want 35 (mean of 20 and 50)", got)
	}
}

// Settled only (stored rows): pattern-occurrence guards, receipt
// attachment, the settled posted-time requirement, and Safe Spending's
// posted-basis coverage inside evidence count a row only when it is
// neither pending nor void. Enabled is not part of this rule — surfaces
// that need it gate on it separately (pattern occurrences do; receipt
// attachment does not) — so the settled owner-disabled state still
// satisfies this rule alone.
func TestSettledOnlyParticipationMatrix(t *testing.T) {
	want := []bool{false, false, false, false, true, true}
	for index, state := range participationStates {
		t.Run(state.name, func(t *testing.T) {
			transaction := types.Transaction{
				ID:      "matrix-tx",
				Enabled: state.enabled,
				Pending: state.pending,
				Void:    state.void,
				Claim:   participationClaim(state),
			}
			if got := SettledParticipates(transaction); got != want[index] {
				t.Fatalf("SettledParticipates = %v, want %v", got, want[index])
			}
		})
	}
}

// Settled only (analysis snapshots): income, BNPL, closing-day, transfer,
// and stream detection read bank facts through
// AnalysisSettledParticipates. The snapshot carries no enabled or claim
// state, so the pending enabled claimed hold is excluded exactly like the
// unclaimed pending row, and only the two settled states count.
func TestAnalysisSettledOnlyParticipationMatrix(t *testing.T) {
	want := []bool{false, false, false, false, true, true}
	for index, state := range participationStates {
		t.Run(state.name, func(t *testing.T) {
			transaction := types.AnalysisTransaction{
				TransactionID: "matrix-tx",
				Pending:       state.pending,
				Void:          state.void,
			}
			if got := AnalysisSettledParticipates(transaction); got != want[index] {
				t.Fatalf("AnalysisSettledParticipates = %v, want %v", got, want[index])
			}
		})
	}
}

// Sharing feed: sharing-policy coverage excludes void rows only. Pending
// and owner-disabled rows qualify exactly like settled ones, because the
// policy's account and date coverage decides visibility.
func TestSharingFeedParticipationMatrix(t *testing.T) {
	want := []bool{true, true, false, false, true, true}
	for index, state := range participationStates {
		t.Run(state.name, func(t *testing.T) {
			transaction := types.Transaction{
				ID:      "matrix-tx",
				Enabled: state.enabled,
				Pending: state.pending,
				Void:    state.void,
				Claim:   participationClaim(state),
			}
			if got := SharingFeedParticipates(transaction); got != want[index] {
				t.Fatalf("SharingFeedParticipates = %v, want %v", got, want[index])
			}
		})
	}
}

// Unclaimed pending hold: sync repricing selects only the pending,
// non-void, unclaimed state, so exactly one of the six states qualifies.
func TestUnclaimedPendingHoldParticipationMatrix(t *testing.T) {
	want := []bool{true, false, false, false, false, false}
	for index, state := range participationStates {
		t.Run(state.name, func(t *testing.T) {
			transaction := types.Transaction{
				ID:      "matrix-tx",
				Enabled: state.enabled,
				Pending: state.pending,
				Void:    state.void,
				Claim:   participationClaim(state),
			}
			if got := UnclaimedPendingHoldParticipates(transaction); got != want[index] {
				t.Fatalf("UnclaimedPendingHoldParticipates = %v, want %v", got, want[index])
			}
		})
	}
}

// Evidence excludes projected rows even when enabled and settled: the
// projected exclusion spending review previously re-derived by hand is
// part of the evidence rule itself.
func TestEvidenceParticipationExcludesProjected(t *testing.T) {
	transaction := types.Transaction{
		ID:              "projected-tx",
		Enabled:         true,
		Source:          "projected",
		TransactionTime: mustMidnightUnix(t, "2026-03-01"),
	}
	if EvidenceParticipates(transaction) {
		t.Fatal("projected settled enabled row counts as evidence, want excluded")
	}
}
