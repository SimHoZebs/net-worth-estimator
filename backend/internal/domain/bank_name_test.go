package domain

import (
	"strings"
	"testing"
)

func TestTruncateBankName(t *testing.T) {
	if got := TruncateBankName("  Corner Store  "); got != "Corner Store" {
		t.Fatalf("trim = %q, want Corner Store", got)
	}
	if got := TruncateBankName("   "); got != PendingCardChargeName {
		t.Fatalf("empty = %q, want %q", got, PendingCardChargeName)
	}
	long := strings.Repeat("é", 90)
	got := TruncateBankName(long)
	if len([]rune(got)) != 80 || got != strings.Repeat("é", 80) {
		t.Fatalf("eighty-rune cap = %q (%d runes)", got, len([]rune(got)))
	}
}
