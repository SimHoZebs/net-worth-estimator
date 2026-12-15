package projections

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"

	"golang.org/x/sync/singleflight"

	"github.com/simhozebs/net-worth-estimator/backend/internal/domain"
	"github.com/simhozebs/net-worth-estimator/backend/internal/store"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

// Unified build and read orchestration: one canonical state per user. Any
// authoritative write invalidates the whole window; the next canonical request
// recomputes it and publishes the assembled result atomically.

const unifiedEngineVersion = "v4"

// canonicalEvalJSON serializes evaluation tables in EvaluationTypeOrder
// via the tables codec.
func canonicalEvalJSON(tables *types.EvaluationTables) (string, error) {
	encoded, err := json.Marshal(tables)
	if err != nil {
		return "", err
	}
	return string(encoded), nil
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

// buildFlight shares concurrent identical builds.
var buildFlight singleflight.Group

// buildDeterministic computes the full window and publishes it atomically.
// Concurrent identical builds share one flight, keyed by user, canonical
// window, and evaluation fingerprint, so requests carrying different
// evaluations build independently instead of joining the wrong build and
// recomputing inline after the read misses. The revision-guarded publish
// still fences stale writes.
func (s *handler) buildDeterministic(model *types.FinancialModel, settings *types.ProjectionRuntimeSettings) (*types.ProjectionResult, error) {
	key, err := s.deterministicFlightKey(model, settings)
	if err != nil {
		return nil, err
	}
	built, err, _ := buildFlight.Do(key, func() (any, error) {
		result, err := s.buildDeterministicLocked(model, settings)
		if err != nil {
			return nil, err
		}
		if result == nil {
			return nil, nil
		}
		return result, nil
	})
	if err != nil {
		return nil, err
	}
	if built == nil {
		return nil, nil
	}
	result, ok := built.(*types.ProjectionResult)
	if !ok {
		return nil, fmt.Errorf("deterministic build returned %T, want *ProjectionResult", built)
	}
	return result, nil
}

// deterministicFlightKey identifies one deterministic build: the owning
// user, the canonical window it addresses, and the selected evaluation
// tables it was built with, resolved from the model's evaluations so
// different selections still fly separately. The singleflight key is the
// SHA-256 digest of that canonical preimage, bounded regardless of the
// evaluation tables' size while keeping exact-content equality.
func (s *handler) deterministicFlightKey(model *types.FinancialModel, settings *types.ProjectionRuntimeSettings) (string, error) {
	selected := domain.SelectedModelEvaluations(model, settings)
	evalJSON, err := canonicalEvalJSON(&selected)
	if err != nil {
		return "", err
	}
	start := string(settings.FallbackProjectionStartDate)
	preimage := "det:" + s.resourceID + "\x00" + start + "\x00" + domain.AddYearsClamped(start, settings.HorizonYears) + "\x00" + evalJSON
	return digestKey([]byte(preimage)), nil
}

func (s *handler) buildDeterministicLocked(model *types.FinancialModel, settings *types.ProjectionRuntimeSettings) (*types.ProjectionResult, error) {
	state, canonical, err := s.ensureCanonicalState(settings)
	if err != nil || !canonical {
		if err == nil {
			err = fmt.Errorf("settings do not address the canonical state")
		}
		return nil, err
	}
	selected := domain.SelectedModelEvaluations(model, settings)
	evalJSON, err := canonicalEvalJSON(&selected)
	if err != nil {
		return nil, err
	}
	if !state.Dirty && evalJSON == state.DetEvaluationsJSON {
		// An offline cache conversion can leave outputs without the assembled
		// payload. Both must be present before a build is skipped.
		if _, _, payloadServed, err := s.store.ReadDeterministicProjection(state.ID, state.Revision); err != nil {
			return nil, err
		} else if payloadServed {
			served, err := s.outputsSatisfy(state.ID, "deterministic", &selected, state.Revision)
			if err != nil {
				return nil, err
			}
			if served {
				return nil, nil
			}
		}
	}

	storedLinks, err := s.store.ListTransferLinks()
	if err != nil {
		return nil, err
	}
	path, base, err := domain.ProjectCore(model, settings, types.ModelOverrides{}, nil, domain.TransferLinkPairs(storedLinks), true)
	if err != nil {
		return nil, err
	}
	result := *base
	if err := s.applyStoredFundingIconKinds(&result); err != nil {
		return nil, err
	}

	// Re-check the state before publishing: a concurrent model write wins.
	currentState, err := s.store.GetProjectionState()
	if err != nil {
		return nil, err
	}
	if currentState.Revision != state.Revision {
		return nil, fmt.Errorf("projection inputs changed while building; skipping the stale write")
	}
	write, err := s.deterministicWrite(state, path, result, evalJSON, &selected)
	if err != nil {
		return nil, err
	}
	// Assemble the served result from the computed rows and events the
	// write carries, exactly as the stored reader assembles it (live
	// recorded history plus the projected rows, events sorted, the
	// stored model), so the cold response equals the warm one without
	// rereading storage.
	served, err := s.assembleComputedDeterministic(model, settings, state, write, result, path)
	if err != nil {
		return nil, err
	}
	published, err := s.store.SaveDeterministicProjection(write)
	if err != nil {
		return nil, err
	}
	if !published {
		return nil, fmt.Errorf("projection inputs changed while building; skipping the stale write")
	}
	return served, nil
}

// assembleComputedDeterministic renders the public result from one
// computed deterministic write the same way readDeterministic renders it
// from storage: recorded history computed live, the write's projected
// rows, its events sorted by date and sequence, and the computed
// evaluation tables.
func (s *handler) assembleComputedDeterministic(model *types.FinancialModel, settings *types.ProjectionRuntimeSettings, state types.ProjectionState, write store.DeterministicProjectionWrite, computed types.ProjectionResult, path *types.ProjectionPath) (*types.ProjectionResult, error) {
	history, initialBalances, err := domain.HistoricalProjectionRows(model, settings, types.ModelOverrides{})
	if err != nil {
		return nil, err
	}
	rows := make([]types.ProjectionRow, 0, len(history)+len(write.Rows))
	rows = append(rows, history...)
	rows = append(rows, write.Rows...)
	events := make([]types.TransactionEventWire, len(computed.TransactionEvents))
	copy(events, computed.TransactionEvents)
	sort.Slice(events, func(i, j int) bool {
		if events[i].Date != events[j].Date {
			return events[i].Date < events[j].Date
		}
		return events[i].Sequence < events[j].Sequence
	})
	// Thread the build replay's captured first-sync baseline and actual
	// history cut so the served summary matches the computed result
	// without a second replay.
	served := domain.RenderProjectionResultWithFirstSync(rows, events, *model, initialBalances, types.IsoDate(state.ProjectionStart), path.HistoryCutInstant, path.FirstSyncInstant, path.FirstSyncBalances)
	served.Evaluations = computed.Evaluations
	return served, nil
}

// deterministicWrite assembles one full-window payload: the projected rows,
// their transaction events, and the evaluation outputs in final wire shape.
func (s *handler) deterministicWrite(state types.ProjectionState, path *types.ProjectionPath, result types.ProjectionResult, evalJSON string, selected *types.EvaluationTables) (store.DeterministicProjectionWrite, error) {
	write := store.DeterministicProjectionWrite{
		StateID: state.ID, Revision: state.Revision, EvaluationsJSON: evalJSON,
		// Persist the summary statistic computed by the build replay so
		// stored reads serve it verbatim instead of replaying again.
		ChangeSinceFirstSync: result.Summary.ChangeSinceFirstSync,
	}
	for _, row := range path.Rows {
		if row.IsHistorical || string(row.Date) < state.ProjectionStart {
			continue
		}
		write.Rows = append(write.Rows, row)
	}
	for _, event := range result.TransactionEvents {
		encoded, err := json.Marshal(event)
		if err != nil {
			return store.DeterministicProjectionWrite{}, err
		}
		write.Events = append(write.Events, store.ProjectionEvent{
			StateID: state.ID, Revision: state.Revision,
			Date: string(event.Date), Sequence: event.Sequence, EventJSON: string(encoded),
		})
	}
	outputs, err := evaluationRows(state.ID, "deterministic", result.Evaluations, evaluationInstanceNames(selected), state.Revision)
	if err != nil {
		return store.DeterministicProjectionWrite{}, err
	}
	write.Outputs = outputs
	return write, nil
}

func decodeStoredProjectionRows(payload *store.ProjectionPayload) ([]types.ProjectionRow, error) {
	if payload == nil {
		return nil, fmt.Errorf("missing deterministic projection payload")
	}
	return payload.Rows, nil
}

// outputsSatisfy reports whether stored outputs cover the tables at the revision.
func (s *handler) outputsSatisfy(stateID, kind string, tables *types.EvaluationTables, revision int64) (bool, error) {
	_, served, err := s.assembleEvaluations(stateID, kind, tables, revision)
	return served, err
}

// evaluationInstanceNames resolves instance display names from the
// configured tables: the stored-output name column is fed from the
// instance, not from the result envelope, which carries no name.
func evaluationInstanceNames(tables *types.EvaluationTables) map[string]string {
	names := map[string]string{}
	if tables == nil {
		return names
	}
	for _, kind := range types.EvaluationTypeOrder {
		for _, instance := range tables.Rows[kind] {
			names[instance.InstanceID] = instance.Name
		}
	}
	return names
}

// evaluationRow is the wire payload of one stored evaluation result. The
// deterministic and probabilistic strings are the exact bytes the domain
// produced; no typed result struct is involved on either side of storage.
func evaluationRow(stateID, kind string, position int, envelope types.EvaluationResultEnvelope, name string, revision int64) (types.EvaluationOutput, error) {
	diagnostics, err := json.Marshal(envelope.Diagnostics)
	if err != nil {
		return types.EvaluationOutput{}, err
	}
	row := types.EvaluationOutput{
		StateID: stateID, Kind: kind, InstanceID: envelope.InstanceID, Position: position,
		Name: name, Status: string(envelope.Status), DiagnosticsJSON: string(diagnostics),
		BuiltRevision: revision,
	}
	if envelope.Deterministic != nil {
		row.DeterministicJSON, err = marshalJSON(envelope.Deterministic)
		if err != nil {
			return types.EvaluationOutput{}, err
		}
	}
	if envelope.Probabilistic != nil {
		row.ProbabilisticJSON, err = marshalJSON(envelope.Probabilistic)
		if err != nil {
			return types.EvaluationOutput{}, err
		}
	}
	return row, nil
}

func marshalJSON(value types.JsonValue) (string, error) {
	if value == nil {
		return "null", nil
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return "", err
	}
	return string(encoded), nil
}

func evaluationRows(stateID, kind string, tables types.EvaluationResultTables, names map[string]string, builtRevision int64) ([]types.EvaluationOutput, error) {
	rows := []types.EvaluationOutput{}
	for _, evalKind := range types.EvaluationTypeOrder {
		for position, envelope := range tables.Rows[evalKind] {
			row, err := evaluationRow(stateID, kind, position, envelope, names[envelope.InstanceID], builtRevision)
			if err != nil {
				return nil, err
			}
			rows = append(rows, row)
		}
	}
	return rows, nil
}

// assembleEvaluations rebuilds result tables from stored wire payloads. The
// payload strings are decoded straight into envelopes, preserving the bytes
// the domain emitted.
func (s *handler) assembleEvaluations(stateID, kind string, tables *types.EvaluationTables, revision int64) (types.EvaluationResultTables, bool, error) {
	rows, err := s.store.ListEvaluationOutputs(stateID, kind)
	if err != nil {
		return types.EvaluationResultTables{}, false, err
	}
	return assembleEvaluationRows(rows, tables, revision)
}

func assembleEvaluationRows(rows []types.EvaluationOutput, tables *types.EvaluationTables, revision int64) (types.EvaluationResultTables, bool, error) {
	out := types.EmptyEvaluationResultTables()
	want := wantInstances(tables)
	if want == 0 {
		return out, true, nil
	}
	instanceTypes := map[string]string{}
	for _, kind := range types.EvaluationTypeOrder {
		for _, instance := range tables.Rows[kind] {
			instanceTypes[instance.InstanceID] = kind
		}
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
			InstanceID: row.InstanceID,
			Status:     types.EvaluationResultStatus(row.Status), Diagnostics: diagnostics,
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
		if _, known := out.Rows[tableType]; known {
			out.Rows[tableType] = append(out.Rows[tableType], envelope)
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
	for _, kind := range types.EvaluationTypeOrder {
		want += len(tables.Rows[kind])
	}
	return want
}

// readDeterministic assembles the complete result from the stored payload,
// recorded history computed live, and the stored evaluation outputs.
func (s *handler) readDeterministic(model *types.FinancialModel, settings *types.ProjectionRuntimeSettings) (*types.ProjectionResult, bool, error) {
	state, canonical, err := s.ensureCanonicalState(settings)
	if err != nil || !canonical {
		return nil, false, err
	}
	if state.Dirty || state.PublishedRevision != state.Revision {
		return nil, false, nil
	}
	selected := domain.SelectedModelEvaluations(model, settings)
	evalJSON, err := canonicalEvalJSON(&selected)
	if err != nil {
		return nil, false, err
	}
	if evalJSON != state.DetEvaluationsJSON {
		return nil, false, nil
	}
	payload, storedEvents, served, err := s.store.ReadDeterministicProjection(state.ID, state.Revision)
	if err != nil || !served {
		return nil, false, err
	}
	tables, served, err := s.assembleEvaluations(state.ID, "deterministic", &selected, state.Revision)
	if err != nil || !served {
		return nil, false, err
	}
	history, initialBalances, err := domain.HistoricalProjectionRows(model, settings, types.ModelOverrides{})
	if err != nil {
		return nil, false, err
	}
	projectedRows, err := decodeStoredProjectionRows(payload)
	if err != nil {
		return nil, false, err
	}
	rows := make([]types.ProjectionRow, 0, len(history)+len(projectedRows))
	rows = append(rows, history...)
	rows = append(rows, projectedRows...)
	events := make([]types.TransactionEventWire, 0, len(storedEvents))
	for _, stored := range storedEvents {
		var event types.TransactionEventWire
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
	// The statistic was computed by the build replay and persisted with
	// the payload; serve it verbatim instead of replaying history again.
	result := domain.RenderProjectionResultWithStoredChange(rows, events, *model, initialBalances, types.IsoDate(state.ProjectionStart), payload.ChangeSinceFirstSync)
	result.Evaluations = tables
	if err := s.applyStoredFundingIconKinds(result); err != nil {
		return nil, false, err
	}
	return result, true, nil
}

// buildStochastic computes trials and publishes the evaluation outputs.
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
	if state.Dirty {
		// The stochastic and deterministic endpoints can request the same
		// rebuild concurrently; the deterministic build flight is the one gate.
		if _, err := s.buildDeterministic(model, settings); err != nil {
			return nil, err
		}
		state, err = s.store.GetProjectionState()
		if err != nil {
			return nil, err
		}
	}
	// Seed and run count are request-local: the stored range records the
	// parameters of its last build, and a request with different
	// parameters rebuilds and replaces it instead of failing.
	effective := domain.NormalizeStochasticConfig(config)
	result, err := domain.StochasticProjection(context.Background(), model, settings, types.ModelOverrides{}, effective, nil)
	if err != nil {
		return nil, err
	}
	result.Config = effective
	selected := domain.SelectedModelEvaluations(model, settings)
	evalJSON, err := canonicalEvalJSON(&selected)
	if err != nil {
		return nil, err
	}
	outputs, err := evaluationRows(state.ID, "stochastic", result.Evaluations, evaluationInstanceNames(&selected), state.Revision)
	if err != nil {
		return nil, err
	}
	published, err := s.store.SaveStochasticProjection(store.StochasticProjectionWrite{
		StateID: state.ID, Revision: state.Revision,
		TrialCount: effective.RunCount, Seed: effective.Seed, EvaluationsJSON: evalJSON,
		Outputs: outputs,
	})
	if err != nil {
		return nil, err
	}
	if !published {
		return nil, fmt.Errorf("projection inputs or range settings changed while building; skipping the stale write")
	}
	return result, nil
}

// readStochastic assembles the evaluation envelopes from the stored outputs.
func (s *handler) readStochastic(model *types.FinancialModel, settings *types.ProjectionRuntimeSettings, config types.StochasticConfig) (*types.StochasticProjectionResult, bool, error) {
	state, canonical, err := s.ensureCanonicalState(settings)
	if err != nil || !canonical {
		return nil, false, err
	}
	if config.RunCount != state.TrialCount {
		return nil, false, nil
	}
	if config.Seed == nil || state.StochasticSeed == nil || *config.Seed != *state.StochasticSeed {
		return nil, false, nil
	}
	if state.Dirty {
		return nil, false, nil
	}
	selected := domain.SelectedModelEvaluations(model, settings)
	evalJSON, err := canonicalEvalJSON(&selected)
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
	if config.Seed == nil || state.StochasticSeed == nil || *config.Seed != *state.StochasticSeed {
		return nil, false, nil
	}
	tables, served, err := assembleEvaluationRows(snapshot.Outputs, &selected, state.Revision)
	if err != nil {
		return nil, false, err
	}
	if !served {
		return nil, false, nil
	}
	result := &types.StochasticProjectionResult{
		Config:      types.StochasticConfig{RunCount: config.RunCount, Seed: state.StochasticSeed},
		Evaluations: tables,
	}
	return result, true, nil
}
