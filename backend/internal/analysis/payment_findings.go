package analysis

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/simhozebs/net-worth-estimator/backend/internal/money"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

func (pat *classifiedPayment) findings() []types.AnalysisDetection {
	ids := make([]string, 0, len(pat.occurrences))
	for _, item := range pat.occurrences {
		ids = append(ids, item.transaction.TransactionID)
	}
	sort.Strings(ids)
	first := time.Unix(pat.occurrences[0].day*86400, 0).UTC().Format("2006-01-02")
	last := time.Unix(pat.occurrences[len(pat.occurrences)-1].day*86400, 0).UTC().Format("2006-01-02")
	strength := "moderate"
	if pat.deterministicDecision() == "supported" {
		strength = "strong"
	}
	if pat.judgment != nil && pat.judgment.Status == "ready" {
		strength = pat.judgment.Strength
	}
	code := pat.classification.ID + "." + pat.direction + ":annualized"
	if pat.cadence == "" {
		code = pat.classification.ID + ".purpose"
	}
	if pat.isMain {
		code = pat.classification.ID + ".main-inflow:annualized"
	}
	reason := fmt.Sprintf("%d payments from %q occur approximately %s (median interval %d days, typical source amount %.2f %s, %s to %s, annualized estimate %.2f %s).", len(pat.occurrences), pat.merchant, pat.cadence, int64(math.Round(pat.medianGap)), money.Round(pat.typical), pat.currency, first, last, money.Round(pat.annualized), pat.currency)
	annualized := ""
	if pat.cadence != "" {
		annualized = strconv.FormatFloat(money.Round(pat.annualized), 'f', 2, 64)
	} else {
		reason = fmt.Sprintf("%d recorded payments from %q (%s to %s, typical source amount %.2f %s). Repetition and an annual estimate are not established.", len(pat.occurrences), pat.merchant, first, last, money.Round(pat.typical), pat.currency)
	}
	if pat.isMain {
		reason += " This is the main consistent inflow."
	}
	reason += fmt.Sprintf(" Assessment of %s: %s. This does not establish a forecast rule.", pat.classification.Label, pat.decision())
	if len(pat.signals) > 0 {
		reason += " Observed signals: " + strings.Join(pat.signals, ", ") + "."
	}
	if pat.judgment != nil && pat.judgment.Reason != "" {
		reason += " Assessment: " + pat.judgment.Reason
	}
	findings := make([]types.AnalysisDetection, 0, len(pat.occurrences))
	request := pat.judgmentInput()
	for _, item := range pat.occurrences {
		findings = append(findings, types.AnalysisDetection{
			StreamID:      pat.streamID,
			TransactionID: item.transaction.TransactionID, Kind: pat.classification.ID, Provider: pat.merchant,
			Product: pat.cadence, Role: pat.direction, Strength: strength,
			Evidence:      []types.AnalysisEvidence{{Code: code, Reason: reason, TransactionIDs: ids}},
			JudgmentInput: request, Judgment: pat.judgment,
			Pattern: &types.AnalysisPaymentPattern{PatternID: pat.patternID, Currency: pat.currency,
				TypicalAmount: strconv.FormatFloat(money.Round(pat.typical), 'f', 2, 64), AnnualizedEstimate: annualized},
		})
	}
	return findings
}
