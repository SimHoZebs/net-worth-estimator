package sqlite

import (
	"database/sql"
)

// upsertAvailableBalanceTx writes the bank-reported available figure for one
// checkpoint and reports how many rows it changed. A nil value deletes the
// sidecar row, so an owner replacement or a later report without the field
// never leaves stale evidence behind. Rewriting the figure already stored
// changes nothing.
func upsertAvailableBalanceTx(tx *userTx, accountID string, observedAt int64, value *float64) (int64, error) {
	if value == nil {
		result, err := tx.Exec(`DELETE FROM checkpoint_available_balances WHERE model_account_id = ? AND observed_at = ? AND user_id = ?`, accountID, observedAt)
		if err != nil {
			return 0, err
		}
		affected, err := result.RowsAffected()
		return affected, err
	}
	result, err := tx.Exec(`INSERT INTO checkpoint_available_balances (model_account_id, observed_at, available_balance, user_id) VALUES (?,?,?, ?)
		ON CONFLICT(user_id, model_account_id, observed_at) DO UPDATE SET available_balance = excluded.available_balance
		WHERE checkpoint_available_balances.available_balance IS NOT excluded.available_balance`, accountID, observedAt, *value)
	if err != nil {
		return 0, err
	}
	affected, err := result.RowsAffected()
	return affected, err
}

// scanAvailableBalance reads a nullable sidecar column.
func scanAvailableBalance(raw sql.NullFloat64) *float64 {
	if !raw.Valid {
		return nil
	}
	value := raw.Float64
	return &value
}
