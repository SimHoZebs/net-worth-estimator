package evidence

import (
	"testing"
	"time"

	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

// Evidence participation matrix over the six lifecycle states at a cut
// after every movement occurred. The evidence rule counts a row that is
// enabled or pending and not void: pending rows count even while disabled
// for execution, void rows never count, and a settled row counts only
// while enabled. Expected cells are derived state by state from that rule
// at the cut, not from any balance arithmetic on this surface.
func TestEvidenceParticipationMatrix(t *testing.T) {
	cut := time.Date(2026, time.March, 10, 23, 59, 59, 0, time.UTC).Unix()
	occurred := cut - 3600
	states := []struct {
		name    string
		pending bool
		void    bool
		enabled bool
		want    bool
	}{
		{name: "pending disabled unclaimed", pending: true, enabled: false, want: true},
		{name: "pending enabled claimed", pending: true, enabled: true, want: true},
		{name: "void disabled", void: true, enabled: false, want: false},
		{name: "void enabled", void: true, enabled: true, want: false},
		{name: "settled enabled", enabled: true, want: true},
		{name: "settled owner-disabled", enabled: false, want: false},
	}
	for _, state := range states {
		t.Run(state.name, func(t *testing.T) {
			transaction := types.Transaction{
				ID:              "matrix-row",
				Source:          "banksync",
				TransactionTime: occurred,
				Enabled:         state.enabled,
				Pending:         state.pending,
				Void:            state.void,
			}
			if !state.pending {
				transaction.PostedTime = occurred
			}
			if got := Fact(transaction); got != state.want {
				t.Fatalf("Fact = %v, want %v", got, state.want)
			}
			if got := RecordedByCut(transaction, cut); got != state.want {
				t.Fatalf("RecordedByCut = %v, want %v", got, state.want)
			}
		})
	}
}
