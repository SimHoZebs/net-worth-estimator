package domain

import (
	"time"

	"github.com/simhozebs/net-worth-estimator/backend/internal/money"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

// Path adaptation. Go is the owner.

// roundCurrency rounds one money amount to cents, half away from zero over
// its shortest decimal representation (see internal/money). It is the single
// rounding rule at every response boundary; internal rows and events stay
// exact.
func roundCurrency(value float64) float64 { return money.Round(value) }

func createRow(date string, isHistorical bool, balances map[string]float64, accounts []types.Account, externalInflowAmount, externalOutflowAmount, internalTransferAmount float64) types.ProjectionRow {
	accountSnapshots := make([]types.AccountSnapshot, 0, len(accounts))
	for _, account := range accounts {
		accountSnapshots = append(accountSnapshots, types.AccountSnapshot{
			AccountID: account.ID,
			Balance:   balances[account.ID],
		})
	}
	return types.ProjectionRow{
		Date:                   date,
		IsHistorical:           isHistorical,
		NetWorth:               ComputeNetWorth(balances, accounts),
		AccountSnapshots:       accountSnapshots,
		ExternalInflowAmount:   externalInflowAmount,
		ExternalOutflowAmount:  externalOutflowAmount,
		InternalTransferAmount: internalTransferAmount,
	}
}

// wireRow builds the public row for one exact internal row. The result
// shares no slices with the internal row, so internal rows are never mutated
// by rendering and evaluations keep reading exact balances.
func wireRow(row types.ProjectionRow) types.ProjectionRowWire {
	snapshots := make([]types.AccountSnapshotWire, len(row.AccountSnapshots))
	for index, snapshot := range row.AccountSnapshots {
		snapshots[index] = types.AccountSnapshotWire{
			AccountID: snapshot.AccountID,
			Balance:   roundCurrency(snapshot.Balance),
		}
	}
	return types.ProjectionRowWire{
		Date:                   row.Date,
		IsHistorical:           row.IsHistorical,
		NetWorth:               roundCurrency(row.NetWorth),
		AccountSnapshots:       snapshots,
		ExternalInflowAmount:   roundCurrency(row.ExternalInflowAmount),
		ExternalOutflowAmount:  roundCurrency(row.ExternalOutflowAmount),
		InternalTransferAmount: roundCurrency(row.InternalTransferAmount),
	}
}

// InternalProjectionRows converts wire rows back to internal rows for
// consumers that aggregate over exact-shaped events (the flow graph). Wire
// values are already cent-rounded; passing them through the flow builder's
// own cent rounding is idempotent.
func InternalProjectionRows(rows []types.ProjectionRowWire) []types.ProjectionRow {
	out := make([]types.ProjectionRow, len(rows))
	for index, row := range rows {
		snapshots := make([]types.AccountSnapshot, len(row.AccountSnapshots))
		for snapshotIndex, snapshot := range row.AccountSnapshots {
			snapshots[snapshotIndex] = types.AccountSnapshot{AccountID: snapshot.AccountID, Balance: snapshot.Balance}
		}
		out[index] = types.ProjectionRow{
			Date:                   row.Date,
			IsHistorical:           row.IsHistorical,
			NetWorth:               row.NetWorth,
			AccountSnapshots:       snapshots,
			ExternalInflowAmount:   row.ExternalInflowAmount,
			ExternalOutflowAmount:  row.ExternalOutflowAmount,
			InternalTransferAmount: row.InternalTransferAmount,
		}
	}
	return out
}

// InternalTransactionEvents converts wire events back to internal events for
// consumers that aggregate over events (the flow graph). Execution-only
// fields (pre-event balances, remaining cap) are absent on the wire and stay
// nil here; those consumers do not read them.
func InternalTransactionEvents(events []types.TransactionEventWire) []types.TransactionEvent {
	if events == nil {
		return nil
	}
	out := make([]types.TransactionEvent, len(events))
	for index, event := range events {
		var deltas []types.TransactionAccountDelta
		if event.AccountDeltas != nil {
			deltas = make([]types.TransactionAccountDelta, len(event.AccountDeltas))
			for deltaIndex, delta := range event.AccountDeltas {
				deltas[deltaIndex] = types.TransactionAccountDelta{AccountID: delta.AccountID, Delta: delta.Delta}
			}
		}
		out[index] = types.TransactionEvent{
			Date:            event.Date,
			Sequence:        event.Sequence,
			Origin:          event.Origin,
			RequestedAmount: event.RequestedAmount,
			RealizedAmount:  event.RealizedAmount,
			AccountDeltas:   deltas,
		}
	}
	return out
}

// roundWireEvent deep-copies one wire event with every money field rounded
// to cents. Render applies it at the boundary so stored and freshly built
// wire events can never carry sub-cent values.
func roundWireEvent(event types.TransactionEventWire) types.TransactionEventWire {
	event.RequestedAmount = roundCurrency(event.RequestedAmount)
	event.RealizedAmount = roundCurrency(event.RealizedAmount)
	if event.AccountDeltas != nil {
		deltas := make([]types.TransactionAccountDeltaWire, len(event.AccountDeltas))
		for index, delta := range event.AccountDeltas {
			deltas[index] = types.TransactionAccountDeltaWire{AccountID: delta.AccountID, Delta: roundCurrency(delta.Delta)}
		}
		event.AccountDeltas = deltas
	} else {
		event.AccountDeltas = []types.TransactionAccountDeltaWire{}
	}
	if event.AvailableAmount != nil {
		available := roundCurrency(*event.AvailableAmount)
		event.AvailableAmount = &available
	}
	if event.Fulfillment != nil {
		fulfillment := *event.Fulfillment
		fulfillment.UnfulfilledAmount = roundCurrency(fulfillment.UnfulfilledAmount)
		event.Fulfillment = &fulfillment
	}
	if event.FundingGap != nil {
		gap := *event.FundingGap
		gap.OpeningBalance = roundCurrency(gap.OpeningBalance)
		gap.RequiredAmount = roundCurrency(gap.RequiredAmount)
		gap.AvailableAmount = roundCurrency(gap.AvailableAmount)
		gap.UnfulfilledAmount = roundCurrency(gap.UnfulfilledAmount)
		if gap.Entries != nil {
			entries := make([]types.FundingGapLedgerEntry, len(gap.Entries))
			for index, entry := range gap.Entries {
				entries[index] = entry
				entries[index].Amount = roundCurrency(entry.Amount)
			}
			gap.Entries = entries
		} else {
			gap.Entries = []types.FundingGapLedgerEntry{}
		}
		event.FundingGap = &gap
	}
	return event
}

// publicTransactionEvents builds fresh wire events from the exact internal
// events. Internal events are never mutated.
func publicTransactionEvents(path *types.ProjectionPath) []types.TransactionEventWire {
	if path.TransactionEvents == nil {
		return nil
	}
	// Single-pass display: the shared assessment already reconstructed
	// pre-event balances, applied the cap ledger in sorted order, and derived
	// fulfillment, binding constraints, remaining cap, and available amount.
	// Formatting reads those results without re-deriving them.
	evaluatedBySequence := make(map[int]evaluatedTransactionEvent, len(path.TransactionEvents))
	for _, evaluated := range evaluateTransactionEvents(path) {
		evaluatedBySequence[evaluated.event.Sequence] = evaluated
	}
	events := make([]types.TransactionEventWire, len(path.TransactionEvents))
	for index, source := range path.TransactionEvents {
		event := types.TransactionEventWire{
			Date:            source.Date,
			Sequence:        source.Sequence,
			Origin:          source.Origin,
			RequestedAmount: roundCurrency(source.RequestedAmount),
			RealizedAmount:  roundCurrency(source.RealizedAmount),
			AccountDeltas:   []types.TransactionAccountDeltaWire{},
		}
		if source.AccountDeltas != nil {
			deltas := make([]types.TransactionAccountDeltaWire, len(source.AccountDeltas))
			for deltaIndex, delta := range source.AccountDeltas {
				deltas[deltaIndex] = types.TransactionAccountDeltaWire{AccountID: delta.AccountID, Delta: roundCurrency(delta.Delta)}
			}
			event.AccountDeltas = deltas
		}
		evaluated := evaluatedBySequence[source.Sequence]
		fulfillment := evaluated.fulfillment()
		event.Fulfillment = &fulfillment
		constraints := evaluated.bindingConstraints
		if len(constraints) > 0 {
			event.BindingConstraints = make([]types.JsonValue, len(constraints))
			for constraintIndex, constraint := range constraints {
				event.BindingConstraints[constraintIndex] = constraint.toTypes()
			}
			if evaluated.availableAmount != nil {
				available := roundCurrency(*evaluated.availableAmount)
				event.AvailableAmount = &available
			}
		}
		events[index] = event
	}
	return events
}

type classifiedAttempts struct {
	externalInflowAmount   float64
	externalOutflowAmount  float64
	internalTransferAmount float64
}

func classifyAttempts(attempts []*types.TransactionEvent, transactionsByID map[string]*types.Transaction, links []TransferLinkPair) classifiedAttempts {
	var result classifiedAttempts
	for _, attempt := range attempts {
		transaction, ok := transactionsByID[attempt.Origin.TransactionID]
		if !ok {
			continue
		}
		switch {
		case IsExternalInflow(transaction):
			// Inflow totals are net of investment losses: a negative
			// realized amount on a sourceless inflow transaction is money
			// actually lost, and balances already reflect it.
			result.externalInflowAmount += attempt.RealizedAmount
		case IsExternalOutflow(transaction):
			result.externalOutflowAmount += attempt.RealizedAmount
		case IsInternalTransfer(transaction):
			result.internalTransferAmount += attempt.RealizedAmount
		}
	}
	netLinkedAttempts(&result, attempts, transactionsByID, links)
	return result
}

// netLinkedAttempts keeps confirmed pairs count-once in row totals: linked
// actuals that classify as an external outflow plus an external inflow with
// equal absolute realized amounts move from inflow/outflow into transfer.
// Pairs that do not both appear that date as external and opposite stay
// split, so money is never dropped.
func netLinkedAttempts(result *classifiedAttempts, attempts []*types.TransactionEvent, transactionsByID map[string]*types.Transaction, links []TransferLinkPair) {
	plan := PlanTransferNetting(transactionsByID, links)
	if len(plan) == 0 {
		return
	}
	byID := map[string][]*types.TransactionEvent{}
	for _, attempt := range attempts {
		id := attempt.Origin.TransactionID
		byID[id] = append(byID[id], attempt)
	}
	netted := map[string]bool{}
	for _, pair := range plan {
		if netted[pair.OutflowID] || netted[pair.InflowID] {
			continue
		}
		outflow, ok := transactionsByID[pair.OutflowID]
		if !ok {
			continue
		}
		inflow, ok := transactionsByID[pair.InflowID]
		if !ok {
			continue
		}
		var outSum, inSum float64
		for _, attempt := range byID[pair.OutflowID] {
			outSum += attempt.RealizedAmount
		}
		for _, attempt := range byID[pair.InflowID] {
			inSum += attempt.RealizedAmount
		}
		_, _, amount, ok := NettableTransferLink(outflow, inflow, outSum, inSum)
		if !ok {
			continue
		}
		result.externalOutflowAmount -= amount
		result.externalInflowAmount -= amount
		result.internalTransferAmount += amount
		netted[pair.OutflowID], netted[pair.InflowID] = true, true
	}
}

// BuildProjectionPathWithLinks adapts a run and
// additionally nets confirmed transfer pairs into transfer row totals, so
// the timeline classifies linked actuals the same way flows renders them.
func BuildProjectionPathWithLinks(prepared *types.PreparedProjection, run *types.SimulationRun, links []TransferLinkPair) *types.ProjectionPath {
	return buildProjectionPath(prepared, run, true, links)
}

// BuildStochasticSamplePath adapts one Monte Carlo sample run. Sample
// consumers (percentile bands plus the threshold, fulfillment, and FI
// accumulators) read row dates, net worth, per-account balances, transaction
// events, and transaction state — never per-account impacts or classified
// cashflow totals — so impact classification is skipped. Every retained
// field is bit-identical to the detailed path builder.
func BuildStochasticSamplePath(prepared *types.PreparedProjection, run *types.SimulationRun) *types.ProjectionPath {
	return buildProjectionPath(prepared, run, false, nil)
}

func buildProjectionPath(prepared *types.PreparedProjection, run *types.SimulationRun, detailed bool, links []TransferLinkPair) *types.ProjectionPath {
	effectiveModel := prepared.EffectiveModel
	var transactionsByID map[string]*types.Transaction
	var attemptsByDate map[string][]*types.TransactionEvent
	if detailed {
		transactions := ResolvedTransactionTransactions(&effectiveModel)
		transactionsByID = map[string]*types.Transaction{}
		for index := range transactions {
			transaction := &transactions[index]
			transactionsByID[transaction.ID] = transaction
		}
		attemptsByDate = map[string][]*types.TransactionEvent{}
		for index := range run.TransactionAttempts {
			attempt := &run.TransactionAttempts[index]
			attemptsByDate[attempt.Date] = append(attemptsByDate[attempt.Date], attempt)
		}
	}

	historicalRows := make([]types.ProjectionRow, 0, len(prepared.HistoricalSnapshots))
	for _, snapshot := range prepared.HistoricalSnapshots {
		historicalRows = append(historicalRows, createRow(
			snapshot.Date, true, snapshot.Balances, effectiveModel.Accounts, 0, 0, 0,
		))
	}
	projectedRows := make([]types.ProjectionRow, 0, len(run.Snapshots))
	for _, snapshot := range run.Snapshots {
		classified := classifiedAttempts{}
		if detailed {
			classified = classifyAttempts(attemptsByDate[snapshot.Date], transactionsByID, links)
		}
		projectedRows = append(projectedRows, createRow(
			snapshot.Date, false, snapshot.Balances, effectiveModel.Accounts,
			classified.externalInflowAmount,
			classified.externalOutflowAmount, classified.internalTransferAmount,
		))
	}
	rows := append(append([]types.ProjectionRow{}, historicalRows...), projectedRows...)

	path := &types.ProjectionPath{
		Rows:                rows,
		TransactionEvents:   run.TransactionAttempts,
		EffectiveModel:      effectiveModel,
		ProjectionStartDate: run.Request.StartDate,
		ProjectionEndDate:   run.Request.EndDate,
		HistoryCutInstant:   prepared.Request.HistoryCutInstant,
		FirstSyncInstant:    prepared.FirstSyncInstant,
		FirstSyncBalances:   prepared.FirstSyncBalances,
	}
	initialStateClone := CloneSimulationState(run.InitialState)
	path.ProjectionStartTransactionState.LatestRealizedTransactionAmounts = initialStateClone.LatestRealizedTransactionAmounts
	path.ProjectionStartTransactionState.LatestRealizedTransactionDates = initialStateClone.LatestRealizedTransactionDates
	path.ProjectionStartTransactionState.RealizedTransactionAmountsByYear = initialStateClone.RealizedTransactionAmountsByYear
	return path
}

// AdaptSimulationRun produces RawProjectionOutput (path + public result).
func AdaptSimulationRun(prepared *types.PreparedProjection, run *types.SimulationRun) (*types.ProjectionPath, *types.ProjectionResult) {
	return AdaptSimulationRunWithLinks(prepared, run, nil)
}

// AdaptSimulationRunWithLinks adapts a run like AdaptSimulationRun and nets
// confirmed transfer pairs into transfer row totals.
func AdaptSimulationRunWithLinks(prepared *types.PreparedProjection, run *types.SimulationRun, links []TransferLinkPair) (*types.ProjectionPath, *types.ProjectionResult) {
	path := BuildProjectionPathWithLinks(prepared, run, links)
	events := publicTransactionEvents(path)
	AttachFundingGapEvidence(path, events, run.InitialState.Balances)
	result := RenderProjectionResultWithFirstSync(path.Rows, events, path.EffectiveModel, run.InitialState.Balances, run.Request.StartDate, path.HistoryCutInstant, path.FirstSyncInstant, path.FirstSyncBalances)
	return path, result
}

// ProjectRawFinancialModel prepares and simulates without evaluations.
func ProjectRawFinancialModel(model *types.FinancialModel, settings *types.ProjectionRuntimeSettings, overrides types.ModelOverrides, monteCarloSample *types.MonteCarloSample) (*types.ProjectionPath, *types.ProjectionResult, error) {
	return ProjectCore(model, settings, overrides, monteCarloSample, nil, false)
}

// HistoricalProjectionRows applies recorded history through the as-of cut and returns
// unrounded historical rows plus the applied initial balances. The unified
// reader serves history live and projected dates from slices.
func HistoricalProjectionRows(model *types.FinancialModel, settings *types.ProjectionRuntimeSettings, overrides types.ModelOverrides) ([]types.ProjectionRow, map[string]float64, error) {
	position, err := prepareRecordedProjectionPosition(model, settings, overrides)
	if err != nil {
		return nil, nil, err
	}
	rows := make([]types.ProjectionRow, 0, len(position.snapshots))
	for _, snapshot := range position.snapshots {
		rows = append(rows, createRow(
			snapshot.Date, true, snapshot.Balances, position.model.Accounts, 0, 0, 0,
		))
	}
	return rows, position.state.Balances, nil
}

// RenderProjectionResult assembles the public result from unrounded rows and
// final-form events. AdaptSimulationRun and the unified reader share it so
// stored and computed responses agree bit-for-bit. The summary's
// since-first-sync change falls back to a replay at the start-day close
// cut when no captured baseline travels with the rows.
func RenderProjectionResult(rows []types.ProjectionRow, events []types.TransactionEventWire, model types.FinancialModel, initialBalances map[string]float64, startDate types.IsoDate) *types.ProjectionResult {
	cutInstant := int64(0)
	if start, err := ParseIsoDate(string(startDate)); err == nil {
		cutInstant = start.Add(24*time.Hour).Unix() - 1
	}
	return RenderProjectionResultWithFirstSync(rows, events, model, initialBalances, startDate, cutInstant, 0, nil)
}

// RenderProjectionResultWithFirstSync is RenderProjectionResult with the
// preparation replay's captured first-sync baseline and the actual
// history cut threaded in: when firstSyncBalances is present and its
// instant is at or before cutInstant, the summary change uses that
// capture at the actual cut instead of replaying history again. Without a
// usable capture it replays at the passed cutInstant (strict: a first
// sync after the cut reports no statistic, matching the current
// position), never at an implied end-of-day cut.
func RenderProjectionResultWithFirstSync(rows []types.ProjectionRow, events []types.TransactionEventWire, model types.FinancialModel, initialBalances map[string]float64, startDate types.IsoDate, cutInstant int64, firstSyncInstant int64, firstSyncBalances map[string]float64) *types.ProjectionResult {
	currentNetWorth := roundCurrency(ComputeNetWorth(initialBalances, model.Accounts))
	var change *types.NetWorthChangeSinceFirstSync
	switch {
	case firstSyncBalances != nil && firstSyncInstant > 0 && firstSyncInstant <= cutInstant:
		// Threaded capture: the baseline recorded balances travelled with
		// the preparation replay, and cutInstant is that replay's actual
		// history cut, so the statistic matches the current position's.
		baselineNetWorth := roundCurrency(ComputeNetWorth(firstSyncBalances, model.Accounts))
		change = netWorthChangeFromBaseline(currentNetWorth, baselineNetWorth, firstSyncInstant)
	case cutInstant > 0:
		change = netWorthChangeSinceFirstSync(&model, currentNetWorth, cutInstant, types.EmptyModelOverrides())
	}
	return renderProjectionResult(rows, events, model, initialBalances, startDate, change)
}

// RenderProjectionResultWithStoredChange renders a stored result whose
// since-first-sync statistic was computed and persisted at build time.
// The stored statistic is served verbatim — never recomputed — so stored
// reads pay no replay. A nil stored change means the build itself found
// no bank-sync checkpoint at or before its cut.
func RenderProjectionResultWithStoredChange(rows []types.ProjectionRow, events []types.TransactionEventWire, model types.FinancialModel, initialBalances map[string]float64, startDate types.IsoDate, stored *types.NetWorthChangeSinceFirstSync) *types.ProjectionResult {
	var change *types.NetWorthChangeSinceFirstSync
	if stored != nil {
		copied := *stored
		if stored.Fraction != nil {
			fraction := *stored.Fraction
			copied.Fraction = &fraction
		}
		change = &copied
	}
	return renderProjectionResult(rows, events, model, initialBalances, startDate, change)
}

func renderProjectionResult(rows []types.ProjectionRow, events []types.TransactionEventWire, model types.FinancialModel, initialBalances map[string]float64, startDate types.IsoDate, change *types.NetWorthChangeSinceFirstSync) *types.ProjectionResult {
	accounts := model.Accounts
	var latestHistoricalRow *types.ProjectionRow
	var latestProjectedRow *types.ProjectionRow
	for index := range rows {
		row := &rows[index]
		if row.IsHistorical {
			latestHistoricalRow = row
		} else {
			latestProjectedRow = row
		}
	}
	// The prepared initial balances are the authoritative current position.
	// Historical rows use the same actual-only replay and converge to it.
	currentNetWorth := ComputeNetWorth(initialBalances, accounts)
	endingBalances := map[string]float64{}
	if latestProjectedRow != nil {
		for _, snapshot := range latestProjectedRow.AccountSnapshots {
			endingBalances[snapshot.AccountID] = snapshot.Balance
		}
	} else {
		endingBalances = initialBalances
	}
	accountSummaries := make([]types.ProjectionAccountSummary, 0, len(accounts))
	for _, account := range accounts {
		accountSummaries = append(accountSummaries, types.ProjectionAccountSummary{
			AccountID:       account.ID,
			Name:            account.Name,
			Color:           account.Color,
			Enabled:         account.Enabled,
			StartingBalance: roundCurrency(initialBalances[account.ID]),
			EndingBalance:   roundCurrency(endingBalances[account.ID]),
		})
	}
	result := &types.ProjectionResult{}
	result.Timeline.Rows = make([]types.ProjectionRowWire, len(rows))
	for index, row := range rows {
		result.Timeline.Rows[index] = wireRow(row)
	}
	// Totals are the sum of the rounded wire row values they summarize, so
	// displayed identities hold to the cent.
	totals := struct {
		inflow   float64
		outflow  float64
		transfer float64
	}{}
	for _, row := range result.Timeline.Rows {
		totals.inflow += row.ExternalInflowAmount
		totals.outflow += row.ExternalOutflowAmount
		totals.transfer += row.InternalTransferAmount
	}

	result.AccountSummaries = accountSummaries
	result.Totals.ExternalInflowAmount = roundCurrency(totals.inflow)
	result.Totals.ExternalOutflowAmount = roundCurrency(totals.outflow)
	result.Totals.InternalTransferAmount = roundCurrency(totals.transfer)
	if latestHistoricalRow != nil {
		date := latestHistoricalRow.Date
		result.Milestones.LatestHistoricalDate = &date
	}
	result.Milestones.ProjectionStartDate = startDate
	result.Summary.CurrentNetWorth = roundCurrency(currentNetWorth)
	result.Summary.ChangeSinceFirstSync = change
	finalNetWorth := currentNetWorth
	if latestProjectedRow != nil {
		finalNetWorth = latestProjectedRow.NetWorth
	}
	result.Summary.FinalNetWorth = roundCurrency(finalNetWorth)
	if events != nil {
		result.TransactionEvents = make([]types.TransactionEventWire, len(events))
		for index, event := range events {
			result.TransactionEvents[index] = roundWireEvent(event)
		}
	}
	return result
}
