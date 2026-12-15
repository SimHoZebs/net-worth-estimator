package analysis

import (
	"context"
	"sort"

	"github.com/simhozebs/net-worth-estimator/backend/internal/domain"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

const TransferVersion = "transfer-v2"

type Transfer struct{}

func (Transfer) Type() string    { return "transfer" }
func (Transfer) Version() string { return TransferVersion }

// Analyze pairs opposite legs of one internal money movement. It only
// annotates observed transactions: an unmatched leg emits nothing, and no
// missing leg is ever fabricated. Candidate generation, scoring, and
// selection live in domain.AnalyzeTransferCandidates: a matched pair with
// no rival at all, or a clear scoring winner, is a strong match; every
// other leg with candidates stays visible for review at moderate strength
// with all candidates ranked best-first in its evidence. Payment detection
// excludes exactly the strong legs this selection confirms.
func (Transfer) Analyze(ctx context.Context, input types.AnalysisSnapshot) ([]types.AnalysisDetection, error) {
	legs, err := domain.TransferCandidateLegs(ctx, input.Transactions)
	if err != nil {
		return nil, err
	}
	selection, err := domain.AnalyzeTransferCandidates(ctx, legs)
	if err != nil {
		return nil, err
	}
	byID := make(map[string]domain.TransferCandidateLeg, len(legs))
	for _, leg := range legs {
		byID[leg.TransactionID] = leg
	}
	detection := func(leg domain.TransferCandidateLeg, strength string, partnerIDs []string) types.AnalysisDetection {
		ids := append([]string{leg.TransactionID}, partnerIDs...)
		code := "transfer.exact-leg-match"
		reason := "An opposite-direction transaction for the exact amount posts on another account within the transfer window. Date proximity, amount rarity, descriptive signals, and provider continuity select this leg. Both legs are observed; neither is fabricated."
		if strength == "moderate" {
			code = "transfer.ambiguous-legs"
			reason = "Several opposite-direction transactions match this amount and date. Candidates rank best-first by date proximity, amount rarity, descriptive signals, and provider continuity. Review selects the true opposite leg; unmatched candidates stay visible."
		}
		role := "inflow"
		if leg.Key.Outflow {
			role = "outflow"
		}
		return types.AnalysisDetection{
			TransactionID: leg.TransactionID,
			Kind:          "transfer",
			Provider:      leg.Provider,
			Product:       "internal-transfer",
			Role:          role,
			Strength:      strength,
			Evidence:      []types.AnalysisEvidence{{Code: code, Reason: reason, TransactionIDs: ids}},
		}
	}
	findings := []types.AnalysisDetection{}
	for _, pair := range selection.Strong {
		outflow := byID[pair.OutflowID]
		inflow := byID[pair.InflowID]
		findings = append(findings, detection(outflow, "strong", []string{pair.InflowID}))
		findings = append(findings, detection(inflow, "strong", []string{pair.OutflowID}))
	}
	strongIDs := selection.StrongIDs()
	for _, leg := range legs {
		if strongIDs[leg.TransactionID] {
			continue
		}
		partners := selection.Ranked[leg.TransactionID]
		if len(partners) == 0 {
			continue
		}
		findings = append(findings, detection(leg, "moderate", partners))
	}
	sort.Slice(findings, func(a, b int) bool { return findings[a].TransactionID < findings[b].TransactionID })
	return findings, nil
}
