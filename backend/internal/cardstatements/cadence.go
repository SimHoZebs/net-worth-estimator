// Package cardstatements derives credit card statement closes and prices their
// balances from recorded cash evidence. It owns statement cadence, the closed
// close price and the per-card statement ledger; Safe Spending consumes them to
// reserve card payoffs.
package cardstatements

import (
	"fmt"
	"time"

	"github.com/simhozebs/net-worth-estimator/backend/internal/domain"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

// DefaultClosingDay is the statement closing day used when a card has no
// authored closing day. The card editor persists 1..31; 19 is its default.
const DefaultClosingDay = 19

// ClosingDay returns the card's authored closing day, falling back to the
// default when the value is outside 1..31.
func ClosingDay(account types.Account) int {
	return clampDay(account.StatementClosingDay, DefaultClosingDay)
}

func clampDay(value, fallback int) int {
	if value >= 1 && value <= 31 {
		return value
	}
	return fallback
}

func shiftIsoDay(date string, days int) string {
	return domain.FormatIsoDate(domain.MustParseIsoDate(date).AddDate(0, 0, days))
}

// dayCloseCut parses a calendar day into its day-close cut for statement
// evidence comparisons. Callers pass internally derived closing dates, so an
// invalid day fails closed to the zero instant (the statement stays unknown)
// instead of panicking.
func dayCloseCut(date string) int64 {
	cut, err := domain.DayCloseUnix(date)
	if err != nil {
		return 0
	}
	return cut
}

// LastClosingBefore returns the occurrence of day strictly before date,
// clamped to the last day of shorter months.
func LastClosingBefore(day int, date string) string {
	anchor := domain.MustParseIsoDate(date)
	candidate := closingOnOrBefore(day, anchor)
	if candidate >= date {
		candidate = closingOnOrBefore(day, previousMonth(anchor))
	}
	return candidate
}

// NextClosingAfter returns the occurrence of day strictly after date, clamped
// to the last day of shorter months.
func NextClosingAfter(day int, date string) string {
	anchor := domain.MustParseIsoDate(date)
	candidate := closingOnOrBefore(day, anchor)
	if candidate <= date {
		candidate = closingOnOrBefore(day, nextMonth(anchor))
	}
	return candidate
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
