package model

import (
	"testing"

	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

// incomeFinding fabricates one stored occurrence finding in the shape the
// analysis store reloads it: the pattern summary carries no annualized
// estimate, the judgment input does.
func incomeFinding(patternID, code, merchant, cadence, currency, annualized string) types.AnalysisFinding {
	return types.AnalysisFinding{
		AnalysisDetection: types.AnalysisDetection{
			StreamID:      "stream-" + patternID,
			TransactionID: "tx-" + patternID,
			Kind:          "income",
			Provider:      merchant,
			Product:       cadence,
			Role:          "inflow",
			Strength:      "strong",
			Evidence:      []types.AnalysisEvidence{{Code: code, Reason: "test"}},
			JudgmentInput: &types.AnalysisJudgmentInput{
				ID:        "request-" + patternID,
				Kind:      "income",
				PatternID: patternID,
				Pattern: types.JudgmentPattern{
					Merchant: merchant, Cadence: cadence, Currency: currency,
					AnnualizedEstimate: annualized,
				},
			},
			Pattern: &types.AnalysisPaymentPattern{
				PatternID: patternID, Currency: currency, TypicalAmount: "2000.00",
			},
		},
		ID:     "finding-" + patternID,
		Status: "active",
	}
}

func TestLikelyIncomeFromMainInflow(t *testing.T) {
	findings := []types.AnalysisFinding{
		incomeFinding("p1", "income.main-inflow:annualized", "ACME Corp", "biweekly", "USD", "52000.00"),
		incomeFinding("p1", "income.main-inflow:annualized", "ACME Corp", "biweekly", "USD", "52000.00"),
	}
	likely, unavailable := likelyIncomeFromFindings(findings)
	if unavailable != "" || likely == nil {
		t.Fatalf("likely = %+v unavailable = %q, want a likely income", likely, unavailable)
	}
	if likely.AnnualEstimate != 52000 || likely.Currency != "USD" || likely.Merchant != "ACME Corp" || likely.Cadence != "biweekly" {
		t.Fatalf("likely = %+v", likely)
	}
}

func TestLikelyIncomeNoEvidence(t *testing.T) {
	cases := map[string][]types.AnalysisFinding{
		"none": nil,
		"purpose only": {
			incomeFinding("p1", "income.purpose", "ACME Corp", "", "USD", ""),
		},
		"established but unranked single currency": {
			incomeFinding("p1", "income.inflow:annualized", "ACME Corp", "monthly", "USD", "24000.00"),
		},
	}
	for name, findings := range cases {
		likely, unavailable := likelyIncomeFromFindings(findings)
		if likely != nil || unavailable != "no-evidence" {
			t.Errorf("%s: likely = %+v unavailable = %q, want no-evidence", name, likely, unavailable)
		}
	}
}

func TestLikelyIncomeMixedCurrencies(t *testing.T) {
	findings := []types.AnalysisFinding{
		incomeFinding("p1", "income.inflow:annualized", "ACME Corp", "monthly", "USD", "24000.00"),
		incomeFinding("p2", "income.inflow:annualized", "Globex", "monthly", "EUR", "30000.00"),
	}
	likely, unavailable := likelyIncomeFromFindings(findings)
	if likely != nil || unavailable != "mixed-currencies" {
		t.Fatalf("likely = %+v unavailable = %q, want mixed-currencies", likely, unavailable)
	}
}

func TestLikelyIncomeIgnoresDismissedAndStale(t *testing.T) {
	main := incomeFinding("p1", "income.main-inflow:annualized", "ACME Corp", "biweekly", "USD", "52000.00")
	dismissed := main
	dismissed.Dismissed = true
	if likely, unavailable := likelyIncomeFromFindings([]types.AnalysisFinding{dismissed}); likely != nil || unavailable != "no-evidence" {
		t.Fatalf("dismissed main: likely = %+v unavailable = %q", likely, unavailable)
	}
	stale := main
	stale.Stale = true
	if likely, unavailable := likelyIncomeFromFindings([]types.AnalysisFinding{stale}); likely != nil || unavailable != "no-evidence" {
		t.Fatalf("stale main: likely = %+v unavailable = %q", likely, unavailable)
	}
}
