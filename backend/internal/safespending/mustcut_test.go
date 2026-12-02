package safespending

import (
	"testing"

	"github.com/simhozebs/net-worth-estimator/backend/internal/domain"
)

// mustDayClose parses a validated calendar day into its day-close cut for
// test fixtures. Fixture dates are constants, so a failure is a programmer
// error caught here instead of in production expansion.
func mustDayClose(t *testing.T, date string) int64 {
	t.Helper()
	cut, err := domain.DayCloseUnix(date)
	if err != nil {
		t.Fatalf("mustDayClose(%q): %v", date, err)
	}
	return cut
}
