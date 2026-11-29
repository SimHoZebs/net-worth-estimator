package sqlite

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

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
	for _, row := range pending {
		updated, err := supersedeRewriteConfig(row.evalType, row.config, manualID, syncedID, deletedTransactions, deletedRules)
		if err != nil {
			return fmt.Errorf("rewrite evaluation %s: %w", row.instanceID, err)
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

func supersedeRewriteConfig(evalType, raw, manualID, syncedID string, deletedTransactions, deletedRules map[string]bool) (string, error) {
	switch evalType {
	case types.EvaluationTypeAccountBalance:
		var config types.AccountBalanceConfig
		if err := json.Unmarshal([]byte(raw), &config); err != nil {
			return "", err
		}
		if config.AccountID == manualID {
			config.AccountID = syncedID
		}
		return marshalJSONString(config)
	case types.EvaluationTypeCycleFulfillment:
		var config types.CycleFulfillmentConfig
		if err := json.Unmarshal([]byte(raw), &config); err != nil {
			return "", err
		}
		config.AccountIDs = replaceIDs(config.AccountIDs, manualID, syncedID)
		return marshalJSONString(config)
	case types.EvaluationTypeTransactionFulfillment:
		var config types.TransactionFulfillmentConfig
		if err := json.Unmarshal([]byte(raw), &config); err != nil {
			return "", err
		}
		config.TransactionIDs = removeIDs(config.TransactionIDs, deletedTransactions)
		return marshalJSONString(config)
	case types.EvaluationTypeFinancialIndependence:
		var plan types.FIPlan
		if err := json.Unmarshal([]byte(raw), &plan); err != nil {
			return "", err
		}
		sources := plan.Sources[:0]
		for _, source := range plan.Sources {
			if source.TransactionID != "" && deletedTransactions[source.TransactionID] {
				continue
			}
			if source.AccountID == manualID {
				source.AccountID = syncedID
			}
			sources = append(sources, source)
		}
		plan.Sources = sources
		plan.ContinuingTransactionIDs = removeIDs(plan.ContinuingTransactionIDs, deletedTransactions)
		return marshalJSONString(plan)
	case types.EvaluationTypeWhatIf:
		var config types.ModelOverrides
		if err := json.Unmarshal([]byte(raw), &config); err != nil {
			return "", err
		}
		accounts := config.AddedAccounts[:0]
		for _, account := range config.AddedAccounts {
			if account.ID == manualID {
				continue
			}
			accounts = append(accounts, account)
		}
		config.AddedAccounts = accounts
		transactions := config.AddedTransactions[:0]
		for _, transaction := range config.AddedTransactions {
			if transaction.SourceAccountID != nil && *transaction.SourceAccountID == manualID {
				replacement := syncedID
				transaction.SourceAccountID = &replacement
			}
			transaction.Destinations = replaceIDs(transaction.Destinations, manualID, syncedID)
			supersedeAmountResolution(&transaction.Amount, manualID, syncedID)
			if transaction.SourceAccountID != nil && containsID(transaction.Destinations, *transaction.SourceAccountID) {
				continue
			}
			if transaction.Claim != nil && deletedRules[transaction.Claim.ScheduleID] {
				transaction.Claim = nil
			}
			transactions = append(transactions, transaction)
		}
		config.AddedTransactions = transactions
		rules := config.AddedRules[:0]
		for _, rule := range config.AddedRules {
			if rule.SourceAccountID != nil && *rule.SourceAccountID == manualID {
				replacement := syncedID
				rule.SourceAccountID = &replacement
			}
			rule.Destinations = replaceIDs(rule.Destinations, manualID, syncedID)
			if rule.SourceAccountID != nil && containsID(rule.Destinations, *rule.SourceAccountID) {
				continue
			}
			supersedeAmountResolution(&rule.Amount, manualID, syncedID)
			rules = append(rules, rule)
		}
		config.AddedRules = rules
		config.DisabledAccountIDs = replaceIDs(config.DisabledAccountIDs, manualID, syncedID)
		config.DisabledTransactionIDs = removeIDs(config.DisabledTransactionIDs, deletedTransactions)
		config.DisabledScheduleIDs = removeIDs(config.DisabledScheduleIDs, deletedRules)
		return marshalWhatIfOverrides(config)
	default:
		// Known types are handled explicitly. Leave an unknown future config
		// untouched so validation fails closed instead of rewriting a string
		// that only happens to equal an account ID.
		return raw, nil
	}
}

func marshalWhatIfOverrides(config types.ModelOverrides) (string, error) {
	payload := struct {
		AddedAccounts          []types.Account     `json:"addedAccounts,omitempty"`
		AddedTransactions      []types.Transaction `json:"addedTransactions,omitempty"`
		AddedRules             []types.Schedule    `json:"addedSchedules,omitempty"`
		DisabledAccountIDs     []string            `json:"disabledAccountIds,omitempty"`
		DisabledTransactionIDs []string            `json:"disabledTransactionIds,omitempty"`
		DisabledScheduleIDs    []string            `json:"disabledScheduleIds,omitempty"`
	}{
		AddedAccounts:          config.AddedAccounts,
		AddedTransactions:      config.AddedTransactions,
		AddedRules:             config.AddedRules,
		DisabledAccountIDs:     config.DisabledAccountIDs,
		DisabledTransactionIDs: config.DisabledTransactionIDs,
		DisabledScheduleIDs:    config.DisabledScheduleIDs,
	}
	return marshalJSONString(payload)
}

func marshalJSONString(value any) (string, error) {
	encoded, err := json.Marshal(value)
	if err != nil {
		return "", err
	}
	return string(encoded), nil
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
