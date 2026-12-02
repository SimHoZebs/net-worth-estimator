package domain

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

type dateVectors struct {
	Valid   []string `json:"valid"`
	Invalid []string `json:"invalid"`
	Clamp   []struct {
		Start  string `json:"start"`
		Months int    `json:"months"`
		Want   string `json:"want"`
	} `json:"clampMonth"`
	DayClose []struct {
		Date     string `json:"date"`
		WantUnix int64  `json:"wantUnix"`
	} `json:"dayClose"`
	NthWeekday []struct {
		Start       string `json:"start"`
		WantWeekday int    `json:"wantWeekday"`
		WantNth     int    `json:"wantNth"`
		WantIsLast  bool   `json:"wantIsLast"`
	} `json:"nthWeekday"`
}

func loadDateVectors(t *testing.T) dateVectors {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", "..", "testdata", "date-vectors", "vectors.json"))
	if err != nil {
		t.Fatal(err)
	}
	var vectors dateVectors
	if err := json.Unmarshal(raw, &vectors); err != nil {
		t.Fatal(err)
	}
	return vectors
}

// TestSharedDateVectors asserts the shared calendar-day vectors so backend
// and frontend cannot drift on validation, month clamping, leap days,
// fifth-weekday anchors, invalid days, or day-close cuts.
func TestSharedDateVectors(t *testing.T) {
	vectors := loadDateVectors(t)
	for _, value := range vectors.Valid {
		if !IsValidIsoDate(value) {
			t.Errorf("IsValidIsoDate(%q) = false, want true", value)
		}
	}
	for _, value := range vectors.Invalid {
		if IsValidIsoDate(value) {
			t.Errorf("IsValidIsoDate(%q) = true, want false", value)
		}
	}
	for _, c := range vectors.Clamp {
		if got := AddMonthsClamped(c.Start, c.Months); got != c.Want {
			t.Errorf("AddMonthsClamped(%q, %d) = %q, want %q", c.Start, c.Months, got, c.Want)
		}
	}
	for _, c := range vectors.DayClose {
		if got := mustDayCloseUnix(t, c.Date); got != c.WantUnix {
			t.Errorf("DayCloseUnix(%q) = %d, want %d", c.Date, got, c.WantUnix)
		}
	}
	for _, c := range vectors.NthWeekday {
		weekday, nth, isLast := mustNthWeekday(t, c.Start)
		if int(weekday) != c.WantWeekday || nth != c.WantNth || isLast != c.WantIsLast {
			t.Errorf("recurrenceNthWeekday(%q) = (%d, %d, %v), want (%d, %d, %v)",
				c.Start, int(weekday), nth, isLast, c.WantWeekday, c.WantNth, c.WantIsLast)
		}
	}
}
