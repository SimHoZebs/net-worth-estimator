package sqlite

import (
	"github.com/simhozebs/net-worth-estimator/backend/internal/store"
	"testing"

	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

func seedTransferLeg(t *testing.T, s *sqliteStore, name, account, bridge, transaction, amount string) string {
	t.Helper()
	seedAccount(t, s, account)
	applyDirectives(t, s, []store.BankDirective{
		bankUpsertDirective(bankSeedTransaction(name, account, amount, false), store.ProviderSimpleFIN, bridge, transaction),
		{Observe: &store.BankObservation{
			Keys:  bankKeys(store.ProviderSimpleFIN, bridge, transaction),
			Facts: types.TransactionFacts{Description: name, Amount: amount, Currency: "USD", PostedTime: 1785628800},
		}},
	})
	rows, err := s.LoadBankTransactions()
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range rows {
		if row.Transaction.Name == name {
			return row.Transaction.ID
		}
	}
	t.Fatalf("missing leg %q in %+v", name, rows)
	return ""
}

func completeTransferAnalysis(t *testing.T, s *sqliteStore, detections []types.AnalysisDetection) []types.AnalysisFinding {
	t.Helper()
	run, _, claimed, err := s.ClaimAnalysis("transfer", "transfer-v1")
	if err != nil {
		t.Fatalf("claim err=%v", err)
	}
	if claimed {
		if err := s.CompleteAnalysis(run, detections, ""); err != nil {
			t.Fatal(err)
		}
	}
	// An unchanged repeat import claims nothing: findings persist as-is.
	findings, err := s.ListAnalysisFindings(types.AnalysisFindingFilter{})
	if err != nil {
		t.Fatal(err)
	}
	return findings
}

func TestTransferFindingsPairLegsAndSurviveReruns(t *testing.T) {
	s := openSQLiteStore(t)
	checking := seedTransferLeg(t, s, "CREDIT CARD PAYMENT", "checking", "bridge-checking", "out-1", "-500.00")
	card := seedTransferLeg(t, s, "PAYMENT RECEIVED", "card", "bridge-card", "in-1", "500.00")
	detections := []types.AnalysisDetection{
		{TransactionID: checking, Kind: "transfer", Provider: "simplefin", Product: "internal-transfer", Role: "outflow", Strength: "strong", Evidence: []types.AnalysisEvidence{{Code: "transfer.exact-leg-match", TransactionIDs: []string{checking, card}}}},
		{TransactionID: card, Kind: "transfer", Provider: "simplefin", Product: "internal-transfer", Role: "inflow", Strength: "strong", Evidence: []types.AnalysisEvidence{{Code: "transfer.exact-leg-match", TransactionIDs: []string{checking, card}}}},
	}
	first := completeTransferAnalysis(t, s, detections)
	if len(first) != 2 {
		t.Fatalf("findings=%+v", first)
	}
	// A repeated import reruns the same detections without new identities.
	second := completeTransferAnalysis(t, s, detections)
	if len(second) != 2 {
		t.Fatalf("rerun findings=%+v", second)
	}
	byTransaction := map[string]types.AnalysisFinding{}
	for _, item := range first {
		byTransaction[item.TransactionID] = item
	}
	for _, item := range second {
		original, ok := byTransaction[item.TransactionID]
		if !ok || original.ID != item.ID || original.FirstDetectedAt != item.FirstDetectedAt {
			t.Fatalf("rerun rewrote finding identity: %+v vs %+v", original, item)
		}
	}
	// A user correction persists across detector reruns. New evidence (an
	// updated memo on the same bank keys) schedules a fresh run.
	if err := s.DismissAnalysisFinding(byTransaction[checking].ID, true, ""); err != nil {
		t.Fatal(err)
	}
	applyDirectives(t, s, []store.BankDirective{{Observe: &store.BankObservation{
		Keys:  bankKeys(store.ProviderSimpleFIN, "bridge-card", "in-1"),
		Facts: types.TransactionFacts{Description: "PAYMENT RECEIVED", Memo: "autopay", Amount: "500.00", Currency: "USD", PostedTime: 1785628800},
	}}})
	third := completeTransferAnalysis(t, s, detections)
	if len(third) != 2 {
		t.Fatalf("rereun findings=%+v", third)
	}
	for _, item := range third {
		if item.TransactionID == checking && !item.Dismissed {
			t.Fatalf("dismissal lost: %+v", item)
		}
		if original, ok := byTransaction[item.TransactionID]; !ok || original.ID != item.ID || original.FirstDetectedAt != item.FirstDetectedAt {
			t.Fatalf("rerun rewrote finding identity: %+v vs %+v", original, item)
		}
	}
}
