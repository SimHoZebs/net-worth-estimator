// Package isodate owns strict YYYY-MM-DD calendar-day parsing shared by the
// canonical model types and domain logic. It sits below both so model
// validation never imports domain.
package isodate

import (
	"fmt"
	"time"
)

// ParseIsoDate parses a YYYY-MM-DD string as UTC midnight. time.Parse alone
// normalizes impossible days (February 30 becomes March 2), so values must
// round-trip exactly.
func ParseIsoDate(value string) (time.Time, error) {
	t, err := time.ParseInLocation("2006-01-02", value, time.UTC)
	if err != nil {
		return time.Time{}, fmt.Errorf("invalid ISO date %q: %w", value, err)
	}
	if FormatIsoDate(t) != value {
		return time.Time{}, fmt.Errorf("invalid ISO date %q", value)
	}
	return t, nil
}

// IsValidIsoDate reports whether value is a well-formed YYYY-MM-DD calendar
// string.
func IsValidIsoDate(value string) bool {
	_, err := ParseIsoDate(value)
	return err == nil
}

// FormatIsoDate formats a timestamp as YYYY-MM-DD in UTC.
func FormatIsoDate(date time.Time) string {
	return date.UTC().Format("2006-01-02")
}
