package sqlite

import (
	"fmt"
	"testing"

	"github.com/simhozebs/net-worth-estimator/backend/internal/store"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

// seedClosingDayEvidence provisions one model account linked to one bridge
// account with one settled bank transaction that can anchor a closing-day
// finding. It returns the anchor transaction ID.
func seedClosingDayEvidence(t *testing.T, s *sqliteStore, account types.Account) string {
	t.Helper()
	if _, err := s.CreateAccount(account); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SaveAccountLink(store.AccountLink{BridgeAccountID: "bridge-card", ModelAccountID: account.ID, BridgeName: "Chase Sapphire", Institution: "Chase", Origin: store.LinkOriginAuto}); err != nil {
		t.Fatal(err)
	}
	keys := bankKeys(ProviderSimpleFIN, "bridge-card", "charge")
	facts := types.TransactionFacts{Description: "CARD PURCHASE", Amount: "-25.00", Currency: "USD", PostedTime: 1785628800, Metadata: map[string]string{}}
	applyDirectives(t, s, []BankDirective{
		bankUpsertDirective(bankSeedTransaction("CARD PURCHASE", account.ID, "25", false), ProviderSimpleFIN, "bridge-card", "charge"),
		{Observe: &BankObservation{Keys: keys, Facts: facts}},
	})
	rows, err := s.LoadBankTransactions()
	if err != nil || len(rows) != 1 {
		t.Fatalf("bank=%+v err=%v", rows, err)
	}
	return rows[0].Transaction.ID
}

func closingDayDetection(anchor, accountID string, strength string, day int) types.AnalysisDetection {
	return types.AnalysisDetection{
		TransactionID: anchor,
		AccountID:     accountID,
		Kind:          "closing-day",
		Strength:      strength,
		Evidence:      []types.AnalysisEvidence{{Code: "closing-day.payment-match", Reason: "A payment matches the owed balance.", TransactionIDs: []string{anchor}}},
		ClosingDay:    &day,
	}
}

var closingDayPublishVersion = 0

func publishClosingDay(t *testing.T, s *sqliteStore, detections []types.AnalysisDetection) {
	t.Helper()
	closingDayPublishVersion++
	version := "closing-day-v1"
	if closingDayPublishVersion > 1 {
		version = fmt.Sprintf("closing-day-test-%d", closingDayPublishVersion)
	}
	run, _, claimed, err := s.ClaimAnalysis("closing-day", version)
	if err != nil || !claimed {
		t.Fatalf("claim=%v err=%v", claimed, err)
	}
	if err := s.CompleteAnalysis(run, detections, ""); err != nil {
		t.Fatal(err)
	}
}

func closingDayAccount(t *testing.T, s *sqliteStore, id string) types.Account {
	t.Helper()
	model, err := s.LoadModel()
	if err != nil {
		t.Fatal(err)
	}
	for _, account := range model.Accounts {
		if account.ID == id {
			return account
		}
	}
	t.Fatalf("account %s missing", id)
	return types.Account{}
}

func closingDaySource(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

func TestClosingDayPublishFillsUnknownCardDay(t *testing.T) {
	s := openSQLiteStore(t)
	anchor := seedClosingDayEvidence(t, s, types.Account{ID: "card", Name: "Card", Kind: types.AccountKindCreditCard, Enabled: true})
	before, err := s.LoadModel()
	if err != nil {
		t.Fatal(err)
	}
	beforeRevision, err := store.ModelETag(before)
	if err != nil {
		t.Fatal(err)
	}
	publishClosingDay(t, s, []types.AnalysisDetection{closingDayDetection(anchor, "card", "strong", 15)})
	account := closingDayAccount(t, s, "card")
	if account.StatementClosingDay == nil || *account.StatementClosingDay != 15 {
		t.Fatalf("day=%+v", account.StatementClosingDay)
	}
	if closingDaySource(account.StatementClosingDaySource) != types.ClosingDaySourceDetected {
		t.Fatalf("source=%+v", account.StatementClosingDaySource)
	}
	after, err := s.LoadModel()
	if err != nil {
		t.Fatal(err)
	}
	afterRevision, err := store.ModelETag(after)
	if err != nil {
		t.Fatal(err)
	}
	if beforeRevision == afterRevision {
		t.Fatal("model revision did not bump on fill")
	}

	// An idempotent rerun keeps the detected day and source.
	publishClosingDay(t, s, []types.AnalysisDetection{closingDayDetection(anchor, "card", "strong", 15)})
	repeated := closingDayAccount(t, s, "card")
	if *repeated.StatementClosingDay != 15 || closingDaySource(repeated.StatementClosingDaySource) != types.ClosingDaySourceDetected {
		t.Fatalf("rerun=%+v %+v", repeated.StatementClosingDay, repeated.StatementClosingDaySource)
	}
}

func TestClosingDayPublishSkipsIneligibleFills(t *testing.T) {
	owner := types.ClosingDaySourceOwner
	for _, test := range []struct {
		name      string
		account   types.Account
		fill      types.AnalysisDetection
		setup     func(t *testing.T, s *sqliteStore, anchor string)
		wantDay   *int
		wantOwner bool
	}{
		{
			name:    "moderate never writes",
			account: types.Account{ID: "card", Name: "Card", Kind: types.AccountKindCreditCard, Enabled: true},
			fill:    types.AnalysisDetection{Kind: "closing-day", Strength: "moderate", ClosingDay: intPtr(15)},
		},
		{
			name:      "known day never overwritten",
			account:   types.Account{ID: "card", Name: "Card", Kind: types.AccountKindCreditCard, Enabled: true, StatementClosingDay: intPtr(20), StatementClosingDaySource: &owner},
			fill:      types.AnalysisDetection{Kind: "closing-day", Strength: "strong", ClosingDay: intPtr(15)},
			wantDay:   intPtr(20),
			wantOwner: true,
		},
		{
			name:      "owner source blocks auto-fill",
			account:   types.Account{ID: "card", Name: "Card", Kind: types.AccountKindCreditCard, Enabled: true, StatementClosingDaySource: &owner},
			fill:      types.AnalysisDetection{Kind: "closing-day", Strength: "strong", ClosingDay: intPtr(15)},
			wantOwner: true,
		},
		{
			name:    "non-card never filled",
			account: types.Account{ID: "card", Name: "Cash", Kind: types.AccountKindCash, Enabled: true},
			fill:    types.AnalysisDetection{Kind: "closing-day", Strength: "strong", ClosingDay: intPtr(15)},
		},
		{
			name:    "dismissed never writes",
			account: types.Account{ID: "card", Name: "Card", Kind: types.AccountKindCreditCard, Enabled: true},
			fill:    types.AnalysisDetection{Kind: "closing-day", Strength: "strong", ClosingDay: intPtr(15)},
			setup: func(t *testing.T, s *sqliteStore, anchor string) {
				t.Helper()
				publishClosingDay(t, s, []types.AnalysisDetection{closingDayDetection(anchor, "card", "moderate", 9)})
				finding := onlyFinding(t, s)
				if err := s.DismissAnalysisFinding(finding.ID, true, "verified-owner"); err != nil {
					t.Fatal(err)
				}
			},
		},
		{
			name:    "rejected never writes",
			account: types.Account{ID: "card", Name: "Card", Kind: types.AccountKindCreditCard, Enabled: true},
			fill:    types.AnalysisDetection{Kind: "closing-day", Strength: "strong", ClosingDay: intPtr(15)},
			setup: func(t *testing.T, s *sqliteStore, anchor string) {
				t.Helper()
				publishClosingDay(t, s, []types.AnalysisDetection{closingDayDetection(anchor, "card", "moderate", 9)})
				finding := onlyFinding(t, s)
				if _, err := s.ReviewAnalysisFinding(finding.ID, feedbackInput(t, finding, "reject")); err != nil {
					t.Fatal(err)
				}
			},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			s := openSQLiteStore(t)
			anchor := seedClosingDayEvidence(t, s, test.account)
			if test.setup != nil {
				test.setup(t, s, anchor)
			}
			fill := test.fill
			fill.TransactionID = anchor
			fill.AccountID = "card"
			publishClosingDay(t, s, []types.AnalysisDetection{fill})
			account := closingDayAccount(t, s, "card")
			if test.wantDay != nil {
				if account.StatementClosingDay == nil || *account.StatementClosingDay != *test.wantDay {
					t.Fatalf("day=%+v want %d", account.StatementClosingDay, *test.wantDay)
				}
			} else if account.StatementClosingDay != nil {
				t.Fatalf("unexpected fill: day=%+v", account.StatementClosingDay)
			}
			if test.wantOwner {
				if closingDaySource(account.StatementClosingDaySource) != types.ClosingDaySourceOwner {
					t.Fatalf("source=%+v want owner", account.StatementClosingDaySource)
				}
			} else if account.StatementClosingDaySource != nil {
				t.Fatalf("unexpected source: %+v", account.StatementClosingDaySource)
			}
		})
	}
}

func TestClosingDaySuggestionReadsCurrentStrongFinding(t *testing.T) {
	s := openSQLiteStore(t)
	anchor := seedClosingDayEvidence(t, s, types.Account{ID: "card", Name: "Card", Kind: types.AccountKindCreditCard, Enabled: true})
	publishClosingDay(t, s, []types.AnalysisDetection{closingDayDetection(anchor, "card", "strong", 15)})
	day, ok, err := s.ClosingDaySuggestion("card")
	if err != nil || !ok || day != 15 {
		t.Fatalf("suggestion=%v %v err=%v", day, ok, err)
	}
	if _, ok, err := s.ClosingDaySuggestion("other"); err != nil || ok {
		t.Fatalf("unrelated suggestion=%v err=%v", ok, err)
	}

	// Changed evidence makes the finding stale, so it no longer suggests.
	keys := bankKeys(ProviderSimpleFIN, "bridge-card", "charge")
	applyDirectives(t, s, []BankDirective{{Observe: &BankObservation{Keys: keys, Facts: types.TransactionFacts{Description: "CARD PURCHASE UPDATED", Amount: "-25.00", Currency: "USD", PostedTime: 1785628800, Metadata: map[string]string{}}}}})
	if _, ok, err := s.ClosingDaySuggestion("card"); err != nil || ok {
		t.Fatalf("stale suggestion=%v err=%v", ok, err)
	}
}

func intPtr(value int) *int { return &value }
