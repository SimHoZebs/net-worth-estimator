package safespending

import (
	"slices"

	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

// statusOf maps the kept reason taxonomy back to the certainty levels the
// summary used to publish as a status field. A missing cash baseline is the
// only definite absence; every other gap is uncertainty.
func statusOf(s types.SafeSpendingSummary) string {
	if slices.Contains(s.Reasons, ReasonCashBaselineMissing) || slices.Contains(s.Reasons, ReasonCashAccountsMissing) {
		return "missing"
	}
	if len(s.Reasons) > 0 {
		return "uncertain"
	}
	return "available"
}
