// Package money owns the single cent-rounding rule for every USD amount the
// backend computes or serves. Calculations stay exact internally; rounding
// happens once, at the response boundary, through Round or Cents.
//
// The rule works on the shortest round-trip decimal representation of the
// float64 (strconv.FormatFloat(v, 'f', -1, 64)), rounded to two fractional
// digits, half away from zero. Working on the shortest representation means
// a computed product whose shortest form is 1.0049999… rounds down, while a
// JSON literal 1.005 (whose shortest form is exactly "1.005") rounds up to
// 1.01. The frontend roundMoney helper in format.ts implements the identical
// algorithm and is pinned to the same parity table.
package money

import (
	"math"
	"strconv"
	"strings"
)

// maxAbs is the largest magnitude Cents accepts. Amounts beyond it, and
// non-finite amounts, report ok=false so callers decide explicitly whether
// to reject, skip, or keep the raw value; Round keeps the raw value.
const maxAbs = 1e13

// Cents converts v to integer cents, half away from zero, over its shortest
// decimal representation. ok is false for non-finite input or |v| > 1e13.
// Negative zero normalizes to 0.
func Cents(v float64) (cents int64, ok bool) {
	if math.IsNaN(v) || math.IsInf(v, 0) || math.Abs(v) > maxAbs {
		return 0, false
	}
	s := strconv.FormatFloat(v, 'f', -1, 64)
	negative := strings.HasPrefix(s, "-")
	s = strings.TrimPrefix(s, "-")
	intPart, fracPart, _ := strings.Cut(s, ".")
	// Keep the first two fractional digits (zero-padded); the third digit
	// decides rounding half away from zero, so any digit ≥ '5' rounds the
	// kept magnitude up (later digits cannot change a '<5' outcome, and a
	// '5' followed by anything still rounds up).
	frac := fracPart + "000"
	kept := intPart + frac[:2]
	if frac[2] >= '5' {
		kept = incrementDecimal(kept)
	}
	kept = strings.TrimLeft(kept, "0")
	if kept == "" {
		return 0, true
	}
	n, err := strconv.ParseInt(kept, 10, 64)
	if err != nil {
		return 0, false
	}
	if negative {
		n = -n
	}
	return n, true
}

// incrementDecimal adds one to a non-negative decimal integer string.
func incrementDecimal(s string) string {
	b := []byte(s)
	for i := len(b) - 1; i >= 0; i-- {
		if b[i] == '9' {
			b[i] = '0'
			continue
		}
		b[i]++
		return string(b)
	}
	return "1" + string(b)
}

// Round returns v rounded to cents, half away from zero over its shortest
// decimal representation. When Cents cannot represent v (non-finite or
// |v| > 1e13) it returns v unchanged, so non-finite values pass through as
// they did before cent rounding.
//
// Integer-cents callers must use Cents directly; never recover cents from
// Round via int64(Round(v)*100), which reintroduces binary multiplication
// error (e.g. 2.675*100 = 267.49999…).
func Round(v float64) float64 {
	cents, ok := Cents(v)
	if !ok {
		return v
	}
	return float64(cents) / 100
}
