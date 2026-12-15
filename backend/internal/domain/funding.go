package domain

import (
	"math"
	"sort"
	"strconv"
	"time"

	"github.com/simhozebs/net-worth-estimator/backend/internal/money"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

// roundedPartsShortfallCents is the single shortfall rule every gap
// predicate and emitted amount shares: round(requested) − round(realized)
// in integer cents, floored at 0 (derived amounts come from rounded parts).
// ok=false when either amount is outside money.Cents' domain; callers fall
// back to the exact residual there.
func roundedPartsShortfallCents(requested, realized float64) (int64, bool) {
	requestedCents, requestedOK := money.Cents(requested)
	realizedCents, realizedOK := money.Cents(realized)
	if !requestedOK || !realizedOK {
		return 0, false
	}
	if diff := requestedCents - realizedCents; diff > 0 {
		return diff, true
	}
	return 0, true
}

// roundedPartsShortfall is the rounded-parts shortfall in dollars. Outside
// money.Cents' domain it falls back to the exact residual.
func roundedPartsShortfall(requested, realized float64) float64 {
	if cents, ok := roundedPartsShortfallCents(requested, realized); ok {
		return float64(cents) / 100
	}
	return math.Max(0, requested-realized)
}

// reportableUnfulfilled returns the exact shortfall when the event is
// reportable under the rounded-parts rule: round(requested) −
// round(realized) ≥ $0.01. The predicate and the emitted wire amount
// (wireUnfulfilled) derive from the same rounded parts, so a reported gap
// can never render a zero shortfall (e.g. requested 1.01 / realized 1.005:
// exact shortfall ≈0.005 but both parts round to 1.01 — not reportable).
// Outside money.Cents' domain the exact residual's own cent value decides,
// matching wireUnfulfilled's roundCurrency fallback.
func reportableUnfulfilled(event *types.TransactionEvent) float64 {
	exact := math.Max(0, event.RequestedAmount-event.RealizedAmount)
	if cents, ok := roundedPartsShortfallCents(event.RequestedAmount, event.RealizedAmount); ok {
		if cents >= 1 {
			return exact
		}
		return 0
	}
	if cents, ok := money.Cents(exact); ok && cents >= 1 {
		return exact
	}
	return 0
}

// wireUnfulfilled derives the displayed unfulfilled amount from rounded
// parts: round(requested) − round(realized), floored at 0, so the wire
// identity holds to the cent and agrees with reportableUnfulfilled. When
// the internal residual is not reportable (zero) the wire amount is zero.
// exact is the internal residual.
func wireUnfulfilled(requested, realized, exact float64) float64 {
	if exact <= 0 {
		return 0
	}
	if cents, ok := roundedPartsShortfallCents(requested, realized); ok {
		return float64(cents) / 100
	}
	return roundCurrency(exact)
}

type evaluatedTransactionEvent struct {
	event              *types.TransactionEvent
	bindingConstraints []accountTransactionConstraint
	destinationLimited float64
	unfulfilled        float64
	fundingShortfall   float64 // Reportable residual (rounded-parts rule); mirrors unfulfilled.
	capRemaining       *float64
	availableAmount    *float64
}

func (evaluated evaluatedTransactionEvent) fulfillment() types.TransactionFulfillment {
	return types.TransactionFulfillment{
		UnfulfilledAmount: wireUnfulfilled(evaluated.event.RequestedAmount, evaluated.event.RealizedAmount, evaluated.unfulfilled),
	}
}

// availableAmountFromLimits derives the displayable available amount in the same
// single pass as constraint classification. It mirrors the former display-path
// rules: min of withdrawable source, destination headroom, and remaining cap.
// Returns nil when unconstrained inputs leave an infinite bound or when
// pre-event balances are unavailable.
func availableAmountFromLimits(transaction *types.Transaction, balancesBefore map[string]float64, hasBalances bool, accountsByID map[string]types.Account, capRemaining *float64) *float64 {
	if transaction == nil || !hasBalances {
		return nil
	}
	available := math.Inf(1)
	if transaction.SourceAccountID != nil {
		if _, exists := accountsByID[*transaction.SourceAccountID]; exists {
			available = math.Min(available, GetWithdrawableAmount(balancesBefore, accountsByID, *transaction.SourceAccountID))
		} else {
			available = 0
		}
	}
	if transaction.Destinations != nil {
		available = math.Min(available, GetTotalDestinationHeadroom(balancesBefore, accountsByID, transaction.Destinations))
	}
	if capRemaining != nil {
		available = math.Min(available, *capRemaining)
	}
	if math.IsInf(available, 0) {
		return nil
	}
	rounded := roundCurrency(available)
	return &rounded
}

// evaluateTransactionEvents is the shared assessment behind public evidence,
// fulfillment evaluations, and purchase scheduling. It does not read evaluation
// configuration, so a disabled or narrowly scoped check cannot hide a gap.
//
// Single-pass owner: it reconstructs pre-event balances and applies the
// cap ledger once, returning fulfillment inputs, binding constraints,
// remaining cap, and display-ready available amount together. Display callers
// format from this result without re-deriving balances, sort order, or caps.
func evaluateTransactionEvents(path *types.ProjectionPath) []evaluatedTransactionEvent {
	return evaluateTransactionEventsTimeline(types.TimelineFromPath(path))
}

func evaluateTransactionEventsTimeline(timeline *types.EvaluationTimeline) []evaluatedTransactionEvent {
	if timeline == nil {
		return nil
	}
	// Prefer the simulation's own pre-event balances and remaining cap carried
	// on each event. Reconstruction from rows stays only as the fallback for
	// hand-built or synthesized events that carry none.
	var balancesBeforeBySequence map[int]map[string]float64
	needsReconstruction := false
	for index := range timeline.TransactionEvents {
		if timeline.TransactionEvents[index].BalancesBefore == nil {
			needsReconstruction = true
			break
		}
	}
	if needsReconstruction {
		balancesBeforeBySequence = ReconstructBalancesBeforeEventsTimeline(timeline)
	} else {
		balancesBeforeBySequence = map[int]map[string]float64{}
	}
	accountsByID := map[string]types.Account{}
	for _, account := range timeline.EffectiveModel.Accounts {
		accountsByID[account.ID] = account
	}
	transactionsByID := map[string]*types.Transaction{}
	transactions := ResolvedTransactionTransactions(&timeline.EffectiveModel)
	for index := range transactions {
		transaction := &transactions[index]
		transactionsByID[transaction.ID] = transaction
	}
	capsByID := RuleCapsByID(&timeline.EffectiveModel)
	realizedByTransactionAndYear := map[string]float64{}
	for transactionID, byYear := range timeline.ProjectionStartTransactionState.RealizedTransactionAmountsByYear {
		for year, amount := range byYear {
			realizedByTransactionAndYear[transactionID+":"+year] = amount
		}
	}

	sorted := make([]*types.TransactionEvent, len(timeline.TransactionEvents))
	for index := range timeline.TransactionEvents {
		sorted[index] = &timeline.TransactionEvents[index]
	}
	sort.SliceStable(sorted, func(i, j int) bool {
		if sorted[i].Date != sorted[j].Date {
			return sorted[i].Date < sorted[j].Date
		}
		return sorted[i].Sequence < sorted[j].Sequence
	})

	out := make([]evaluatedTransactionEvent, 0, len(sorted))
	for _, event := range sorted {
		transaction := transactionsByID[event.Origin.TransactionID]
		capKey := event.Origin.TransactionID + ":" + event.Date[:4]
		realizedBefore := realizedByTransactionAndYear[capKey]
		beforeBalances := event.BalancesBefore
		hasBalances := beforeBalances != nil
		if !hasBalances {
			beforeBalances = balancesBeforeBySequence[event.Sequence]
			hasBalances = beforeBalances != nil
		}
		if beforeBalances == nil {
			beforeBalances = map[string]float64{}
		}
		var bindingConstraints []accountTransactionConstraint
		var capRemaining *float64
		if cap, capped := capsByID[event.Origin.TransactionID]; capped && transaction != nil {
			if event.AnnualCapRemaining != nil {
				remaining := *event.AnnualCapRemaining
				capRemaining = &remaining
			} else {
				limitRemaining := math.Max(0, cap-realizedBefore)
				remaining := limitRemaining
				capRemaining = &remaining
			}
			bindingConstraints = ClassifyTransactionConstraints(transactionConstraintInput{
				SourceAccountID: transaction.SourceAccountID,
				Destinations:    transaction.Destinations,
				RequestedAmount: event.RequestedAmount,
				RealizedAmount:  event.RealizedAmount,
				BalancesBefore:  beforeBalances,
				AccountsByID:    accountsByID,
				LimitRemaining:  capRemaining,
			})
		} else if transaction != nil {
			bindingConstraints = ClassifyTransactionConstraints(transactionConstraintInput{
				SourceAccountID: transaction.SourceAccountID,
				Destinations:    transaction.Destinations,
				RequestedAmount: event.RequestedAmount,
				RealizedAmount:  event.RealizedAmount,
				BalancesBefore:  beforeBalances,
				AccountsByID:    accountsByID,
				LimitRemaining:  nil,
			})
		} else {
			bindingConstraints = []accountTransactionConstraint{}
		}
		residual := reportableUnfulfilled(event)
		destinationLimited := false
		for _, constraint := range bindingConstraints {
			if constraint.Type == "destination-ceiling" {
				destinationLimited = true
				break
			}
		}
		destinationLimitedAmount := 0.0
		unfulfilledAmount := 0.0
		fundingShortfall := 0.0
		if destinationLimited {
			destinationLimitedAmount = residual
		} else {
			unfulfilledAmount = residual
			fundingShortfall = residual
		}
		var availableAmount *float64
		if len(bindingConstraints) > 0 && transaction != nil && hasBalances {
			availableAmount = availableAmountFromLimits(transaction, beforeBalances, true, accountsByID, capRemaining)
		}
		// Losses are balance adjustments, not cap consumption.
		realizedByTransactionAndYear[capKey] = realizedBefore + maxFloat(0, event.RealizedAmount)
		out = append(out, evaluatedTransactionEvent{
			event: event, bindingConstraints: bindingConstraints,
			destinationLimited: destinationLimitedAmount, unfulfilled: unfulfilledAmount,
			fundingShortfall: fundingShortfall,
			capRemaining:     capRemaining, availableAmount: availableAmount,
		})
	}
	return out
}

// AttachFundingGapEvidence sets server-owned funding-gap evidence on every
// reportable unfulfilled public transaction event. The Funding gaps
// inspector renders it directly; display callers map it without
// re-deriving balances, ledgers, or sort order.
func AttachFundingGapEvidence(path *types.ProjectionPath, events []types.TransactionEventWire, initialBalances map[string]float64) {
	if path == nil || len(events) == 0 {
		return
	}
	evaluatedBySequence := map[int]evaluatedTransactionEvent{}
	for _, evaluated := range evaluateTransactionEvents(path) {
		evaluatedBySequence[evaluated.event.Sequence] = evaluated
	}
	accountsByID := map[string]types.Account{}
	for _, account := range path.EffectiveModel.Accounts {
		accountsByID[account.ID] = account
	}
	transactions := ResolvedTransactionTransactions(&path.EffectiveModel)
	transactionsByID := make(map[string]*types.Transaction, len(transactions))
	for index := range transactions {
		transactionsByID[transactions[index].ID] = &transactions[index]
	}
	sources := fundingSourcesOf(&path.EffectiveModel)
	for index := range events {
		event := &events[index]
		evaluated, ok := evaluatedBySequence[event.Sequence]
		if !ok || evaluated.unfulfilled <= 0 {
			continue
		}
		evidence := buildFundingGapEvidence(path, event, evaluated, accountsByID, transactionsByID, sources, initialBalances)
		if evidence == nil {
			continue
		}
		event.FundingGap = evidence
	}
}

// buildFundingGapEvidence derives one evidence payload from the shared
// funding assessment: the funding account, the month-window opening
// balance, the rounded required, available, and unfulfilled amounts, and
// the ordered in-window ledger.
func buildFundingGapEvidence(path *types.ProjectionPath, event *types.TransactionEventWire, evaluated evaluatedTransactionEvent, accountsByID map[string]types.Account, transactionsByID map[string]*types.Transaction, sources map[string]fundingSourceIndex, initialBalances map[string]float64) *types.FundingGapEvidence {
	transaction := transactionsByID[event.Origin.TransactionID]
	accountID := ""
	if transaction != nil {
		if transaction.SourceAccountID != nil {
			accountID = *transaction.SourceAccountID
		} else if len(transaction.Destinations) > 0 {
			accountID = transaction.Destinations[0]
		}
	}
	if accountID == "" {
		for _, delta := range event.AccountDeltas {
			if delta.Delta < 0 {
				accountID = delta.AccountID
				break
			}
		}
		if accountID == "" {
			for _, delta := range event.AccountDeltas {
				if delta.Delta > 0 {
					accountID = delta.AccountID
					break
				}
			}
		}
	}
	if accountID == "" {
		return nil
	}
	windowStart := fundingWindowStart(event.Date)
	// Available falls back to the wire realized amount (already rounded);
	// the evaluated available amount is rounded by availableAmountFromLimits.
	// Required is the wire requested amount. Unfulfilled derives from the
	// rounded parts so Required − Realized = Unfulfilled holds on the wire.
	available := roundCurrency(event.RealizedAmount)
	if evaluated.availableAmount != nil {
		available = roundCurrency(*evaluated.availableAmount)
	}
	return &types.FundingGapEvidence{
		FundingAccountID:   accountID,
		FundingAccountName: fundingAccountName(accountsByID, accountID),
		OpeningBalance:     fundingGapOpeningBalance(path, accountID, windowStart, initialBalances),
		RequiredAmount:     roundCurrency(event.RequestedAmount),
		AvailableAmount:    available,
		UnfulfilledAmount:  wireUnfulfilled(event.RequestedAmount, event.RealizedAmount, evaluated.unfulfilled),
		WindowStartDate:    windowStart,
		Entries:            fundingGapLedgerEntries(path, event, accountID, windowStart, accountsByID, sources),
	}
}

// fundingWindowStart opens the evidence window at the failure month, the
// same month boundary the Funding gaps inspector uses.
func fundingWindowStart(date types.IsoDate) types.IsoDate {
	day := string(date)
	if len(day) >= 7 {
		return types.IsoDate(day[:7] + "-01")
	}
	return date
}

// fundingGapOpeningBalance reads the latest row strictly before the window
// month, the same scan the inspector performs over public points. Rows
// carry unrounded balances, so the scan rounds to the displayed point
// values. With no earlier row the recorded baseline at the projection
// start stands in for the saved account balance.
func fundingGapOpeningBalance(path *types.ProjectionPath, accountID string, windowStart types.IsoDate, initialBalances map[string]float64) float64 {
	fallback := roundCurrency(initialBalances[accountID])
	for index := len(path.Rows) - 1; index >= 0; index-- {
		row := &path.Rows[index]
		if row.Date >= windowStart {
			continue
		}
		for _, snapshot := range row.AccountSnapshots {
			if snapshot.AccountID == accountID {
				return roundCurrency(snapshot.Balance)
			}
		}
		return fallback
	}
	return fallback
}

// fundingSourceIndex carries the display identity of every transaction,
// schedule, mirroring the client model index with manual transactions
// winning ties.
type fundingSourceIndex struct {
	name            string
	sourceAccountID *string
	destinations    []string
}

func fundingSourcesOf(model *types.FinancialModel) map[string]fundingSourceIndex {
	out := map[string]fundingSourceIndex{}
	for _, transaction := range model.Transactions {
		if _, exists := out[transaction.ID]; !exists {
			out[transaction.ID] = fundingSourceIndex{name: transaction.Name, sourceAccountID: transaction.SourceAccountID, destinations: transaction.Destinations}
		}
	}
	for _, schedule := range model.Schedules {
		if _, exists := out[schedule.ID]; !exists {
			out[schedule.ID] = fundingSourceIndex{name: schedule.Name, sourceAccountID: schedule.SourceAccountID, destinations: schedule.Destinations}
		}
	}
	return out
}

func fundingAccountName(accountsByID map[string]types.Account, accountID string) string {
	if account, ok := accountsByID[accountID]; ok {
		return account.Name
	}
	return "Unknown account"
}

// eventTouchesAccount reports whether an event moves the funding account,
// mirroring the inspector ledger filter over public deltas with the model
// route as fallback.
func eventTouchesAccount(event *types.TransactionEvent, source *fundingSourceIndex, accountID string) bool {
	if len(event.AccountDeltas) > 0 {
		for _, delta := range event.AccountDeltas {
			if delta.AccountID == accountID {
				return true
			}
		}
		return false
	}
	if source == nil {
		return false
	}
	if source.sourceAccountID != nil && *source.sourceAccountID == accountID {
		return true
	}
	for _, destination := range source.destinations {
		if destination == accountID {
			return true
		}
	}
	return false
}

type fundingLedgerDelta struct {
	accountID string
	delta     float64
}

// effectiveLedgerDeltas resolves the signed per-account effects the
// inspector renders: public deltas when present, otherwise the model route
// synthesized the same way the account activity does.
func effectiveLedgerDeltas(event *types.TransactionEvent, source *fundingSourceIndex) []fundingLedgerDelta {
	if len(event.AccountDeltas) > 0 {
		out := make([]fundingLedgerDelta, 0, len(event.AccountDeltas))
		for _, delta := range event.AccountDeltas {
			out = append(out, fundingLedgerDelta{accountID: delta.AccountID, delta: roundCurrency(delta.Delta)})
		}
		return out
	}
	out := []fundingLedgerDelta{}
	var fromID, toID string
	var destinations []string
	if source != nil {
		if source.sourceAccountID != nil {
			fromID = *source.sourceAccountID
		}
		destinations = source.destinations
		if len(destinations) > 0 {
			toID = destinations[0]
		}
	}
	if fromID != "" {
		out = append(out, fundingLedgerDelta{accountID: fromID, delta: -roundCurrency(event.RequestedAmount)})
	}
	if toID != "" {
		out = append(out, fundingLedgerDelta{accountID: toID, delta: roundCurrency(event.RealizedAmount)})
	}
	return out
}

// FundingLedgerIconKind is the inspector icon kind for one ledger entry:
// the transaction's category group wins (through the shared category
// grouping in types.CategoryGroup), and the served flow is the fallback.
// Serving paths that know the stored categories re-derive the kind at
// serve time so a category change is reflected without a rebuild.
func FundingLedgerIconKind(category, flow string) string {
	switch types.CategoryGroup(category) {
	case types.CategoryIncome:
		return "income"
	case types.CategoryTransferIn, types.CategoryTransferOut:
		return "transfer"
	case types.CategoryRentAndUtilities:
		return "housing"
	case types.CategoryFoodAndDrink:
		return "groceries"
	case types.CategoryHomeImprovement:
		return "repair"
	case types.CategoryGovernmentAndNonProfit:
		return "tax"
	}
	switch flow {
	case "transfer":
		return "transfer"
	case "income":
		return "income"
	}
	return "other"
}

// fundingLedgerFlow classifies the movement for the inspector icon:
// a funded source with destinations is a transfer, a funded source alone
// an expense, and anything else income.
func fundingLedgerFlow(source *fundingSourceIndex, destinations []string) string {
	var fromID string
	if source != nil && source.sourceAccountID != nil {
		fromID = *source.sourceAccountID
	}
	if fromID != "" && len(destinations) > 0 {
		return "transfer"
	}
	if fromID != "" {
		return "expense"
	}
	return "income"
}

// fundingLedgerDestinations resolves the destination list the inspector
// names: the model route when set, otherwise the positive-delta accounts.
func fundingLedgerDestinations(source *fundingSourceIndex, deltas []fundingLedgerDelta) []string {
	if source != nil && len(source.destinations) > 0 {
		return append([]string(nil), source.destinations...)
	}
	out := []string{}
	for _, delta := range deltas {
		if delta.delta > 0 {
			out = append(out, delta.accountID)
		}
	}
	return out
}

// fundingCounterpartName names the non-external side of the movement for
// the inspector, mirroring the account activity connection wording.
func fundingCounterpartName(direction string, source *fundingSourceIndex, destinations []string, accountID string, accountsByID map[string]types.Account) *string {
	var fromID string
	if source != nil && source.sourceAccountID != nil {
		fromID = *source.sourceAccountID
	}
	from := "External income"
	if fromID != "" {
		from = fundingAccountName(accountsByID, fromID)
	}
	selectedIsSource := fromID == accountID
	otherDestination := ""
	for _, destination := range destinations {
		if destination != accountID {
			otherDestination = destination
			break
		}
	}
	to := fundingAccountName(accountsByID, accountID)
	if selectedIsSource {
		to = "External spending"
		if otherDestination != "" {
			to = fundingAccountName(accountsByID, otherDestination)
		}
	}
	counterparty := from
	if direction != "in" {
		counterparty = to
	}
	if counterparty == "External income" || counterparty == "External spending" {
		return nil
	}
	name := counterparty
	return &name
}

// fundingProjectedEntry maps one in-window projected event to its evidence
// entry, applying the inspector's signed-amount and naming rules over
// rounded public values.
func fundingProjectedEntry(event *types.TransactionEvent, source *fundingSourceIndex, accountID string, entryID string, accountsByID map[string]types.Account) types.FundingGapLedgerEntry {
	deltas := effectiveLedgerDeltas(event, source)
	var selected *fundingLedgerDelta
	for index := range deltas {
		if deltas[index].accountID == accountID && selected == nil {
			selected = &deltas[index]
		}
	}
	accountAmount := roundCurrency(event.RealizedAmount)
	if selected != nil {
		accountAmount = math.Abs(selected.delta)
	}
	direction := "in"
	if selected != nil && selected.delta < 0 {
		direction = "out"
	}
	amount := accountAmount
	if direction != "in" {
		amount = -accountAmount
	}
	destinations := fundingLedgerDestinations(source, deltas)
	name := event.Origin.TransactionID
	if source != nil && source.name != "" {
		name = source.name
	}
	flow := fundingLedgerFlow(source, destinations)
	return types.FundingGapLedgerEntry{
		ID: entryID, TransactionID: event.Origin.TransactionID,
		Date: event.Date, Name: name, Amount: amount,
		Flow:                   flow,
		IconKind:               FundingLedgerIconKind("", flow),
		CounterpartAccountName: fundingCounterpartName(direction, source, destinations, accountID, accountsByID),
	}
}

// fundingRecordedEntry maps one recorded actual in the window to its
// evidence entry. The amount is the realized movement from the history
// replay. Callers admit rows through FundingRecordedParticipates, so a
// claimed pending hold that already executed appears here while void and
// unclaimed pending rows do not.
func fundingRecordedEntry(transaction *types.Transaction, accountID string, day string, realized float64, accountsByID map[string]types.Account) (types.FundingGapLedgerEntry, bool) {
	magnitude := math.Max(0, realized)
	amount := magnitude
	if transaction.SourceAccountID != nil && *transaction.SourceAccountID == accountID {
		amount = -magnitude
	} else {
		found := false
		for _, destination := range transaction.Destinations {
			if destination == accountID {
				found = true
				break
			}
		}
		if !found {
			return types.FundingGapLedgerEntry{}, false
		}
	}
	destinations := append([]string(nil), transaction.Destinations...)
	direction := "in"
	if amount < 0 {
		direction = "out"
	}
	name := transaction.Name
	if name == "" {
		name = transaction.ID
	}
	source := &fundingSourceIndex{name: name, sourceAccountID: transaction.SourceAccountID, destinations: transaction.Destinations}
	flow := fundingLedgerFlow(source, destinations)
	return types.FundingGapLedgerEntry{
		ID: "recorded-" + transaction.ID, TransactionID: transaction.ID,
		Date: types.IsoDate(day), Name: name, Amount: roundCurrency(amount),
		Flow:                   flow,
		IconKind:               FundingLedgerIconKind("", flow),
		CounterpartAccountName: fundingCounterpartName(direction, source, destinations, accountID, accountsByID),
	}, true
}

// displayOccurredDay is the owner-visible occurred day of a stored row:
// transaction time first, posted time as fallback.
func displayOccurredDay(transaction *types.Transaction) string {
	if transaction.TransactionTime > 0 {
		return FormatIsoDate(time.Unix(transaction.TransactionTime, 0).UTC())
	}
	if transaction.PostedTime > 0 {
		return FormatIsoDate(time.Unix(transaction.PostedTime, 0).UTC())
	}
	return ""
}

// fundingGapLedgerEntries builds the ordered in-window ledger the inspector
// shows: projected movements in execution order before the failure plus
// settled recorded actuals in the window, sorted by day then ledger id,
// excluding the failure's own transaction and day fragments.
func fundingGapLedgerEntries(path *types.ProjectionPath, failure *types.TransactionEventWire, accountID string, windowStart types.IsoDate, accountsByID map[string]types.Account, sources map[string]fundingSourceIndex) []types.FundingGapLedgerEntry {
	type orderedEntry struct {
		date  string
		id    string
		entry types.FundingGapLedgerEntry
	}
	ordered := []orderedEntry{}
	sorted := make([]*types.TransactionEvent, len(path.TransactionEvents))
	for index := range path.TransactionEvents {
		sorted[index] = &path.TransactionEvents[index]
	}
	sort.SliceStable(sorted, func(i, j int) bool {
		if sorted[i].Date != sorted[j].Date {
			return sorted[i].Date < sorted[j].Date
		}
		return sorted[i].Sequence < sorted[j].Sequence
	})
	firstIndex := map[[2]string]int{}
	failurePos := -1
	for position, event := range sorted {
		key := [2]string{event.Origin.TransactionID, string(event.Date)}
		if _, exists := firstIndex[key]; !exists {
			firstIndex[key] = position
		}
		if event.Sequence == failure.Sequence {
			failurePos = position
		}
	}
	projectedCount := 0
	for _, event := range sorted {
		// Cent check: an amount that rounds to $0.00 is not a ledger entry.
		if roundCurrency(event.RequestedAmount) <= 0 {
			continue
		}
		if event.Date < windowStart || event.Date > failure.Date {
			continue
		}
		if event.Origin.TransactionID == failure.Origin.TransactionID && event.Date == failure.Date {
			continue
		}
		key := [2]string{event.Origin.TransactionID, string(event.Date)}
		if failurePos < 0 || firstIndex[key] >= failurePos {
			continue
		}
		var source *fundingSourceIndex
		if found, ok := sources[event.Origin.TransactionID]; ok {
			entry := found
			source = &entry
		}
		if !eventTouchesAccount(event, source, accountID) {
			continue
		}
		id := "projected-" + event.Origin.TransactionID + "-" + string(event.Date) + "-" + strconv.Itoa(projectedCount)
		projectedCount++
		ordered = append(ordered, orderedEntry{
			date: string(event.Date), id: id,
			entry: fundingProjectedEntry(event, source, accountID, id, accountsByID),
		})
	}
	for index := range path.EffectiveModel.Transactions {
		transaction := &path.EffectiveModel.Transactions[index]
		if !FundingRecordedParticipates(*transaction) {
			continue
		}
		occurredDay := displayOccurredDay(transaction)
		if occurredDay == "" || occurredDay > string(path.ProjectionStartDate) {
			continue
		}
		applicationDay := string(transactionDay(transaction))
		if applicationDay == "" {
			continue
		}
		if applicationDay < string(windowStart) || applicationDay > string(failure.Date) {
			continue
		}
		if transaction.ID == failure.Origin.TransactionID && types.IsoDate(applicationDay) == failure.Date {
			continue
		}
		touches := false
		if transaction.SourceAccountID != nil && *transaction.SourceAccountID == accountID {
			touches = true
		}
		for _, destination := range transaction.Destinations {
			if destination == accountID {
				touches = true
			}
		}
		if !touches {
			continue
		}
		realized, ok := path.ProjectionStartTransactionState.LatestRealizedTransactionAmounts[transaction.ID]
		if !ok {
			continue
		}
		entry, ok := fundingRecordedEntry(transaction, accountID, applicationDay, realized, accountsByID)
		if !ok {
			continue
		}
		ordered = append(ordered, orderedEntry{date: applicationDay, id: entry.ID, entry: entry})
	}
	sort.SliceStable(ordered, func(i, j int) bool {
		if ordered[i].date != ordered[j].date {
			return ordered[i].date < ordered[j].date
		}
		return ordered[i].id < ordered[j].id
	})
	out := make([]types.FundingGapLedgerEntry, 0, len(ordered))
	for _, item := range ordered {
		out = append(out, item.entry)
	}
	return out
}
