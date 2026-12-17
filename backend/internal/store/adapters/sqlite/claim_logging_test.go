package sqlite

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"strings"
	"testing"

	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

// captureClaimLogs swaps the default logger for a JSON buffer and returns
// the records carrying the claim-change message, in emission order.
func captureClaimLogs(t *testing.T) func() []map[string]any {
	t.Helper()
	previous := slog.Default()
	var buffer bytes.Buffer
	slog.SetDefault(slog.New(slog.NewJSONHandler(&buffer, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(previous) })
	return func() []map[string]any {
		var records []map[string]any
		for _, line := range strings.Split(strings.TrimSpace(buffer.String()), "\n") {
			if line == "" {
				continue
			}
			var record map[string]any
			if err := json.Unmarshal([]byte(line), &record); err != nil {
				t.Fatalf("log line %q: %v", line, err)
			}
			if record["msg"] == "transaction claim changed" {
				records = append(records, record)
			}
		}
		return records
	}
}

func seedClaimLoggingTransaction(t *testing.T, s *sqliteStore) types.Transaction {
	t.Helper()
	seedAccount(t, s, "checking")
	if _, err := s.CreateSchedule(autoClaimSchedule("rent", "checking")); err != nil {
		t.Fatalf("rule = %v", err)
	}
	checking := "checking"
	transaction, err := s.CreateTransaction(types.Transaction{
		Name:            "Rent payment",
		SourceAccountID: &checking,
		Amount:          autoClaimAmount("1000"),
		PostedTime:      autoClaimNoon("2026-02-01"),
		TransactionTime: autoClaimNoon("2026-02-01"),
		Enabled:         true,
	})
	if err != nil {
		t.Fatalf("create transaction = %v", err)
	}
	return transaction
}

func TestClaimChangeLogUpdateChangeAndRelease(t *testing.T) {
	s := openSQLiteStore(t)
	seeded := seedClaimLoggingTransaction(t, s)
	records := captureClaimLogs(t)

	row := findTransactionByID(t, s, seeded.ID)
	row.Claim = &types.TransactionClaim{ScheduleID: "rent", OccurrenceDate: "2026-02-01"}
	if _, err := s.UpdateTransaction(row); err != nil {
		t.Fatalf("claim update = %v", err)
	}
	// An unrelated edit carrying the same claim writes it verbatim and
	// must not log a second link.
	row = findTransactionByID(t, s, seeded.ID)
	row.Name = "Rent payment corrected"
	if _, err := s.UpdateTransaction(row); err != nil {
		t.Fatalf("rename update = %v", err)
	}
	row = findTransactionByID(t, s, seeded.ID)
	row.Claim = &types.TransactionClaim{ScheduleID: "rent", OccurrenceDate: "2026-03-01"}
	if _, err := s.UpdateTransaction(row); err != nil {
		t.Fatalf("claim change = %v", err)
	}
	row = findTransactionByID(t, s, seeded.ID)
	row.Claim = nil
	if _, err := s.UpdateTransaction(row); err != nil {
		t.Fatalf("release update = %v", err)
	}

	got := records()
	if len(got) != 3 {
		t.Fatalf("claim log records = %+v, want set, set-with-previous, release", got)
	}
	set := got[0]
	if set["source"] != "transaction_update" || set["action"] != "set" ||
		set["transaction_id"] != seeded.ID || set["schedule_id"] != "rent" ||
		set["occurrence_date"] != "2026-02-01" {
		t.Fatalf("set record = %+v", set)
	}
	if _, ok := set["previous_schedule_id"]; ok {
		t.Fatalf("first set record carries a previous claim: %+v", set)
	}
	changed := got[1]
	if changed["action"] != "set" || changed["occurrence_date"] != "2026-03-01" ||
		changed["previous_schedule_id"] != "rent" || changed["previous_occurrence_date"] != "2026-02-01" {
		t.Fatalf("changed record = %+v", changed)
	}
	release := got[2]
	if release["action"] != "release" || release["previous_occurrence_date"] != "2026-03-01" {
		t.Fatalf("release record = %+v", release)
	}
	if _, ok := release["schedule_id"]; ok {
		t.Fatalf("release record carries a schedule: %+v", release)
	}
}

func TestClaimChangeLogCreateTransaction(t *testing.T) {
	s := openSQLiteStore(t)
	seedAccount(t, s, "checking")
	if _, err := s.CreateSchedule(autoClaimSchedule("rent", "checking")); err != nil {
		t.Fatalf("rule = %v", err)
	}
	records := captureClaimLogs(t)
	checking := "checking"
	transaction, err := s.CreateTransaction(types.Transaction{
		Name:            "Rent payment",
		SourceAccountID: &checking,
		Amount:          autoClaimAmount("1000"),
		PostedTime:      autoClaimNoon("2026-02-01"),
		TransactionTime: autoClaimNoon("2026-02-01"),
		Claim:           &types.TransactionClaim{ScheduleID: "rent", OccurrenceDate: "2026-02-01"},
		Enabled:         true,
	})
	if err != nil {
		t.Fatalf("create transaction = %v", err)
	}
	got := records()
	if len(got) != 1 || got[0]["source"] != "transaction_create" || got[0]["action"] != "set" ||
		got[0]["transaction_id"] != transaction.ID {
		t.Fatalf("create records = %+v", got)
	}
}

func TestClaimChangeLogRollbackEmitsNothing(t *testing.T) {
	s := openSQLiteStore(t)
	seeded := seedClaimLoggingTransaction(t, s)
	records := captureClaimLogs(t)

	tx, err := s.db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	if err := insertClaimTx(tx, "transaction_update", types.TransactionClaimUpdate{
		TransactionID: seeded.ID,
		Claim:         types.TransactionClaim{ScheduleID: "rent", OccurrenceDate: "2026-02-01"},
	}); err != nil {
		tx.Rollback()
		t.Fatal(err)
	}
	if err := tx.Rollback(); err != nil {
		t.Fatal(err)
	}
	if got := records(); len(got) != 0 {
		t.Fatalf("rolled-back claim logged records = %+v, want none", got)
	}
}

func TestAutoClaimSweepDerivedMerchantKeyLogsSource(t *testing.T) {
	s := openSQLiteStore(t)
	seedAccount(t, s, "checking")
	checking := "checking"
	schedule := types.Schedule{
		ID: "insurance", Name: "Car Insurance", SourceAccountID: &checking,
		Amount:     autoClaimAmount("159.89"),
		Recurrence: types.Recurrence{Unit: types.RecurrenceMonth, Interval: 1, MonthlyMode: types.RecurrenceMonthlyByDate},
		StartDate:  "2026-01-16", Enabled: true,
	}
	if _, err := s.CreateSchedule(schedule); err != nil {
		t.Fatalf("rule = %v", err)
	}
	if _, err := s.CreateTransaction(types.Transaction{
		Name:            "PROG DIRECT INS INS PREM",
		SourceAccountID: &checking,
		Amount:          autoClaimAmount("159.89"),
		PostedTime:      autoClaimNoon("2026-01-16"),
		TransactionTime: autoClaimNoon("2026-01-16"),
		Claim:           &types.TransactionClaim{ScheduleID: "insurance", OccurrenceDate: "2026-01-16"},
		Enabled:         true,
	}); err != nil {
		t.Fatalf("seed claimed = %v", err)
	}
	next, err := s.CreateTransaction(types.Transaction{
		Name:            "PROG DIRECT INS INS PREM XXXXX6514",
		SourceAccountID: &checking,
		Amount:          autoClaimAmount("159.89"),
		PostedTime:      autoClaimNoon("2026-02-16"),
		TransactionTime: autoClaimNoon("2026-02-16"),
		Enabled:         true,
	})
	if err != nil {
		t.Fatalf("seed unclaimed = %v", err)
	}

	records := captureClaimLogs(t)
	if err := s.autoClaimSweep(); err != nil {
		t.Fatalf("sweep = %v", err)
	}

	row := findTransactionByID(t, s, next.ID)
	if row.Claim == nil || row.Claim.ScheduleID != "insurance" || string(row.Claim.OccurrenceDate) != "2026-02-16" {
		t.Fatalf("swept row claim = %+v, want insurance on 2026-02-16 via derived merchant key", row.Claim)
	}
	got := records()
	if len(got) != 1 || got[0]["source"] != "auto_claim_sweep" || got[0]["action"] != "set" ||
		got[0]["transaction_id"] != next.ID || got[0]["schedule_id"] != "insurance" ||
		got[0]["occurrence_date"] != "2026-02-16" {
		t.Fatalf("sweep records = %+v", got)
	}
}
