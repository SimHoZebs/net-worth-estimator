package domain

import (
	"fmt"
	"math"
	"sort"
	"sync/atomic"
	"time"

	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

// historyReplayPasses counts chronological history replay passes: one per
// replay call. Preparation runs exactly one pass; the benchmark and the
// single-replay regression test read it.
var historyReplayPasses atomic.Int64

// Request preparation for simulation. Go is the owner.

// SimulationPreparationError carries validation issues blocking simulation.
type SimulationPreparationError struct {
	Issues []types.ModelValidationIssue
}

func (e *SimulationPreparationError) Error() string {
	message := "Cannot prepare an invalid financial model:"
	for _, issue := range e.Issues {
		message += " " + issue.Message
	}
	return message
}

// appliedHistory is the chronological application result shared by current
// position and projection preparation: one calculation authority.
type appliedHistory struct {
	state                  *SimulationState
	snapshots              []types.HistoricalObservationSnapshot
	includeStartDateEvents bool
	latestObserved         map[string]types.Checkpoint
	// noopCheckpointKeys holds observations whose raw balance matched the
	// balance immediately before their reset (within float tolerance).
	// Persistence uses this exact set so a sub-dollar balance change is never
	// mistaken for a no-op.
	noopCheckpointKeys map[ObservationKey]struct{}
	// captureBalances are the recorded balances at the requested capture
	// instant (the first bank-sync instant), captured mid-replay so the
	// since-first-sync statistic needs no second replay. Nil when no
	// capture was requested.
	captureBalances map[string]float64
}

// historyEvent is the single unified input for applying recorded history: either one transaction/rule
// occurrence at its effective instant or one absolute observation. There
// are no date-wide gates, no per-day phases, and no identity-suppression
// maps: one sorted list, one forward pass.
type historyEvent struct {
	instant       int64
	isObservation bool
	checkpoint    types.Checkpoint
	occurrence    DatedTransactionOccurrence
	execDate      string
	seq           int
}

// historyEarliestDay is the rule-expansion lower bound for history replay:
// the earliest observation day, else the start day itself so start-day
// movements are still applied exactly once.
func historyEarliestDay(model *types.FinancialModel, projectionStartDate string) string {
	earliestDay := projectionStartDate
	for _, checkpoint := range model.Checkpoints {
		day := FormatIsoDate(time.Unix(CheckpointInstant(checkpoint), 0).UTC())
		if CompareIsoDates(day, earliestDay) < 0 {
			earliestDay = day
		}
	}
	return earliestDay
}

// collectHistoryEvents builds the single unified input for applying recorded
// history: every transaction/rule occurrence at its effective instant plus
// every absolute observation. There are no date-wide gates, no per-day
// phases, and no identity-suppression maps: one sorted list, one forward
// pass. The model schedules always add modeled occurrences for transaction
// ledgers.
func collectHistoryEvents(model *types.FinancialModel, earliestDay, projectionStartDate string, cutInstant int64) ([]historyEvent, error) {
	var history ResolvedOccurrences
	history, err := ResolveOccurrences(model.Schedules, model.Transactions, earliestDay, projectionStartDate, true)
	if err != nil {
		return nil, err
	}

	events := []historyEvent{}
	seq := 0
	addedTransaction := map[string]bool{}
	for date, occurrences := range history.ByDate {
		for _, occurrence := range occurrences {
			// The execution rule (domain.ExecutionParticipates) decides:
			// enabled alone. Pending and void are stored provider
			// lifecycle metadata; translation assigns them Enabled
			// false, and the engine never reinterprets them here.
			if !ExecutionParticipates(*occurrence.Transaction) {
				continue
			}
			instant, err := EffectiveOccurrenceInstant(occurrence, date)
			if err != nil {
				return nil, err
			}
			if instant <= 0 || instant > cutInstant {
				continue
			}
			events = append(events, historyEvent{
				instant:       instant,
				isObservation: false,
				occurrence:    occurrence,
				execDate:      date,
				seq:           seq,
			})
			seq++
			if occurrence.Rule == nil {
				addedTransaction[occurrence.Transaction.ID] = true
			}
		}
	}
	// Manual transactions before the rule-expansion lower bound are still applied:
	// history has no lower bound for confirmed actuals, only the cut.
	for index := range model.Transactions {
		transaction := &model.Transactions[index]
		if addedTransaction[transaction.ID] {
			continue
		}
		if !ExecutionParticipates(*transaction) {
			continue
		}
		day := transactionDay(transaction)
		if day == "" || CompareIsoDates(day, projectionStartDate) > 0 {
			continue
		}
		instant := TransactionInstant(transaction)
		if instant <= 0 || instant > cutInstant {
			continue
		}
		events = append(events, historyEvent{
			instant:       instant,
			isObservation: false,
			occurrence:    DatedTransactionOccurrence{Transaction: transaction, Index: 1000000 + index, Rule: nil, DocPath: []any{"transactions", index}},
			execDate:      day,
			seq:           seq,
		})
		seq++
	}
	for _, checkpoint := range model.Checkpoints {
		instant := CheckpointInstant(checkpoint)
		if instant <= 0 || instant > cutInstant {
			continue
		}
		events = append(events, historyEvent{
			instant:       instant,
			isObservation: true,
			checkpoint:    checkpoint,
			execDate:      FormatIsoDate(time.Unix(instant, 0).UTC()),
			seq:           seq,
		})
		seq++
	}

	sort.SliceStable(events, func(i, j int) bool {
		if events[i].instant != events[j].instant {
			return events[i].instant < events[j].instant
		}
		if events[i].isObservation != events[j].isObservation {
			return !events[i].isObservation
		}
		if events[i].isObservation {
			leftOwner, rightOwner := IsOwnerAuthored(events[i].checkpoint.Source), IsOwnerAuthored(events[j].checkpoint.Source)
			if leftOwner != rightOwner {
				return !leftOwner && rightOwner
			}
			return events[i].seq < events[j].seq
		}
		if tied := compareDatedTransactionOccurrences(events[i].occurrence, events[j].occurrence); tied != 0 {
			return tied < 0
		}
		return events[i].seq < events[j].seq
	})

	return events, nil
}

// newHistoryRuntime binds one chronological history runtime over the model.
func newHistoryRuntime(model *types.FinancialModel, projectionStartDate string) *TransitionRuntime {
	return CreateTransitionRuntime(types.SimulationInputs{
		Accounts:     model.Accounts,
		Transactions: model.Transactions,
		Schedules:    model.Schedules,
		PaymentTerms: model.PaymentTerms,
	}, SimulationState{
		Balances:                         InitAccountBalances(model.Accounts),
		LatestRealizedTransactionAmounts: map[string]float64{},
		RealizedTransactionAmountsByYear: map[string]map[string]float64{},
	}, projectionStartDate, nil)
}

// historyEvidence is the recorded-side readout of one history replay: daily
// balance samples, the latest observation per account, and the observations
// whose raw balance matched the balance immediately before their reset.
type historyEvidence struct {
	snapshots          []types.HistoricalObservationSnapshot
	latestObserved     map[string]types.Checkpoint
	noopCheckpointKeys map[ObservationKey]struct{}
	captureBalances    map[string]float64
}

// executeHistoryOccurrence applies one occurrence, mapping amount failures to
// preparation errors.
func executeHistoryOccurrence(runtime *TransitionRuntime, occurrence DatedTransactionOccurrence, date string, historicalActual bool) error {
	_, execErr := runtime.ExecuteTransaction(occurrence, date, historicalActual)
	if execErr != nil {
		message := execErr.Error()
		switch typed := execErr.(type) {
		case *AmountResolutionError:
			message = typed.Message
		case *EvalError:
			message = typed.Message
		case *ParseError:
			message = typed.Error()
		}
		return &SimulationPreparationError{Issues: []types.ModelValidationIssue{{
			Severity: types.SeverityError,
			Code:     "transaction.history.execution",
			Message: fmt.Sprintf("Could not apply transaction '%s' on %s: %s",
				occurrence.Transaction.ID, date, message),
			Path: occurrence.DocPath,
		}}}
	}
	return nil
}

// applyHistoryObservation SETs one account balance, tracking the latest
// observation and no-op resets on the recorded side only.
func applyHistoryObservation(runtime *TransitionRuntime, observation types.Checkpoint, evidence *historyEvidence, track bool) {
	if track {
		modeledBalance := runtime.State.Balances[observation.AccountID]
		if math.Abs(observation.Balance-modeledBalance) < 1e-9 {
			evidence.noopCheckpointKeys[ObservationKey{AccountID: observation.AccountID, ObservedAt: observation.ObservedAt}] = struct{}{}
		}
		evidence.latestObserved[observation.AccountID] = observation
	}
	runtime.State.Balances[observation.AccountID] = observation.Balance
}

// runUnifiedHistoryEvents makes one forward pass over the sorted stream over
// two runtimes at once: recorded actuals plus observations move the recorded
// balance authority, while every occurrence (including schedule instances)
// feeds the modeled transaction ledgers. Snapshots, latest observations, and
// no-op resets derive from the recorded side, so the single pass replaces
// the former recorded-only plus modeled replays without changing their
// merged result.
func runUnifiedHistoryEvents(recorded, modeled *TransitionRuntime, events []historyEvent, captureInstant int64) (*historyEvidence, error) {
	evidence := &historyEvidence{
		latestObserved:     map[string]types.Checkpoint{},
		noopCheckpointKeys: map[ObservationKey]struct{}{},
	}
	currentDay := ""
	dayHasRecorded := false
	flushDay := func() {
		if currentDay == "" || !dayHasRecorded {
			return
		}
		snapshot := types.HistoricalObservationSnapshot{
			Date:     currentDay,
			Balances: SnapshotBalances(recorded.State.Balances),
		}
		evidence.snapshots = append(evidence.snapshots, snapshot)
	}
	captured := captureInstant <= 0
	for _, event := range events {
		if !captured && event.instant > captureInstant {
			evidence.captureBalances = SnapshotBalances(recorded.State.Balances)
			captured = true
		}
		if event.execDate != currentDay {
			flushDay()
			currentDay = event.execDate
			dayHasRecorded = false
		}
		if event.isObservation {
			applyHistoryObservation(recorded, event.checkpoint, evidence, true)
			modeled.State.Balances[event.checkpoint.AccountID] = event.checkpoint.Balance
			dayHasRecorded = true
			continue
		}
		historicalActual := event.occurrence.Rule == nil
		if event.occurrence.Rule == nil {
			if err := executeHistoryOccurrence(recorded, event.occurrence, event.execDate, historicalActual); err != nil {
				return nil, err
			}
			dayHasRecorded = true
		}
		if err := executeHistoryOccurrence(modeled, event.occurrence, event.execDate, historicalActual); err != nil {
			return nil, err
		}
	}
	if !captured {
		evidence.captureBalances = SnapshotBalances(recorded.State.Balances)
	}
	flushDay()
	return evidence, nil
}

// applyChronologicalHistoryUnified applies recorded history and schedule
// occurrences in one chronological replay. Recorded actuals set the
// authoritative balance baseline; modeled schedule instances additionally
// feed the transaction ledgers both share. The merged state carries recorded
// balances with modeled ledgers, exactly as the former two-pass preparation
// assembled them. Every event at or before the cut instant is applied and
// everything after is future; observations SET their account balance while
// transactions CHANGE balances. Recurrence instances take effect at the
// day-close instant of their date, transactions execute before an
// observation on a tie with owner observations last at the same instant,
// and each account anchors independently so arrival order never matters.
func applyChronologicalHistoryUnified(model *types.FinancialModel, projectionStartDate string, cutInstant int64) (*appliedHistory, error) {
	return applyChronologicalHistoryUnifiedCapture(model, projectionStartDate, cutInstant, 0)
}

// applyChronologicalHistoryUnifiedCapture additionally captures the
// recorded balances at captureInstant (events at the instant included)
// during the same forward pass. A captureInstant of zero disables capture.
func applyChronologicalHistoryUnifiedCapture(model *types.FinancialModel, projectionStartDate string, cutInstant int64, captureInstant int64) (*appliedHistory, error) {
	for _, checkpoint := range model.Checkpoints {
		day := FormatIsoDate(time.Unix(CheckpointInstant(checkpoint), 0).UTC())
		if CompareIsoDates(day, projectionStartDate) > 0 {
			return nil, &SimulationPreparationError{Issues: []types.ModelValidationIssue{{
				Severity: types.SeverityError,
				Code:     "checkpoint.date.future",
				Message: fmt.Sprintf("Checkpoint for '%s' is after the projection start (%s).",
					checkpoint.AccountID, projectionStartDate),
				Path: []any{"checkpoints"},
			}}}
		}
	}

	events, err := collectHistoryEvents(model, historyEarliestDay(model, projectionStartDate), projectionStartDate, cutInstant)
	if err != nil {
		return nil, err
	}
	historyReplayPasses.Add(1)
	recorded := newHistoryRuntime(model, projectionStartDate)
	modeled := newHistoryRuntime(model, projectionStartDate)
	evidence, err := runUnifiedHistoryEvents(recorded, modeled, events, captureInstant)
	if err != nil {
		return nil, err
	}
	merged := CloneSimulationState(modeled.State)
	merged.Balances = SnapshotBalances(recorded.State.Balances)

	return &appliedHistory{
		state:                  &merged,
		snapshots:              evidence.snapshots,
		includeStartDateEvents: true,
		latestObserved:         evidence.latestObserved,
		noopCheckpointKeys:     evidence.noopCheckpointKeys,
		captureBalances:        evidence.captureBalances,
	}, nil
}

type preparedPosition struct {
	model                  types.FinancialModel
	state                  *SimulationState
	snapshots              []types.HistoricalObservationSnapshot
	includeStartDateEvents bool
	appliedHistory         *appliedHistory
}

// prepareRecordedProjectionPosition prepares the single chronological replay
// shared by saved-result reads and full projection preparation: one pass
// produces the recorded balance baseline and historical rows together with
// the modeled transaction ledgers. Simulation continues after the cut
// without repeating applied occurrences.
func prepareRecordedProjectionPosition(model *types.FinancialModel, settings *types.ProjectionRuntimeSettings, overrides types.ModelOverrides) (*preparedPosition, error) {
	startDate := string(settings.FallbackProjectionStartDate)
	if !IsValidIsoDate(startDate) {
		return nil, &SimulationPreparationError{Issues: []types.ModelValidationIssue{{
			Severity: types.SeverityError,
			Code:     "settings.projection-start.format",
			Message:  fmt.Sprintf("fallbackProjectionStartDate must be a YYYY-MM-DD calendar date (got %q).", startDate),
			Path:     []any{"fallbackProjectionStartDate"},
		}}}
	}
	cutInstant, err := dayCloseUnix(startDate)
	if err != nil {
		return nil, err
	}
	if settings.AsOfInstant != nil {
		cutInstant = *settings.AsOfInstant
		if FormatIsoDate(time.Unix(cutInstant, 0).UTC()) != startDate {
			return nil, &SimulationPreparationError{Issues: []types.ModelValidationIssue{{
				Severity: types.SeverityError,
				Code:     "settings.asOfInstant.day-mismatch",
				Message:  fmt.Sprintf("asOfInstant must fall on the projection start date %s.", startDate),
				Path:     []any{"asOfInstant"},
			}}}
		}
	}
	captureInstant := int64(0)
	if firstSync, ok := firstBankSyncInstant(model); ok && firstSync > 0 && firstSync <= cutInstant {
		captureInstant = firstSync
	}
	return preparePositionWithValidator(model, startDate, cutInstant, overrides, ValidateFinancialModel, captureInstant)
}

// prepareFinancePositionAt applies recorded history for ordinary finance reads
// (current position, account balances) using pure finance validation, so
// no evaluation-owned check can block history.
func prepareFinancePositionAt(model *types.FinancialModel, startDate string, cutInstant int64, overrides types.ModelOverrides) (*preparedPosition, error) {
	return prepareFinancePositionAtCapture(model, startDate, cutInstant, overrides, 0)
}

// prepareFinancePositionAtCapture is prepareFinancePositionAt with a
// mid-replay balance capture at captureInstant (zero disables capture).
func prepareFinancePositionAtCapture(model *types.FinancialModel, startDate string, cutInstant int64, overrides types.ModelOverrides, captureInstant int64) (*preparedPosition, error) {
	// Historical finance reads ignore later observations. Projection preparation
	// retains its future-checkpoint validation. Copy before filtering so a read
	// cannot alter the caller's model or its checkpoint backing array.
	if model != nil {
		cutModel := *model
		cutModel.Checkpoints = make([]types.Checkpoint, 0, len(model.Checkpoints))
		for _, checkpoint := range model.Checkpoints {
			if CheckpointInstant(checkpoint) <= cutInstant {
				cutModel.Checkpoints = append(cutModel.Checkpoints, checkpoint)
			}
		}
		model = &cutModel
	}
	return preparePositionWithValidator(model, startDate, cutInstant, overrides, ValidateFinanceModel, captureInstant)
}

func preparePositionWithValidator(model *types.FinancialModel, startDate string, cutInstant int64, overrides types.ModelOverrides, validate func(*types.FinancialModel) []types.ModelValidationIssue, captureInstant int64) (*preparedPosition, error) {
	if model == nil {
		model = &types.FinancialModel{Evaluations: types.EmptyEvaluationTables()}
	}
	effectiveModel := types.ApplyModelOverrides(*model, overrides)
	issues := validate(&effectiveModel)
	validationErrors := []types.ModelValidationIssue{}
	for _, issue := range issues {
		if issue.Severity == types.SeverityError {
			validationErrors = append(validationErrors, issue)
		}
	}
	if len(validationErrors) > 0 {
		return nil, &SimulationPreparationError{Issues: validationErrors}
	}

	if !IsValidIsoDate(startDate) {
		return nil, &SimulationPreparationError{Issues: []types.ModelValidationIssue{{
			Severity: types.SeverityError,
			Code:     "settings.projection-start.format",
			Message:  fmt.Sprintf("fallbackProjectionStartDate must be a YYYY-MM-DD calendar date (got %q).", startDate),
			Path:     []any{"fallbackProjectionStartDate"},
		}}}
	}
	applied, err := applyChronologicalHistoryUnifiedCapture(&effectiveModel, startDate, cutInstant, captureInstant)
	if err != nil {
		return nil, err
	}

	return &preparedPosition{effectiveModel, applied.state, applied.snapshots, applied.includeStartDateEvents, applied}, nil
}

// PrepareSimulationRequest resolves overrides, validation, history, and dates.
// One chronological replay sets the authoritative recorded balance baseline
// and historical rows through the cut together with the modeled transaction
// ledgers. Simulation continues after the cut without repeating applied
// occurrences.
func PrepareSimulationRequest(model *types.FinancialModel, settings *types.ProjectionRuntimeSettings, overrides types.ModelOverrides, monteCarloSample *types.MonteCarloSample) (*types.PreparedProjection, error) {
	startDate := string(settings.FallbackProjectionStartDate)
	position, err := prepareRecordedProjectionPosition(model, settings, overrides)
	if err != nil {
		return nil, err
	}
	cutInstant, err := dayCloseUnix(startDate)
	if err != nil {
		return nil, err
	}
	if settings.AsOfInstant != nil {
		cutInstant = *settings.AsOfInstant
	}
	effectiveModel := position.model
	prepared := &types.PreparedProjection{
		EffectiveModel:      effectiveModel,
		HistoricalSnapshots: position.snapshots,
	}
	if position.appliedHistory != nil && position.appliedHistory.captureBalances != nil {
		if firstSync, ok := firstBankSyncInstant(model); ok {
			prepared.FirstSyncInstant = firstSync
			prepared.FirstSyncBalances = position.appliedHistory.captureBalances
		}
	}
	prepared.Request = types.SimulationRequest{
		Model: types.SimulationInputs{
			Accounts:     effectiveModel.Accounts,
			Transactions: effectiveModel.Transactions,
			Schedules:    effectiveModel.Schedules,
			PaymentTerms: effectiveModel.PaymentTerms,
		},
		InitialState:           *position.state,
		StartDate:              settings.FallbackProjectionStartDate,
		EndDate:                AddYearsClamped(settings.FallbackProjectionStartDate, settings.HorizonYears),
		IncludeStartDateEvents: true,
		MonteCarloSample:       monteCarloSample,
		HistoryCutInstant:      cutInstant,
	}
	return prepared, nil
}
