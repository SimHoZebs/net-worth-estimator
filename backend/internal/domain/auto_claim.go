package domain

import (
	"math"
	"sort"
	"strings"
	"time"

	"github.com/simhozebs/net-worth-estimator/backend/internal/money"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

// Auto-claim matches a new transaction to one existing schedule occurrence.
//
// The claim remains the only association: a match writes the same
// transaction_claims row a manual claim would write. Validation stays
// authoritative. False positives are fixed by tightening this matcher,
// never by removing automatic assignment.
// AutoClaimWindowDays returns the match window in days around a transaction
// day per recurrence unit: daily schedules repeat every day, weekly ones
// within a few days, monthly ones within a week, and annual ones within a
// month. Unknown units return zero and never match.
func AutoClaimWindowDays(recurrence types.Recurrence) int {
	switch recurrence.Unit {
	case types.RecurrenceDay:
		return 1
	case types.RecurrenceWeek:
		return 3
	case types.RecurrenceMonth:
		return 7
	case types.RecurrenceYear:
		return 31
	default:
		return 0
	}
}

// autoClaimLiteralCents parses a literal schedule amount in integer cents.
// Only a plain expression resolver with no bound inputs and a positive finite
// numeric amount qualifies. Shared by auto-claim matching and claimed-average
// claim collection so literal parsing has one authority.
func autoClaimLiteralCents(amount types.TransactionAmountResolution) (int64, bool) {
	value, fixed := FixedAmount(amount)
	if !fixed || value <= 0 {
		return 0, false
	}
	// Skip (false) outside money.Cents' domain; never a zeroed claim amount.
	return money.Cents(value)
}

// autoClaimAmountTolerance is the ± fractional amount window around the
// schedule baseline for a normal claim.
const autoClaimAmountTolerance = 0.15

func autoClaimNamesMatch(a, b string) bool {
	left := autoClaimNameTokens(a)
	right := autoClaimNameTokens(b)
	if len(left) == 0 || len(right) == 0 {
		return false
	}
	if len(left) <= len(right) {
		return autoClaimTokensContain(right, left)
	}
	return autoClaimTokensContain(left, right)
}

// autoClaimMerchantMatches gates a transaction against the normalized merchant
// key persisted with a schedule's promotion. The key survives a rule rename;
// the schedule name does not. It matches only when the descriptor normalizes to
// the same key or carries that key as a whole token, never a substring, so a
// mismatched promotion refuses a claim the old name-only gate would accept.
func autoClaimMerchantMatches(name, key string) bool {
	if key == "" {
		return false
	}
	if NormalizedMerchantKey(name) == key {
		return true
	}
	nameTokens := autoClaimNameTokens(name)
	keyTokens := autoClaimNameTokens(key)
	if len(nameTokens) == 0 || len(keyTokens) == 0 {
		return false
	}
	return autoClaimTokensContain(nameTokens, keyTokens)
}

func autoClaimNameTokens(name string) []string {
	upper := strings.ToUpper(strings.TrimSpace(name))
	fields := strings.FieldsFunc(upper, func(r rune) bool {
		return (r < 'A' || r > 'Z') && (r < '0' || r > '9')
	})
	out := make([]string, 0, len(fields))
	for _, token := range fields {
		if token != "" {
			out = append(out, token)
		}
	}
	return out
}

func autoClaimTokensContain(haystack, needle []string) bool {
	set := make(map[string]int, len(haystack))
	for _, token := range haystack {
		set[token]++
	}
	for _, token := range needle {
		if set[token] == 0 {
			return false
		}
		set[token]--
	}
	return true
}

func autoClaimRoutesMatch(transaction types.Transaction, schedule types.Schedule) bool {
	if (transaction.SourceAccountID == nil) != (schedule.SourceAccountID == nil) {
		return false
	}
	if transaction.SourceAccountID != nil && schedule.SourceAccountID != nil &&
		*transaction.SourceAccountID != *schedule.SourceAccountID {
		return false
	}
	if len(transaction.Destinations) != len(schedule.Destinations) {
		return false
	}
	seen := make(map[string]int, len(transaction.Destinations))
	for _, id := range transaction.Destinations {
		seen[id]++
	}
	for _, id := range schedule.Destinations {
		if seen[id] == 0 {
			return false
		}
		seen[id]--
	}
	return true
}

func autoClaimStartOffset(start, lower string, recurrence types.Recurrence) int {
	if CompareIsoDates(start, lower) >= 0 {
		return 0
	}
	interval := recurrence.Interval
	if interval <= 0 {
		interval = 1
	}
	switch recurrence.Unit {
	case types.RecurrenceDay:
		if days := DaysBetween(start, lower); days/interval > 2 {
			return days/interval - 2
		}
	case types.RecurrenceWeek:
		if weeks := DaysBetween(start, lower) / 7; weeks/interval > 2 {
			return weeks/interval - 2
		}
	case types.RecurrenceMonth:
		startTime, err := ParseIsoDate(start)
		if err != nil {
			return 0
		}
		lowerTime, err := ParseIsoDate(lower)
		if err != nil {
			return 0
		}
		months := (lowerTime.Year()-startTime.Year())*12 + int(lowerTime.Month()-startTime.Month())
		if months/interval > 2 {
			return months/interval - 2
		}
	case types.RecurrenceYear:
		startTime, err := ParseIsoDate(start)
		if err != nil {
			return 0
		}
		lowerTime, err := ParseIsoDate(lower)
		if err != nil {
			return 0
		}
		if years := lowerTime.Year() - startTime.Year(); years/interval > 2 {
			return years/interval - 2
		}
	}
	return 0
}

func autoClaimDay(transaction types.Transaction) string {
	// Claims identify the scheduled occurrence independently of the bank's
	// application day, so matching stays transaction-time first even when a
	// settled bank row carries a later posted time.
	stamp := transaction.TransactionTime
	if stamp <= 0 {
		stamp = transaction.PostedTime
	}
	if stamp <= 0 {
		return ""
	}
	return FormatIsoDate(time.Unix(stamp, 0).UTC())
}

// MatchAutoClaim returns the single schedule occurrence a transaction records,
// or nil when there is no unambiguous match. Zero or multiple winners means
// no automatic claim, leaving the row for manual review.
//
// Literal schedules match amounts within ±15% of the literal. Claimed-average
// schedules (see claimedAverageSchedule) match within ±15% of their robust
// average baseline; a transaction outside ±15% still claims as a spike when
// adding it keeps spikes within the schedule's spike allowance over its
// current window. claimsBySchedule holds claimed actuals per schedule,
// ordered by occurrence date, including claims assigned earlier in the batch.
func MatchAutoClaim(transaction types.Transaction, schedules []types.Schedule, claimed map[string]map[string]bool, merchantKeys map[string][]string, claimsBySchedule map[string][]ClaimedAmount) *types.TransactionClaim {
	// Automatic claiming reads evidence rows: an unclaimed enabled or
	// pending non-void row (projected rows never claim automatically).
	if transaction.Claim != nil || !EvidenceParticipates(transaction) {
		return nil
	}
	day := autoClaimDay(transaction)
	if !IsValidIsoDate(day) {
		return nil
	}
	transactionCents, ok := autoClaimLiteralCents(transaction.Amount)
	if !ok {
		return nil
	}
	transactionDollars := float64(transactionCents) / 100
	// tier 0 = within ±15% of baseline; tier 1 = spike claim. Within-±15%
	// candidates beat spike candidates.
	type candidate struct {
		scheduleID string
		date       string
		daysDiff   int
		amountDiff float64
		tier       int
	}
	candidates := []candidate{}
	for i := range schedules {
		schedule := &schedules[i]
		if !schedule.Enabled {
			continue
		}
		if !IsValidIsoDate(schedule.StartDate) {
			continue
		}
		if !autoClaimRoutesMatch(transaction, *schedule) {
			continue
		}
		if keys := merchantKeys[schedule.ID]; len(keys) > 0 {
			matched := false
			for _, key := range keys {
				if autoClaimMerchantMatches(transaction.Name, key) {
					matched = true
					break
				}
			}
			if !matched {
				continue
			}
		} else if !autoClaimNamesMatch(transaction.Name, schedule.Name) {
			continue
		}
		scheduleCents, isLiteral := autoClaimLiteralCents(schedule.Amount)
		claimedAvgFallback, isClaimedAverage := claimedAverageSchedule(schedule.Amount)
		if !isLiteral && !isClaimedAverage {
			continue
		}
		window := AutoClaimWindowDays(schedule.Recurrence)
		if window <= 0 {
			continue
		}
		if !validRecurrence(schedule.Recurrence) {
			continue
		}
		base, err := ParseIsoDate(day)
		if err != nil {
			return nil
		}
		lower := FormatIsoDate(base.AddDate(0, 0, -window))
		upper := FormatIsoDate(base.AddDate(0, 0, window))
		bestDate := ""
		bestDiff := 0
		first := true
		// Weekly multi-day schedules enumerate every active weekday, so the
		// fast-forward offset counts whole weeks rather than occurrences.
		// An expansion error fails closed: the schedule yields no candidate
		// instead of panicking.
		dates, err := recurrenceDatesFrom(schedule.Recurrence, schedule.StartDate, upper, autoClaimStartOffset(schedule.StartDate, lower, schedule.Recurrence))
		if err != nil {
			continue
		}
		for _, occurrence := range dates {
			if CompareIsoDates(occurrence, lower) < 0 {
				continue
			}
			if CompareIsoDates(occurrence, schedule.StartDate) < 0 {
				continue
			}
			if schedule.EndDate != nil && CompareIsoDates(occurrence, *schedule.EndDate) > 0 {
				continue
			}
			if claimed[schedule.ID][occurrence] {
				continue
			}
			diff := DaysBetween(occurrence, day)
			if diff < 0 {
				diff = -diff
			}
			if first || diff < bestDiff {
				bestDate, bestDiff, first = occurrence, diff, false
			}
		}
		if bestDate == "" {
			continue
		}
		// Amount gate, evaluated once the occurrence date is known.
		var amountDiff float64
		tier := 0
		if isLiteral {
			amountDiff = math.Abs(float64(transactionCents-scheduleCents)) / float64(scheduleCents)
			if amountDiff > autoClaimAmountTolerance {
				continue
			}
		} else {
			claims := claimsBySchedule[schedule.ID]
			baseline := ClaimedAverage(claims, "", claimedAvgFallback, DefaultClaimedAverageConfig)
			amountDiff = math.Abs(transactionDollars-baseline) / baseline
			if amountDiff > autoClaimAmountTolerance {
				// Spike claim: simulate inserting this transaction into the
				// window and allow it only when spikes stay within allowance
				// and the new amount itself is an excluded spike.
				candidateClaim := ClaimedAmount{OccurrenceDate: bestDate, Cents: transactionCents}
				if !ClaimedAverageSpikeClaimAllowed(claims, candidateClaim, "", DefaultClaimedAverageConfig) {
					continue
				}
				tier = 1
			}
		}
		candidates = append(candidates, candidate{
			scheduleID: schedule.ID,
			date:       bestDate,
			daysDiff:   bestDiff,
			amountDiff: amountDiff,
			tier:       tier,
		})
	}
	if len(candidates) == 0 {
		return nil
	}
	best := candidates[0]
	for _, item := range candidates[1:] {
		if item.tier < best.tier ||
			(item.tier == best.tier && item.daysDiff < best.daysDiff) ||
			(item.tier == best.tier && item.daysDiff == best.daysDiff && item.amountDiff < best.amountDiff) {
			best = item
		}
	}
	tied := 0
	for _, item := range candidates {
		if item.tier == best.tier && item.daysDiff == best.daysDiff && item.amountDiff == best.amountDiff {
			tied++
		}
	}
	if tied > 1 {
		return nil
	}
	return &types.TransactionClaim{ScheduleID: best.scheduleID, OccurrenceDate: best.date}
}

// MerchantKeysForAutoClaim builds the per-schedule merchant keys the
// matcher gates on. Each schedule inherits the normalized merchant keys of
// its participating claimed transactions, so matching follows the
// descriptor family a schedule already records rather than its current
// display name; a non-empty promotion key replaces the derived keys for
// its schedule.
func MerchantKeysForAutoClaim(transactions []types.Transaction, promotionKeys map[string]string) map[string][]string {
	keys := make(map[string][]string)
	seen := make(map[string]map[string]bool)
	for i := range transactions {
		transaction := &transactions[i]
		if transaction.Claim == nil || !ClaimedActualParticipates(*transaction) {
			continue
		}
		key := NormalizedMerchantKey(transaction.Name)
		if key == "" {
			continue
		}
		scheduleSeen := seen[transaction.Claim.ScheduleID]
		if scheduleSeen == nil {
			scheduleSeen = map[string]bool{}
			seen[transaction.Claim.ScheduleID] = scheduleSeen
		}
		if scheduleSeen[key] {
			continue
		}
		scheduleSeen[key] = true
		keys[transaction.Claim.ScheduleID] = append(keys[transaction.Claim.ScheduleID], key)
	}
	for scheduleID, key := range promotionKeys {
		if key != "" {
			keys[scheduleID] = []string{key}
		}
	}
	return keys
}

// FindAutoClaims maps every unclaimed transaction to its unambiguous schedule
// occurrence. Callers apply the updates through the existing claim write
// path so validation and dirty marking stay uniform.
func FindAutoClaims(transactions []types.Transaction, schedules []types.Schedule, merchantKeys map[string][]string) []types.TransactionClaimUpdate {
	claimed := make(map[string]map[string]bool, len(schedules))
	for i := range transactions {
		transaction := &transactions[i]
		if transaction.Claim == nil {
			continue
		}
		// Claims on void or disabled rows do not reserve their occurrence.
		if !ClaimedActualParticipates(*transaction) {
			continue
		}
		dates, ok := claimed[transaction.Claim.ScheduleID]
		if !ok {
			dates = map[string]bool{}
			claimed[transaction.Claim.ScheduleID] = dates
		}
		dates[transaction.Claim.OccurrenceDate] = true
	}
	// Claimed-actual amounts per schedule, ordered by occurrence date; claims
	// assigned earlier in this batch are added so later transactions in the
	// batch see them.
	claimsBySchedule := ClaimedAmountsBySchedule(transactions)
	updates := []types.TransactionClaimUpdate{}
	for i := range transactions {
		transaction := &transactions[i]
		if transaction.Claim != nil {
			continue
		}
		match := MatchAutoClaim(*transaction, schedules, claimed, merchantKeys, claimsBySchedule)
		if match == nil {
			continue
		}
		updates = append(updates, types.TransactionClaimUpdate{
			TransactionID: transaction.ID,
			Claim:         *match,
		})
		dates, ok := claimed[match.ScheduleID]
		if !ok {
			dates = map[string]bool{}
			claimed[match.ScheduleID] = dates
		}
		dates[match.OccurrenceDate] = true
		// A literal claimed actual assigned earlier in the batch counts
		// toward the window and spike allowance for later transactions.
		// The match supplies the claim, so this row joins the baseline
		// under the same rule as ClaimedAmountsBySchedule: claimed,
		// enabled, and non-void (pending claimed rows included).
		claimedRow := *transaction
		claimedRow.Claim = match
		if ClaimedActualParticipates(claimedRow) {
			if transactionCents, literal := autoClaimLiteralCents(transaction.Amount); literal {
				claimsBySchedule[match.ScheduleID] = insertClaimedAmountSorted(claimsBySchedule[match.ScheduleID], ClaimedAmount{
					OccurrenceDate: match.OccurrenceDate,
					Cents:          transactionCents,
				})
			}
		}
	}
	return updates
}

func insertClaimedAmountSorted(claims []ClaimedAmount, claim ClaimedAmount) []ClaimedAmount {
	out := make([]ClaimedAmount, 0, len(claims)+1)
	out = append(out, claims...)
	out = append(out, claim)
	sort.SliceStable(out, func(i, j int) bool { return out[i].OccurrenceDate < out[j].OccurrenceDate })
	return out
}
