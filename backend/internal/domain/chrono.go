package domain

import (
	"fmt"
	"time"

	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

// Chronological event instants for recorded-history application. This file owns
// instant definitions (observation and transaction instants) shared by
// recorded-history application, current position and projection preparation. Ordering
// of the history-application stream lives in prepare.go; a second ordering engine
// must never be added elsewhere (including the frontend).
//
// An observation carries only its exact instant (ObservedAt). There is no
// canonical Date and no day-close fallback.

// dayCloseUnix returns the last second of a UTC calendar day.
// A malformed day is an error, never a panic: expansion callers propagate it.
func dayCloseUnix(date string) (int64, error) {
	parsed, err := ParseIsoDate(date)
	if err != nil {
		return 0, err
	}
	return parsed.Add(24*time.Hour - time.Second).Unix(), nil
}

// DayCloseUnix is the exported form used by callers that need a validated
// YYYY-MM-DD day-close cut. A malformed day is an error, never a panic.
func DayCloseUnix(date string) (int64, error) {
	return dayCloseUnix(date)
}

// ParseAsOfCut resolves an as-of cut to an instant and its calendar day.
// A "YYYY-MM-DD" date means the day-close cut at the end of that
// UTC day (inclusive). An RFC 3339 timestamp means
// that exact instant. Anything else is an error.
func ParseAsOfCut(asOf string) (cutInstant int64, cutDate string, err error) {
	if IsValidIsoDate(asOf) {
		closeUnix, closeErr := dayCloseUnix(asOf)
		if closeErr != nil {
			return 0, "", fmt.Errorf("as-of cut must be a YYYY-MM-DD calendar date or an RFC 3339 timestamp (got %q)", asOf)
		}
		return closeUnix, asOf, nil
	}
	instant, parseErr := time.Parse(time.RFC3339, asOf)
	if parseErr != nil {
		return 0, "", fmt.Errorf("as-of cut must be a YYYY-MM-DD calendar date or an RFC 3339 timestamp (got %q)", asOf)
	}
	return instant.Unix(), FormatIsoDate(instant.UTC()), nil
}

// CheckpointInstant returns the ordering instant of one observation: its
// required exact Unix time. Validation rejects zero instants; the runtime
// never invents timestamps.
func CheckpointInstant(checkpoint types.Checkpoint) int64 {
	return checkpoint.ObservedAt
}

// IsSyncCheckpoint reports bank-owned observations. Row authorship is
// "user" (owner-authored) or a
// sync-owned name set by the server; any other non-empty author is
// system-owned sync output, matched by exclusion rather than by name.
func IsSyncCheckpoint(source string) bool {
	return source != "" && source != "user"
}

// IsOwnerAuthored reports owner-authored rows.
func IsOwnerAuthored(source string) bool {
	return !IsSyncCheckpoint(source)
}

// EffectiveOccurrenceInstant is the instant an occurrence is applied or
// simulates at: actuals use their canonical application instant (positive
// posted time for bank rows, transaction time for owner rows), while rule
// instances take effect in the day-close phase of their date.
// A malformed rule date is an error, never a panic.
func EffectiveOccurrenceInstant(occurrence DatedTransactionOccurrence, date string) (int64, error) {
	if occurrence.Rule != nil {
		return dayCloseUnix(date)
	}
	return TransactionInstant(occurrence.Transaction), nil
}

// TransactionInstant returns the application and ordering instant of a
// transaction. Transaction time remains the canonical occurred and display
// time. A non-owner-authored bank movement with a positive posted time applies
// at that posted instant; pending bank rows without one continue to use
// transaction time. Owner-authored rows, including an empty source, remain
// transaction-time first with posted time as fallback.
func TransactionInstant(transaction *types.Transaction) int64 {
	if !IsOwnerAuthored(transaction.Source) && transaction.PostedTime > 0 {
		return transaction.PostedTime
	}
	if transaction.TransactionTime > 0 {
		return transaction.TransactionTime
	}
	return transaction.PostedTime
}
