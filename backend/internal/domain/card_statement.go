package domain

import (
	"fmt"
	"math"
	"strings"

	"github.com/simhozebs/net-worth-estimator/backend/internal/money"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

// DefaultCardStatementCurrency is the owner-facing currency of a derived
// statement, matching the USD-oriented financial model.
const DefaultCardStatementCurrency = "USD"

// MoneyCentsOK converts a dollar amount to integer cents with the shared
// money rule. ok is false for non-finite input or |v| > 1e13; validation
// paths must reject on ok=false instead of treating the amount as zero.
func MoneyCentsOK(value float64) (int64, bool) {
	return money.Cents(value)
}

// MoneyCents converts a dollar amount to integer cents with consistent
// rounding. All remaining, cap, and sum comparisons use cents so 100.30 minus
// 40.10 yields exactly 6020 cents and accepts a 60.20 payment. Reachable
// callers pass construction-guaranteed cent-exact values (evidence.Money,
// MoneyFromCents, validated allocations); for out-of-domain magnitudes it
// keeps the legacy conversion rather than silently zeroing the amount.
// Input-validation paths use MoneyCentsOK and reject.
func MoneyCents(value float64) int64 {
	if cents, ok := money.Cents(value); ok {
		return cents
	}
	return int64(math.Round(value * 100))
}

// MoneyFromCents is the inverse of MoneyCents for wire values.
func MoneyFromCents(cents int64) float64 {
	return float64(cents) / 100
}

// HasSubCent reports whether an authored amount carries a fraction of a cent
// under the shared shortest-representation rule.
func HasSubCent(value float64) bool {
	cents, ok := money.Cents(value)
	if !ok {
		return true
	}
	return float64(cents)/100 != value
}

// NormalizeCardStatementCurrency fills an omitted currency with USD and
// uppercases an authored code so one canonical value is stored.
func NormalizeCardStatementCurrency(currency string) string {
	if strings.TrimSpace(currency) == "" {
		return DefaultCardStatementCurrency
	}
	return strings.ToUpper(strings.TrimSpace(currency))
}

// ValidateStatementAllocation gates one explicit allocation. The payment must
// be a settled transfer into the card, the amount must be a positive part of
// that payment and of the statement's remaining balance, and the payment must
// post no earlier than the statement close. A statement whose balance could
// not be derived cannot back an allocation: unknown is never invented into a
// billed amount. No amount-based auto-claim happens here; the owner has
// already chosen the payment and statement.
func ValidateStatementAllocation(statement types.DerivedStatement, postedDate, currency string, paymentAmount, amount, remaining float64) error {
	if statement.Balance == nil {
		return fmt.Errorf("the statement balance is not known from bank evidence")
	}
	balance := *statement.Balance
	if amount <= 0 || math.IsInf(amount, 0) || math.IsNaN(amount) || amount > 1_000_000_000_000 {
		return fmt.Errorf("allocation amount must be a positive finite amount")
	}
	if HasSubCent(amount) {
		return fmt.Errorf("allocation amount must be an exact number of cents")
	}
	if balance <= 0 || HasSubCent(balance) || HasSubCent(remaining) || HasSubCent(paymentAmount) {
		return fmt.Errorf("statement and payment amounts must be exact positive numbers of cents")
	}
	amountCents, amountOK := MoneyCentsOK(amount)
	paymentCents, paymentOK := MoneyCentsOK(paymentAmount)
	remainingCents, remainingOK := MoneyCentsOK(remaining)
	if !amountOK || !paymentOK || !remainingOK {
		// Unreachable after the exact-cent gates above; reject rather than
		// ever compare against a silently zeroed amount.
		return fmt.Errorf("statement and payment amounts must be exact positive numbers of cents")
	}
	if paymentCents <= 0 || amountCents > paymentCents {
		return fmt.Errorf("allocation amount must not exceed the posted payment")
	}
	if remainingCents <= 0 || amountCents > remainingCents {
		return fmt.Errorf("allocation amount must not exceed the statement's remaining balance")
	}
	if !IsValidIsoDate(postedDate) {
		return fmt.Errorf("posted payment date must be a YYYY-MM-DD calendar date")
	}
	if CompareIsoDates(postedDate, statement.ClosingDate) < 0 {
		return fmt.Errorf("a payment cannot settle a statement before it closed")
	}
	if NormalizeCardStatementCurrency(currency) != NormalizeCardStatementCurrency(statement.Currency) {
		return fmt.Errorf("payment currency does not match the statement currency")
	}
	return nil
}
