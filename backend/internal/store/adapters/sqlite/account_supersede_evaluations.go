package sqlite

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/simhozebs/net-worth-estimator/backend/internal/domain"
)

// supersedeEvaluations points every evaluation config that names the manual
// account (or a transaction/schedule the merge deletes) at the synced
// account, through each kind's RewriteReferences hook. Kinds without a
// matching reference stay byte-identical.
func supersedeEvaluations(tx *userTx, manualID, syncedID string, deletedTransactions, deletedRules map[string]bool) error {
	rows, err := tx.Query(`SELECT type, instance_id, config_json FROM evaluations WHERE user_id = :user_id`)
	if err != nil {
		return fmt.Errorf("read evaluations for account merge: %w", err)
	}
	type evaluationRow struct {
		evalType   string
		instanceID string
		config     string
	}
	var pending []evaluationRow
	for rows.Next() {
		var row evaluationRow
		if err := rows.Scan(&row.evalType, &row.instanceID, &row.config); err != nil {
			rows.Close()
			return err
		}
		if configReferencesIDs(row.config, map[string]bool{manualID: true}, deletedTransactions, deletedRules) {
			pending = append(pending, row)
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()
	mapping := domain.ReferenceMapping{
		Accounts:            map[string]string{manualID: syncedID},
		RemovedTransactions: deletedTransactions,
		RemovedSchedules:    deletedRules,
	}
	for _, row := range pending {
		updated, err := supersedeRewriteConfig(row.evalType, row.config, mapping)
		if err != nil {
			return fmt.Errorf("rewrite evaluation %s: %w", row.instanceID, err)
		}
		if updated == row.config {
			continue
		}
		if _, err := tx.Exec(`UPDATE evaluations SET config_json = ? WHERE type = ? AND instance_id = ? AND user_id = :user_id`,
			updated, row.evalType, row.instanceID); err != nil {
			return fmt.Errorf("update evaluation %s: %w", row.instanceID, err)
		}
	}
	return nil
}

func configReferencesIDs(raw string, accounts, transactions, rules map[string]bool) bool {
	for _, ids := range []map[string]bool{accounts, transactions, rules} {
		for id := range ids {
			if id != "" && strings.Contains(raw, id) {
				return true
			}
		}
	}
	return false
}

// supersedeRewriteConfig rewrites one stored config through its kind's
// hook. Unknown kinds keep their raw config untouched, so validation fails
// closed instead of rewriting a string that only equals an account ID.
func supersedeRewriteConfig(evalType, raw string, mapping domain.ReferenceMapping) (string, error) {
	definition, ok := domain.RegisteredEvaluationDefinition(evalType)
	if !ok || definition.RewriteReferences == nil {
		return raw, nil
	}
	var config any
	if err := json.Unmarshal([]byte(raw), &config); err != nil {
		return "", err
	}
	rewritten, changed, err := definition.RewriteReferences(config, mapping)
	if err != nil {
		return "", err
	}
	if !changed {
		return raw, nil
	}
	return marshalJSONString(rewritten)
}

func supersedeReplaceValue(value any, oldID, newID string) any {
	switch typed := value.(type) {
	case string:
		if typed == oldID {
			return newID
		}
		return typed
	case []any:
		out := make([]any, 0, len(typed))
		for _, item := range typed {
			out = append(out, supersedeReplaceValue(item, oldID, newID))
		}
		return out
	case map[string]any:
		out := make(map[string]any, len(typed))
		for key, item := range typed {
			out[key] = supersedeReplaceValue(item, oldID, newID)
		}
		return out
	default:
		return value
	}
}

func marshalJSONString(value any) (string, error) {
	encoded, err := json.Marshal(value)
	if err != nil {
		return "", err
	}
	return string(encoded), nil
}
