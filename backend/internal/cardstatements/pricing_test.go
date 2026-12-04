package cardstatements

import (
	"testing"
	"time"

	"github.com/simhozebs/net-worth-estimator/backend/internal/domain"
	"github.com/simhozebs/net-worth-estimator/backend/internal/evidence"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

// fakeEvidence is a minimal in-memory Evidence for statement pricing tests. It
// replays static posted amounts with the same gate as production: pending is
// excluded, an unresolved amount or unknown routing in the replayed span
// leaves the balance unknown, and chronology follows the canonical instant
// with posted time as the settlement bound. Amounts resolve at the replay
// instant so recorded facts never borrow later observations.
type fakeEvidence struct {
	cut          int64
	cashAsOf     string
	checkpoints  []types.Checkpoint
	transactions []types.Transaction
	amounts      map[string]float64
	unresolved   map[string]bool
}

func (f *fakeEvidence) Cut() int64 { return f.cut }

func (f *fakeEvidence) CashAsOf() string { return f.cashAsOf }

func (f *fakeEvidence) RecordedBalanceAt(cut int64) RecordedBalance {
	latest := map[string]types.Checkpoint{}
	for _, cp := range f.checkpoints {
		if cp.ObservedAt > cut {
			continue
		}
		if old, ok := latest[cp.AccountID]; !ok || cp.ObservedAt > old.ObservedAt {
			latest[cp.AccountID] = cp
		}
	}
	balances := map[string]float64{}
	for id, cp := range latest {
		total := cp.Balance
		unknown := false
		for i := range f.transactions {
			tx := &f.transactions[i]
			if tx.Pending || !evidence.Touches(*tx, id) {
				continue
			}
			if !evidence.Posted(*tx, cut) {
				continue
			}
			if domain.TransactionInstant(tx) <= cp.ObservedAt {
				continue
			}
			if len(tx.Destinations) > 1 {
				unknown = true
				break
			}
			amount, ok := f.amounts[tx.ID]
			if !ok || f.unresolved[tx.ID] {
				unknown = true
				break
			}
			total += evidence.CashDelta(*tx, id, amount)
		}
		if !unknown {
			balances[id] = total
		}
	}
	return RecordedBalance{Latest: latest, Balances: balances}
}

func (f *fakeEvidence) EarliestCheckpointAfter(cardID string, afterExclusive, uptoInclusive int64) (types.Checkpoint, bool) {
	var earliest types.Checkpoint
	found := false
	for _, cp := range f.checkpoints {
		if cp.AccountID != cardID {
			continue
		}
		if cp.ObservedAt <= afterExclusive || cp.ObservedAt > uptoInclusive {
			continue
		}
		if !found || cp.ObservedAt < earliest.ObservedAt {
			earliest, found = cp, true
		}
	}
	return earliest, found
}

func (f *fakeEvidence) PostedDeltaBetween(cardID string, fromExclusive, toInclusive int64) (float64, bool) {
	if toInclusive <= fromExclusive {
		return 0, true
	}
	total := 0.0
	for i := range f.transactions {
		tx := &f.transactions[i]
		if tx.Pending || !evidence.Touches(*tx, cardID) {
			continue
		}
		if !evidence.RecordedByCut(*tx, toInclusive) {
			continue
		}
		settled := max(domain.TransactionInstant(tx), tx.PostedTime)
		if settled <= fromExclusive || settled > toInclusive {
			continue
		}
		if len(tx.Destinations) > 1 {
			return 0, false
		}
		amount, ok := f.amounts[tx.ID]
		if !ok || f.unresolved[tx.ID] {
			return 0, false
		}
		total += evidence.CashDelta(*tx, cardID, amount)
	}
	return total, true
}

func (f *fakeEvidence) RecordedAmount(transactionID string) (float64, bool) {
	if f.unresolved[transactionID] {
		return 0, false
	}
	amount, ok := f.amounts[transactionID]
	return amount, ok
}

func (f *fakeEvidence) ResolveOccurrence(occurrence domain.DatedTransactionOccurrence, date string) (float64, error) {
	return 0, errUnknownForTest
}

func (f *fakeEvidence) HoldAmount(tx types.Transaction) *float64 { return nil }

func (f *fakeEvidence) ClaimSettled(claim types.TransactionClaim) bool { return false }

func (f *fakeEvidence) ClaimPending(claim types.TransactionClaim) bool { return false }

func (f *fakeEvidence) Bills() []types.SafeSpendingBill { return nil }

type fakeError string

func (e fakeError) Error() string { return string(e) }

const errUnknownForTest fakeError = "unknown for test"

func mustClose(t *testing.T, day string) int64 {
	t.Helper()
	cut, err := domain.DayCloseUnix(day)
	if err != nil {
		t.Fatalf("day close %q: %v", day, err)
	}
	return cut
}

func mustStamp(t *testing.T, instant string) int64 {
	t.Helper()
	parsed, err := time.Parse(time.RFC3339, instant)
	if err != nil {
		t.Fatalf("stamp %q: %v", instant, err)
	}
	return parsed.Unix()
}

func cardTx(id, card string, at int64) types.Transaction {
	src := card
	return types.Transaction{
		ID:              id,
		SourceAccountID: &src,
		Amount:          types.TransactionAmountResolution{},
		PostedTime:      at,
		TransactionTime: at,
		Enabled:         true,
		Source:          "banksync",
	}
}

func cardPayment(id, cash, card string, amount float64, at int64, amounts map[string]float64) types.Transaction {
	src := cash
	tx := types.Transaction{
		ID:              id,
		SourceAccountID: &src,
		Destinations:    []string{card},
		Amount:          types.TransactionAmountResolution{},
		PostedTime:      at,
		TransactionTime: at,
		Enabled:         true,
		Source:          "banksync",
	}
	amounts[id] = amount
	return tx
}

func noSourceCredit(id, card string, amount float64, at int64, amounts map[string]float64) types.Transaction {
	tx := types.Transaction{
		ID:              id,
		Destinations:    []string{card},
		Amount:          types.TransactionAmountResolution{},
		PostedTime:      at,
		TransactionTime: at,
		Enabled:         true,
		Source:          "banksync",
	}
	amounts[id] = amount
	return tx
}

func assertCardAmount(t *testing.T, got *float64, want float64, label string) {
	t.Helper()
	if got == nil {
		t.Fatalf("%s = nil, want %.2f", label, want)
	}
	if *got != want {
		t.Fatalf("%s = %.2f, want %.2f", label, *got, want)
	}
}

func TestClosedPricesFromPreviousCloseObservation(t *testing.T) {
	// A $0 balance observed exactly at the Oct 19 close plus a posted $2,615.01
	// charge on Nov 17 is an exact $2,615.01 Nov 19 statement.
	obs := mustClose(t, "2026-10-19")
	chargeAt := mustStamp(t, "2026-11-17T12:00:00Z")
	cut := mustClose(t, "2026-11-19")
	ev := &fakeEvidence{
		cut:      cut,
		cashAsOf: "2026-11-19",
		checkpoints: []types.Checkpoint{
			{AccountID: "card", Balance: 0, ObservedAt: obs},
		},
		transactions: []types.Transaction{cardTx("charge", "card", chargeAt)},
		amounts:      map[string]float64{"charge": 2615.01},
		unresolved:   map[string]bool{},
	}
	got := ClosedStatementBalance(ev, "card", "2026-11-19")
	if got == nil || *got != 2615.01 {
		t.Fatalf("close = %v, want 2615.01", got)
	}
}

func TestClosedPricesFromLaterObservationByReverse(t *testing.T) {
	// A card linked just after the Oct 19 close with its first observation on
	// Nov 05 is priced by removing the posted facts between the close and
	// that observation.
	closeCut := mustClose(t, "2026-10-19")
	chargeAt := mustStamp(t, "2026-10-25T12:00:00Z")
	obsAt := mustClose(t, "2026-11-05")
	ev := &fakeEvidence{
		cut:      obsAt,
		cashAsOf: "2026-11-05",
		checkpoints: []types.Checkpoint{
			{AccountID: "card", Balance: -140, ObservedAt: obsAt},
		},
		transactions: []types.Transaction{cardTx("charge", "card", chargeAt)},
		amounts:      map[string]float64{"charge": 40},
		unresolved:   map[string]bool{},
	}
	_ = closeCut
	got := ClosedStatementBalance(ev, "card", "2026-10-19")
	if got == nil || *got != 100 {
		t.Fatalf("reverse close = %v, want 100", got)
	}
}

func TestClosedStaysUnknownWithoutObservation(t *testing.T) {
	ev := &fakeEvidence{
		cut:        mustClose(t, "2026-11-19"),
		cashAsOf:   "2026-11-19",
		amounts:    map[string]float64{},
		unresolved: map[string]bool{},
	}
	if got := ClosedStatementBalance(ev, "card", "2026-11-19"); got != nil {
		t.Fatalf("close without observation = %v, want nil", *got)
	}
}

func TestClosedStaysUnknownWithUnresolvedFactInSpan(t *testing.T) {
	obs := mustClose(t, "2026-09-19")
	chargeAt := mustStamp(t, "2026-10-10T12:00:00Z")
	cut := mustClose(t, "2026-10-19")
	ev := &fakeEvidence{
		cut:      cut,
		cashAsOf: "2026-10-19",
		checkpoints: []types.Checkpoint{
			{AccountID: "card", Balance: -100, ObservedAt: obs},
		},
		transactions: []types.Transaction{cardTx("charge", "card", chargeAt)},
		amounts:      map[string]float64{},
		unresolved:   map[string]bool{"charge": true},
	}
	if got := ClosedStatementBalance(ev, "card", "2026-10-19"); got != nil {
		t.Fatalf("close with unresolved fact = %v, want nil", *got)
	}
}

func TestUnknownOlderDoesNotBlankUnrelatedNewer(t *testing.T) {
	// Three closes, no payments: the middle period holds an unresolved charge
	// so its row is unknown, but the newer row with only known activity stays
	// known because no payment allocation is ambiguous.
	openObs := mustClose(t, "2026-10-19")
	unresolvedAt := mustStamp(t, "2026-11-10T12:00:00Z")
	knownAt := mustStamp(t, "2026-12-10T12:00:00Z")
	cut := mustClose(t, "2026-12-19")
	model := &types.FinancialModel{
		Accounts: []types.Account{{ID: "card", Kind: types.AccountKindCreditCard, Enabled: true, StatementClosingDay: intDay(19)}},
		Transactions: []types.Transaction{
			cardTx("unknown-charge", "card", unresolvedAt),
			cardTx("known-charge", "card", knownAt),
		},
	}
	ev := &fakeEvidence{
		cut:      cut,
		cashAsOf: "2026-12-19",
		checkpoints: []types.Checkpoint{
			{AccountID: "card", Balance: -100, ObservedAt: openObs},
		},
		transactions: model.Transactions,
		amounts:      map[string]float64{"known-charge": 50},
		unresolved:   map[string]bool{"unknown-charge": true},
	}
	closes := []StatementClose{
		{Date: "2026-10-19", Closed: true},
		{Date: "2026-11-19"},
		{Date: "2026-12-19"},
	}
	rows, exact := CardStatementRows(LedgerInput{
		Evidence: ev,
		Model:    model,
		CardID:   "card",
		Tracked:  map[string]bool{"card": true},
		Closes:   closes,
		Payoffs:  []string{"2027-01-19"},
	})
	if len(rows) != 3 {
		t.Fatalf("rows = %d, want 3", len(rows))
	}
	if rows[0] == nil || *rows[0] != 100 {
		t.Fatalf("opening row = %v, want 100", rows[0])
	}
	if rows[1] != nil {
		t.Fatalf("unknown middle row = %v, want nil", *rows[1])
	}
	if rows[2] == nil || *rows[2] != 50 {
		t.Fatalf("unrelated newer row = %v, want 50", rows[2])
	}
	if exact {
		t.Fatal("exact = true with an unknown row, want false")
	}
}

func TestOpeningUnknownLeavesUnrelatedNewerPriced(t *testing.T) {
	// Opening unknown with no payments or carry: a later $50 period prices.
	chargeAt := mustStamp(t, "2026-11-10T12:00:00Z")
	cut := mustClose(t, "2026-11-19")
	model := &types.FinancialModel{
		Accounts: []types.Account{{ID: "card", Kind: types.AccountKindCreditCard, Enabled: true, StatementClosingDay: intDay(19)}},
		Transactions: []types.Transaction{
			cardTx("charge", "card", chargeAt),
		},
	}
	ev := &fakeEvidence{
		cut:          cut,
		cashAsOf:     "2026-11-19",
		transactions: model.Transactions,
		amounts:      map[string]float64{"charge": 50},
		unresolved:   map[string]bool{},
	}
	closes := []StatementClose{
		{Date: "2026-10-19", Closed: true},
		{Date: "2026-11-19"},
	}
	rows, exact := CardStatementRows(LedgerInput{
		Evidence: ev,
		Model:    model,
		CardID:   "card",
		Tracked:  map[string]bool{"card": true},
		Closes:   closes,
		Payoffs:  []string{"2026-12-19"},
	})
	if len(rows) != 2 {
		t.Fatalf("rows = %d, want 2", len(rows))
	}
	if rows[0] != nil {
		t.Fatalf("unknown opening row = %v, want nil", *rows[0])
	}
	if rows[1] == nil || *rows[1] != 50 {
		t.Fatalf("newer row = %v, want 50", rows[1])
	}
	if exact {
		t.Fatal("exact = true with an unknown row, want false")
	}
}

func TestEstimateOpenCyclePricedWhenLastClosedUnknown(t *testing.T) {
	// The open estimate stays known when the last closed close is unknown but
	// the open period holds only known activity and no payments.
	chargeAt := mustStamp(t, "2026-11-10T12:00:00Z")
	model := &types.FinancialModel{
		Accounts: []types.Account{{ID: "card", Kind: types.AccountKindCreditCard, Enabled: true, StatementClosingDay: intDay(19)}},
		Transactions: []types.Transaction{
			cardTx("charge", "card", chargeAt),
		},
	}
	ev := &fakeEvidence{
		cut:          mustClose(t, "2026-11-19"),
		cashAsOf:     "2026-11-19",
		transactions: model.Transactions,
		amounts:      map[string]float64{"charge": 50},
		unresolved:   map[string]bool{},
	}
	got := estimateOpenCycle(ev, model, "card", 19, "2026-10-19", "2026-11-19", "2026-12-19", map[string]bool{"card": true})
	if got == nil || *got != 50 {
		t.Fatalf("open estimate = %v, want 50", got)
	}
}

func TestKnownCarryIntoUnknownPoisonsNewer(t *testing.T) {
	// Row0 overpaid leaving credit, row1 unknown, row2 known: row2 is nil
	// because the credit would have settled the unknown first.
	openObs := mustClose(t, "2026-10-19")
	payAt := mustStamp(t, "2026-11-05T12:00:00Z")
	unresolvedAt := mustStamp(t, "2026-11-10T12:00:00Z")
	knownAt := mustStamp(t, "2026-12-10T12:00:00Z")
	cut := mustClose(t, "2026-12-19")
	amounts := map[string]float64{}
	model := &types.FinancialModel{
		Accounts: []types.Account{
			{ID: "cash", Kind: types.AccountKindCash, Enabled: true},
			{ID: "card", Kind: types.AccountKindCreditCard, Enabled: true, StatementClosingDay: intDay(19)},
		},
	}
	payment := cardPayment("pay", "cash", "card", 100, payAt, amounts)
	amounts["known-charge"] = 30
	model.Transactions = []types.Transaction{
		payment,
		cardTx("unknown-charge", "card", unresolvedAt),
		cardTx("known-charge", "card", knownAt),
	}
	ev := &fakeEvidence{
		cut:      cut,
		cashAsOf: "2026-12-19",
		checkpoints: []types.Checkpoint{
			{AccountID: "card", Balance: -50, ObservedAt: openObs},
		},
		transactions: model.Transactions,
		amounts:      amounts,
		unresolved:   map[string]bool{"unknown-charge": true},
	}
	closes := []StatementClose{
		{Date: "2026-10-19", Closed: true},
		{Date: "2026-11-19"},
		{Date: "2026-12-19"},
	}
	rows, _ := CardStatementRows(LedgerInput{
		Evidence: ev,
		Model:    model,
		CardID:   "card",
		Tracked:  map[string]bool{"card": true},
		Closes:   closes,
		Payoffs:  []string{"2027-01-19"},
	})
	if len(rows) != 3 {
		t.Fatalf("rows = %d, want 3", len(rows))
	}
	if rows[2] != nil {
		t.Fatalf("poisoned newer row = %v, want nil", *rows[2])
	}
}

func TestConsumedPaymentDoesNotPoisonNewer(t *testing.T) {
	// A $100 payment fully consumed by known row0 leaves unknown row1 with no
	// unsettled carry, so known row2 with no new payments stays priced.
	openObs := mustClose(t, "2026-10-19")
	payAt := mustStamp(t, "2026-10-25T12:00:00Z")
	unresolvedAt := mustStamp(t, "2026-11-10T12:00:00Z")
	knownAt := mustStamp(t, "2026-12-10T12:00:00Z")
	cut := mustClose(t, "2026-12-19")
	amounts := map[string]float64{}
	model := &types.FinancialModel{
		Accounts: []types.Account{
			{ID: "cash", Kind: types.AccountKindCash, Enabled: true},
			{ID: "card", Kind: types.AccountKindCreditCard, Enabled: true, StatementClosingDay: intDay(19)},
		},
	}
	payment := cardPayment("pay", "cash", "card", 100, payAt, amounts)
	amounts["known-charge"] = 30
	model.Transactions = []types.Transaction{
		payment,
		cardTx("unknown-charge", "card", unresolvedAt),
		cardTx("known-charge", "card", knownAt),
	}
	ev := &fakeEvidence{
		cut:      cut,
		cashAsOf: "2026-12-19",
		checkpoints: []types.Checkpoint{
			{AccountID: "card", Balance: -100, ObservedAt: openObs},
		},
		transactions: model.Transactions,
		amounts:      amounts,
		unresolved:   map[string]bool{"unknown-charge": true},
	}
	closes := []StatementClose{
		{Date: "2026-10-19", Closed: true},
		{Date: "2026-11-19"},
		{Date: "2026-12-19"},
	}
	rows, _ := CardStatementRows(LedgerInput{
		Evidence: ev,
		Model:    model,
		CardID:   "card",
		Tracked:  map[string]bool{"card": true},
		Closes:   closes,
		Payoffs:  []string{"2027-01-19"},
	})
	if len(rows) != 3 {
		t.Fatalf("rows = %d, want 3", len(rows))
	}
	if rows[1] != nil {
		t.Fatalf("unknown middle row = %v, want nil", *rows[1])
	}
	if rows[2] == nil || *rows[2] != 30 {
		t.Fatalf("newer row = %v, want 30", rows[2])
	}
}

func TestForwardAndReverseAgree(t *testing.T) {
	// One transaction set with checkpoints on both sides of the Oct 19 close
	// and charges on both sides prices the same balance forward and backward,
	// including a payment as well as a charge.
	beforeObs := mustClose(t, "2026-09-19")
	chargeBeforeAt := mustStamp(t, "2026-10-10T12:00:00Z")
	payAfterAt := mustStamp(t, "2026-10-25T12:00:00Z")
	chargeAfterAt := mustStamp(t, "2026-10-26T12:00:00Z")
	afterObs := mustClose(t, "2026-11-05")
	amounts := map[string]float64{"before": 100, "pay": 40, "after": 20}
	shared := []types.Transaction{
		cardTx("before", "card", chargeBeforeAt),
		{
			ID: "pay", SourceAccountID: ptr("cash"), Destinations: []string{"card"},
			Amount:     types.TransactionAmountResolution{},
			PostedTime: payAfterAt, TransactionTime: payAfterAt,
			Enabled: true, Source: "banksync",
		},
		cardTx("after", "card", chargeAfterAt),
	}
	forward := &fakeEvidence{
		cut:      mustClose(t, "2026-10-19"),
		cashAsOf: "2026-10-19",
		checkpoints: []types.Checkpoint{
			{AccountID: "card", Balance: 0, ObservedAt: beforeObs},
			{AccountID: "card", Balance: -80, ObservedAt: afterObs},
		},
		transactions: shared,
		amounts:      amounts,
		unresolved:   map[string]bool{},
	}
	forwardGot := ClosedStatementBalance(forward, "card", "2026-10-19")
	reverse := &fakeEvidence{
		cut:      afterObs,
		cashAsOf: "2026-11-05",
		checkpoints: []types.Checkpoint{
			{AccountID: "card", Balance: -80, ObservedAt: afterObs},
		},
		transactions: shared,
		amounts:      amounts,
		unresolved:   map[string]bool{},
	}
	reverseGot := ClosedStatementBalance(reverse, "card", "2026-10-19")
	if forwardGot == nil || reverseGot == nil || *forwardGot != *reverseGot {
		t.Fatalf("forward = %v reverse = %v, want agreement", forwardGot, reverseGot)
	}
	if *forwardGot != 100 {
		t.Fatalf("agreed balance = %v, want 100", *forwardGot)
	}
}

func TestNoSourcePaymentSettlesBilledCloseBeforeOpenCharges(t *testing.T) {
	// Production shape: a $2,727.53 November close, a $2,727.53 bank
	// payment with no source account, and $1,422.04 of new charges. The
	// payment settles the closed statement oldest first. The billed close
	// stays 2,727.53 and the open estimate is the new charges only.
	closeObs := mustClose(t, "2026-11-19")
	payAt := mustStamp(t, "2026-11-29T12:00:00Z")
	chargeAt := mustStamp(t, "2026-12-02T12:00:00Z")
	cut := mustClose(t, "2026-12-03")
	amounts := map[string]float64{"charge": 1422.04}
	model := &types.FinancialModel{
		Accounts: []types.Account{{ID: "card", Kind: types.AccountKindCreditCard, Enabled: true, StatementClosingDay: intDay(19)}},
	}
	model.Transactions = []types.Transaction{
		noSourceCredit("payment", "card", 2727.53, payAt, amounts),
		cardTx("charge", "card", chargeAt),
	}
	ev := &fakeEvidence{
		cut:          cut,
		cashAsOf:     "2026-12-03",
		checkpoints:  []types.Checkpoint{{AccountID: "card", Balance: -2727.53, ObservedAt: closeObs}},
		transactions: model.Transactions,
		amounts:      amounts,
		unresolved:   map[string]bool{},
	}
	in := LedgerInput{
		Evidence: ev,
		Model:    model,
		CardID:   "card",
		Tracked:  map[string]bool{"card": true},
		Closes:   []StatementClose{{Date: "2026-11-19", Closed: true}, {Date: "2026-12-19"}},
		Payoffs:  []string{"2026-12-01", "2027-01-01"},
	}
	rows, exact := CardStatementRows(in)
	if !exact {
		t.Fatal("exact = false, want true")
	}
	if len(rows) != 2 {
		t.Fatalf("rows = %d, want 2", len(rows))
	}
	assertCardAmount(t, rows[0], 0, "closed outstanding")
	assertCardAmount(t, rows[1], 1422.04, "open estimate")
	billed := CardStatementBilledRows(in)
	assertCardAmount(t, billed[0], 2727.53, "billed close")
	assertCardAmount(t, billed[1], 1422.04, "open charges")
}

func TestNoSourceCreditLeavesPartialCloseOutstanding(t *testing.T) {
	// A $300.37 close with a $275.55 no-source credit leaves 24.82
	// outstanding while the billed amount stays 300.37.
	closeObs := mustClose(t, "2026-11-19")
	creditAt := mustStamp(t, "2026-11-29T12:00:00Z")
	cut := mustClose(t, "2026-12-03")
	amounts := map[string]float64{}
	model := &types.FinancialModel{
		Accounts: []types.Account{{ID: "card", Kind: types.AccountKindCreditCard, Enabled: true, StatementClosingDay: intDay(19)}},
	}
	model.Transactions = []types.Transaction{
		noSourceCredit("credit", "card", 275.55, creditAt, amounts),
	}
	ev := &fakeEvidence{
		cut:          cut,
		cashAsOf:     "2026-12-03",
		checkpoints:  []types.Checkpoint{{AccountID: "card", Balance: -300.37, ObservedAt: closeObs}},
		transactions: model.Transactions,
		amounts:      amounts,
		unresolved:   map[string]bool{},
	}
	in := LedgerInput{
		Evidence: ev,
		Model:    model,
		CardID:   "card",
		Tracked:  map[string]bool{"card": true},
		Closes:   []StatementClose{{Date: "2026-11-19", Closed: true}, {Date: "2026-12-19"}},
		Payoffs:  []string{"2026-12-01", "2027-01-01"},
	}
	rows, exact := CardStatementRows(in)
	if !exact {
		t.Fatal("exact = false, want true")
	}
	assertCardAmount(t, rows[0], 24.82, "closed outstanding")
	assertCardAmount(t, rows[1], 0, "open estimate")
	billed := CardStatementBilledRows(in)
	assertCardAmount(t, billed[0], 300.37, "billed close")
}

func TestMerchantRefundReducesOpenWhenNoOlderStatementIsUnpaid(t *testing.T) {
	// A $0 November close has no unpaid older statement, so a $30
	// no-source merchant refund carries forward and reduces the $100 open
	// period to 70.
	closeObs := mustClose(t, "2026-11-19")
	refundAt := mustStamp(t, "2026-11-29T12:00:00Z")
	chargeAt := mustStamp(t, "2026-12-02T12:00:00Z")
	cut := mustClose(t, "2026-12-03")
	amounts := map[string]float64{"charge": 100}
	model := &types.FinancialModel{
		Accounts: []types.Account{{ID: "card", Kind: types.AccountKindCreditCard, Enabled: true, StatementClosingDay: intDay(19)}},
	}
	model.Transactions = []types.Transaction{
		noSourceCredit("refund", "card", 30, refundAt, amounts),
		cardTx("charge", "card", chargeAt),
	}
	ev := &fakeEvidence{
		cut:          cut,
		cashAsOf:     "2026-12-03",
		checkpoints:  []types.Checkpoint{{AccountID: "card", Balance: 0, ObservedAt: closeObs}},
		transactions: model.Transactions,
		amounts:      amounts,
		unresolved:   map[string]bool{},
	}
	in := LedgerInput{
		Evidence: ev,
		Model:    model,
		CardID:   "card",
		Tracked:  map[string]bool{"card": true},
		Closes:   []StatementClose{{Date: "2026-11-19", Closed: true}, {Date: "2026-12-19"}},
		Payoffs:  []string{"2026-12-01", "2027-01-01"},
	}
	rows, exact := CardStatementRows(in)
	if !exact {
		t.Fatal("exact = false, want true")
	}
	assertCardAmount(t, rows[0], 0, "closed outstanding")
	assertCardAmount(t, rows[1], 70, "open estimate")
}

func TestRefundLargerThanOldestStatementCarriesToTheNext(t *testing.T) {
	// A $150 no-source refund settles the $100 November close and carries
	// the remaining $50 into the $80 open period, leaving 30.
	closeObs := mustClose(t, "2026-11-19")
	refundAt := mustStamp(t, "2026-11-29T12:00:00Z")
	chargeAt := mustStamp(t, "2026-12-02T12:00:00Z")
	cut := mustClose(t, "2026-12-03")
	amounts := map[string]float64{"charge": 80}
	model := &types.FinancialModel{
		Accounts: []types.Account{{ID: "card", Kind: types.AccountKindCreditCard, Enabled: true, StatementClosingDay: intDay(19)}},
	}
	model.Transactions = []types.Transaction{
		noSourceCredit("refund", "card", 150, refundAt, amounts),
		cardTx("charge", "card", chargeAt),
	}
	ev := &fakeEvidence{
		cut:          cut,
		cashAsOf:     "2026-12-03",
		checkpoints:  []types.Checkpoint{{AccountID: "card", Balance: -100, ObservedAt: closeObs}},
		transactions: model.Transactions,
		amounts:      amounts,
		unresolved:   map[string]bool{},
	}
	in := LedgerInput{
		Evidence: ev,
		Model:    model,
		CardID:   "card",
		Tracked:  map[string]bool{"card": true},
		Closes:   []StatementClose{{Date: "2026-11-19", Closed: true}, {Date: "2026-12-19"}},
		Payoffs:  []string{"2026-12-01", "2027-01-01"},
	}
	rows, exact := CardStatementRows(in)
	if !exact {
		t.Fatal("exact = false, want true")
	}
	assertCardAmount(t, rows[0], 0, "closed outstanding")
	assertCardAmount(t, rows[1], 30, "open estimate")
	billed := CardStatementBilledRows(in)
	assertCardAmount(t, billed[0], 100, "billed close")
	assertCardAmount(t, billed[1], 80, "open charges")
}

func TestPendingNoSourceCreditKeepsTheGate(t *testing.T) {
	// A pending credit is not confirmed cash, so the statement rows stay
	// unknown rather than settling the oldest statement.
	closeObs := mustClose(t, "2026-11-19")
	creditAt := mustStamp(t, "2026-11-29T12:00:00Z")
	cut := mustClose(t, "2026-12-03")
	amounts := map[string]float64{}
	model := &types.FinancialModel{
		Accounts: []types.Account{{ID: "card", Kind: types.AccountKindCreditCard, Enabled: true, StatementClosingDay: intDay(19)}},
	}
	pending := noSourceCredit("pending-credit", "card", 50, creditAt, amounts)
	pending.Pending = true
	model.Transactions = []types.Transaction{pending}
	ev := &fakeEvidence{
		cut:          cut,
		cashAsOf:     "2026-12-03",
		checkpoints:  []types.Checkpoint{{AccountID: "card", Balance: -100, ObservedAt: closeObs}},
		transactions: model.Transactions,
		amounts:      amounts,
		unresolved:   map[string]bool{},
	}
	in := LedgerInput{
		Evidence: ev,
		Model:    model,
		CardID:   "card",
		Tracked:  map[string]bool{"card": true},
		Closes:   []StatementClose{{Date: "2026-11-19", Closed: true}, {Date: "2026-12-19"}},
		Payoffs:  []string{"2026-12-01", "2027-01-01"},
	}
	rows, exact := CardStatementRows(in)
	if rows != nil {
		t.Fatalf("pending credit produced rows %v, want nil", rows)
	}
	if exact {
		t.Fatal("exact = true with a pending credit, want false")
	}
}

func TestCardToCardTransferKeepsExistingLegs(t *testing.T) {
	// A transfer from tracked card A to tracked card B charges A and pays B.
	// The payment settles B's oldest statement first, while both billed
	// closes stay unchanged.
	closeObs := mustClose(t, "2026-11-19")
	transferAt := mustStamp(t, "2026-11-25T12:00:00Z")
	chargeAt := mustStamp(t, "2026-12-02T12:00:00Z")
	cut := mustClose(t, "2026-12-03")
	amounts := map[string]float64{"charge": 20}
	src := "card-a"
	model := &types.FinancialModel{
		Accounts: []types.Account{
			{ID: "card-a", Kind: types.AccountKindCreditCard, Enabled: true, StatementClosingDay: intDay(19)},
			{ID: "card-b", Kind: types.AccountKindCreditCard, Enabled: true, StatementClosingDay: intDay(19)},
		},
	}
	model.Transactions = []types.Transaction{
		{
			ID: "transfer", SourceAccountID: &src, Destinations: []string{"card-b"},
			Amount: types.TransactionAmountResolution{}, PostedTime: transferAt, TransactionTime: transferAt,
			Enabled: true, Source: "banksync",
		},
		cardTx("charge", "card-b", chargeAt),
	}
	amounts["transfer"] = 40
	ev := &fakeEvidence{
		cut:      cut,
		cashAsOf: "2026-12-03",
		checkpoints: []types.Checkpoint{
			{AccountID: "card-a", Balance: -100, ObservedAt: closeObs},
			{AccountID: "card-b", Balance: -100, ObservedAt: closeObs},
		},
		transactions: model.Transactions,
		amounts:      amounts,
		unresolved:   map[string]bool{},
	}
	closes := []StatementClose{{Date: "2026-11-19", Closed: true}, {Date: "2026-12-19"}}
	payoffs := []string{"2026-12-01", "2027-01-01"}
	tracked := map[string]bool{"card-a": true, "card-b": true}
	aRows, aExact := CardStatementRows(LedgerInput{Evidence: ev, Model: model, CardID: "card-a", Tracked: tracked, Closes: closes, Payoffs: payoffs})
	if !aExact {
		t.Fatal("card A exact = false, want true")
	}
	assertCardAmount(t, aRows[0], 100, "card A billed close")
	assertCardAmount(t, aRows[1], 40, "card A open charge")
	bRows, bExact := CardStatementRows(LedgerInput{Evidence: ev, Model: model, CardID: "card-b", Tracked: tracked, Closes: closes, Payoffs: payoffs})
	if !bExact {
		t.Fatal("card B exact = false, want true")
	}
	assertCardAmount(t, bRows[0], 60, "card B closed outstanding")
	assertCardAmount(t, bRows[1], 20, "card B open estimate")
	bBilled := CardStatementBilledRows(LedgerInput{Evidence: ev, Model: model, CardID: "card-b", Tracked: tracked, Closes: closes, Payoffs: payoffs})
	assertCardAmount(t, bBilled[0], 100, "card B billed close")
}

func ptr(s string) *string { return &s }

func intDay(v int) *int { return &v }
