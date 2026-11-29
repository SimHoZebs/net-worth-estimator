package domain

import (
	"testing"
	"time"

	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

func TestApplyRecordedHistoryAtIsReadOnly(t *testing.T) {
	model := recordedHistoryModel()
	cut := time.Date(2026, time.February, 21, 12, 0, 0, 0, time.UTC).Format(time.RFC3339)

	read, err := ApplyRecordedHistoryAt(model, cut, types.EmptyModelOverrides())
	if err != nil {
		t.Fatal(err)
	}
	balance, ok := read.Balance("checking")
	if !ok || balance != 9300 {
		t.Fatalf("checking balance = %v, known=%v; want 9300", balance, ok)
	}
	observed, ok := read.Observation("checking")
	if !ok || observed.ObservedAt != recordedHistoryInstant(time.February, 20, 9) {
		t.Fatalf("latest observation = %+v, known=%v", observed, ok)
	}

	// The returned checkpoint is a value copy and the balance map is private,
	// so a consumer cannot rewrite the shared recorded-history evidence.
	observed.Balance = -1
	again, _ := read.Observation("checking")
	if again.Balance != 9300 {
		t.Fatalf("mutating a returned observation changed the read: %+v", again)
	}
	if _, ok := read.Balance("missing"); ok {
		t.Fatal("unknown account reported as known")
	}
}
