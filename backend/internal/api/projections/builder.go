package projections

import (
	"context"
	"crypto/rand"
	"encoding/binary"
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

func midnightRFC3339(date string) string {
	return date + "T00:00:00Z"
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
func (s *handler) buildDeterministic(model *types.FinancialModel, settings *types.ProjectionRuntimeSettings) error {
	key, err := s.deterministicFlightKey(settings)
	if err != nil {
		return err
	}
	_, err, _ = buildFlight.Do(key, func() (any, error) {
		return nil, s.buildDeterministicLocked(model, settings)
	})
	return err
}

// deterministicFlightKey identifies one deterministic build: the owning
// user, the canonical window it addresses, and the evaluation tables it
// was built with.
func (s *handler) deterministicFlightKey(settings *types.ProjectionRuntimeSettings) (string, error) {
	evalJSON, err := canonicalEvalJSON(&settings.Evaluations)
	if err != nil {
		return "", err
	}
	start := string(settings.FallbackProjectionStartDate)
	return "det:" + s.resourceID + "\x00" + start + "\x00" + domain.AddYearsClamped(start, settings.HorizonYears) + "\x00" + evalJSON, nil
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
	if !state.Dirty && evalJSON == state.DetEvaluationsJSON {
		// An offline cache conversion can leave outputs without the assembled
		// payload. Both must be present before a build is skipped.
		if _, _, payloadServed, err := s.store.ReadDeterministicProjection(state.ID, state.Revision); err != nil {
			return err
		} else if payloadServed {
			served, err := s.outputsSatisfy(state.ID, "deterministic", &settings.Evaluations, state.Revision)
			if err != nil {
				return err
			}
			if served {
				return nil
			}
		}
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

	// Re-check the state before publishing: a concurrent model write wins.
	currentState, err := s.store.GetProjectionState()
	if err != nil {
		return err
	}
	if currentState.Revision != state.Revision {
		return fmt.Errorf("projection inputs changed while building; skipping the stale write")
	}
	write, err := s.deterministicWrite(state, path, result, evalJSON)
	if err != nil {
		return err
	}
	published, err := s.store.SaveDeterministicProjection(write)
	if err != nil {
		return err
	}
	if !published {
		return fmt.Errorf("projection inputs changed while building; skipping the stale write")
	}
	return nil
}

// deterministicWrite assembles one full-window payload: the projected rows,
// their transaction events, and the evaluation outputs in final wire shape.
func (s *handler) deterministicWrite(state types.ProjectionState, path *types.ProjectionPath, result types.ProjectionResult, evalJSON string) (store.DeterministicProjectionWrite, error) {
	write := store.DeterministicProjectionWrite{
		StateID: state.ID, Revision: state.Revision, EvaluationsJSON: evalJSON,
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
	outputs, err := evaluationRows(state.ID, "deterministic", result.Evaluations, state.Revision)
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

// evaluationRow is the wire payload of one stored evaluation result. The
// deterministic and probabilistic strings are the exact bytes the domain
// produced; no typed result struct is involved on either side of storage.
func evaluationRow(stateID, kind string, position int, envelope types.EvaluationResultEnvelope, revision int64) (types.EvaluationOutput, error) {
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

func evaluationRows(stateID, kind string, tables types.EvaluationResultTables, builtRevision int64) ([]types.EvaluationOutput, error) {
	rows := []types.EvaluationOutput{}
	for _, table := range tables.Tables() {
		for position, envelope := range *table.Rows {
			row, err := evaluationRow(stateID, kind, position, envelope, builtRevision)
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
	evalJSON, err := canonicalEvalJSON(&settings.Evaluations)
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
	tables, served, err := s.assembleEvaluations(state.ID, "deterministic", &settings.Evaluations, state.Revision)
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
	events := make([]types.TransactionEvent, 0, len(storedEvents))
	for _, stored := range storedEvents {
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

// buildStochastic computes trials and publishes statistics plus outputs.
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
	outputs, err := evaluationRows(state.ID, "stochastic", result.Evaluations, state.Revision)
	if err != nil {
		return nil, err
	}
	statistics, err := netWorthStatistics(state.ID, samples, state.ProjectionStart, result.Bands)
	if err != nil {
		return nil, err
	}
	published, err := s.store.SaveStochasticProjection(store.StochasticProjectionWrite{
		StateID: state.ID, Revision: state.Revision,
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

// netWorthStatistics prepares portfolio bands and verifies that every
// projected result date has exactly one portfolio summary before publication.
func netWorthStatistics(stateID string, samples map[string][]float64, projectionStart string, bands []types.StochasticBandRow) ([]types.MonteCarloStatistic, error) {
	statistics := []types.MonteCarloStatistic{}
	for date, values := range samples {
		if date < projectionStart {
			continue
		}
		statistics = append(statistics, summarizeSamples(stateID, date, values))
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
		return statistics[i].AccountID < statistics[j].AccountID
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

func summarizeSamples(stateID, date string, values []float64) types.MonteCarloStatistic {
	bands := domain.ComputePercentiles(values)
	return types.MonteCarloStatistic{
		StateID: stateID,
		AsOfAt:  midnightRFC3339(date),
		P10:     bands.P10,
		P25:     bands.P25,
		P50:     bands.P50,
		P75:     bands.P75,
		P90:     bands.P90,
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
	if state.Dirty {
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
	tables, served, err := assembleEvaluationRows(snapshot.Outputs, &settings.Evaluations, state.Revision)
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
	// accumulation marks the first row seen per date, and recorded history is
	// applied before projected dates simulate.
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
