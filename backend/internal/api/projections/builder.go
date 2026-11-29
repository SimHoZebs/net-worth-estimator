package projections

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"sort"
	"time"

	"golang.org/x/sync/singleflight"

	"github.com/simhozebs/net-worth-estimator/backend/internal/domain"
	"github.com/simhozebs/net-worth-estimator/backend/internal/store"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

// Unified build and read orchestration: one canonical state per user.
// Slice validity is revision-scoped; the dirty date scopes the rewrite.

const unifiedEngineVersion = "v2"

// States created before the 400-scenario default persisted 1000 even when no
// range had ever been requested. A seed or evaluation fingerprint marks a
// deliberately frozen range and always wins over default synchronization.
const legacyDefaultProjectionTrialCount = 1000

func canSyncStochasticSettings(state types.ProjectionState) bool {
	if state.StochasticSeed != nil || state.StochEvaluationsJSON != "" {
		return false
	}
	return state.TrialCount <= 0 || state.TrialCount == types.DefaultProjectionTrialCount || state.TrialCount == legacyDefaultProjectionTrialCount
}

// canonicalEvalJSON serializes evaluation tables in struct field order.
func canonicalEvalJSON(tables *types.EvaluationTables) (string, error) {
	encoded, err := json.Marshal(tables)
	if err != nil {
		return "", err
	}
	return string(encoded), nil
}

// yearlyBounds partitions [start, horizonEnd) into calendar-year slices.
func yearlyBounds(start, horizonEnd string) [][2]string {
	out := [][2]string{}
	from := start
	for from < horizonEnd {
		to := domain.AddYearsClamped(from, 1)
		if to <= from {
			break
		}
		if to > horizonEnd {
			to = horizonEnd
		}
		out = append(out, [2]string{from, to})
		from = to
	}
	return out
}

func midnightRFC3339(date string) string {
	return date + "T00:00:00Z"
}

// midnightUnix returns Unix seconds for UTC midnight of a calendar day. It
// uses the shared strict day check; an invalid day panics loudly instead of
// silently returning epoch 0.
func midnightUnix(date string) int64 {
	return domain.MustParseIsoDate(date).Unix()
}

// sliceForDate finds the slice whose [from, to) range contains the date.
// The horizon end equals the last slice's to_at and belongs to it.
func sliceForDate(slices []types.ProjectionSlice, date string) string {
	instant := midnightUnix(date)
	for _, slice := range slices {
		if slice.FromAt <= instant && instant < slice.ToAt {
			return slice.ID
		}
	}
	if len(slices) > 0 && instant == slices[len(slices)-1].ToAt {
		return slices[len(slices)-1].ID
	}
	return ""
}

// slicesCover reports whether slices partition [start, horizonEnd) exactly.
func slicesCover(slices []types.ProjectionSlice, start, horizonEnd string) bool {
	want := midnightUnix(start)
	end := midnightUnix(horizonEnd)
	for _, slice := range slices {
		if slice.FromAt != want {
			return false
		}
		want = slice.ToAt
	}
	return want == end
}

// ensureCanonicalState freezes the canonical window on first build and
// reports whether the request settings address it.
func (s *handler) ensureCanonicalState(settings *types.ProjectionRuntimeSettings) (types.ProjectionState, bool, error) {
	state, err := s.store.GetProjectionState()
	if err != nil {
		return state, false, err
	}
	if state.EngineVersion != unifiedEngineVersion {
		state, err = s.store.InitializeProjectionState("", "", "", unifiedEngineVersion)
		if err != nil {
			return state, false, err
		}
	}
	if state.ProjectionStart == "" {
		if settings.FallbackProjectionStartDate == "" {
			return state, false, fmt.Errorf("canonical state needs a fallback projection start date")
		}
		start := string(settings.FallbackProjectionStartDate)
		horizonEnd := domain.AddYearsClamped(start, settings.HorizonYears)
		state, err = s.store.InitializeProjectionState(start, horizonEnd, s.resourceID, unifiedEngineVersion)
		if err != nil {
			return state, false, err
		}
	}
	if settings.AsOfInstant != nil {
		return state, false, nil
	}
	if string(settings.FallbackProjectionStartDate) != state.ProjectionStart {
		return state, false, nil
	}
	if domain.AddYearsClamped(state.ProjectionStart, settings.HorizonYears) != state.HorizonEnd {
		return state, false, nil
	}
	return state, true, nil
}

// buildFlight shares one concurrent build per user.
var buildFlight singleflight.Group

// buildDeterministic computes the full window and persists the invalid suffix.
func (s *handler) buildDeterministic(model *types.FinancialModel, settings *types.ProjectionRuntimeSettings) error {
	_, err, _ := buildFlight.Do("det:"+s.resourceID, func() (any, error) {
		return nil, s.buildDeterministicLocked(model, settings)
	})
	return err
}

func (s *handler) buildDeterministicLocked(model *types.FinancialModel, settings *types.ProjectionRuntimeSettings) error {
	state, canonical, err := s.ensureCanonicalState(settings)
	if err != nil || !canonical {
		if err == nil {
			err = fmt.Errorf("settings do not address the canonical state")
		}
		return err
	}
	evalJSON, err := canonicalEvalJSON(&settings.Evaluations)
	if err != nil {
		return err
	}
	slices, err := s.store.ListProjectionSlices()
	if err != nil {
		return err
	}
	complete := state.DirtyFrom == 0 && slicesCover(slices, state.ProjectionStart, state.HorizonEnd) && currentRevision(slices, state.Revision)
	if complete && evalJSON == state.DetEvaluationsJSON {
		served, err := s.outputsSatisfy(state.ID, "deterministic", &settings.Evaluations, state.Revision)
		if err != nil {
			return err
		}
		if served {
			return nil
		}
	}
	if complete {
		// Clean with complete slices but stale outputs: persist outputs only.
		path, result, err := domain.ProjectWithPath(model, settings, types.ModelOverrides{}, nil)
		if err != nil {
			return err
		}
		_ = path
		if err := s.writeEvaluationOutputs(state.ID, "deterministic", result.Evaluations, state.Revision); err != nil {
			return err
		}
		return s.persistEvaluationFingerprint(state, evalJSON)
	}
	storedLinks, err := s.store.ListTransferLinks()
	if err != nil {
		return err
	}
	path, base, err := domain.ProjectRawFinancialModelWithLinks(model, settings, types.ModelOverrides{}, nil, domain.TransferLinkPairs(storedLinks))
	if err != nil {
		return err
	}
	result := *base
	result.Evaluations = domain.EvaluateProjectionPath(path, settings, nil)
	// Re-check the state before persisting: a concurrent model write wins.
	currentState, err := s.store.GetProjectionState()
	if err != nil {
		return err
	}
	if currentState.Revision != state.Revision || currentState.DirtyFrom != state.DirtyFrom {
		return fmt.Errorf("projection inputs changed while building; skipping the stale write")
	}
	prefix, suffix := suffixSlices(slices, state.DirtyFrom)
	if state.DirtyFrom > 0 && len(slices) > 0 && len(suffix) == 0 {
		// Dirty beyond the horizon: no projected date changes. Adopt the
		// manifest, refresh outputs, and clear the flag.
		if err := s.writeEvaluationOutputs(state.ID, "deterministic", result.Evaluations, state.Revision); err != nil {
			return err
		}
		if err := s.adoptSlices(prefix, state.Revision); err != nil {
			return err
		}
		if err := s.persistEvaluationFingerprint(state, evalJSON); err != nil {
			return err
		}
		_, err = s.store.PublishProjection(state.Revision)
		return err
	}
	suffixFrom := midnightUnix(state.ProjectionStart)
	if len(suffix) > 0 {
		suffixFrom = suffix[0].FromAt
	}
	suffixIDs := make([]string, 0, len(suffix))
	for _, slice := range suffix {
		suffixIDs = append(suffixIDs, slice.ID)
	}
	if err := s.deleteSliceRows(suffixIDs); err != nil {
		return err
	}
	// Per-type writers clear their own kind below; nothing to clear here.
	fresh, err := s.ensureSuffixManifest(state, suffixFrom)
	if err != nil {
		return err
	}
	byID := map[string]types.ProjectionSlice{}
	for _, slice := range fresh {
		byID[slice.ID] = slice
	}
	for _, slice := range prefix {
		byID[slice.ID] = slice
	}
	if err := s.writeDeterministicRows(path, result, byID, suffixFrom); err != nil {
		return err
	}
	if err := s.writeEvaluationOutputs(state.ID, "deterministic", result.Evaluations, state.Revision); err != nil {
		return err
	}
	if err := s.adoptSlices(prefix, state.Revision); err != nil {
		return err
	}
	if err := s.persistEvaluationFingerprint(state, evalJSON); err != nil {
		return err
	}
	_, err = s.store.PublishProjection(state.Revision)
	return err
}

// persistEvaluationFingerprint records the revision only while it is still stored.
func (s *handler) persistEvaluationFingerprint(state types.ProjectionState, evalJSON string) error {
	ok, err := s.store.SaveDeterministicEvaluations(state.ID, state.Revision, evalJSON)
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("projection inputs changed while building; skipping the stale write")
	}
	return nil
}

// currentRevision reports whether every slice was built at the revision.
func currentRevision(slices []types.ProjectionSlice, revision int64) bool {
	if len(slices) == 0 {
		return false
	}
	for _, slice := range slices {
		if slice.BuiltRevision != revision {
			return false
		}
	}
	return true
}

// outputsSatisfy reports whether stored outputs cover the tables at the revision.
func (s *handler) outputsSatisfy(stateID, kind string, tables *types.EvaluationTables, revision int64) (bool, error) {
	_, served, err := s.assembleEvaluations(stateID, kind, tables, revision)
	return served, err
}

func suffixSlices(slices []types.ProjectionSlice, dirtyFrom int64) (prefix, suffix []types.ProjectionSlice) {
	index := domain.FindFirstInvalidSlice(slices, dirtyFrom)
	if index < 0 {
		return slices, nil
	}
	return slices[:index], slices[index:]
}

// adoptSlices carries prefix slices onto the current revision.
func (s *handler) adoptSlices(prefix []types.ProjectionSlice, revision int64) error {
	for _, slice := range prefix {
		if slice.BuiltRevision == revision {
			continue
		}
		slice.BuiltRevision = revision
		if _, err := s.store.SaveProjectionSlice(slice); err != nil {
			return err
		}
	}
	return nil
}

// deleteSliceRows removes generated transactions, checkpoints, timeline rows,
// and statistics for slices.
func (s *handler) deleteSliceRows(sliceIDs []string) error {
	if len(sliceIDs) == 0 {
		return nil
	}
	if err := s.store.DeleteGeneratedTransactions(sliceIDs); err != nil {
		return err
	}
	if err := s.store.DeleteProjectionRows(sliceIDs); err != nil {
		return err
	}
	return s.store.DeleteMonteCarloStatistics(sliceIDs)
}

// ensureSuffixManifest creates yearly slices for the suffix range.
func (s *handler) ensureSuffixManifest(state types.ProjectionState, fromUnix int64) ([]types.ProjectionSlice, error) {
	from := time.Unix(fromUnix, 0).UTC().Format("2006-01-02")
	bounds := yearlyBounds(from, state.HorizonEnd)
	out := make([]types.ProjectionSlice, 0, len(bounds))
	for _, bound := range bounds {
		id := state.ID + ":" + bound[0]
		slice, err := s.store.SaveProjectionSlice(types.ProjectionSlice{
			ID:                id,
			ProjectionStateID: state.ID,
			FromAt:            midnightUnix(bound[0]),
			ToAt:              midnightUnix(bound[1]),
			BuiltRevision:     state.Revision,
			Status:            "ready",
		})
		if err != nil {
			return nil, err
		}
		out = append(out, slice)
	}
	return out, nil
}

// writeDeterministicRows persists projected rows, events, generated transactions,
// and generated checkpoints for dates at or after suffixFrom.
func (s *handler) writeDeterministicRows(path *types.ProjectionPath, result types.ProjectionResult, byID map[string]types.ProjectionSlice, suffixFrom int64) error {
	slices := make([]types.ProjectionSlice, 0, len(byID))
	for _, slice := range byID {
		slices = append(slices, slice)
	}
	modelByID := map[string]types.Transaction{}
	for _, transaction := range path.EffectiveModel.Transactions {
		modelByID[transaction.ID] = transaction
	}
	modelRuleByID := map[string]types.Schedule{}
	for _, rule := range path.EffectiveModel.Schedules {
		modelRuleByID[rule.ID] = rule
	}
	var rows []store.ProjectionRowPayload
	var transactions []store.GeneratedTransaction
	for _, row := range path.Rows {
		if row.IsHistorical || midnightUnix(string(row.Date)) < suffixFrom {
			continue
		}
		sliceID := sliceForDate(slices, string(row.Date))
		if sliceID == "" {
			continue
		}
		encoded, err := json.Marshal(row)
		if err != nil {
			return err
		}
		rows = append(rows, store.ProjectionRowPayload{SliceID: sliceID, Date: string(row.Date), Payload: string(encoded)})
	}
	for _, event := range result.TransactionEvents {
		if midnightUnix(string(event.Date)) < suffixFrom {
			continue
		}
		sliceID := sliceForDate(slices, string(event.Date))
		if sliceID == "" {
			continue
		}
		encoded, err := json.Marshal(event)
		if err != nil {
			return err
		}
		transaction := store.GeneratedTransaction{
			SliceID:         sliceID,
			PostedTime:      midnightUnix(string(event.Date)),
			TransactionTime: midnightUnix(string(event.Date)),
			EventJSON:       string(encoded),
			AppliedAmount:   event.RealizedAmount,
			Outcome:         fulfillmentOutcome(event.Fulfillment),
		}
		if source, ok := modelByID[event.Origin.TransactionID]; ok {
			transaction.Name = source.Name
			transaction.SourceAccountID = source.SourceAccountID
			transaction.DestinationIDs = source.Destinations
		} else if rule, ok := modelRuleByID[event.Origin.TransactionID]; ok {
			transaction.Name = rule.Name
			transaction.SourceAccountID = rule.SourceAccountID
			transaction.DestinationIDs = rule.Destinations
		}
		transactions = append(transactions, transaction)
	}
	if err := s.store.SaveProjectionRows(rows); err != nil {
		return err
	}
	if err := s.store.SaveGeneratedTransactions(transactions); err != nil {
		return err
	}
	return nil
}

func fulfillmentOutcome(fulfillment *types.TransactionFulfillment) string {
	if fulfillment == nil {
		return "fulfilled"
	}
	if fulfillment.UnfulfilledAmount > 0 {
		return "unfulfilled"
	}
	return "fulfilled"
}

// evaluationRow is the wire payload of one stored evaluation result. The
// deterministic and probabilistic strings are the exact bytes the domain
// produced; no typed result struct is involved on either side of storage.
func evaluationRow(stateID, kind string, tableType string, position int, envelope types.EvaluationResultEnvelope, revision int64) (types.EvaluationOutput, error) {
	diagnostics, err := json.Marshal(envelope.Diagnostics)
	if err != nil {
		return types.EvaluationOutput{}, err
	}
	row := types.EvaluationOutput{
		StateID: stateID, Kind: kind, InstanceID: envelope.InstanceID, Position: position,
		Name: envelope.Name, Status: string(envelope.Status), DiagnosticsJSON: string(diagnostics),
		BuiltRevision: revision,
	}
	if envelope.Deterministic != nil {
		row.DeterministicJSON = marshalJSON(envelope.Deterministic)
	}
	if envelope.Probabilistic != nil {
		row.ProbabilisticJSON = marshalJSON(envelope.Probabilistic)
	}
	return row, nil
}

func marshalJSON(value types.JsonValue) string {
	if value == nil {
		return "null"
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return "null"
	}
	return string(encoded)
}

// writeEvaluationOutputs stores the domain's final wire payloads verbatim.
func (s *handler) writeEvaluationOutputs(stateID, kind string, tables types.EvaluationResultTables, builtRevision int64) error {
	rows, err := evaluationRows(stateID, kind, tables, builtRevision)
	if err != nil {
		return err
	}
	return s.store.SaveEvaluationOutputs(stateID, kind, rows, builtRevision)
}

func evaluationRows(stateID, kind string, tables types.EvaluationResultTables, builtRevision int64) ([]types.EvaluationOutput, error) {
	rows := []types.EvaluationOutput{}
	for _, table := range tables.Tables() {
		for position, envelope := range *table.Rows {
			row, err := evaluationRow(stateID, kind, table.Type, position, envelope, builtRevision)
			if err != nil {
				return nil, err
			}
			rows = append(rows, row)
		}
	}
	return rows, nil
}

// buildEvaluationOutputs bridges the verbatim payloads into the legacy typed
// snapshot the stochastic atomic writer expects. The raw JSON fields carry
// the payload; no result struct is decoded or rebuilt.
func (s *handler) buildEvaluationOutputs(stateID, kind string, tables types.EvaluationResultTables, builtRevision int64) (store.StochasticEvaluationOutputs, error) {
	outputs := store.StochasticEvaluationOutputs{}
	for _, table := range tables.Tables() {
		for position, envelope := range *table.Rows {
			row, err := evaluationRow(stateID, kind, table.Type, position, envelope, builtRevision)
			if err != nil {
				return outputs, err
			}
			base := types.EvaluationOutputBase{
				StateID: row.StateID, Kind: row.Kind, InstanceID: row.InstanceID, Name: row.Name,
				Position: row.Position, Status: row.Status, DiagnosticsJSON: row.DiagnosticsJSON,
				BuiltRevision: row.BuiltRevision, HasDeterministic: row.DeterministicJSON != "",
				HasProbabilistic: row.ProbabilisticJSON != "", DeterministicJSON: row.DeterministicJSON,
				ProbabilisticJSON: row.ProbabilisticJSON,
			}
			switch table.Type {
			case types.EvaluationTypeNetWorthThreshold:
				outputs.NetWorthThreshold = append(outputs.NetWorthThreshold, types.NetWorthThresholdOutput{EvaluationOutputBase: base})
			case types.EvaluationTypeAccountBalance:
				outputs.AccountBalance = append(outputs.AccountBalance, types.AccountBalanceOutput{EvaluationOutputBase: base})
			case types.EvaluationTypeTransactionFulfillment:
				outputs.TransactionFulfillment = append(outputs.TransactionFulfillment, types.TransactionFulfillmentOutput{EvaluationOutputBase: base})
			case types.EvaluationTypeCycleFulfillment:
				outputs.CycleFulfillment = append(outputs.CycleFulfillment, types.CycleFulfillmentOutput{EvaluationOutputBase: base})
			case types.EvaluationTypePlannedPurchases:
				outputs.PlannedPurchases = append(outputs.PlannedPurchases, types.PlannedPurchasesOutput{EvaluationOutputBase: base})
			case types.EvaluationTypeFinancialIndependence:
				outputs.FinancialIndependence = append(outputs.FinancialIndependence, types.FinancialIndependenceOutput{EvaluationOutputBase: base})
			case types.EvaluationTypeWhatIf:
				outputs.WhatIf = append(outputs.WhatIf, types.WhatIfOutput{EvaluationOutputBase: base})
			}
		}
	}
	return outputs, nil
}

// evaluationOutputReader lets stored and snapshot-backed ranges share the
// same completeness and revision checks while assembling envelopes.
type evaluationOutputReader interface {
	ListEvaluationOutputs(stateID, kind string) ([]types.EvaluationOutput, error)
}

type storeEvaluationReader struct{ store evaluationOutputReader }

func (r storeEvaluationReader) ListEvaluationOutputs(stateID, kind string) ([]types.EvaluationOutput, error) {
	return r.store.ListEvaluationOutputs(stateID, kind)
}

type snapshotEvaluationReader struct {
	outputs store.StochasticEvaluationOutputs
}

func (r snapshotEvaluationReader) ListEvaluationOutputs(stateID, kind string) ([]types.EvaluationOutput, error) {
	rows := []types.EvaluationOutput{}
	seen := map[string]bool{}
	add := func(base types.EvaluationOutputBase) {
		// Every typed slice is filled from the same unified table, so an
		// instance appears in each of them. Serve each row once.
		if seen[base.InstanceID] {
			return
		}
		seen[base.InstanceID] = true
		rows = append(rows, types.EvaluationOutput{
			StateID: base.StateID, Kind: base.Kind, InstanceID: base.InstanceID,
			Position: base.Position, Name: base.Name, Status: base.Status,
			DiagnosticsJSON: base.DiagnosticsJSON, BuiltRevision: base.BuiltRevision,
			DeterministicJSON: base.DeterministicJSON, ProbabilisticJSON: base.ProbabilisticJSON,
		})
	}
	for _, output := range r.outputs.NetWorthThreshold {
		add(output.EvaluationOutputBase)
	}
	for _, output := range r.outputs.AccountBalance {
		add(output.EvaluationOutputBase)
	}
	for _, output := range r.outputs.TransactionFulfillment {
		add(output.EvaluationOutputBase)
	}
	for _, output := range r.outputs.CycleFulfillment {
		add(output.EvaluationOutputBase)
	}
	for _, output := range r.outputs.PlannedPurchases {
		add(output.EvaluationOutputBase)
	}
	for _, output := range r.outputs.FinancialIndependence {
		add(output.EvaluationOutputBase)
	}
	for _, output := range r.outputs.WhatIf {
		add(output.EvaluationOutputBase)
	}
	return rows, nil
}

// assembleEvaluations rebuilds result tables from stored wire payloads. The
// payload strings are decoded straight into envelopes, preserving the bytes
// the domain emitted.
func (s *handler) assembleEvaluations(stateID, kind string, tables *types.EvaluationTables, revision int64) (types.EvaluationResultTables, bool, error) {
	return assembleEvaluationRows(storeEvaluationReader{store: s.store}, stateID, kind, tables, revision)
}

func assembleEvaluationRows(reader evaluationOutputReader, stateID, kind string, tables *types.EvaluationTables, revision int64) (types.EvaluationResultTables, bool, error) {
	out := types.EvaluationResultTables{
		FinancialIndependence:  []types.EvaluationResultEnvelope{},
		NetWorthThreshold:      []types.EvaluationResultEnvelope{},
		AccountBalance:         []types.EvaluationResultEnvelope{},
		TransactionFulfillment: []types.EvaluationResultEnvelope{},
		CycleFulfillment:       []types.EvaluationResultEnvelope{},
	}
	want := wantInstances(tables)
	if want == 0 {
		return out, true, nil
	}
	instanceTypes := map[string]string{}
	for _, table := range tables.Tables() {
		for _, instance := range *table.Rows {
			instanceTypes[instance.InstanceID] = table.Type
		}
	}
	rows, err := reader.ListEvaluationOutputs(stateID, kind)
	if err != nil {
		return out, false, err
	}
	count := 0
	for _, row := range rows {
		if row.BuiltRevision != revision {
			return out, false, nil
		}
		tableType, known := instanceTypes[row.InstanceID]
		if !known {
			continue
		}
		raw := row.DiagnosticsJSON
		if raw == "" {
			raw = "[]"
		}
		var diagnostics []types.EvaluationDiagnostic
		if err := json.Unmarshal([]byte(raw), &diagnostics); err != nil {
			return out, false, err
		}
		if diagnostics == nil {
			diagnostics = []types.EvaluationDiagnostic{}
		}
		envelope := types.EvaluationResultEnvelope{
			InstanceID: row.InstanceID, Name: row.Name,
			Status: types.EvaluationResultStatus(row.Status), Diagnostics: diagnostics,
		}
		if row.DeterministicJSON != "" {
			if err := json.Unmarshal([]byte(row.DeterministicJSON), &envelope.Deterministic); err != nil {
				return out, false, err
			}
		}
		if row.ProbabilisticJSON != "" {
			if err := json.Unmarshal([]byte(row.ProbabilisticJSON), &envelope.Probabilistic); err != nil {
				return out, false, err
			}
		}
		if table := out.ByType(tableType); table != nil {
			*table = append(*table, envelope)
		}
		count++
	}
	if count != want {
		return out, false, nil
	}
	return out, true, nil
}

func wantInstances(tables *types.EvaluationTables) int {
	want := 0
	for _, table := range tables.Tables() {
		want += len(*table.Rows)
	}
	return want
}

// readDeterministic assembles the complete result from stored rows.
func (s *handler) readDeterministic(model *types.FinancialModel, settings *types.ProjectionRuntimeSettings) (*types.ProjectionResult, bool, error) {
	state, canonical, err := s.ensureCanonicalState(settings)
	if err != nil || !canonical {
		return nil, false, err
	}
	if state.DirtyFrom > 0 {
		return nil, false, nil
	}
	evalJSON, err := canonicalEvalJSON(&settings.Evaluations)
	if err != nil {
		return nil, false, err
	}
	if evalJSON != state.DetEvaluationsJSON {
		return nil, false, nil
	}
	slices, err := s.store.ListProjectionSlices()
	if err != nil {
		return nil, false, err
	}
	if !slicesCover(slices, state.ProjectionStart, state.HorizonEnd) || !currentRevision(slices, state.Revision) {
		return nil, false, nil
	}
	ids := make([]string, 0, len(slices))
	for _, slice := range slices {
		ids = append(ids, slice.ID)
	}
	storedRows, err := s.store.ListProjectionRows(ids)
	if err != nil {
		return nil, false, err
	}
	storedTransactions, err := s.store.ListGeneratedTransactions(ids)
	if err != nil {
		return nil, false, err
	}
	tables, served, err := s.assembleEvaluations(state.ID, "deterministic", &settings.Evaluations, state.Revision)
	if err != nil {
		return nil, false, err
	}
	if !served {
		return nil, false, nil
	}
	history, initialBalances, err := domain.HistoricalProjectionRows(model, settings, types.ModelOverrides{})
	if err != nil {
		return nil, false, err
	}
	rows := make([]types.ProjectionRow, 0, len(history)+len(storedRows))
	rows = append(rows, history...)
	for _, stored := range storedRows {
		var row types.ProjectionRow
		if err := json.Unmarshal([]byte(stored.Payload), &row); err != nil {
			return nil, false, err
		}
		rows = append(rows, row)
	}
	events := make([]types.TransactionEvent, 0, len(storedTransactions))
	for _, stored := range storedTransactions {
		var event types.TransactionEvent
		if err := json.Unmarshal([]byte(stored.EventJSON), &event); err != nil {
			return nil, false, err
		}
		events = append(events, event)
	}
	sort.Slice(events, func(i, j int) bool {
		if events[i].Date != events[j].Date {
			return events[i].Date < events[j].Date
		}
		return events[i].Sequence < events[j].Sequence
	})
	result := domain.RenderProjectionResult(rows, events, *model, initialBalances, types.IsoDate(state.ProjectionStart))
	result.Evaluations = tables
	return result, true, nil
}

// buildStochastic computes trials and persists statistics plus outputs.
func (s *handler) buildStochastic(model *types.FinancialModel, settings *types.ProjectionRuntimeSettings, config types.StochasticConfig) (*types.StochasticProjectionResult, error) {
	// No singleflight here: concurrent identical seeded runs already
	// converge in the shared-run registry, which also attaches streams.
	// A per-user gate would only serialize different seeds needlessly.
	return s.buildStochasticLocked(model, settings, config)
}

func (s *handler) buildStochasticLocked(model *types.FinancialModel, settings *types.ProjectionRuntimeSettings, config types.StochasticConfig) (*types.StochasticProjectionResult, error) {
	state, canonical, err := s.ensureCanonicalState(settings)
	if err != nil || !canonical {
		if err == nil {
			err = fmt.Errorf("settings do not address the canonical state")
		}
		return nil, err
	}
	if state.DirtyFrom > 0 {
		// Route through the shared build flight: the stochastic path and the
		// deterministic endpoint can request the same rebuild concurrently,
		// and two interleaved slice writes would append duplicate rows.
		if err := s.buildDeterministic(model, settings); err != nil {
			return nil, err
		}
		state, err = s.store.GetProjectionState()
		if err != nil {
			return nil, err
		}
	}
	previousTrialCount := state.TrialCount
	allowSettingsSync := canSyncStochasticSettings(state)
	if allowSettingsSync {
		state.TrialCount = config.RunCount
	} else if config.RunCount != state.TrialCount {
		return nil, fmt.Errorf("run count %d does not match canonical %d", config.RunCount, state.TrialCount)
	}
	seed := state.StochasticSeed
	if seed != nil && config.Seed != nil && *config.Seed != *seed {
		return nil, fmt.Errorf("seed %d does not match canonical %d", *config.Seed, *seed)
	}
	if seed == nil {
		frozen := config.Seed
		if frozen == nil {
			var value uint64
			if err := binary.Read(rand.Reader, binary.LittleEndian, &value); err != nil {
				return nil, err
			}
			drawn := int64(value >> 1)
			frozen = &drawn
		}
		seed = frozen
	}
	slices, err := s.store.ListProjectionSlices()
	if err != nil {
		return nil, err
	}
	if !slicesCover(slices, state.ProjectionStart, state.HorizonEnd) {
		fresh, err := s.ensureSuffixManifest(state, midnightUnix(state.ProjectionStart))
		if err != nil {
			return nil, err
		}
		slices = append(slices, fresh...)
	}
	if !currentRevision(slices, state.Revision) {
		return nil, fmt.Errorf("projection slices do not match revision %d", state.Revision)
	}
	effective := types.StochasticConfig{RunCount: state.TrialCount, Seed: seed}
	result, samples, err := domain.StochasticNetWorthSamples(context.Background(), model, settings, types.ModelOverrides{}, effective, nil)
	if err != nil {
		return nil, err
	}
	result.Config = effective
	evalJSON, err := canonicalEvalJSON(&settings.Evaluations)
	if err != nil {
		return nil, err
	}
	outputs, err := s.buildEvaluationOutputs(state.ID, "stochastic", result.Evaluations, state.Revision)
	if err != nil {
		return nil, err
	}
	statistics, err := netWorthStatistics(slices, samples, state.ProjectionStart, result.Bands)
	if err != nil {
		return nil, err
	}
	published, err := s.store.SaveStochasticProjection(store.StochasticProjectionWrite{
		StateID: state.ID, Revision: state.Revision, DirtyFrom: state.DirtyFrom,
		TrialCount: state.TrialCount, Seed: seed, EvaluationsJSON: evalJSON,
		PreviousTrialCount: previousTrialCount, AllowSettingsSync: allowSettingsSync,
		Statistics: statistics, Outputs: outputs,
	})
	if err != nil {
		return nil, err
	}
	if !published {
		return nil, fmt.Errorf("projection inputs or range settings changed while building; skipping the stale write")
	}
	return result, nil
}

// netWorthStatistics prepares portfolio bands and verifies that every projected
// result date has exactly one portfolio summary before publication.
func netWorthStatistics(slices []types.ProjectionSlice, samples map[string][]float64, projectionStart string, bands []types.StochasticBandRow) ([]types.MonteCarloStatistic, error) {
	if len(slices) == 0 {
		return nil, fmt.Errorf("no slices for statistics")
	}
	statistics := []types.MonteCarloStatistic{}
	for date, values := range samples {
		if date < projectionStart {
			continue
		}
		sliceID := sliceForDate(slices, date)
		if sliceID == "" {
			return nil, fmt.Errorf("no projection slice for statistic date %s", date)
		}
		statistics = append(statistics, summarizeSamples(sliceID, date, values))
	}
	dates := make([]string, 0, len(bands))
	for _, band := range bands {
		if !band.IsHistorical {
			dates = append(dates, string(band.Date))
		}
	}
	if !statisticsCoverDates(statistics, dates) {
		return nil, fmt.Errorf("stochastic statistics do not cover every projected date")
	}
	sort.Slice(statistics, func(i, j int) bool {
		if statistics[i].AsOfAt != statistics[j].AsOfAt {
			return statistics[i].AsOfAt < statistics[j].AsOfAt
		}
		return statistics[i].ProjectionSliceID < statistics[j].ProjectionSliceID
	})
	return statistics, nil
}

func statisticsCoverDates(statistics []types.MonteCarloStatistic, dates []string) bool {
	covered := map[string]bool{}
	for _, stat := range statistics {
		if stat.AccountID == "" && len(stat.AsOfAt) >= 10 {
			covered[stat.AsOfAt[:10]] = true
		}
	}
	for _, date := range dates {
		if !covered[date] {
			return false
		}
	}
	return true
}

func summarizeSamples(sliceID, date string, values []float64) types.MonteCarloStatistic {
	bands := domain.ComputePercentiles(values)
	return types.MonteCarloStatistic{
		ProjectionSliceID: sliceID,
		AsOfAt:            midnightRFC3339(date),
		P10:               bands.P10,
		P25:               bands.P25,
		P50:               bands.P50,
		P75:               bands.P75,
		P90:               bands.P90,
	}
}

// readStochastic assembles bands and evaluations from stored statistics.
func (s *handler) readStochastic(model *types.FinancialModel, settings *types.ProjectionRuntimeSettings, config types.StochasticConfig) (*types.StochasticProjectionResult, bool, error) {
	state, canonical, err := s.ensureCanonicalState(settings)
	if err != nil || !canonical {
		return nil, false, err
	}
	if config.RunCount != state.TrialCount {
		return nil, false, nil
	}
	if config.Seed != nil && (state.StochasticSeed == nil || *config.Seed != *state.StochasticSeed) {
		return nil, false, nil
	}
	if state.DirtyFrom > 0 {
		return nil, false, nil
	}
	evalJSON, err := canonicalEvalJSON(&settings.Evaluations)
	if err != nil {
		return nil, false, err
	}
	if evalJSON != state.StochEvaluationsJSON {
		return nil, false, nil
	}
	snapshot, served, err := s.store.ReadStochasticProjection(state.ID, "stochastic", state.Revision, evalJSON)
	if err != nil || !served {
		return nil, served, err
	}
	state = snapshot.State
	if config.RunCount != state.TrialCount {
		return nil, false, nil
	}
	if config.Seed != nil && (state.StochasticSeed == nil || *config.Seed != *state.StochasticSeed) {
		return nil, false, nil
	}
	if !slicesCover(snapshot.Slices, state.ProjectionStart, state.HorizonEnd) || !currentRevision(snapshot.Slices, state.Revision) {
		return nil, false, nil
	}
	all := snapshot.Statistics
	if len(all) == 0 || !statisticsCoverDates(all, snapshot.ProjectionDates) {
		return nil, false, nil
	}
	byDate := map[string][]types.MonteCarloStatistic{}
	for _, stat := range all {
		if len(stat.AsOfAt) < 10 {
			return nil, false, nil
		}
		date := stat.AsOfAt[:10]
		byDate[date] = append(byDate[date], stat)
	}
	tables, served, err := assembleEvaluationRows(snapshotEvaluationReader{outputs: snapshot.Outputs}, state.ID, "stochastic", &settings.Evaluations, state.Revision)
	if err != nil {
		return nil, false, err
	}
	if !served {
		return nil, false, nil
	}
	history, _, err := domain.HistoricalProjectionRows(model, settings, types.ModelOverrides{})
	if err != nil {
		return nil, false, err
	}
	// A date counts as historical when history already covers it: sample
	// accumulation marks the first row seen per date, and recorded history is applied
	// before projected dates simulate.
	historical := map[string]bool{}
	for _, row := range history {
		historical[string(row.Date)] = true
	}
	bands := make([]types.StochasticBandRow, 0, len(history)+len(byDate))
	for _, row := range history {
		balance := domain.RoundSampleValue(row.NetWorth)
		bands = append(bands, types.StochasticBandRow{
			Date:         row.Date,
			IsHistorical: true,
			NetWorth:     types.PercentileBands{P10: balance, P25: balance, P50: balance, P75: balance, P90: balance},
		})
	}
	dates := make([]string, 0, len(byDate))
	for date := range byDate {
		if date < state.ProjectionStart {
			continue
		}
		dates = append(dates, date)
	}
	sort.Strings(dates)
	for _, date := range dates {
		portfolio, ok := portfolioStat(byDate[date])
		if !ok {
			return nil, false, nil
		}
		bands = append(bands, types.StochasticBandRow{
			Date:         types.IsoDate(date),
			IsHistorical: historical[date],
			NetWorth: types.PercentileBands{
				P10: portfolio.P10, P25: portfolio.P25, P50: portfolio.P50,
				P75: portfolio.P75, P90: portfolio.P90,
			},
		})
	}
	if len(bands) == 0 {
		return nil, false, nil
	}
	result := &types.StochasticProjectionResult{
		Config:      types.StochasticConfig{RunCount: config.RunCount, Seed: state.StochasticSeed},
		Bands:       bands,
		Evaluations: tables,
	}
	result.Milestones.FinalNetWorthPercentiles = bands[len(bands)-1].NetWorth
	return result, true, nil
}

func portfolioStat(stats []types.MonteCarloStatistic) (types.MonteCarloStatistic, bool) {
	for _, stat := range stats {
		if stat.AccountID == "" {
			return stat, true
		}
	}
	return types.MonteCarloStatistic{}, false
}
