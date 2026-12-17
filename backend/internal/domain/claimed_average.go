package domain

import (
	"math"
	"sort"
	"strings"

	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

// Claimed-average amounts: a schedule can project its future occurrences at
// the robust average of its recent claimed actuals instead of a fixed literal.
//
// Inputs are claimed actuals of the owning schedule: enabled, non-void
// transactions whose Claim.ScheduleID names the schedule (a claimed
// pending hold counts, per ClaimedActualParticipates), carrying a literal
// amount (same parsing as auto-claim), ordered by Claim.OccurrenceDate.
// Resolving an occurrence dated D uses only claims whose occurrence date is
// before D, so modeled history and the future stay consistent and deterministic.
//
// Spike handling is developer configuration in one struct; there is no
// user-facing setting and no environment variable.

// ClaimedAverageProvider is the registered provider name.
const ClaimedAverageProvider = "claimed-average"

// ClaimedAverageFallbackArg is the required positive fallback argument key.
const ClaimedAverageFallbackArg = "fallback"

// ClaimedAmount is one claimed actual in integer cents tied to its occurrence date.
type ClaimedAmount struct {
	// OccurrenceDate is the scheduled occurrence this transaction records (ISO YYYY-MM-DD).
	OccurrenceDate string
	// Cents is the literal claimed amount in integer cents.
	Cents int64
}

// ClaimedAverageConfig tunes the robust average. Defaults live in
// DefaultClaimedAverageConfig; changing them is a code change pinned by tests.
type ClaimedAverageConfig struct {
	// WindowSize is how many of the most recent claims (before the resolved
	// date) are considered. Last N claims, not a time span.
	WindowSize int
	// SpikeThreshold is the fraction away from the window median marking a
	// claim as a spike: a claim more than this fraction from the median is a
	// spike. 0.25 means "more than 25% away".
	SpikeThreshold float64
	// SpikeAllowance is how many spikes per window may be excluded from the
	// average. When no more than this many claims deviate, exactly those
	// outliers are excluded; when more claims than the allowance deviate,
	// none are excluded and the new level is averaged in.
	SpikeAllowance int
}

// DefaultClaimedAverageConfig pins the production spike parameters.
var DefaultClaimedAverageConfig = ClaimedAverageConfig{
	WindowSize:     6,
	SpikeThreshold: 0.25,
	SpikeAllowance: 1,
}

// ClaimedAverage returns the robust average amount in dollars over the last
// cfg.WindowSize claims whose occurrence date is before beforeDate (an empty
// beforeDate applies no date filter; claims are sorted by occurrence date).
// Fewer than two claims in the window returns fallback. Spikes (claims more
// than cfg.SpikeThreshold from the window median): when their count is at
// most cfg.SpikeAllowance exactly those outliers are excluded; when more
// claims than the allowance deviate, none are excluded. The result is the
// mean of the remaining claims. fallback is a positive dollar amount.
func ClaimedAverage(claims []ClaimedAmount, beforeDate string, fallback float64, cfg ClaimedAverageConfig) float64 {
	amounts := claimedWindowCents(claims, beforeDate, cfg.WindowSize)
	if len(amounts) < 2 {
		return fallback
	}
	averageCents, ok := robustAverageCents(amounts, cfg)
	if !ok {
		return fallback
	}
	return averageCents / 100.0
}

// ClaimedAverageSpikeClaimAllowed reports whether claiming `candidate` as a
// spike keeps the window valid. It simulates inserting candidate sorted by
// occurrence date, trims to the last cfg.WindowSize claims, applies the same
// spike detection and allowance as robustAverageCents, and requires the
// resulting spike count to be at most cfg.SpikeAllowance AND the candidate
// itself to be one of the excluded spikes. `claims` are current claimed
// actuals ordered by occurrence date; candidate's occurrence must not already
// be claimed. beforeDate filters existing claims before insertion when set.
func ClaimedAverageSpikeClaimAllowed(claims []ClaimedAmount, candidate ClaimedAmount, beforeDate string, cfg ClaimedAverageConfig) bool {
	window := claimedWindowWithCandidate(claims, candidate, beforeDate, cfg.WindowSize)
	if len(window.claims) < 2 {
		return false
	}
	// locate candidate index in the trimmed window
	candidateIndex := -1
	for i := range window.claims {
		if window.claims[i].OccurrenceDate == candidate.OccurrenceDate && window.claims[i].Cents == candidate.Cents {
			// prefer the last match (candidate sorts stably after equals)
			candidateIndex = i
		}
	}
	if candidateIndex < 0 {
		return false
	}
	excluded := excludedSpikes(window.cents, cfg)
	if len(excluded) > cfg.SpikeAllowance {
		return false
	}
	for _, index := range excluded {
		if index == candidateIndex {
			return true
		}
	}
	return false
}

// ClaimedAveragePromotion reports whether a literal-amount schedule's
// claimed actuals consistently disagree with its literal amount, and builds
// the claimed-average descriptor the schedule should carry instead. The
// window is the last DefaultClaimedAverageConfig.WindowSize claimed
// actuals: promotion needs at least three, at most the spike allowance
// among them, and at least one non-spike claim deviating from the literal
// amount by more than the auto-claim tolerance — proof the literal amount
// is wrong while the observed amounts agree with each other. The fallback
// is the window's robust average. Non-literal schedules never promote.
func ClaimedAveragePromotion(schedule types.Schedule, transactions []types.Transaction) (types.TransactionAmountResolution, float64, int, bool) {
	literalCents, ok := autoClaimLiteralCents(schedule.Amount)
	if !ok {
		return types.TransactionAmountResolution{}, 0, 0, false
	}
	cfg := DefaultClaimedAverageConfig
	claims := ClaimedAmountsBySchedule(transactions)[schedule.ID]
	windowCents := claimedWindowCents(claims, "", cfg.WindowSize)
	if len(windowCents) < 3 {
		return types.TransactionAmountResolution{}, 0, 0, false
	}
	spikes := spikeIndices(windowCents, cfg)
	if len(spikes) > cfg.SpikeAllowance {
		return types.TransactionAmountResolution{}, 0, 0, false
	}
	isSpike := make(map[int]bool, len(spikes))
	for _, index := range spikes {
		isSpike[index] = true
	}
	deviates := false
	for index, cents := range windowCents {
		if isSpike[index] {
			continue
		}
		if math.Abs(float64(cents-literalCents))/float64(literalCents) > autoClaimAmountTolerance {
			deviates = true
			break
		}
	}
	if !deviates {
		return types.TransactionAmountResolution{}, 0, 0, false
	}
	fallbackCents, ok := robustAverageCents(windowCents, cfg)
	if !ok || fallbackCents <= 0 {
		return types.TransactionAmountResolution{}, 0, 0, false
	}
	fallback := fallbackCents / 100
	descriptor := types.TransactionAmountResolution{
		Resolver: "expression",
		Config:   map[string]any{"expression": "amount"},
		Inputs: map[string]types.AmountInputBinding{
			"amount": {Source: types.AmountInputSourceProvider, Provider: ClaimedAverageProvider, Arguments: map[string]any{ClaimedAverageFallbackArg: fallback}},
		},
	}
	return descriptor, fallback, len(windowCents), true
}

// ClaimedAmountsBySchedule precomputes per-schedule claimed-actual amounts,
// sorted by occurrence date. Claims on void or disabled rows and
// transactions without a literal amount are not claimed actuals; a claimed
// pending hold is one, because claiming enabled it to execute.
func ClaimedAmountsBySchedule(transactions []types.Transaction) map[string][]ClaimedAmount {
	out := map[string][]ClaimedAmount{}
	for index := range transactions {
		transaction := &transactions[index]
		if !ClaimedActualParticipates(*transaction) {
			continue
		}
		cents, ok := autoClaimLiteralCents(transaction.Amount)
		if !ok {
			continue
		}
		scheduleID := transaction.Claim.ScheduleID
		out[scheduleID] = append(out[scheduleID], ClaimedAmount{
			OccurrenceDate: string(transaction.Claim.OccurrenceDate),
			Cents:          cents,
		})
	}
	for scheduleID := range out {
		claims := out[scheduleID]
		sort.SliceStable(claims, func(i, j int) bool { return claims[i].OccurrenceDate < claims[j].OccurrenceDate })
	}
	return out
}

// claimedAverageFallback reads and validates the required positive fallback argument.
func claimedAverageFallback(args map[string]types.JsonValue) (float64, error) {
	fallback, err := argFloat(args, ClaimedAverageFallbackArg, true, 0)
	if err != nil {
		return 0, err
	}
	if fallback <= 0 {
		return 0, amtErrf("Amount provider argument '%s' must be a positive number.", ClaimedAverageFallbackArg)
	}
	return fallback, nil
}

// claimedAverageSchedule reports whether amount is a claimed-average schedule
// amount and returns its fallback. The accepted shape is tight: resolver
// "expression", exactly one input bound to provider claimed-average, and an
// expression that is exactly that input's name (no surrounding arithmetic),
// so the projected amount equals the robust average.
func claimedAverageSchedule(amount types.TransactionAmountResolution) (float64, bool) {
	if amount.Resolver != "expression" {
		return 0, false
	}
	if len(amount.Inputs) != 1 {
		return 0, false
	}
	expression, ok := amount.Config["expression"].(string)
	if !ok {
		return 0, false
	}
	for name, binding := range amount.Inputs {
		if binding.Source != types.AmountInputSourceProvider || binding.Provider != ClaimedAverageProvider {
			return 0, false
		}
		if strings.TrimSpace(expression) != name {
			return 0, false
		}
		fallback, err := claimedAverageFallback(binding.Arguments)
		if err != nil {
			return 0, false
		}
		return fallback, true
	}
	return 0, false
}

// robustAverageCents averages integer cents with spike exclusion.
func robustAverageCents(amounts []int64, cfg ClaimedAverageConfig) (float64, bool) {
	if len(amounts) < 2 {
		return 0, false
	}
	excluded := excludedSpikes(amounts, cfg)
	skip := make(map[int]bool, len(excluded))
	for _, index := range excluded {
		skip[index] = true
	}
	var sum int64
	var count int
	for index, value := range amounts {
		if skip[index] {
			continue
		}
		sum += value
		count++
	}
	if count == 0 {
		return 0, false
	}
	return float64(sum) / float64(count), true
}

// excludedSpikes returns the spike indices excluded from the average:
// exactly the outliers when their count is at most cfg.SpikeAllowance,
// none when more claims than the allowance deviate. Shared by
// robustAverageCents and spike-claim validation so the rules cannot diverge.
func excludedSpikes(amounts []int64, cfg ClaimedAverageConfig) []int {
	excluded := spikeIndices(amounts, cfg)
	if len(excluded) > cfg.SpikeAllowance {
		return nil
	}
	return excluded
}

// spikeIndices returns indices of claims more than cfg.SpikeThreshold away
// from the window median. Claims are positive integer cents.
func spikeIndices(amounts []int64, cfg ClaimedAverageConfig) []int {
	if len(amounts) == 0 {
		return nil
	}
	sorted := append([]int64(nil), amounts...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i] < sorted[j] })
	n := len(sorted)
	var median float64
	if n%2 == 1 {
		median = float64(sorted[n/2])
	} else {
		median = (float64(sorted[n/2-1]) + float64(sorted[n/2])) / 2
	}
	if median <= 0 {
		return nil
	}
	var out []int
	for index, value := range amounts {
		if math.Abs(float64(value)-median)/median > cfg.SpikeThreshold {
			out = append(out, index)
		}
	}
	return out
}

// claimedWindowCents filters claims before beforeDate (empty keeps all) and
// keeps the last windowSize, returning cents. Inputs are sorted ascending by
// occurrence date by contract (ClaimedAmountsBySchedule); the `< beforeDate`
// cutoff is binary-searched. Equal occurrence dates keep stable insertion
// order.
func claimedWindowCents(claims []ClaimedAmount, beforeDate string, windowSize int) []int64 {
	end := len(claims)
	if beforeDate != "" {
		end = sort.Search(len(claims), func(i int) bool {
			return CompareIsoDates(claims[i].OccurrenceDate, beforeDate) >= 0
		})
	}
	window := claims[:end]
	if windowSize > 0 && len(window) > windowSize {
		window = window[len(window)-windowSize:]
	}
	out := make([]int64, len(window))
	for index, claim := range window {
		out[index] = claim.Cents
	}
	return out
}

// claimedWindowPair is a trimmed window plus cents in parallel.
type claimedWindowPair struct {
	claims []ClaimedAmount
	cents  []int64
}

// claimedWindowWithCandidate inserts candidate sorted by occurrence date
// (stable after equals), applies the `< beforeDate` filter to existing
// claims, trims to the last windowSize, and returns claims plus cents.
func claimedWindowWithCandidate(claims []ClaimedAmount, candidate ClaimedAmount, beforeDate string, windowSize int) claimedWindowPair {
	end := len(claims)
	if beforeDate != "" {
		end = sort.Search(len(claims), func(i int) bool {
			return CompareIsoDates(claims[i].OccurrenceDate, beforeDate) >= 0
		})
	}
	base := claims[:end]
	combined := make([]ClaimedAmount, 0, len(base)+1)
	combined = append(combined, base...)
	// insert candidate sorted ascending; stable: candidate after equals
	insertAt := sort.Search(len(combined), func(i int) bool {
		return combined[i].OccurrenceDate > candidate.OccurrenceDate
	})
	combined = append(combined, ClaimedAmount{})
	copy(combined[insertAt+1:], combined[insertAt:])
	combined[insertAt] = candidate
	window := combined
	if windowSize > 0 && len(window) > windowSize {
		window = window[len(window)-windowSize:]
	}
	out := make([]int64, len(window))
	for index, claim := range window {
		out[index] = claim.Cents
	}
	return claimedWindowPair{claims: window, cents: out}
}
