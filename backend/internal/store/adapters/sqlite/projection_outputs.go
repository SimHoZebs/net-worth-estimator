package sqlite

import (
	"fmt"

	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

// Evaluation outputs are stored as one user-scoped table. The two JSON
// columns hold the final wire payloads the domain already produced, so a
// read serves them without decoding or re-encoding.

const evaluationOutputColumns = `projection_state_id, kind, instance_id, position, name, status, diagnostics_json, built_revision, deterministic_json, probabilistic_json`

func orJSONArray(value string) string {
	if value == "" {
		return "[]"
	}
	return value
}

// saveEvaluationOutputs replaces every output for one state and kind with the
// caller's verbatim JSON payloads.
func (s *sqliteStore) SaveEvaluationOutputs(stateID, kind string, outputs []types.EvaluationOutput, builtRevision int64) error {
	return saveEvaluationOutputs(s.db, stateID, kind, outputs, builtRevision)
}

func saveEvaluationOutputs(db projectionExecer, stateID, kind string, outputs []types.EvaluationOutput, builtRevision int64) error {
	if err := clearEvaluationOutputs(db, stateID, kind); err != nil {
		return err
	}
	for _, output := range outputs {
		if _, err := db.Exec(`INSERT INTO evaluation_outputs (`+evaluationOutputColumns+`, user_id)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, :user_id)`,
			stateID, kind, output.InstanceID, output.Position, output.Name, output.Status,
			orJSONArray(output.DiagnosticsJSON), builtRevision, output.DeterministicJSON, output.ProbabilisticJSON); err != nil {
			return fmt.Errorf("save evaluation output: %w", err)
		}
	}
	return nil
}

func clearEvaluationOutputs(db projectionExecer, stateID, kind string) error {
	for _, table := range projectionOutputTables {
		if _, err := db.Exec(`DELETE FROM `+table+` WHERE projection_state_id = ? AND kind = ? AND user_id = :user_id`, stateID, kind); err != nil {
			return fmt.Errorf("clear projection outputs %s: %w", table, err)
		}
	}
	return nil
}

// ListEvaluationOutputs returns stored outputs in instance order. Payloads
// are returned exactly as stored.
func (s *sqliteStore) ListEvaluationOutputs(stateID, kind string) ([]types.EvaluationOutput, error) {
	return listEvaluationOutputs(s.db, stateID, kind)
}

func listEvaluationOutputs(db projectionQueryer, stateID, kind string) ([]types.EvaluationOutput, error) {
	out := []types.EvaluationOutput{}
	rows, err := db.Query(`SELECT `+evaluationOutputColumns+` FROM evaluation_outputs WHERE projection_state_id = ? AND kind = ? AND user_id = :user_id ORDER BY position, instance_id`, stateID, kind)
	if err != nil {
		return nil, fmt.Errorf("list evaluation outputs: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var output types.EvaluationOutput
		if err := rows.Scan(&output.StateID, &output.Kind, &output.InstanceID, &output.Position, &output.Name,
			&output.Status, &output.DiagnosticsJSON, &output.BuiltRevision, &output.DeterministicJSON, &output.ProbabilisticJSON); err != nil {
			return nil, fmt.Errorf("scan evaluation output: %w", err)
		}
		out = append(out, output)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate evaluation outputs: %w", err)
	}
	return out, nil
}
