package domain

import (
	"context"
	"fmt"
	"math/rand"
	"reflect"
	"sort"
	"testing"
)

// bruteForceTransferCandidates is the straightforward all-pairs reference:
// every outflow probes every inflow, then the same greedy claim, clear
// winner, and ranking rules select the result. The indexed production
// generation must return byte-identical selections.
func bruteForceTransferCandidates(ctx context.Context, legs []TransferCandidateLeg) TransferCandidateSelection {
	var outflows, inflows []TransferCandidateLeg
	for _, leg := range legs {
		if leg.Key.Outflow {
			outflows = append(outflows, leg)
		} else {
			inflows = append(inflows, leg)
		}
	}
	frequency := map[int64]int{}
	for _, leg := range outflows {
		frequency[leg.Key.Cents]++
	}
	for _, leg := range inflows {
		frequency[leg.Key.Cents]++
	}
	type edge struct {
		outflow, inflow, score int
	}
	edgeScore := map[[2]int]int{}
	var edges []edge
	outflowCandidates := make([][]int, len(outflows))
	inflowCandidates := make([][]int, len(inflows))
	for o, outflow := range outflows {
		for i, inflow := range inflows {
			if !TransferLegsMatch(outflow.Key, inflow.Key) {
				continue
			}
			score := transferScore(outflow, inflow, frequency[outflow.Key.Cents])
			edgeScore[[2]int{o, i}] = score
			edges = append(edges, edge{o, i, score})
			outflowCandidates[o] = append(outflowCandidates[o], i)
			inflowCandidates[i] = append(inflowCandidates[i], o)
		}
	}
	sort.Slice(edges, func(a, b int) bool {
		if edges[a].score != edges[b].score {
			return edges[a].score > edges[b].score
		}
		if outflows[edges[a].outflow].TransactionID != outflows[edges[b].outflow].TransactionID {
			return outflows[edges[a].outflow].TransactionID < outflows[edges[b].outflow].TransactionID
		}
		return inflows[edges[a].inflow].TransactionID < inflows[edges[b].inflow].TransactionID
	})
	candidates := make([]TransferCandidatePair, 0, len(edges))
	for _, candidate := range edges {
		candidates = append(candidates, TransferCandidatePair{outflows[candidate.outflow].TransactionID, inflows[candidate.inflow].TransactionID, candidate.score})
	}
	matchedInflow := make([]int, len(outflows))
	for o := range matchedInflow {
		matchedInflow[o] = -1
	}
	matchedOutflow := make([]int, len(inflows))
	for i := range matchedOutflow {
		matchedOutflow[i] = -1
	}
	for _, candidate := range edges {
		if matchedInflow[candidate.outflow] >= 0 || matchedOutflow[candidate.inflow] >= 0 {
			continue
		}
		matchedInflow[candidate.outflow] = candidate.inflow
		matchedOutflow[candidate.inflow] = candidate.outflow
	}
	clearWinner := func(o, i, score int) bool {
		if score < transferStrongThreshold {
			return false
		}
		for _, rival := range outflowCandidates[o] {
			if rival != i && edgeScore[[2]int{o, rival}]-score >= -1 && edgeScore[[2]int{o, rival}]-score <= 1 {
				return false
			}
		}
		for _, rival := range inflowCandidates[i] {
			if rival != o && edgeScore[[2]int{rival, i}]-score >= -1 && edgeScore[[2]int{rival, i}]-score <= 1 {
				return false
			}
		}
		return true
	}
	var strong []TransferCandidatePair
	for o, outflow := range outflows {
		i := matchedInflow[o]
		if i < 0 {
			continue
		}
		if (len(outflowCandidates[o]) == 1 && len(inflowCandidates[i]) == 1) || clearWinner(o, i, edgeScore[[2]int{o, i}]) {
			strong = append(strong, TransferCandidatePair{outflow.TransactionID, inflows[i].TransactionID, edgeScore[[2]int{o, i}]})
		}
	}
	ranked := map[string][]string{}
	rank := func(id string, partners []string) {
		if len(partners) > 0 {
			ranked[id] = partners
		}
	}
	for o, outflow := range outflows {
		cands := append([]int(nil), outflowCandidates[o]...)
		sort.Slice(cands, func(a, b int) bool {
			sa, sb := edgeScore[[2]int{o, cands[a]}], edgeScore[[2]int{o, cands[b]}]
			if sa != sb {
				return sa > sb
			}
			return inflows[cands[a]].TransactionID < inflows[cands[b]].TransactionID
		})
		var partners []string
		for _, i := range cands {
			partners = append(partners, inflows[i].TransactionID)
		}
		rank(outflow.TransactionID, partners)
	}
	for i, inflow := range inflows {
		cands := append([]int(nil), inflowCandidates[i]...)
		sort.Slice(cands, func(a, b int) bool {
			sa, sb := edgeScore[[2]int{cands[a], i}], edgeScore[[2]int{cands[b], i}]
			if sa != sb {
				return sa > sb
			}
			return outflows[cands[a]].TransactionID < outflows[cands[b]].TransactionID
		})
		var partners []string
		for _, o := range cands {
			partners = append(partners, outflows[o].TransactionID)
		}
		rank(inflow.TransactionID, partners)
	}
	return TransferCandidateSelection{Candidates: candidates, Strong: strong, Ranked: ranked}
}

func randomTransferLegs(rng *rand.Rand, count int, prefix string, outflow bool) []TransferCandidateLeg {
	centsPool := []int64{5000, 10000, 25000, 50000, 12345}
	accounts := []string{"acct-a", "acct-b", "acct-c"}
	providers := []string{"p1", "p2", ""}
	texts := []string{"transfer out 123456", "payment received", "credit card payment", "refund reversal", "plain purchase", "transfer in 987654"}
	legs := make([]TransferCandidateLeg, 0, count)
	for i := 0; i < count; i++ {
		cents := centsPool[rng.Intn(len(centsPool))]
		if rng.Intn(5) == 0 {
			cents = int64(1000 + rng.Intn(100000))
		}
		currency := "USD"
		if rng.Intn(10) == 0 {
			currency = "EUR"
		}
		legs = append(legs, TransferCandidateLeg{
			TransactionID: fmt.Sprintf("%s-%d", prefix, i),
			Provider:      providers[rng.Intn(len(providers))],
			Key: TransferLegFacts{
				AccountID: accounts[rng.Intn(len(accounts))],
				Currency:  currency,
				Cents:     cents,
				Day:       19000 + int64(rng.Intn(24)),
				Outflow:   outflow,
				Settled:   true,
			},
			Text: texts[rng.Intn(len(texts))],
		})
	}
	return legs
}

func TestAnalyzeTransferCandidatesMatchesBruteForce(t *testing.T) {
	for seed := int64(1); seed <= 30; seed++ {
		rng := rand.New(rand.NewSource(seed))
		legs := append(
			randomTransferLegs(rng, rng.Intn(16), "out", true),
			randomTransferLegs(rng, rng.Intn(16), "in", false)...,
		)
		rng.Shuffle(len(legs), func(a, b int) { legs[a], legs[b] = legs[b], legs[a] })
		got, err := AnalyzeTransferCandidates(context.Background(), legs)
		if err != nil {
			t.Fatalf("seed %d: %v", seed, err)
		}
		want := bruteForceTransferCandidates(context.Background(), legs)
		if !reflect.DeepEqual(got.Candidates, want.Candidates) {
			t.Fatalf("seed %d candidates:\ngot  %+v\nwant %+v", seed, got.Candidates, want.Candidates)
		}
		if !reflect.DeepEqual(got.Strong, want.Strong) {
			t.Fatalf("seed %d strong:\ngot  %+v\nwant %+v", seed, got.Strong, want.Strong)
		}
		if !reflect.DeepEqual(got.Ranked, want.Ranked) {
			t.Fatalf("seed %d ranked:\ngot  %+v\nwant %+v", seed, got.Ranked, want.Ranked)
		}
	}
}

func BenchmarkAnalyzeTransferCandidatesIndexed(b *testing.B) {
	rng := rand.New(rand.NewSource(7))
	legs := append(
		randomTransferLegs(rng, 3000, "out", true),
		randomTransferLegs(rng, 3000, "in", false)...,
	)
	b.ResetTimer()
	for range b.N {
		if _, err := AnalyzeTransferCandidates(context.Background(), legs); err != nil {
			b.Fatal(err)
		}
	}
}
