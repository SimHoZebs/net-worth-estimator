package safespending

import (
	"fmt"
	"time"

	"github.com/simhozebs/net-worth-estimator/backend/internal/domain"
)

// The calendar helpers below are shared by the cash evidence read and the
// statement evidence read. They describe recorded time only: neither a
// configured payday nor a spending reset day enters any of them.

func nextIsoDay(date string) string {
	return domain.FormatIsoDate(domain.MustParseIsoDate(date).AddDate(0, 0, 1))
}

func previousIsoDay(date string) string {
	return domain.FormatIsoDate(domain.MustParseIsoDate(date).AddDate(0, 0, -1))
}

// nearTermBillEnd is the inclusive end of the near-term bill window. It starts
// at the evidence day and stops the day before the same day next month, clamped
// to shorter months, so the window spans one month of recorded time alone.
func nearTermBillEnd(today string) string {
	return previousIsoDay(domain.AddMonthsClamped(today, 1))
}

// closingOnOrBefore returns the occurrence of day in the month containing
// anchor, clamped to the last day of shorter months.
func closingOnOrBefore(day int, anchor time.Time) string {
	last := time.Date(anchor.Year(), anchor.Month()+1, 0, 0, 0, 0, 0, time.UTC).Day()
	if day > last {
		day = last
	}
	return fmt.Sprintf("%04d-%02d-%02d", anchor.Year(), int(anchor.Month()), day)
}

func previousMonth(anchor time.Time) time.Time {
	return time.Date(anchor.Year(), anchor.Month(), 1, 0, 0, 0, 0, time.UTC).AddDate(0, -1, 0)
}

func nextMonth(anchor time.Time) time.Time {
	return time.Date(anchor.Year(), anchor.Month(), 1, 0, 0, 0, 0, time.UTC).AddDate(0, 1, 0)
}

func lastClosingBefore(day int, date string) string {
	anchor := domain.MustParseIsoDate(date)
	candidate := closingOnOrBefore(day, anchor)
	if candidate >= date {
		candidate = closingOnOrBefore(day, previousMonth(anchor))
	}
	return candidate
}

func nextClosingAfter(day int, date string) string {
	anchor := domain.MustParseIsoDate(date)
	candidate := closingOnOrBefore(day, anchor)
	if candidate <= date {
		candidate = closingOnOrBefore(day, nextMonth(anchor))
	}
	return candidate
}
