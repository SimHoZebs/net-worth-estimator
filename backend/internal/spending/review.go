package spending

import (
	"fmt"
	"sort"

	"github.com/simhozebs/net-worth-estimator/backend/internal/domain"
	"github.com/simhozebs/net-worth-estimator/backend/internal/safespending"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

const (
	periodPaycheck = "paycheck"
	periodCalendar = "calendarMonth"
)

// Build computes the spending review for the anchored period plus the
// server-selected received-period activity.
func Build(input Input) (types.SpendingReview, error) {
	summary := input.Summary
	if !domain.IsValidIsoDate(summary.CashAsOf) {
		return types.SpendingReview{}, fmt.Errorf("spending: cashAsOf must be a YYYY-MM-DD date")
	}
	anchor := input.Anchor
	if anchor == "" {
		anchor = summary.CashAsOf
	}
	if !domain.IsValidIsoDate(anchor) {
		return types.SpendingReview{}, fmt.Errorf("spending: anchor must be a YYYY-MM-DD date")
	}

	period, err := resolvePeriod(input, anchor)
	if err != nil {
		return types.SpendingReview{}, err
	}

	rows := normalizeRows(input.Rows)
	linkByID := transferLinkByID(input.TransferLinks)

	activity := buildActivity(input, rows, linkByID)

	through := period.End
	if summary.CashAsOf < through {
		through = summary.CashAsOf
	}
	currentWindow := window{
		cashStart:  period.Start,
		fallback:   period.Start,
		end:        through,
		cardStarts: nil,
	}
	if period.currentReceived {
		currentWindow.cashStart = summary.PeriodStart
		currentWindow.fallback = summary.PeriodStart
		currentWindow.cardStarts = openStatementStarts(summary.Paychecks)
		currentWindow.end = summary.CashAsOf
	}
	spending, _ := selectWindow(rows, summary.EffectiveCardAccountIDs, summary.EffectiveCashAccountIDs, currentWindow, linkByID)

	preceding := make([]periodAgg, 0, len(period.Preceding))
	for _, prior := range period.Preceding {
		// A preceding period that starts after the cash cut has not
		// happened in evidence yet. It is absent from the typical
		// series rather than a known $0, so a future anchor can fall
		// below three preceding periods and read null. Calendar
		// months otherwise step back the full six periods.
		if prior.Start > summary.CashAsOf {
			continue
		}
		end := prior.End
		if summary.CashAsOf < end {
			end = summary.CashAsOf
		}
		priorSpending, _ := selectWindow(rows, summary.EffectiveCardAccountIDs, summary.EffectiveCashAccountIDs, window{
			cashStart: prior.Start,
			fallback:  prior.Start,
			end:       end,
		}, linkByID)
		preceding = append(preceding, aggregate(priorSpending))
	}
	current := aggregate(spending)

	review := types.SpendingReview{
		Anchor:      anchor,
		CashAsOf:    summary.CashAsOf,
		PeriodKind:  period.Kind,
		PeriodStart: period.Start,
		PeriodEnd:   period.End,
		Through:     through,
		Groups:      []types.SpendingGroup{},
		Merchants:   []types.SpendingMerchant{},
		Recurring:   []types.SpendingRecurringCharge{},
		Activity:    activity,
		// The anchored selection already applied transfer links and the
		// unknown-amount rule; its rows are the drill-down authority for
		// every id the groups, merchants, and recurring lists name.
		AnchoredActivity: activityRows(spending),
	}
	if period.currentReceived {
		review.Through = summary.CashAsOf
	}
	totalCents, totalKnown := totalCentsOf(spending, true)
	review.Total = dollarsPtr(totalCents, totalKnown)
	review.Count = len(spending)
	review.Groups = buildGroups(current, preceding, spending)
	review.Uncategorized = buildUncategorized(current, preceding, spending)
	review.Merchants = buildMerchants(spending)
	review.Recurring = buildRecurring(input, spending)
	return review, nil
}

type periodWindow struct {
	Start string
	End   string
}

type resolvedPeriod struct {
	Kind            string
	Start           string
	End             string
	Preceding       []periodWindow
	currentReceived bool
}

func incomeRules(input Input) []types.Schedule {
	if len(input.Summary.EffectiveIncomeScheduleIDs) == 0 {
		return nil
	}
	wanted := map[string]bool{}
	for _, id := range input.Summary.EffectiveIncomeScheduleIDs {
		wanted[id] = true
	}
	rules := []types.Schedule{}
	for _, rule := range input.Schedules {
		if wanted[rule.ID] && rule.Enabled {
			rules = append(rules, rule)
		}
	}
	return rules
}

func resolvePeriod(input Input, anchor string) (resolvedPeriod, error) {
	summary := input.Summary
	rules := incomeRules(input)
	if len(rules) > 0 {
		period, ok, err := paycheckPeriod(input, rules, anchor)
		if err != nil {
			return resolvedPeriod{}, err
		}
		if ok {
			// The received period is the summary period containing the
			// cash cut; its card window follows open statements.
			if period.Start == summary.PeriodStart && summary.PeriodStart != "" &&
				summary.CashAsOf >= period.Start && summary.CashAsOf <= period.End {
				period.currentReceived = true
			}
			return period, nil
		}
	}
	start := anchor[:8] + "01"
	end := safespending.PreviousIsoDay(domain.AddMonthsClamped(start, 1))
	preceding := []periodWindow{}
	for i := 6; i >= 1; i-- {
		priorStart := domain.AddMonthsClamped(start, -i)
		priorEnd := safespending.PreviousIsoDay(domain.AddMonthsClamped(priorStart, 1))
		preceding = append(preceding, periodWindow{Start: priorStart, End: priorEnd})
	}
	return resolvedPeriod{Kind: periodCalendar, Start: start, End: end, Preceding: preceding}, nil
}

// paycheckPeriod expands the income schedules so period lengths match
// reality, including the six periods preceding the anchored one. The
// expansion runs from the earliest income rule start, so every preceding
// period the schedules ever produced is present. A rule with an invalid
// start date is skipped, and an anchor before the first paycheck has no
// paycheck period at all: both cases report ok=false so the caller falls
// back to the calendar month containing the anchor.
func paycheckPeriod(input Input, rules []types.Schedule, anchor string) (resolvedPeriod, bool, error) {
	windowStart := ""
	valid := make([]types.Schedule, 0, len(rules))
	for _, rule := range rules {
		if !domain.IsValidIsoDate(rule.StartDate) {
			continue
		}
		valid = append(valid, rule)
		if windowStart == "" || rule.StartDate < windowStart {
			windowStart = rule.StartDate
		}
	}
	if len(valid) == 0 {
		return resolvedPeriod{}, false, nil
	}
	latest := anchor
	if input.Summary.CashAsOf > latest {
		latest = input.Summary.CashAsOf
	}
	windowEnd := domain.AddMonthsClamped(latest, 13)
	occurrences, err := domain.ResolveOccurrences(valid, nil, windowStart, windowEnd, true)
	if err != nil {
		return resolvedPeriod{}, false, err
	}
	dates := make([]string, 0, len(occurrences.ByDate))
	for date := range occurrences.ByDate {
		dates = append(dates, date)
	}
	sort.Strings(dates)
	if len(dates) == 0 {
		return resolvedPeriod{}, false, nil
	}
	if anchor < dates[0] {
		return resolvedPeriod{}, false, nil
	}

	idx := 0
	for i, date := range dates {
		if date <= anchor {
			idx = i
		} else {
			break
		}
	}
	end := windowEnd
	if idx+1 < len(dates) {
		end = safespending.PreviousIsoDay(dates[idx+1])
	} else {
		// No next paycheck in the expansion: cap the period at the
		// 12-month horizon from the cash cut, mirroring
		// receivedPeriodEnd in the summary ledger. The expansion
		// bound stays the floor when the anchor sits beyond it.
		horizon := domain.AddMonthsClamped(input.Summary.CashAsOf, 12)
		if horizon >= dates[idx] {
			end = horizon
		}
	}
	preceding := []periodWindow{}
	from := idx - 6
	if from < 0 {
		from = 0
	}
	for j := from; j < idx; j++ {
		preceding = append(preceding, periodWindow{Start: dates[j], End: safespending.PreviousIsoDay(dates[j+1])})
	}
	return resolvedPeriod{Kind: periodPaycheck, Start: dates[idx], End: end, Preceding: preceding}, true, nil
}

type bucketKey struct {
	Group         string
	Category      string
	Needs         bool
	Uncategorized bool
}

var leaflessGroups = map[string]bool{
	types.CategoryIncome:          true,
	types.CategoryLoanPayments:    true,
	types.CategoryHomeImprovement: true,
	types.CategoryTravel:          true,
}

func bucketOf(row selRow) bucketKey {
	return bucketOfCategory(row.norm.category)
}

func bucketOfCategory(category string) bucketKey {
	if category == "" || !types.ValidCategory(category) {
		return bucketKey{Uncategorized: true}
	}
	group := types.CategoryGroup(category)
	// Any group key with leaves is a needs-a-category hint, whatever
	// source stored it. In practice only inferred hints hold one, but
	// the bucket does not depend on that provenance.
	if category == group && !leaflessGroups[group] {
		return bucketKey{Group: group, Needs: true}
	}
	return bucketKey{Group: group, Category: category}
}

// bucketAllocation is one transaction's merged allocation to a bucket:
// gross is the unsigned magnitude, signed is its spending effect (refunds
// negate, following the existing selection).
type bucketAllocation struct {
	bucket bucketKey
	gross  int64
	signed int64
}

// bucketAllocations merges the row's category allocations by bucket. A
// transaction reaches each bucket at most once here, which is what makes
// the per-category counts below count it once per category it touches.
func (s selRow) bucketAllocations() []bucketAllocation {
	out := []bucketAllocation{}
	for _, part := range s.norm.allocations {
		bucket := bucketOfCategory(part.category)
		signed := part.cents
		if s.refund {
			signed = -part.cents
		}
		for i := range out {
			if out[i].bucket == bucket {
				out[i].gross += part.cents
				out[i].signed += signed
				goto next
			}
		}
		out = append(out, bucketAllocation{bucket: bucket, gross: part.cents, signed: signed})
	next:
	}
	if len(out) == 0 {
		// Defensive: normalizeRows always seeds one allocation.
		bucket := bucketOf(s)
		signed := s.spendingCents
		return []bucketAllocation{{bucket: bucket, gross: s.norm.cents, signed: signed}}
	}
	return out
}

type agg struct {
	cents int64
	known bool
	count int
}

type periodAgg struct {
	buckets map[bucketKey]*agg
	groups  map[string]*agg
	uncat   *agg
}

func aggregate(rows []selRow) periodAgg {
	out := periodAgg{
		buckets: map[bucketKey]*agg{},
		groups:  map[string]*agg{},
		uncat:   &agg{known: true},
	}
	addCents := func(target *agg, row selRow, signed int64) {
		if !row.norm.centsOK {
			target.known = false
			return
		}
		target.cents += signed
	}
	for _, row := range rows {
		// A transaction counts once in each category it allocates to,
		// once in each group it allocates to (even across two categories
		// of that group), and once in Uncategorized when it allocates
		// there. The review total stays distinct transactions; only the
		// bucket and group counts follow allocations.
		seenGroups := map[string]bool{}
		for _, allocation := range row.bucketAllocations() {
			bucket := allocation.bucket
			b := out.buckets[bucket]
			if b == nil {
				b = &agg{known: true}
				out.buckets[bucket] = b
			}
			b.count++
			addCents(b, row, allocation.signed)
			if bucket.Uncategorized {
				out.uncat.count++
				addCents(out.uncat, row, allocation.signed)
				continue
			}
			g := out.groups[bucket.Group]
			if g == nil {
				g = &agg{known: true}
				out.groups[bucket.Group] = g
			}
			addCents(g, row, allocation.signed)
			if !seenGroups[bucket.Group] {
				seenGroups[bucket.Group] = true
				g.count++
			}
		}
	}
	return out
}

func averagePtr(total agg) *float64 {
	if !total.known || total.count == 0 {
		return nil
	}
	v := dollars(divRoundHalfAway(total.cents, int64(total.count)))
	return &v
}

func divRoundHalfAway(numer, denom int64) int64 {
	if denom <= 0 {
		return 0
	}
	q := numer / denom
	r := numer % denom
	if r != 0 {
		absR := r
		if absR < 0 {
			absR = -absR
		}
		if absR*2 >= denom {
			if numer < 0 {
				q--
			} else {
				q++
			}
		}
	}
	return q
}

type periodValue struct {
	cents int64
	known bool
}

// typicalOf is the median of the preceding period totals: $0 periods
// count, fewer than three preceding periods or any unknown preceding
// total leaves the typical unknown.
func typicalOf(values []periodValue) *float64 {
	if len(values) < 3 {
		return nil
	}
	cents := make([]int64, 0, len(values))
	for _, value := range values {
		if !value.known {
			return nil
		}
		cents = append(cents, value.cents)
	}
	sort.Slice(cents, func(i, j int) bool { return cents[i] < cents[j] })
	n := len(cents)
	var median int64
	if n%2 == 1 {
		median = cents[n/2]
	} else {
		median = divRoundHalfAway(cents[n/2-1]+cents[n/2], 2)
	}
	v := dollars(median)
	return &v
}

func bucketSeries(preceding []periodAgg, key bucketKey) []periodValue {
	values := make([]periodValue, 0, len(preceding))
	for _, prior := range preceding {
		if agg := prior.buckets[key]; agg != nil {
			values = append(values, periodValue{cents: agg.cents, known: agg.known})
		} else {
			values = append(values, periodValue{cents: 0, known: true})
		}
	}
	return values
}

func groupSeries(preceding []periodAgg, group string) []periodValue {
	values := make([]periodValue, 0, len(preceding))
	for _, prior := range preceding {
		if agg := prior.groups[group]; agg != nil {
			values = append(values, periodValue{cents: agg.cents, known: agg.known})
		} else {
			values = append(values, periodValue{cents: 0, known: true})
		}
	}
	return values
}

func uncatSeries(preceding []periodAgg) []periodValue {
	values := make([]periodValue, 0, len(preceding))
	for _, prior := range preceding {
		values = append(values, periodValue{cents: prior.uncat.cents, known: prior.uncat.known})
	}
	return values
}

func idsFor(rows []selRow, keep func(bucketKey) bool) []string {
	ids := []string{}
	for _, row := range rows {
		for _, allocation := range row.bucketAllocations() {
			if keep(allocation.bucket) {
				ids = append(ids, row.norm.row.Transaction.ID)
				break
			}
		}
	}
	return ids
}

// allocationsFor lists the partial allocations into one bucket: a counted
// transaction whose allocated gross amount differs from its full
// transaction amount. Fully allocated transactions have no entry.
func allocationsFor(rows []selRow, key bucketKey) []types.SpendingAllocation {
	out := []types.SpendingAllocation{}
	for _, row := range rows {
		if !row.norm.centsOK {
			continue
		}
		for _, allocation := range row.bucketAllocations() {
			if allocation.bucket == key && allocation.gross != row.norm.cents {
				amount := dollars(allocation.signed)
				out = append(out, types.SpendingAllocation{
					TransactionID: row.norm.row.Transaction.ID,
					Amount:        amount,
				})
				break
			}
		}
	}
	return out
}

func buildGroups(current periodAgg, preceding []periodAgg, rows []selRow) []types.SpendingGroup {
	categoryOrder := map[string]int{}
	for i, key := range types.AllCategoryKeys {
		categoryOrder[key] = i
	}
	out := []types.SpendingGroup{}
	for _, group := range types.CategoryKeys {
		groupAgg := current.groups[group]
		if groupAgg == nil || groupAgg.count == 0 {
			continue
		}
		categories := []types.SpendingCategory{}
		bucketKeys := []bucketKey{}
		for key := range current.buckets {
			if key.Group == group && !key.Needs && !key.Uncategorized {
				bucketKeys = append(bucketKeys, key)
			}
		}
		sort.Slice(bucketKeys, func(i, j int) bool {
			return categoryOrder[bucketKeys[i].Category] < categoryOrder[bucketKeys[j].Category]
		})
		for _, key := range bucketKeys {
			bucketAgg := current.buckets[key]
			categories = append(categories, types.SpendingCategory{
				Category:       key.Category,
				Total:          dollarsPtr(bucketAgg.cents, bucketAgg.known),
				Count:          bucketAgg.count,
				Average:        averagePtr(*bucketAgg),
				Typical:        typicalOf(bucketSeries(preceding, key)),
				TransactionIDs: idsFor(rows, func(bucket bucketKey) bool { return bucket == key }),
				Allocations:    allocationsFor(rows, key),
			})
		}
		needsKey := bucketKey{Group: group, Needs: true}
		needsAgg := current.buckets[needsKey]
		needsTotal := int64(0)
		needsKnown := true
		needsCount := 0
		if needsAgg != nil {
			needsTotal = needsAgg.cents
			needsKnown = needsAgg.known
			needsCount = needsAgg.count
		}
		out = append(out, types.SpendingGroup{
			Group:                       group,
			Total:                       dollarsPtr(groupAgg.cents, groupAgg.known),
			Count:                       groupAgg.count,
			Average:                     averagePtr(*groupAgg),
			Typical:                     typicalOf(groupSeries(preceding, group)),
			NeedsCategoryTotal:          dollarsPtr(needsTotal, needsKnown),
			NeedsCategoryCount:          needsCount,
			NeedsCategoryTransactionIDs: idsFor(rows, func(bucket bucketKey) bool { return bucket == needsKey }),
			NeedsCategoryAllocations:    allocationsFor(rows, needsKey),
			Categories:                  categories,
			TransactionIDs:              idsFor(rows, func(bucket bucketKey) bool { return bucket.Group == group && !bucket.Uncategorized }),
		})
	}
	return out
}

func buildUncategorized(current periodAgg, preceding []periodAgg, rows []selRow) types.SpendingUncategorizedRow {
	agg := current.uncat
	return types.SpendingUncategorizedRow{
		Total:          dollarsPtr(agg.cents, agg.known),
		Count:          agg.count,
		Average:        averagePtr(*agg),
		Typical:        typicalOf(uncatSeries(preceding)),
		TransactionIDs: idsFor(rows, func(bucket bucketKey) bool { return bucket.Uncategorized }),
		Allocations:    allocationsFor(rows, bucketKey{Uncategorized: true}),
	}
}

func buildMerchants(rows []selRow) []types.SpendingMerchant {
	type merchantAgg struct {
		key     string
		cents   int64
		known   bool
		count   int
		ids     []string
		names   map[string]int
		firstAt map[string]int
	}
	byKey := map[string]*merchantAgg{}
	chronological := append([]selRow(nil), rows...)
	sort.SliceStable(chronological, func(i, j int) bool {
		if chronological[i].norm.sortDate != chronological[j].norm.sortDate {
			return chronological[i].norm.sortDate < chronological[j].norm.sortDate
		}
		return chronological[i].norm.row.Transaction.ID < chronological[j].norm.row.Transaction.ID
	})
	seenAt := map[string]int{}
	for i, row := range chronological {
		key := domain.NormalizedMerchantKey(row.norm.row.Transaction.Name)
		if key == "" {
			continue
		}
		seenAt[row.norm.row.Transaction.ID] = i
	}
	for _, row := range rows {
		key := domain.NormalizedMerchantKey(row.norm.row.Transaction.Name)
		if key == "" {
			continue
		}
		m := byKey[key]
		if m == nil {
			m = &merchantAgg{key: key, known: true, names: map[string]int{}, firstAt: map[string]int{}}
			byKey[key] = m
		}
		m.count++
		m.ids = append(m.ids, row.norm.row.Transaction.ID)
		if !row.norm.centsOK {
			m.known = false
		} else {
			m.cents += row.spendingCents
		}
		name := row.norm.row.Transaction.Name
		m.names[name]++
		if _, ok := m.firstAt[name]; !ok {
			m.firstAt[name] = seenAt[row.norm.row.Transaction.ID]
		}
	}
	list := make([]*merchantAgg, 0, len(byKey))
	for _, m := range byKey {
		list = append(list, m)
	}
	sort.Slice(list, func(i, j int) bool {
		a, b := list[i], list[j]
		if a.known != b.known {
			return a.known
		}
		if a.cents != b.cents {
			return a.cents > b.cents
		}
		if a.count != b.count {
			return a.count > b.count
		}
		return a.key < b.key
	})
	out := []types.SpendingMerchant{}
	for _, m := range list {
		exemplar := ""
		bestCount := -1
		bestFirst := 0
		for name, count := range m.names {
			first := m.firstAt[name]
			if count > bestCount || (count == bestCount && (first < bestFirst || (first == bestFirst && name < exemplar))) {
				exemplar = name
				bestCount = count
				bestFirst = first
			}
		}
		out = append(out, types.SpendingMerchant{
			MerchantKey:    m.key,
			Name:           exemplar,
			Total:          dollarsPtr(m.cents, m.known),
			Count:          m.count,
			TransactionIDs: m.ids,
		})
	}
	return out
}

func buildRecurring(input Input, rows []selRow) []types.SpendingRecurringCharge {
	enabled := map[string]types.Schedule{}
	for _, rule := range input.Schedules {
		if rule.Enabled {
			enabled[rule.ID] = rule
		}
	}
	out := []types.SpendingRecurringCharge{}
	for _, row := range rows {
		tx := row.norm.row.Transaction
		if tx.Claim == nil {
			continue
		}
		rule, ok := enabled[tx.Claim.ScheduleID]
		if !ok {
			continue
		}
		entry := types.SpendingRecurringCharge{
			ScheduleID:    rule.ID,
			ScheduleName:  rule.Name,
			TransactionID: tx.ID,
			Date:          row.norm.day,
			Name:          tx.Name,
		}
		if row.norm.centsOK {
			v := dollars(row.spendingCents)
			entry.SpendingAmount = &v
		}
		if types.ValidCategory(row.norm.category) {
			entry.Category = row.norm.category
		}
		switch row.norm.row.CategorySource {
		case types.CategorySourceBank, types.CategorySourceInferred, types.CategorySourceUser:
			entry.CategorySource = row.norm.row.CategorySource
		}
		out = append(out, entry)
	}
	return out
}
