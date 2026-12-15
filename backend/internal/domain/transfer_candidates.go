package domain

import (
	"context"
	"regexp"
	"sort"
	"strings"

	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

// transferStrongThreshold is the minimum edge score for a greedily matched
// pair to count as a clear winner. A unique close pair (time 7 + order 1 +
// rarity 4) already exceeds it, while round amounts with many lookalikes sit
// near it but fail the clear-winner test because their rivals tie them.
const transferStrongThreshold = 5

// TransferCandidateLeg is one settled bank leg fed to transfer candidate
// generation, carrying the shared leg key plus the descriptive signals the
// scoring reads. Text is the lowercased description, payee, and memo joined
// with spaces.
type TransferCandidateLeg struct {
	TransactionID string
	Provider      string
	Key           TransferLegFacts
	Text          string
}

// TransferCandidateLegs builds candidate legs from an analysis snapshot:
// settled-only USD rows whose facts yield a valid leg key. Pending and void
// rows never become legs, whatever their model-row claim or enabled state.
func TransferCandidateLegs(ctx context.Context, transactions []types.AnalysisTransaction) ([]TransferCandidateLeg, error) {
	legs := make([]TransferCandidateLeg, 0, len(transactions))
	for _, transaction := range transactions {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if !AnalysisSettledParticipates(transaction) || transaction.Facts.Currency != "USD" {
			continue
		}
		key, ok := TransferLegKey(transaction.Facts)
		if !ok {
			continue
		}
		key.AccountID = transaction.AccountID
		key.Settled = true
		text := strings.ToLower(transaction.Facts.Description + " " + transaction.Facts.Payee + " " + transaction.Facts.Memo)
		legs = append(legs, TransferCandidateLeg{
			TransactionID: transaction.TransactionID,
			Provider:      transaction.SourceProvider,
			Key:           key,
			Text:          text,
		})
	}
	return legs, nil
}

// TransferCandidatePair is one scored outflow-to-inflow candidate pair.
// Scores are small integers from deterministic local signals only: no
// models, no probabilities, no external data.
type TransferCandidatePair struct {
	OutflowID string
	InflowID  string
	Score     int
}

// TransferCandidateSelection is the one candidate-generation and selection
// result shared by Transfer review and payment detection. Candidates lists
// every matched pair in greedy claim order (score descending, then outflow
// and inflow IDs). Strong lists the greedily selected clear winners in
// outflow-leg order: a matched pair with no rival at all, or a clear
// scoring winner at or above the strong threshold. Ranked maps each leg
// with candidates to its candidate partner IDs, best-first, for review.
type TransferCandidateSelection struct {
	Candidates []TransferCandidatePair
	Strong     []TransferCandidatePair
	Ranked     map[string][]string
}

// StrongIDs returns the exact set of legs in a strong pair. Payment
// exclusion consumes this set, so payments drop a leg exactly when Transfer
// review confirms the pair as strong, never on a merely possible rival.
func (selection TransferCandidateSelection) StrongIDs() map[string]bool {
	ids := map[string]bool{}
	for _, pair := range selection.Strong {
		ids[pair.OutflowID] = true
		ids[pair.InflowID] = true
	}
	return ids
}

// CandidateAdjacency returns both sides of every candidate pair, strong or
// not. Incremental payment recompute uses this adjacency to widen its
// affected scope to whole candidate components; exclusion itself never
// reads it.
func (selection TransferCandidateSelection) CandidateAdjacency() map[string]map[string]bool {
	partners := map[string]map[string]bool{}
	for _, pair := range selection.Candidates {
		if partners[pair.OutflowID] == nil {
			partners[pair.OutflowID] = map[string]bool{}
		}
		if partners[pair.InflowID] == nil {
			partners[pair.InflowID] = map[string]bool{}
		}
		partners[pair.OutflowID][pair.InflowID] = true
		partners[pair.InflowID][pair.OutflowID] = true
	}
	return partners
}

var (
	transferTailDigits = regexp.MustCompile(`[0-9]{4,}`)
	transferTokenSplit = regexp.MustCompile(`[^a-z0-9]+`)
)

var transferKeywords = []string{"transfer", "xfer", "internal", "online banking transfer", "ach transfer", "wire transfer"}

var transferPayoffSides = []string{"credit card payment", "card payment", "payoff"}

var transferPayoffThanks = []string{"payment received", "payment thank", "autopay"}

var transferExclusionMarkers = []string{"refund", "reversal", "reversed", "chargeback", "returned", "return", "dispute"}

// TransferTextHasExclusionMarker reports whether bank text carries a refund
// or reversal marker that taints a transfer candidate.
func TransferTextHasExclusionMarker(text string) bool {
	return transferContainsAny(text, transferExclusionMarkers)
}

// transferCommonTokens are generic banking words that never count as shared
// reference tokens on their own.
var transferCommonTokens = map[string]bool{
	"transfer": true, "payment": true, "payments": true, "amount": true,
	"amounts": true, "date": true, "dates": true, "banking": true,
	"online": true, "internal": true, "account": true, "accounts": true,
	"credit": true, "debit": true, "checking": true, "savings": true,
	"received": true, "thank": true, "payoff": true, "autopay": true,
}

func transferContainsAny(text string, phrases []string) bool {
	for _, phrase := range phrases {
		if strings.Contains(text, phrase) {
			return true
		}
	}
	return false
}

// transferTails returns the trailing 4 digits of every long digit run, so
// masked tails like xx1234 match full account numbers ending in 1234.
func transferTails(text string) map[string]bool {
	tails := map[string]bool{}
	for _, run := range transferTailDigits.FindAllString(text, -1) {
		tails[run[len(run)-4:]] = true
	}
	return tails
}

func transferShareTail(a, b string) bool {
	ours := transferTails(a)
	if len(ours) == 0 {
		return false
	}
	for tail := range transferTails(b) {
		if ours[tail] {
			return true
		}
	}
	return false
}

// transferTokens returns distinctive lowercase tokens of at least 6
// alphanumerics, so shared reference numbers match across legs.
func transferTokens(text string) map[string]bool {
	tokens := map[string]bool{}
	for _, token := range transferTokenSplit.Split(text, -1) {
		if len(token) >= 6 && !transferCommonTokens[token] {
			tokens[token] = true
		}
	}
	return tokens
}

func transferShareToken(a, b string) bool {
	ours := transferTokens(a)
	if len(ours) == 0 {
		return false
	}
	for token := range transferTokens(b) {
		if ours[token] {
			return true
		}
	}
	return false
}

// transferScore ranks one surviving outflow/inflow pair. Higher is stronger.
// Closer dates score higher, outflow-first order earns a small bonus, unique
// amounts outrank round duplicates, transfer wording and shared account tails
// or reference tokens add confidence, card-payoff symmetry adds a little,
// same-provider legs score slightly stronger, and refund/reversal markers
// apply a heavy penalty so tainted pairs lose to clean ones.
func transferScore(outflow, inflow TransferCandidateLeg, frequency int) int {
	gap := outflow.Key.Day - inflow.Key.Day
	if gap < 0 {
		gap = -gap
	}
	score := int(TransferMatchWindowDays - gap)
	if outflow.Key.Day <= inflow.Key.Day {
		score++
	}
	switch frequency {
	case 2:
		score += 4
	case 3:
		score += 2
	case 4:
		score += 1
	}
	outflowKeyword := transferContainsAny(outflow.Text, transferKeywords)
	inflowKeyword := transferContainsAny(inflow.Text, transferKeywords)
	if outflowKeyword || inflowKeyword {
		score += 2
	}
	if outflowKeyword && inflowKeyword {
		score += 2
	}
	if transferShareTail(outflow.Text, inflow.Text) || transferShareToken(outflow.Text, inflow.Text) {
		score += 2
	}
	if (transferContainsAny(outflow.Text, transferPayoffSides) && transferContainsAny(inflow.Text, transferPayoffThanks)) ||
		(transferContainsAny(inflow.Text, transferPayoffSides) && transferContainsAny(outflow.Text, transferPayoffThanks)) {
		score++
	}
	if outflow.Provider != "" && outflow.Provider == inflow.Provider {
		score++
	}
	if transferContainsAny(outflow.Text+" "+inflow.Text, transferExclusionMarkers) {
		score -= 10
	}
	return score
}

// AnalyzeTransferCandidates generates every opposite-leg candidate pair for
// the supplied legs, scores each one, greedily claims the highest-scoring
// pairs first so one leg never matches twice, and selects the strong set:
// a matched pair with no rival at all, or a clear scoring winner. Every
// other leg with candidates stays in Ranked for review.
func AnalyzeTransferCandidates(ctx context.Context, legs []TransferCandidateLeg) (TransferCandidateSelection, error) {
	var outflows, inflows []TransferCandidateLeg
	for _, leg := range legs {
		if leg.Key.Outflow {
			outflows = append(outflows, leg)
		} else {
			inflows = append(inflows, leg)
		}
	}
	frequency := map[int64]int{}
	for _, outflow := range outflows {
		frequency[outflow.Key.Cents]++
	}
	for _, inflow := range inflows {
		frequency[inflow.Key.Cents]++
	}
	type edge struct {
		outflow int
		inflow  int
		score   int
	}
	edgeScore := map[[2]int]int{}
	var edges []edge
	outflowCandidates := make([][]int, len(outflows))
	inflowCandidates := make([][]int, len(inflows))
	// Inflows bucketed by (cents, day): each outflow probes only the
	// buckets its exact-cents, in-window rule can match, so generation
	// stays proportional to candidate pairs instead of outflows×inflows.
	// The post-generation sort below makes the result order-independent.
	type bucketKey struct{ cents, day int64 }
	inflowsByBucket := map[bucketKey][]int{}
	for i, inflow := range inflows {
		key := bucketKey{cents: inflow.Key.Cents, day: inflow.Key.Day}
		inflowsByBucket[key] = append(inflowsByBucket[key], i)
	}
	for o, outflow := range outflows {
		if err := ctx.Err(); err != nil {
			return TransferCandidateSelection{}, err
		}
		for day := outflow.Key.Day - TransferMatchWindowDays; day <= outflow.Key.Day+TransferMatchWindowDays; day++ {
			for _, i := range inflowsByBucket[bucketKey{cents: outflow.Key.Cents, day: day}] {
				inflow := inflows[i]
				if err := ctx.Err(); err != nil {
					return TransferCandidateSelection{}, err
				}
				if !TransferLegsMatch(outflow.Key, inflow.Key) {
					continue
				}
				score := transferScore(outflow, inflow, frequency[outflow.Key.Cents])
				edgeScore[[2]int{o, i}] = score
				edges = append(edges, edge{outflow: o, inflow: i, score: score})
				outflowCandidates[o] = append(outflowCandidates[o], i)
				inflowCandidates[i] = append(inflowCandidates[i], o)
			}
		}
	}
	sort.Slice(edges, func(a, b int) bool {
		if edges[a].score != edges[b].score {
			return edges[a].score > edges[b].score
		}
		outA := outflows[edges[a].outflow].TransactionID
		outB := outflows[edges[b].outflow].TransactionID
		if outA != outB {
			return outA < outB
		}
		return inflows[edges[a].inflow].TransactionID < inflows[edges[b].inflow].TransactionID
	})
	candidates := make([]TransferCandidatePair, 0, len(edges))
	for _, candidate := range edges {
		candidates = append(candidates, TransferCandidatePair{
			OutflowID: outflows[candidate.outflow].TransactionID,
			InflowID:  inflows[candidate.inflow].TransactionID,
			Score:     candidate.score,
		})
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
		if err := ctx.Err(); err != nil {
			return TransferCandidateSelection{}, err
		}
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
			if rival == i {
				continue
			}
			if gap := edgeScore[[2]int{o, rival}] - score; gap >= -1 && gap <= 1 {
				return false
			}
		}
		for _, rival := range inflowCandidates[i] {
			if rival == o {
				continue
			}
			if gap := edgeScore[[2]int{rival, i}] - score; gap >= -1 && gap <= 1 {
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
			strong = append(strong, TransferCandidatePair{
				OutflowID: outflow.TransactionID,
				InflowID:  inflows[i].TransactionID,
				Score:     edgeScore[[2]int{o, i}],
			})
		}
	}
	ranked := map[string][]string{}
	for o, outflow := range outflows {
		if len(outflowCandidates[o]) == 0 {
			continue
		}
		candidates := append([]int(nil), outflowCandidates[o]...)
		sort.Slice(candidates, func(a, b int) bool {
			scoreA := edgeScore[[2]int{o, candidates[a]}]
			scoreB := edgeScore[[2]int{o, candidates[b]}]
			if scoreA != scoreB {
				return scoreA > scoreB
			}
			return inflows[candidates[a]].TransactionID < inflows[candidates[b]].TransactionID
		})
		partners := make([]string, 0, len(candidates))
		for _, i := range candidates {
			partners = append(partners, inflows[i].TransactionID)
		}
		ranked[outflow.TransactionID] = partners
	}
	for i, inflow := range inflows {
		if len(inflowCandidates[i]) == 0 {
			continue
		}
		candidates := append([]int(nil), inflowCandidates[i]...)
		sort.Slice(candidates, func(a, b int) bool {
			scoreA := edgeScore[[2]int{candidates[a], i}]
			scoreB := edgeScore[[2]int{candidates[b], i}]
			if scoreA != scoreB {
				return scoreA > scoreB
			}
			return outflows[candidates[a]].TransactionID < outflows[candidates[b]].TransactionID
		})
		partners := make([]string, 0, len(candidates))
		for _, o := range candidates {
			partners = append(partners, outflows[o].TransactionID)
		}
		ranked[inflow.TransactionID] = partners
	}
	return TransferCandidateSelection{Candidates: candidates, Strong: strong, Ranked: ranked}, nil
}
