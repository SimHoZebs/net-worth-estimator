package sqlite

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/simhozebs/net-worth-estimator/backend/internal/store"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

const defaultProjectionStateID = "default"

// sqlArgs builds positional placeholders and ordered arguments for an IN
// clause over a set of IDs.
func sqlArgs(ids []string) (string, []any) {
	placeholders := make([]string, len(ids))
	args := make([]any, len(ids))
	for i, id := range ids {
		placeholders[i] = "?"
		args[i] = id
	}
	return strings.Join(placeholders, ","), args
}

// sliceIDArgs is retained as the name used by callers for the same helper.
func sliceIDArgs(ids []string) (string, []any) { return sqlArgs(ids) }

type projectionStateScanner interface {
	Scan(dest ...any) error
}

func scanProjectionState(scanner projectionStateScanner) (types.ProjectionState, error) {
	var state types.ProjectionState
	var seed sql.NullInt64
	var dirty int
	if err := scanner.Scan(
		&state.ID, &state.ScopeID, &state.Revision, &state.PublishedRevision, &dirty, &state.ProjectionStart, &state.HorizonEnd, &state.CalendarTimezone, &state.EngineVersion, &state.TrialCount, &seed, &state.DetEvaluationsJSON, &state.StochEvaluationsJSON); err != nil {
		return types.ProjectionState{}, err
	}
	state.Dirty = dirty != 0
	if seed.Valid {
		v := seed.Int64
		state.StochasticSeed = &v
	}
	return state, nil
}

func dirtyInt(dirty bool) int {
	if dirty {
		return 1
	}
	return 0
}

// GetProjectionState returns the single state row, creating it on first use.
func (s *sqliteStore) GetProjectionState() (types.ProjectionState, error) {
	state, err := scanProjectionState(s.db.QueryRow(`SELECT id, scope_id, revision, published_revision, dirty, projection_start, horizon_end, calendar_timezone, engine_version, trial_count, stochastic_seed, det_evaluations_json, stoch_evaluations_json FROM projection_states WHERE id = ? AND user_id = :user_id`, defaultProjectionStateID))
	if errors.Is(err, sql.ErrNoRows) {
		fresh := types.UnifiedProjectionDefaults()
		fresh.ID = defaultProjectionStateID
		return s.SaveProjectionState(fresh)
	}
	if err != nil {
		return types.ProjectionState{}, fmt.Errorf("read projection state: %w", err)
	}
	return state, nil
}

// SaveProjectionState upserts the single state row.
func (s *sqliteStore) SaveProjectionState(state types.ProjectionState) (types.ProjectionState, error) {
	if state.ID == "" {
		state.ID = defaultProjectionStateID
	}
	if state.CalendarTimezone == "" {
		state.CalendarTimezone = "UTC"
	}
	if state.EngineVersion == "" {
		state.EngineVersion = "v2"
	}
	if state.TrialCount <= 0 {
		state.TrialCount = types.DefaultProjectionTrialCount
	}
	var seed any
	if state.StochasticSeed != nil {
		seed = *state.StochasticSeed
	}
	if _, err := s.db.Exec(`INSERT INTO projection_states (id, scope_id, revision, published_revision, dirty, projection_start, horizon_end, calendar_timezone, engine_version, trial_count, stochastic_seed, det_evaluations_json, stoch_evaluations_json, user_id)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, :user_id)
		ON CONFLICT(user_id, id) DO UPDATE SET scope_id = excluded.scope_id, revision = excluded.revision, published_revision = excluded.published_revision, dirty = excluded.dirty, projection_start = excluded.projection_start, horizon_end = excluded.horizon_end, calendar_timezone = excluded.calendar_timezone, engine_version = excluded.engine_version, trial_count = excluded.trial_count, stochastic_seed = excluded.stochastic_seed, det_evaluations_json = excluded.det_evaluations_json, stoch_evaluations_json = excluded.stoch_evaluations_json`,
		state.ID, state.ScopeID, state.Revision, state.PublishedRevision, dirtyInt(state.Dirty), state.ProjectionStart, state.HorizonEnd, state.CalendarTimezone, state.EngineVersion, state.TrialCount, seed, state.DetEvaluationsJSON, state.StochEvaluationsJSON); err != nil {
		return types.ProjectionState{}, fmt.Errorf("save projection state: %w", err)
	}
	return s.GetProjectionState()
}

// InitializeProjectionState applies the engine version and freezes the
// canonical window with conditional updates. Concurrent first requests all
// observe the winning values, and only the request that changes a column
// advances the revision and marks the window dirty.
func (s *sqliteStore) InitializeProjectionState(projectionStart, horizonEnd, scopeID, engineVersion string) (types.ProjectionState, error) {
	state, err := s.GetProjectionState()
	if err != nil {
		return types.ProjectionState{}, err
	}
	if engineVersion != "" && state.EngineVersion != engineVersion {
		if _, err := s.db.Exec(`UPDATE projection_states SET engine_version = ?, revision = revision + 1, dirty = 1 WHERE id = ? AND user_id = :user_id AND engine_version <> ?`,
			engineVersion, state.ID, engineVersion); err != nil {
			return types.ProjectionState{}, fmt.Errorf("initialize projection engine: %w", err)
		}
	}
	if projectionStart != "" && state.ProjectionStart == "" {
		if _, err := s.db.Exec(`UPDATE projection_states SET projection_start = ?, horizon_end = ?, scope_id = ?, revision = revision + 1, dirty = 1 WHERE id = ? AND user_id = :user_id AND projection_start = ''`,
			projectionStart, horizonEnd, scopeID, state.ID); err != nil {
			return types.ProjectionState{}, fmt.Errorf("initialize projection window: %w", err)
		}
	}
	return s.GetProjectionState()
}

// MarkProjectionDirty sets the coarse dirty flag and bumps revision in one
// statement. Every authoritative write invalidates the whole window.
func (s *sqliteStore) MarkProjectionDirty() (types.ProjectionState, error) {
	if _, err := s.GetProjectionState(); err != nil {
		return types.ProjectionState{}, err
	}
	if _, err := s.db.Exec(`UPDATE projection_states SET revision = revision + 1, dirty = 1 WHERE id = ? AND user_id = :user_id`, defaultProjectionStateID); err != nil {
		return types.ProjectionState{}, fmt.Errorf("mark projection dirty: %w", err)
	}
	return s.GetProjectionState()
}

// SaveDeterministicProjection publishes one complete deterministic window in
// one revision-guarded transaction. The guard runs before any artifact write,
// and a failure rolls back both the state marker and the artifacts.
func (s *sqliteStore) SaveDeterministicProjection(write store.DeterministicProjectionWrite) (bool, error) {
	if write.StateID == "" {
		write.StateID = defaultProjectionStateID
	}
	tx, err := s.db.Begin()
	if err != nil {
		return false, fmt.Errorf("save deterministic projection: %w", err)
	}
	defer tx.Rollback()

	result, err := tx.Exec(`UPDATE projection_states SET published_revision = revision, dirty = 0, det_evaluations_json = ? WHERE id = ? AND revision = ? AND user_id = :user_id`,
		write.EvaluationsJSON, write.StateID, write.Revision)
	if err != nil {
		return false, fmt.Errorf("guard deterministic projection: %w", err)
	}
	updated, err := result.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("guard deterministic projection rows: %w", err)
	}
	if updated == 0 {
		return false, nil
	}

	encoded, err := json.Marshal(&store.ProjectionPayload{Rows: write.Rows})
	if err != nil {
		return false, fmt.Errorf("encode deterministic projection rows: %w", err)
	}
	if _, err := tx.Exec(`INSERT INTO projection_results (projection_state_id, revision, payload, user_id)
		VALUES (?, ?, ?, :user_id)
		ON CONFLICT(user_id, projection_state_id, revision) DO UPDATE SET payload = excluded.payload`,
		write.StateID, write.Revision, string(encoded)); err != nil {
		return false, fmt.Errorf("save deterministic projection payload: %w", err)
	}
	if err := saveProjectionEvents(tx, write.StateID, write.Revision, write.Events); err != nil {
		return false, err
	}
	if err := saveEvaluationOutputs(tx, write.StateID, "deterministic", write.Outputs, write.Revision); err != nil {
		return false, err
	}
	if err := tx.Commit(); err != nil {
		return false, fmt.Errorf("commit deterministic projection: %w", err)
	}
	return true, nil
}

func saveProjectionEvents(db projectionExecer, stateID string, revision int64, events []store.ProjectionEvent) error {
	if _, err := db.Exec(`DELETE FROM projection_events WHERE projection_state_id = ? AND revision = ? AND user_id = :user_id`, stateID, revision); err != nil {
		return fmt.Errorf("replace projection events: %w", err)
	}
	for _, event := range events {
		if _, err := db.Exec(`INSERT INTO projection_events (projection_state_id, revision, date, sequence, event_json, user_id)
			VALUES (?, ?, ?, ?, ?, :user_id)`, stateID, revision, event.Date, event.Sequence, event.EventJSON); err != nil {
			return fmt.Errorf("save projection event: %w", err)
		}
	}
	return nil
}

// ReadDeterministicProjection loads the assembled projected rows and their
// events from one snapshot. It serves only a clean, published revision.
func (s *sqliteStore) ReadDeterministicProjection(stateID string, revision int64) (*store.ProjectionPayload, []store.ProjectionEvent, bool, error) {
	if stateID == "" {
		stateID = defaultProjectionStateID
	}
	tx, err := s.db.Begin()
	if err != nil {
		return nil, nil, false, fmt.Errorf("read deterministic projection: %w", err)
	}
	defer tx.Rollback()

	var published int64
	err = tx.QueryRow(`SELECT published_revision FROM projection_states WHERE id = ? AND published_revision = ? AND dirty = 0 AND user_id = :user_id`, stateID, revision).Scan(&published)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil, false, nil
	}
	if err != nil {
		return nil, nil, false, fmt.Errorf("read deterministic projection state: %w", err)
	}
	var payloadJSON string
	err = tx.QueryRow(`SELECT payload FROM projection_results WHERE projection_state_id = ? AND revision = ? AND user_id = :user_id`, stateID, revision).Scan(&payloadJSON)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil, false, nil
	}
	if err != nil {
		return nil, nil, false, fmt.Errorf("read deterministic projection payload: %w", err)
	}
	payload := &store.ProjectionPayload{}
	if err := json.Unmarshal([]byte(payloadJSON), payload); err != nil {
		return nil, nil, false, fmt.Errorf("decode deterministic projection payload: %w", err)
	}
	rows, err := tx.Query(`SELECT date, sequence, event_json FROM projection_events WHERE projection_state_id = ? AND revision = ? AND user_id = :user_id ORDER BY date, sequence`, stateID, revision)
	if err != nil {
		return nil, nil, false, fmt.Errorf("read projection events: %w", err)
	}
	events := []store.ProjectionEvent{}
	for rows.Next() {
		var event store.ProjectionEvent
		event.StateID, event.Revision = stateID, revision
		if err := rows.Scan(&event.Date, &event.Sequence, &event.EventJSON); err != nil {
			rows.Close()
			return nil, nil, false, fmt.Errorf("scan projection event: %w", err)
		}
		events = append(events, event)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, nil, false, fmt.Errorf("iterate projection events: %w", err)
	}
	if err := rows.Close(); err != nil {
		return nil, nil, false, fmt.Errorf("close projection events: %w", err)
	}
	return payload, events, true, nil
}

// ListMonteCarloStatistics returns statistics stored for one projection state.
func (s *sqliteStore) ListMonteCarloStatistics(stateID string) ([]types.MonteCarloStatistic, error) {
	return listMonteCarloStatistics(s.db, stateID)
}

func listMonteCarloStatistics(db projectionQueryer, stateID string) ([]types.MonteCarloStatistic, error) {
	out := []types.MonteCarloStatistic{}
	rows, err := db.Query(`SELECT projection_state_id, account_id, as_of_at, p10, p25, p50, p75, p90 FROM monte_carlo_statistics WHERE projection_state_id = ? AND user_id = :user_id ORDER BY account_id, as_of_at`, stateID)
	if err != nil {
		return nil, fmt.Errorf("list statistics: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var st types.MonteCarloStatistic
		if err := rows.Scan(&st.StateID, &st.AccountID, &st.AsOfAt, &st.P10, &st.P25, &st.P50, &st.P75, &st.P90); err != nil {
			return nil, fmt.Errorf("scan statistic: %w", err)
		}
		out = append(out, st)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate statistics: %w", err)
	}
	return out, nil
}

func saveMonteCarloStatistics(db projectionExecer, stats []types.MonteCarloStatistic) error {
	for _, st := range stats {
		if _, err := db.Exec(`INSERT INTO monte_carlo_statistics (projection_state_id, account_id, as_of_at, p10, p25, p50, p75, p90, user_id)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, :user_id)
			ON CONFLICT(user_id, projection_state_id, account_id, as_of_at) DO UPDATE SET p10 = excluded.p10, p25 = excluded.p25, p50 = excluded.p50, p75 = excluded.p75, p90 = excluded.p90`,
			st.StateID, st.AccountID, st.AsOfAt, st.P10, st.P25, st.P50, st.P75, st.P90); err != nil {
			return fmt.Errorf("save statistic: %w", err)
		}
	}
	return nil
}

func deleteMonteCarloStatistics(db projectionExecer, stateID string) error {
	if _, err := db.Exec(`DELETE FROM monte_carlo_statistics WHERE projection_state_id = ? AND user_id = :user_id`, stateID); err != nil {
		return fmt.Errorf("delete statistics: %w", err)
	}
	return nil
}

// ListProviderConnections returns connections in key order.
func (s *sqliteStore) ListProviderConnections() ([]types.ProviderConnection, error) {
	rows, err := s.db.Query(`SELECT id, provider_key, status, sync_cursor, last_synced_at FROM provider_connections WHERE user_id = :user_id ORDER BY provider_key`)
	if err != nil {
		return nil, fmt.Errorf("list provider connections: %w", err)
	}
	defer rows.Close()
	out := []types.ProviderConnection{}
	for rows.Next() {
		var c types.ProviderConnection
		if err := rows.Scan(&c.ID, &c.ProviderKey, &c.Status, &c.SyncCursor, &c.LastSyncedAt); err != nil {
			return nil, fmt.Errorf("scan provider connection: %w", err)
		}
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate provider connections: %w", err)
	}
	return out, nil
}

// SaveProviderConnection upserts one connection.
func (s *sqliteStore) SaveProviderConnection(conn types.ProviderConnection) (types.ProviderConnection, error) {
	if conn.ID == "" {
		id, err := uuid.NewV7()
		if err != nil {
			return types.ProviderConnection{}, fmt.Errorf("connection id: %w", err)
		}
		conn.ID = id.String()
	}
	if _, err := s.db.Exec(`INSERT INTO provider_connections (id, provider_key, status, sync_cursor, last_synced_at, user_id)
		VALUES (?, ?, ?, ?, ?, :user_id)
		ON CONFLICT(user_id, id) DO UPDATE SET provider_key = excluded.provider_key, status = excluded.status, sync_cursor = excluded.sync_cursor, last_synced_at = excluded.last_synced_at`,
		conn.ID, conn.ProviderKey, conn.Status, conn.SyncCursor, conn.LastSyncedAt); err != nil {
		return types.ProviderConnection{}, fmt.Errorf("save provider connection: %w", err)
	}
	return conn, nil
}

var projectionOutputTables = []string{"evaluation_outputs"}

// purgeProjectionArtifactsTx removes every derived projection and evaluation
// output for the scope. Model replacement and account deletion share this
// cleanup so no stale projected fact or typed output survives its inputs.
// Canonical transactions are never touched: generated events live in their own
// table.
func purgeProjectionArtifactsTx(tx *userTx) error {
	for _, table := range append([]string{"projection_events", "projection_results", "monte_carlo_statistics"}, projectionOutputTables...) {
		if _, err := tx.Exec(`DELETE FROM ` + table + ` WHERE user_id = :user_id`); err != nil {
			return fmt.Errorf("delete projection artifacts %s: %w", table, err)
		}
	}
	return nil
}

// invalidateProjectionStateTx fences every published build and clears its
// evaluation fingerprints in the same transaction as the model cascade. A
// missing state is created at revision one so the invalidation is durable.
func invalidateProjectionStateTx(tx *userTx) error {
	err := tx.QueryRow(`SELECT 1 FROM projection_states WHERE id = ? AND user_id = :user_id`, defaultProjectionStateID).Scan(new(int))
	if errors.Is(err, sql.ErrNoRows) {
		fresh := types.UnifiedProjectionDefaults()
		fresh.ID = defaultProjectionStateID
		fresh.Revision = 1
		_, err = tx.Exec(`INSERT INTO projection_states (id, scope_id, revision, published_revision, dirty, projection_start, horizon_end, calendar_timezone, engine_version, trial_count, stochastic_seed, det_evaluations_json, stoch_evaluations_json, user_id)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, :user_id)`,
			fresh.ID, fresh.ScopeID, fresh.Revision, fresh.PublishedRevision, dirtyInt(fresh.Dirty), fresh.ProjectionStart, fresh.HorizonEnd, fresh.CalendarTimezone, fresh.EngineVersion, fresh.TrialCount, nullable(fresh.StochasticSeed), fresh.DetEvaluationsJSON, fresh.StochEvaluationsJSON)
		if err != nil {
			return fmt.Errorf("create invalid projection state: %w", err)
		}
		return nil
	}
	if err != nil {
		return fmt.Errorf("read projection state for invalidation: %w", err)
	}
	if _, err := tx.Exec(`UPDATE projection_states SET revision = revision + 1, published_revision = 0, dirty = 1,
		det_evaluations_json = '', stoch_evaluations_json = '' WHERE id = ? AND user_id = :user_id`, defaultProjectionStateID); err != nil {
		return fmt.Errorf("invalidate projection state: %w", err)
	}
	return nil
}
