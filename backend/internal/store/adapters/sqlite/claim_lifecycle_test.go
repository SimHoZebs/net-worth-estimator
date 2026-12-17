package sqlite

import (
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/simhozebs/net-worth-estimator/backend/internal/store"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

// seedPendingHold stores one pending, disabled, unclaimed bank hold on the
// checking account and returns its ID.
func seedPendingHold(t *testing.T, s *sqliteStore) string {
	t.Helper()
	seedAccount(t, s, "checking")
	seed := bankSeedTransaction("Rent", "checking", "1000", true)
	seed.TransactionTime = autoClaimNoon("2026-04-01")
	applyDirectives(t, s, []store.BankDirective{bankUpsertDirective(seed, store.ProviderSimpleFIN, "bridge-checking", "pend-apr")})
	model, err := s.LoadModel()
	if err != nil || len(model.Transactions) != 1 {
		t.Fatalf("rows = %+v, err %v", model, err)
	}
	return model.Transactions[0].ID
}

// assertPendingEnabledIffClaimed pins the one pending-bank-row rule: enabled
// exactly when the row carries an occurrence claim.
func assertPendingEnabledIffClaimed(t *testing.T, s *sqliteStore, id string) types.Transaction {
	t.Helper()
	row := findTransactionByID(t, s, id)
	if !row.Pending {
		t.Fatalf("row %s lost its pending state: %+v", id, row)
	}
	if row.Enabled != (row.Claim != nil) {
		t.Fatalf("pending row enabled=%v claim=%v, want enabled exactly when claimed: %+v", row.Enabled, row.Claim, row)
	}
	return row
}

func claimPendingHold(t *testing.T, s *sqliteStore, id, scheduleID string) {
	t.Helper()
	if _, err := s.SetTransactionClaims([]types.TransactionClaimUpdate{{
		TransactionID: id,
		Claim:         types.TransactionClaim{ScheduleID: scheduleID, OccurrenceDate: "2026-04-01"},
	}}); err != nil {
		t.Fatalf("claim = %v", err)
	}
}

func TestClaimInsertViaSetTransactionClaimsEnablesPendingHold(t *testing.T) {
	s := openSQLiteStore(t)
	id := seedPendingHold(t, s)
	if _, err := s.CreateSchedule(autoClaimSchedule("rent", "checking")); err != nil {
		t.Fatalf("rule = %v", err)
	}
	claimPendingHold(t, s, id, "rent")
	assertPendingEnabledIffClaimed(t, s, id)
}

func TestClaimInsertViaUpdateTransactionEnablesPendingHold(t *testing.T) {
	s := openSQLiteStore(t)
	id := seedPendingHold(t, s)
	if _, err := s.CreateSchedule(autoClaimSchedule("rent", "checking")); err != nil {
		t.Fatalf("rule = %v", err)
	}
	row := findTransactionByID(t, s, id)
	row.Claim = &types.TransactionClaim{ScheduleID: "rent", OccurrenceDate: "2026-04-01"}
	if _, err := s.UpdateTransaction(row); err != nil {
		t.Fatalf("claim update = %v", err)
	}
	assertPendingEnabledIffClaimed(t, s, id)
}

func TestClaimInsertViaScheduleFromTransactionEnablesPendingHold(t *testing.T) {
	s := openSQLiteStore(t)
	id := seedPendingHold(t, s)
	schedule := autoClaimSchedule("subscription", "checking")
	if _, err := s.CreateScheduleClaimingTransaction(schedule, id, "2026-04-01"); err != nil {
		t.Fatalf("schedule from transaction = %v", err)
	}
	assertPendingEnabledIffClaimed(t, s, id)
}

// seedPatternWithPendingLast mirrors seedPatternFindings but the latest of
// the three monthly movements arrives as a pending bank hold, so pattern
// promotion must claim a pending row.
func seedPatternWithPendingLast(t *testing.T, s *sqliteStore) (types.AnalysisFinding, string) {
	t.Helper()
	seedAccount(t, s, "checking")
	stamps := []struct {
		day     string
		pending bool
	}{
		{day: "2026-01-15"},
		{day: "2026-02-15"},
		{day: "2026-03-15", pending: true},
	}
	ids := []string{}
	for i, stamp := range stamps {
		when := autoClaimNoon(stamp.day)
		transaction := bankSeedTransaction("GROCER 123", "checking", "-30.00", stamp.pending)
		transaction.PostedTime = when
		if stamp.pending {
			transaction.PostedTime = 0
		}
		transaction.TransactionTime = when
		key := "pattern-" + string(rune('a'+i))
		keys := bankKeys(store.ProviderSimpleFIN, "bank", key)
		applyDirectives(t, s, []store.BankDirective{
			bankUpsertDirective(transaction, store.ProviderSimpleFIN, "bank", key),
			{Observe: &store.BankObservation{Keys: keys, Facts: types.TransactionFacts{Description: "GROCER 123", Amount: "-30.00", Currency: "USD", PostedTime: when, OccurredAt: when}}},
		})
		rows, err := s.LoadBankTransactions()
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, rows[len(rows)-1].Transaction.ID)
	}
	run, _, claimed, err := s.ClaimAnalysis("recurring", "pattern-test-v1")
	if err != nil || !claimed {
		t.Fatalf("claim=%v err=%v", claimed, err)
	}
	detections := make([]types.AnalysisDetection, 0, len(ids))
	for _, id := range ids {
		detections = append(detections, types.AnalysisDetection{
			TransactionID: id, Kind: "recurring", Provider: "grocer", Product: "monthly", Role: "outflow", Strength: "moderate",
			Evidence:      []types.AnalysisEvidence{{Code: "recurring.cadence", Reason: "test pattern", TransactionIDs: ids}},
			Pattern:       &types.AnalysisPaymentPattern{PatternID: "pattern-recurring", Currency: "USD", TypicalAmount: "30.00"},
			JudgmentInput: &types.AnalysisJudgmentInput{ID: "request-recurring", Kind: "recurring", PatternID: "pattern-recurring"},
		})
	}
	if err := s.CompleteAnalysis(run, detections, ""); err != nil {
		t.Fatal(err)
	}
	findings, err := s.ListAnalysisFindings(types.AnalysisFindingFilter{})
	if err != nil || len(findings) != len(ids) {
		t.Fatalf("findings=%+v err=%v", findings, err)
	}
	return confirmFinding(t, s, findings[0]), ids[len(ids)-1]
}

// Pattern promotion never claims a pending row: resolvePatternOccurrences
// rejects pending occurrences as stale evidence before any claim is
// written, so the promotion loop's claims (routed through insertClaimTx
// like every other insert) only ever land on settled rows. This pins that
// rejection; the settled-row promotion claims themselves are covered by
// TestPatternToNewScheduleTracksOneActiveRule.
func TestPatternPromotionRejectsPendingOccurrence(t *testing.T) {
	s := openSQLiteStore(t)
	anchor, targetID := seedPatternWithPendingLast(t, s)
	if _, err := s.PreviewPatternToNewSchedule(anchor.ID); !errors.Is(err, store.ErrPatternToNewScheduleConflict) {
		t.Fatalf("preview err = %v, want pattern conflict", err)
	}
	row := findTransactionByID(t, s, targetID)
	if row.Claim != nil || row.Enabled {
		t.Fatalf("pending occurrence changed: %+v, want unclaimed disabled", row)
	}
}

func TestClaimInsertViaInsertTransactionEnablesPendingHold(t *testing.T) {
	s := openSQLiteStore(t)
	seedAccount(t, s, "checking")
	if _, err := s.CreateSchedule(autoClaimSchedule("rent", "checking")); err != nil {
		t.Fatalf("rule = %v", err)
	}
	pending := bankSeedTransaction("Rent", "checking", "1000", true)
	pending.ID = uuid.NewString()
	pending.TransactionTime = autoClaimNoon("2026-04-01")
	pending.Claim = &types.TransactionClaim{ScheduleID: "rent", OccurrenceDate: "2026-04-01"}
	tx, err := s.db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	if err := insertTransaction(tx, 0, &pending, store.SourceBankSync, "sync_insert"); err != nil {
		tx.Rollback()
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	assertPendingEnabledIffClaimed(t, s, pending.ID)
}

func TestInsertTransactionDisablesUnclaimedPendingHold(t *testing.T) {
	s := openSQLiteStore(t)
	seedAccount(t, s, "checking")
	pending := bankSeedTransaction("Rent", "checking", "1000", true)
	pending.ID = uuid.NewString()
	pending.TransactionTime = autoClaimNoon("2026-04-01")
	pending.Enabled = true
	tx, err := s.db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	if err := insertTransaction(tx, 0, &pending, store.SourceBankSync, "sync_insert"); err != nil {
		tx.Rollback()
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	assertPendingEnabledIffClaimed(t, s, pending.ID)
}

func TestClaimReleaseViaUpdateTransactionDisablesPendingHold(t *testing.T) {
	s := openSQLiteStore(t)
	id := seedPendingHold(t, s)
	if _, err := s.CreateSchedule(autoClaimSchedule("rent", "checking")); err != nil {
		t.Fatalf("rule = %v", err)
	}
	claimPendingHold(t, s, id, "rent")
	assertPendingEnabledIffClaimed(t, s, id)

	row := findTransactionByID(t, s, id)
	row.Claim = nil
	if _, err := s.UpdateTransaction(row); err != nil {
		t.Fatalf("release update = %v", err)
	}
	assertPendingEnabledIffClaimed(t, s, id)
}

func TestOwnerWriteCannotEnableUnclaimedPendingHold(t *testing.T) {
	s := openSQLiteStore(t)
	id := seedPendingHold(t, s)
	row := findTransactionByID(t, s, id)
	row.Enabled = true
	if _, err := s.UpdateTransaction(row); err != nil {
		t.Fatalf("bare enable = %v", err)
	}
	assertPendingEnabledIffClaimed(t, s, id)
}

func TestClaimDeleteViaDeleteScheduleDisablesPendingHold(t *testing.T) {
	s := openSQLiteStore(t)
	id := seedPendingHold(t, s)
	if _, err := s.CreateSchedule(autoClaimSchedule("rent", "checking")); err != nil {
		t.Fatalf("rule = %v", err)
	}
	claimPendingHold(t, s, id, "rent")
	assertPendingEnabledIffClaimed(t, s, id)

	if err := s.DeleteSchedule("rent"); err != nil {
		t.Fatalf("delete rule = %v", err)
	}
	assertPendingEnabledIffClaimed(t, s, id)
}

func TestClaimDeleteViaEndScheduleDisablesPendingHold(t *testing.T) {
	s := openSQLiteStore(t)
	id := seedPendingHold(t, s)
	if _, err := s.CreateSchedule(autoClaimSchedule("rent", "checking")); err != nil {
		t.Fatalf("rule = %v", err)
	}
	claimPendingHold(t, s, id, "rent")
	assertPendingEnabledIffClaimed(t, s, id)

	checking := "checking"
	final := types.Transaction{
		Name: "Rent final", SourceAccountID: &checking,
		Amount:          autoClaimAmount("1000"),
		PostedTime:      autoClaimNoon("2026-04-15"),
		TransactionTime: autoClaimNoon("2026-04-15"),
		Enabled:         true,
	}
	if _, err := s.DeleteScheduleCreatingTransaction("rent", final); err != nil {
		t.Fatalf("end schedule = %v", err)
	}
	assertPendingEnabledIffClaimed(t, s, id)
}
