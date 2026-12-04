package analysis

import (
	"errors"
	"fmt"
	"math"
	"sort"
	"strconv"
	"time"

	"github.com/simhozebs/net-worth-estimator/backend/internal/domain"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

// Pattern-to-existing-rule errors classify why a pattern cannot claim an
// existing rule's occurrences. The persistence layer maps them to its
// invalid/conflict contract.
var (
	ErrRuleNotFound    = errors.New("forecast rule not found")
	ErrRuleDisabled    = errors.New("forecast rule is disabled")
	ErrRoutingMismatch = errors.New("recorded movements do not match the forecast rule")
	ErrNoScheduleMatch = errors.New("cannot match every recorded movement to a distinct scheduled occurrence")
	// ErrScheduleClaimed reports a rule whose occurrences are already claimed
	// by an enabled transaction outside this pattern. The persistence layer
	// maps it to its conflict contract.
	ErrScheduleClaimed = errors.New("that schedule already has payments linked from another source")
)

// ScheduleClaimedReason is the plain-language preview reason when another
// enabled transaction already claims this rule.
const ScheduleClaimedReason = "That schedule already has payments linked from another source. Pick a different schedule or unlink those payments first."

// PatternToExistingScheduleInput carries everything adding needs: the confirmed anchor
// finding, all saved transactions (for routing, claim conflicts, and validation),
// the immutable source facts for display amounts, and the target rule.
type PatternToExistingScheduleInput struct {
	Anchor        types.AnalysisFinding
	Transactions  []types.Transaction
	Facts         map[string]types.TransactionFacts
	Rule          types.Schedule
	OccurrenceIDs []string
}

// PatternToExistingScheduleResult is the builder outcome: one assignment per
// recorded movement plus the rule start date the schedule must carry for those
// claims to validate, and the rule end date when linking extends it. StartDate
// equals the input rule's start when no recorded movement predates it; EndDate
// is nil when the rule has no end or the end already covers every movement.
type PatternToExistingScheduleResult struct {
	Assignments []types.PatternOccurrence
	StartDate   string
	EndDate     *string
}

// parsePatternAmount formats a source decimal spelling as absolute dollars
// through the single cents formatter.
func parsePatternAmount(raw string) (string, error) {
	amount, err := strconv.ParseFloat(raw, 64)
	if err != nil {
		return "", err
	}
	if math.IsNaN(amount) || math.IsInf(amount, 0) {
		return "", fmt.Errorf("non-finite amount %q", raw)
	}
	return formatCents(math.Abs(amount)), nil
}

// patternDisplayAmount renders one recorded movement as absolute dollars for
// link previews: immutable source facts first, then the saved amount
// expression. Creation previews never use this fallback: they resolve
// immutable facts amounts and report stale evidence when facts are missing,
// because a generated rule must start from source truth. Linking only
// assigns dates, so its display may fall back without changing product
// amounts.
func patternDisplayAmount(facts map[string]types.TransactionFacts, transactions map[string]types.Transaction, transactionID string) string {
	if recorded, ok := facts[transactionID]; ok {
		if parsed, err := parsePatternAmount(recorded.Amount); err == nil {
			return parsed
		}
	}
	if transaction, ok := transactions[transactionID]; ok {
		if expr, ok := transaction.Amount.Config["expression"]; ok {
			if s, ok := expr.(string); ok {
				if parsed, err := parsePatternAmount(s); err == nil {
					return parsed
				}
			}
		}
	}
	return ""
}

// rewindStepLimit bounds start-rewind and end-extension loops so a degenerate
// recurrence cannot spin forever.
const rewindStepLimit = 1000

// dayDistance returns absolute calendar days between two valid ISO dates.
func dayDistance(left, right string) int {
	days := domain.DaysBetween(left, right)
	if days < 0 {
		return -days
	}
	return days
}

// firstOccurrenceOnOrAfter returns the first scheduled occurrence of rule
// anchored at start (end date stripped); start itself when no occurrence can
// be enumerated, so measurement degrades to the start-date distance.
func firstOccurrenceOnOrAfter(rule types.Schedule, start string) string {
	probe := rule
	probe.StartDate = start
	probe.EndDate = nil
	bound := start
	if advanced, err := domain.AdvanceRuleDate(start, rule.Recurrence, 1); err == nil && domain.CompareIsoDates(advanced, start) > 0 {
		bound = advanced
	}
	dates, err := domain.RuleScheduleDates(&probe, bound)
	if err != nil || len(dates) == 0 {
		return start
	}
	return dates[0]
}

// rewindStart steps the rule start date back whole recurrence periods until
// stepping one more period back would make the first occurrence farther from
// earliest. Candidates are computed NON-ITERATIVELY from the original start
// (rewindCandidate, k=1,2,...) so short months and leap days never accumulate
// drift, the cadence anchor is preserved (day-of-month, weekday set, interval,
// monthly nth-weekday shape), and every rewound schedule's occurrences are a
// superset of the original schedule's occurrences. Picks minimal k.
func rewindStart(rule types.Schedule, earliest, scheduleThrough string) string {
	original := rule.StartDate
	recurrence := rule.Recurrence
	current := original
	currentDist := dayDistance(firstOccurrenceOnOrAfter(rule, current), earliest)
	originalOccurrences := scheduleOccurrences(rule, original, scheduleThrough)
	for k := 1; k <= rewindStepLimit; k++ {
		candidate, ok := rewindCandidate(original, recurrence, k)
		if !ok || candidate == current {
			continue
		}
		nextDist := dayDistance(firstOccurrenceOnOrAfter(rule, candidate), earliest)
		if nextDist > currentDist {
			break
		}
		if !occurrencesSuperset(originalOccurrences, scheduleOccurrences(rule, candidate, scheduleThrough)) {
			// Anchor would drift (e.g. clamped short month); step one
			// further back rather than accepting a changed cadence.
			continue
		}
		current, currentDist = candidate, nextDist
	}
	return current
}

// rewindCandidate returns the date k whole recurrence periods before
// originalStart, preserving the original cadence anchor. Candidates are
// computed from originalStart, never iteratively, so clamped intermediate
// months cannot accumulate drift. ok is false when the target cannot hold
// the original anchor day (caller steps further back).
func rewindCandidate(originalStart string, recurrence types.Recurrence, k int) (string, bool) {
	if k <= 0 {
		return originalStart, true
	}
	original, err := domain.ParseIsoDate(originalStart)
	if err != nil {
		return "", false
	}
	interval := recurrence.Interval
	if interval < 1 {
		interval = 1
	}
	switch recurrence.Unit {
	case types.RecurrenceDay:
		return isoDay(original.AddDate(0, 0, -k*interval)), true
	case types.RecurrenceWeek:
		// Seven days times interval keeps weekday set and week alignment.
		return isoDay(original.AddDate(0, 0, -k*interval*7)), true
	case types.RecurrenceMonth:
		if recurrence.MonthlyMode == types.RecurrenceMonthlyByNthWeekday {
			return nthWeekdayMonthsBackward(original, k*interval)
		}
		// By-date monthly: clamped short-month targets are rejected so the
		// original day-of-month anchor is preserved; step further back.
		candidate := domain.AddMonthsClamped(originalStart, -k*interval)
		if dayOfMonth(candidate) != original.Day() {
			return "", false
		}
		return candidate, true
	case types.RecurrenceYear:
		// Yearly month-day preserved; a clamped Feb-29 target is rejected so
		// the original anchor day is kept; step further back to a leap year.
		candidate := domain.AddMonthsClamped(originalStart, -k*interval*12)
		if dayOfMonth(candidate) != original.Day() || monthOf(candidate) != int(original.Month()) {
			return "", false
		}
		return candidate, true
	default:
		return "", false
	}
}

// nthWeekdayMonthsBackward resolves the monthly byNthWeekday occurrence
// monthsBack calendar months before origStart's month, preserving origStart's
// weekday ordinal shape (nth, or last). ok is false when the target month
// cannot hold the ordinal (nth=5 in a short month); caller steps further.
func nthWeekdayMonthsBackward(origStart time.Time, monthsBack int) (string, bool) {
	weekday := origStart.Weekday()
	nth := (origStart.Day()-1)/7 + 1
	isLast := origStart.AddDate(0, 0, 7).Month() != origStart.Month()
	monthIndex := (int(origStart.Month()) - 1) - monthsBack
	targetYear := origStart.Year() + floorDiv(monthIndex, 12)
	targetMonth := time.Month(modFloor(monthIndex, 12) + 1)
	return nthWeekdayInMonth(targetYear, targetMonth, weekday, nth, isLast)
}

// nthWeekdayInMonth finds the nth (or last) weekday in a calendar month.
func nthWeekdayInMonth(year int, month time.Month, weekday time.Weekday, nth int, isLast bool) (string, bool) {
	first := time.Date(year, month, 1, 0, 0, 0, 0, time.UTC)
	offset := (int(weekday) - int(first.Weekday()) + 7) % 7
	lastDay := time.Date(year, month+1, 0, 0, 0, 0, 0, time.UTC).Day()
	if isLast {
		day := 1 + offset
		for day+7 <= lastDay {
			day += 7
		}
		return isoDay(time.Date(year, month, day, 0, 0, 0, 0, time.UTC)), true
	}
	day := 1 + offset + 7*(nth-1)
	if day > lastDay {
		return "", false
	}
	return isoDay(time.Date(year, month, day, 0, 0, 0, 0, time.UTC)), true
}

func isoDay(t time.Time) string { return t.UTC().Format("2006-01-02") }

func dayOfMonth(iso string) int {
	if len(iso) < 10 {
		return -1
	}
	return int(iso[8]-'0')*10 + int(iso[9]-'0')
}

func monthOf(iso string) int {
	if len(iso) < 7 {
		return -1
	}
	return int(iso[5]-'0')*10 + int(iso[6]-'0')
}

func floorDiv(a, b int) int {
	q := a / b
	if (a%b != 0) && ((a < 0) != (b < 0)) {
		q--
	}
	return q
}

func modFloor(a, b int) int { return a - floorDiv(a, b)*b }

// scheduleOccurrences lists scheduled dates for rule anchored at start through
// end (rule end date stripped).
func scheduleOccurrences(rule types.Schedule, start, end string) []string {
	probe := rule
	probe.StartDate = start
	probe.EndDate = nil
	dates, err := domain.RuleScheduleDates(&probe, end)
	if err != nil {
		return nil
	}
	return dates
}

// occurrencesSuperset reports whether every original scheduled occurrence is
// still scheduled in adjusted (original cadence preserved, extras allowed).
func occurrencesSuperset(original, adjusted []string) bool {
	set := make(map[string]bool, len(adjusted))
	for _, date := range adjusted {
		set[date] = true
	}
	for _, date := range original {
		if !set[date] {
			return false
		}
	}
	return true
}

// endCoversLatest reports whether a rule with this end date covers latest.
func endCoversLatest(end, latest string) bool {
	return domain.CompareIsoDates(end, latest) >= 0
}

// extendEnd moves end forward whole recurrence periods (cadence anchor
// preserved) until it satisfies covers. Candidates are computed
// NON-ITERATIVELY from the original end (k=1,2,...) so short months and leap
// days cannot accumulate drift; picks minimal k. Extending an end date can
// only add scheduled occurrences, never remove originals.
func extendEnd(originalEnd string, recurrence types.Recurrence, covers func(string) bool) string {
	if covers(originalEnd) {
		return originalEnd
	}
	for k := 1; k <= rewindStepLimit; k++ {
		candidate, err := domain.AdvanceRuleDate(originalEnd, recurrence, k)
		if err != nil {
			// Fall back to whole-period stepping on the raw end date.
			candidate = shiftPeriods(originalEnd, recurrence, k)
		}
		if domain.CompareIsoDates(candidate, originalEnd) <= 0 {
			continue
		}
		if covers(candidate) {
			return candidate
		}
	}
	return originalEnd
}

// shiftPeriods moves a date forward k whole periods for plain day/week/year
// recurrences, used when domain.AdvanceRuleDate cannot resolve.
func shiftPeriods(originalEnd string, recurrence types.Recurrence, k int) string {
	parsed, err := domain.ParseIsoDate(originalEnd)
	if err != nil {
		return originalEnd
	}
	interval := recurrence.Interval
	if interval < 1 {
		interval = 1
	}
	switch recurrence.Unit {
	case types.RecurrenceDay:
		return isoDay(parsed.AddDate(0, 0, k*interval))
	case types.RecurrenceWeek:
		return isoDay(parsed.AddDate(0, 0, k*interval*7))
	case types.RecurrenceYear:
		return domain.AddMonthsClamped(originalEnd, k*interval*12)
	case types.RecurrenceMonth:
		return domain.AddMonthsClamped(originalEnd, k*interval)
	default:
		return originalEnd
	}
}

// BuildPatternToExistingSchedule maps each recorded movement in a confirmed recurring
// pattern onto one unused scheduled occurrence of an existing rule. There is no
// drift tolerance: a picked schedule IS the pattern's schedule. When a recorded
// movement predates the rule start, the start date moves back whole recurrence
// periods; a rule end date before the latest movement extends whole periods.
// It never writes; callers validate the candidate model and persist claims,
// start date, and end date through the ordinary finance boundary.
func BuildPatternToExistingSchedule(input PatternToExistingScheduleInput) (PatternToExistingScheduleResult, error) {
	anchor := input.Anchor
	occurrences, byID, err := resolvePatternOccurrences(anchor, input.OccurrenceIDs, input.Transactions, input.Facts, patternOccurrencePolicy{rejectDismissed: true, requireEnabled: true})
	if err != nil {
		return PatternToExistingScheduleResult{}, err
	}
	rule := input.Rule
	if rule.ID == "" {
		return PatternToExistingScheduleResult{}, ErrRuleNotFound
	}
	if !rule.Enabled {
		return PatternToExistingScheduleResult{}, ErrRuleDisabled
	}
	if !domain.IsValidIsoDate(rule.StartDate) {
		return PatternToExistingScheduleResult{}, fmt.Errorf("%w: rule schedule is unknown", ErrNoScheduleMatch)
	}
	for _, item := range occurrences {
		transaction := byID[item.id]
		if !sameRouting(rule.SourceAccountID, rule.Destinations, transaction.SourceAccountID, transaction.Destinations) {
			return PatternToExistingScheduleResult{}, ErrRoutingMismatch
		}
	}
	// Conflict: any enabled transaction NOT in this pattern's occurrence IDs
	// claiming this rule blocks linking. Disabled transactions claim nothing.
	inPattern := make(map[string]bool, len(input.OccurrenceIDs))
	for _, id := range input.OccurrenceIDs {
		inPattern[id] = true
	}
	for _, transaction := range input.Transactions {
		if !transaction.Enabled || transaction.Claim == nil || transaction.Claim.ScheduleID != rule.ID {
			continue
		}
		if inPattern[transaction.ID] {
			continue
		}
		return PatternToExistingScheduleResult{}, ErrScheduleClaimed
	}

	earliest := occurrences[0].day
	latest := occurrences[len(occurrences)-1].day

	// Generate the schedule through the latest movement plus one recurrence
	// period so a late-drifting last payment still has an occurrence. The
	// rule end date does not truncate matching; end adjustment is persisted
	// separately.
	scheduleThrough, err := domain.AdvanceRuleDate(latest, rule.Recurrence, 1)
	if err != nil {
		return PatternToExistingScheduleResult{}, fmt.Errorf("%w: rule schedule is unknown", ErrNoScheduleMatch)
	}

	// Start rewind: move the start back whole recurrence periods when a
	// recorded movement predates it, preserving the cadence anchor.
	startDate := rule.StartDate
	if domain.CompareIsoDates(earliest, startDate) < 0 {
		startDate = rewindStart(rule, earliest, scheduleThrough)
	}

	matchRule := rule
	matchRule.StartDate = startDate
	matchRule.EndDate = nil
	schedule, err := domain.RuleScheduleDates(&matchRule, scheduleThrough)
	if err != nil {
		return PatternToExistingScheduleResult{}, fmt.Errorf("%w: %v", ErrNoScheduleMatch, err)
	}
	if len(schedule) == 0 {
		return PatternToExistingScheduleResult{}, fmt.Errorf("%w: rule schedule is unknown", ErrNoScheduleMatch)
	}

	// End extension: a rule end date before the latest movement moves forward
	// whole recurrence periods (cadence anchor preserved) until it covers it.
	var endDate *string
	if rule.EndDate != nil {
		originalEnd := string(*rule.EndDate)
		end := originalEnd
		if domain.CompareIsoDates(end, latest) < 0 {
			end = extendEnd(originalEnd, rule.Recurrence, func(candidate string) bool {
				return endCoversLatest(candidate, latest)
			})
		}
		endDate = &end
	}

	// Greedy oldest-first: each movement takes its nearest unused scheduled
	// date; no drift tolerance. Skipped months stay skipped because no
	// movement claims them.
	scheduled := make(map[string]bool, len(schedule))
	for _, date := range schedule {
		scheduled[date] = true
	}
	used := map[string]bool{}
	assignments := make([]types.PatternOccurrence, 0, len(occurrences))
	amountOf := func(transactionID string) string {
		return patternDisplayAmount(input.Facts, byID, transactionID)
	}
	for _, item := range occurrences {
		current := byID[item.id]
		if current.Claim != nil && current.Claim.ScheduleID == rule.ID && !used[current.Claim.OccurrenceDate] {
			// Keep an already-correct claim without re-matching when the
			// stored date is still a scheduled occurrence. Dates past
			// scheduleThrough cannot appear in the prefix schedule, so expand
			// to the claim date itself to verify them.
			kept := scheduled[current.Claim.OccurrenceDate]
			if !kept && domain.CompareIsoDates(current.Claim.OccurrenceDate, scheduleThrough) > 0 {
				// An unparseable claim date fails closed: the claim is not
				// kept without re-matching, and validation reports it.
				if expanded, err := domain.RuleScheduleDates(&matchRule, current.Claim.OccurrenceDate); err == nil {
					for _, date := range expanded {
						if date == current.Claim.OccurrenceDate {
							kept = true
							break
						}
					}
				}
			}
			if kept {
				used[current.Claim.OccurrenceDate] = true
				assignments = append(assignments, types.PatternOccurrence{PatternDatedAmount: types.PatternDatedAmount{Date: current.Claim.OccurrenceDate, Amount: amountOf(item.id)}, TransactionID: item.id})
				continue
			}
		}
		best := ""
		bestDiff := 1 << 30
		for _, date := range schedule {
			if used[date] {
				continue
			}
			diff := domain.DaysBetween(date, item.day)
			if diff < 0 {
				diff = -diff
			}
			if diff < bestDiff || (diff == bestDiff && (best == "" || domain.CompareIsoDates(date, best) < 0)) {
				best, bestDiff = date, diff
			}
		}
		if best == "" {
			return PatternToExistingScheduleResult{}, fmt.Errorf("%w: no unused scheduled occurrence remains for %s", ErrNoScheduleMatch, item.day)
		}
		used[best] = true
		assignments = append(assignments, types.PatternOccurrence{PatternDatedAmount: types.PatternDatedAmount{Date: best, Amount: amountOf(item.id)}, TransactionID: item.id})
	}

	// Claims must name scheduled occurrences under the persisted rule, so a
	// bounded rule end extends whole periods past every assigned occurrence.
	if endDate != nil {
		assignedCovers := func(candidate string) bool {
			for _, item := range assignments {
				if domain.CompareIsoDates(item.Date, candidate) > 0 {
					return false
				}
			}
			return true
		}
		if !assignedCovers(*endDate) {
			end := extendEnd(*endDate, rule.Recurrence, assignedCovers)
			endDate = &end
		}
	}

	sort.Slice(assignments, func(i, j int) bool { return assignments[i].TransactionID < assignments[j].TransactionID })
	return PatternToExistingScheduleResult{Assignments: assignments, StartDate: startDate, EndDate: endDate}, nil
}
