package sqlite

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/simhozebs/net-worth-estimator/backend/internal/store"
)

type projectionExecer interface {
	Exec(query string, args ...any) (sql.Result, error)
}

type projectionQueryer interface {
	Query(query string, args ...any) (*sql.Rows, error)
	QueryRow(query string, args ...any) *sql.Row
}

// SaveStochasticProjection publishes one complete range. The state guard runs
// before artifact replacement and every later statement shares the transaction,
// so a failure restores both the prior completion marker and prior artifacts.
func (s *sqliteStore) SaveStochasticProjection(write store.StochasticProjectionWrite) (bool, error) {
	if write.StateID == "" {
		write.StateID = defaultProjectionStateID
	}
	tx, err := s.db.Begin()
	if err != nil {
		return false, fmt.Errorf("save stochastic projection: %w", err)
	}
	defer tx.Rollback()

	allowSync := 0
	if write.AllowSettingsSync {
		allowSync = 1
	}
	result, err := tx.Exec(`UPDATE projection_states
		SET trial_count = ?, stochastic_seed = ?, stoch_evaluations_json = ?, published_revision = revision, dirty = 0
		WHERE id = ? AND revision = ? AND dirty = 0 AND (
			(? = 1 AND trial_count = ? AND stochastic_seed IS NULL AND stoch_evaluations_json = '')
			OR (trial_count = ? AND stochastic_seed IS NULL AND stoch_evaluations_json = '')
			OR (trial_count = ? AND stochastic_seed IS ?)
		) AND user_id = :user_id`,
		write.TrialCount, nullable(write.Seed), write.EvaluationsJSON, write.StateID, write.Revision,
		allowSync, write.PreviousTrialCount, write.TrialCount, write.TrialCount, nullable(write.Seed))
	if err != nil {
		return false, fmt.Errorf("guard stochastic projection: %w", err)
	}
	updated, err := result.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("guard stochastic projection rows: %w", err)
	}
	if updated == 0 {
		return false, nil
	}

	if err := deleteMonteCarloStatistics(tx, write.StateID); err != nil {
		return false, err
	}
	if err := saveMonteCarloStatistics(tx, write.Statistics); err != nil {
		return false, err
	}
	if err := saveEvaluationOutputs(tx, write.StateID, "stochastic", write.Outputs, write.Revision); err != nil {
		return false, err
	}
	if err := tx.Commit(); err != nil {
		return false, fmt.Errorf("commit stochastic projection: %w", err)
	}
	return true, nil
}

// ReadStochasticProjection reads every part of a published range from one
// transaction snapshot. A concurrent publisher therefore cannot mix old
// statistics with new evaluation outputs in the returned result.
func (s *sqliteStore) ReadStochasticProjection(stateID, kind string, revision int64, evaluationsJSON string) (*store.StochasticProjectionRead, bool, error) {
	if stateID == "" {
		stateID = defaultProjectionStateID
	}
	tx, err := s.db.Begin()
	if err != nil {
		return nil, false, fmt.Errorf("read stochastic projection: %w", err)
	}
	defer tx.Rollback()

	state, err := scanProjectionState(tx.QueryRow(`SELECT id, scope_id, revision, published_revision, dirty, projection_start, horizon_end, calendar_timezone, engine_version, trial_count, stochastic_seed, det_evaluations_json, stoch_evaluations_json FROM projection_states WHERE id = ? AND revision = ? AND published_revision = revision AND dirty = 0 AND stoch_evaluations_json = ? AND user_id = :user_id`, stateID, revision, evaluationsJSON))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("read stochastic projection state: %w", err)
	}

	statistics, err := listMonteCarloStatistics(tx, stateID)
	if err != nil {
		return nil, false, err
	}
	projectionDates, err := listProjectionDates(tx, stateID, revision)
	if err != nil {
		return nil, false, err
	}
	outputs, err := listEvaluationOutputs(tx, stateID, kind)
	if err != nil {
		return nil, false, err
	}
	return &store.StochasticProjectionRead{
		State: state, Statistics: statistics,
		ProjectionDates: projectionDates, Outputs: outputs,
	}, true, nil
}

// listProjectionDates reads the dates of the assembled deterministic rows for
// one revision. They are the coverage set the stochastic statistics must match.
func listProjectionDates(db projectionQueryer, stateID string, revision int64) ([]string, error) {
	var payloadJSON string
	err := db.QueryRow(`SELECT payload FROM projection_results WHERE projection_state_id = ? AND revision = ? AND user_id = :user_id`, stateID, revision).Scan(&payloadJSON)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read deterministic projection dates: %w", err)
	}
	var payload store.ProjectionPayload
	if err := json.Unmarshal([]byte(payloadJSON), &payload); err != nil {
		return nil, fmt.Errorf("decode deterministic projection dates: %w", err)
	}
	dates := make([]string, 0, len(payload.Rows))
	for _, row := range payload.Rows {
		dates = append(dates, string(row.Date))
	}
	return dates, nil
}
