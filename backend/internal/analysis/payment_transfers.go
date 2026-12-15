package analysis

import (
	"context"

	"github.com/simhozebs/net-worth-estimator/backend/internal/domain"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

// paymentLegKeyFacts reads the opposite-leg matching key from bank facts
// without any pending/void eligibility check, so a flipped or deleted fact
// still names the legs it used to pair with. Currency, amount, and stamp
// validity match the transfer detector exactly.
func paymentLegKeyFacts(facts types.TransactionFacts) (cents, day int64, outflow bool, ok bool) {
	if facts.Currency != "USD" {
		return 0, 0, false, false
	}
	key, ok := domain.TransferLegKey(facts)
	if !ok {
		return 0, 0, false, false
	}
	return key.Cents, key.Day, key.Outflow, true
}

// paymentTransferSelection runs the shared domain candidate service over the
// snapshot's settled legs, so payment exclusion, Transfer review, and the
// incremental coupling below all read one candidate generation and
// selection result.
func paymentTransferSelection(ctx context.Context, transactions []types.AnalysisTransaction) (domain.TransferCandidateSelection, error) {
	legs, err := domain.TransferCandidateLegs(ctx, transactions)
	if err != nil {
		return domain.TransferCandidateSelection{}, err
	}
	return domain.AnalyzeTransferCandidates(ctx, legs)
}

// paymentExclusionIDs is the full payment-exclusion set for one selection:
// strong-pair legs plus both legs of every owner-confirmed transfer link.
// A confirmed pair excludes even when review left it merely moderate,
// because the owner already decided those two legs are one movement.
func paymentExclusionIDs(selection domain.TransferCandidateSelection, links []types.TransferLink) map[string]bool {
	ids := selection.StrongIDs()
	for _, link := range links {
		ids[link.LegA] = true
		ids[link.LegB] = true
	}
	return ids
}

// addTransferAdjacency records one undirected candidate edge.
func addTransferAdjacency(adjacency map[string]map[string]bool, first, second string) {
	if adjacency[first] == nil {
		adjacency[first] = map[string]bool{}
	}
	if adjacency[second] == nil {
		adjacency[second] = map[string]bool{}
	}
	adjacency[first][second] = true
	adjacency[second][first] = true
}

// cachedTransferAdjacency pairs the cached (previous-pass) legs against
// each other with the same opposite-leg rule, bucketed by (cents, day) the
// same way live generation probes. These edges name the candidate graph as
// it stood when the cache was written, including partners a changed leg no
// longer matches live — the edges that make a rival's strong status flip
// visible to the incremental affected scope.
func cachedTransferAdjacency(cachedLegs map[string]incrementalTransferLeg) map[string]map[string]bool {
	type bucketKey struct{ cents, day int64 }
	outflows := make([]string, 0, len(cachedLegs))
	inflowsByBucket := map[bucketKey][]string{}
	legKey := func(leg incrementalTransferLeg, account string) domain.TransferLegFacts {
		return domain.TransferLegFacts{AccountID: account, Currency: "USD", Cents: leg.Cents, Day: leg.Day, Outflow: leg.Outflow, Settled: true}
	}
	keys := map[string]domain.TransferLegFacts{}
	for id, leg := range cachedLegs {
		keys[id] = legKey(leg, leg.Account)
		if leg.Outflow {
			outflows = append(outflows, id)
		} else {
			inflowsByBucket[bucketKey{cents: leg.Cents, day: leg.Day}] = append(inflowsByBucket[bucketKey{cents: leg.Cents, day: leg.Day}], id)
		}
	}
	adjacency := map[string]map[string]bool{}
	for _, outflowID := range outflows {
		outflow := cachedLegs[outflowID]
		for day := outflow.Day - domain.TransferMatchWindowDays; day <= outflow.Day+domain.TransferMatchWindowDays; day++ {
			for _, inflowID := range inflowsByBucket[bucketKey{cents: outflow.Cents, day: day}] {
				if domain.TransferLegsMatch(keys[outflowID], keys[inflowID]) {
					addTransferAdjacency(adjacency, outflowID, inflowID)
				}
			}
		}
	}
	return adjacency
}
