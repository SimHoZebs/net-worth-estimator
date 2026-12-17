package sqlite

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/simhozebs/net-worth-estimator/backend/internal/store"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

func capturePromotionLogs(t *testing.T) func() []map[string]any {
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
			if record["msg"] == "schedule amount switched to claimed-average" {
				records = append(records, record)
			}
		}
		return records
	}
}

func utilitiesSchedule() types.Schedule {
	checking := "checking"
	return types.Schedule{
		ID: "utilities", Name: "Seattle Utilities", SourceAccountID: &checking,
		Amount:     autoClaimAmount("98.92"),
		Recurrence: types.Recurrence{Unit: types.RecurrenceMonth, Interval: 1, MonthlyMode: types.RecurrenceMonthlyByDate},
		StartDate:  "2026-10-15", Enabled: true,
	}
}

func seedUtilityClaim(t *testing.T, s *sqliteStore, day, occurrence, amount string) types.Transaction {
	t.Helper()
	checking := "checking"
	transaction, err := s.CreateTransaction(types.Transaction{
		Name:            "SEATTLEUTILTIES WEB_PAY",
		SourceAccountID: &checking,
		Amount:          autoClaimAmount(amount),
		PostedTime:      autoClaimNoon(day),
		TransactionTime: autoClaimNoon(day),
		Claim:           &types.TransactionClaim{ScheduleID: "utilities", OccurrenceDate: types.IsoDate(occurrence)},
		Enabled:         true,
	})
	if err != nil {
		t.Fatalf("seed claimed utility = %v", err)
	}
	return transaction
}

func findScheduleByID(t *testing.T, s *sqliteStore, id string) types.Schedule {
	t.Helper()
	model, err := s.LoadModel()
	if err != nil {
		t.Fatalf("load model: %v", err)
	}
	for _, schedule := range model.Schedules {
		if schedule.ID == id {
			return schedule
		}
	}
	t.Fatalf("schedule %s missing in %+v", id, model.Schedules)
	return types.Schedule{}
}

func TestClaimedAveragePromotionOnConsistentClaims(t *testing.T) {
	s := openSQLiteStore(t)
	seedAccount(t, s, "checking")
	if _, err := s.CreateSchedule(utilitiesSchedule()); err != nil {
		t.Fatalf("rule = %v", err)
	}
	seedUtilityClaim(t, s, "2026-10-15", "2026-10-15", "98.92")
	seedUtilityClaim(t, s, "2026-12-16", "2026-12-15", "303.06")

	checking := "checking"
	february, err := s.CreateTransaction(types.Transaction{
		Name:            "SEATTLEUTILTIES WEB_PAY",
		SourceAccountID: &checking,
		Amount:          autoClaimAmount("303.06"),
		PostedTime:      autoClaimNoon("2027-02-15"),
		TransactionTime: autoClaimNoon("2027-02-15"),
		Enabled:         true,
	})
	if err != nil {
		t.Fatalf("seed february = %v", err)
	}

	records := capturePromotionLogs(t)
	if _, err := s.SetTransactionClaims([]types.TransactionClaimUpdate{{
		TransactionID: february.ID,
		Claim:         types.TransactionClaim{ScheduleID: "utilities", OccurrenceDate: "2027-02-15"},
	}}); err != nil {
		t.Fatalf("claim february = %v", err)
	}

	schedule := findScheduleByID(t, s, "utilities")
	if len(schedule.Amount.Inputs) != 1 {
		t.Fatalf("schedule amount = %+v, want claimed-average after consistent claims", schedule.Amount)
	}
	for _, binding := range schedule.Amount.Inputs {
		if binding.Provider != "claimed-average" {
			t.Fatalf("schedule amount = %+v, want claimed-average provider", schedule.Amount)
		}
		if fallback, ok := binding.Arguments["fallback"].(float64); !ok || fallback != 303.06 {
			t.Fatalf("fallback = %v (%T), want 303.06", binding.Arguments["fallback"], binding.Arguments["fallback"])
		}
	}

	got := records()
	if len(got) != 1 || got[0]["schedule_id"] != "utilities" || got[0]["fallback"] != 303.06 || got[0]["claims"] != float64(3) {
		t.Fatalf("promotion records = %+v", got)
	}

	// The next consistent bill now auto-claims against the average.
	march, err := s.CreateTransaction(types.Transaction{
		Name:            "SEATTLEUTILTIES WEB_PAY",
		SourceAccountID: &checking,
		Amount:          autoClaimAmount("303.06"),
		PostedTime:      autoClaimNoon("2027-03-15"),
		TransactionTime: autoClaimNoon("2027-03-15"),
		Enabled:         true,
	})
	if err != nil {
		t.Fatalf("seed march = %v", err)
	}
	if err := s.autoClaimSweep(); err != nil {
		t.Fatalf("sweep = %v", err)
	}
	row := findTransactionByID(t, s, march.ID)
	if row.Claim == nil || row.Claim.ScheduleID != "utilities" || string(row.Claim.OccurrenceDate) != "2027-03-15" {
		t.Fatalf("march claim = %+v, want utilities on 2027-03-15", row.Claim)
	}
}

func TestClaimedAveragePromotionSkipsStableLiteralAmounts(t *testing.T) {
	s := openSQLiteStore(t)
	seedAccount(t, s, "checking")
	if _, err := s.CreateSchedule(autoClaimSchedule("rent", "checking")); err != nil {
		t.Fatalf("rule = %v", err)
	}
	checking := "checking"
	seed := func(day, occurrence, amount string) {
		t.Helper()
		if _, err := s.CreateTransaction(types.Transaction{
			Name:            "Rent payment",
			SourceAccountID: &checking,
			Amount:          autoClaimAmount(amount),
			PostedTime:      autoClaimNoon(day),
			TransactionTime: autoClaimNoon(day),
			Claim:           &types.TransactionClaim{ScheduleID: "rent", OccurrenceDate: types.IsoDate(occurrence)},
			Enabled:         true,
		}); err != nil {
			t.Fatalf("seed claim = %v", err)
		}
	}
	seed("2026-02-01", "2026-02-01", "1000")
	seed("2026-03-01", "2026-03-01", "1010")
	seed("2026-04-01", "2026-04-01", "990")
	schedule := findScheduleByID(t, s, "rent")
	if len(schedule.Amount.Inputs) != 0 {
		t.Fatalf("stable schedule promoted unexpectedly: %+v", schedule.Amount)
	}
}

func TestClaimedAveragePromotionSkipsRestoreWrites(t *testing.T) {
	s := openSQLiteStore(t)
	seedAccount(t, s, "checking")
	if _, err := s.CreateSchedule(utilitiesSchedule()); err != nil {
		t.Fatalf("rule = %v", err)
	}
	seedUtilityClaim(t, s, "2026-10-15", "2026-10-15", "98.92")
	seedUtilityClaim(t, s, "2026-12-16", "2026-12-15", "303.06")

	checking := "checking"
	february := types.Transaction{
		ID:              uuid.NewString(),
		Name:            "SEATTLEUTILTIES WEB_PAY",
		SourceAccountID: &checking,
		Amount:          autoClaimAmount("303.06"),
		PostedTime:      autoClaimNoon("2027-02-15"),
		TransactionTime: autoClaimNoon("2027-02-15"),
		Claim:           &types.TransactionClaim{ScheduleID: "utilities", OccurrenceDate: "2027-02-15"},
		Enabled:         true,
	}
	tx, err := s.db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	if err := insertTransaction(tx, 0, &february, store.SourceBankSync, "sync_insert"); err != nil {
		tx.Rollback()
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	schedule := findScheduleByID(t, s, "utilities")
	if len(schedule.Amount.Inputs) != 0 {
		t.Fatalf("restore write promoted the schedule: %+v", schedule.Amount)
	}
}
