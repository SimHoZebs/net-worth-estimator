package domain

import "strings"

// PendingCardChargeName is the stored name for a bank row whose
// description is empty after trimming.
const PendingCardChargeName = "Pending card charge"

// TruncateBankName is the one bank-description-to-row-name rule: trim
// surrounding space, fall back to PendingCardChargeName when nothing
// remains, and cap the stored name at eighty runes. Bridge translation
// applies it when a row is stored and the store applies the same rule
// when a claimed-row refresh decides whether the stored name still
// matches the last bank description, so the two cannot drift.
func TruncateBankName(description string) string {
	name := strings.TrimSpace(description)
	if name == "" {
		return PendingCardChargeName
	}
	runes := []rune(name)
	if len(runes) > 80 {
		return string(runes[:80])
	}
	return name
}
