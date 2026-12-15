package sqlite

import (
	"database/sql"
	"encoding/json"
	"fmt"

	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

const accountDisplaysDDL = `CREATE TABLE IF NOT EXISTS account_displays (
	user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	account_id TEXT NOT NULL,
	display_json TEXT NOT NULL,
	PRIMARY KEY(user_id, account_id),
	FOREIGN KEY(user_id, account_id) REFERENCES accounts(user_id, id) ON DELETE CASCADE DEFERRABLE INITIALLY DEFERRED
)`

func saveAccountDisplay(tx *userTx, account types.Account) error {
	if account.Display == nil {
		_, err := tx.Exec(`DELETE FROM account_displays WHERE account_id = ? AND user_id = ?`, account.ID)
		return err
	}
	data, err := json.Marshal(account.Display)
	if err != nil {
		return err
	}
	_, err = tx.Exec(`INSERT INTO account_displays (account_id, display_json, user_id) VALUES (?, ?, ?) ON CONFLICT(user_id, account_id) DO UPDATE SET display_json = excluded.display_json`, account.ID, string(data))
	return err
}

func savePassthroughDisplayTx(tx *userTx, accountID, accountName string) error {
	display := types.PassthroughDisplay(accountID, accountName)
	data, err := json.Marshal(display)
	if err != nil {
		return err
	}
	_, err = tx.Exec(`INSERT INTO account_displays (account_id, display_json, user_id) VALUES (?, ?, ?) ON CONFLICT(user_id, account_id) DO UPDATE SET display_json = excluded.display_json`, accountID, string(data))
	return err
}

func existingDisplayIsGrouped(tx *userTx, accountID string) (bool, error) {
	var data string
	if err := tx.QueryRow(`SELECT display_json FROM account_displays WHERE account_id = ? AND user_id = ?`, accountID).Scan(&data); err != nil {
		if err == sql.ErrNoRows {
			return false, nil
		}
		return false, err
	}
	var display types.AccountDisplay
	if err := json.Unmarshal([]byte(data), &display); err != nil {
		return false, err
	}
	return len(display.Components) == 2, nil
}

// accountClaimedByGroupedDisplay reports whether another account's grouped
// display lists this account as a component (the interest account of a
// loan). Such accounts carry no display row of their own; synthesizing a
// passthrough display for one breaks loan validation on the next read.
func accountClaimedByGroupedDisplay(tx *userTx, accountID string) (bool, error) {
	rows, err := tx.Query(`SELECT account_id, display_json FROM account_displays WHERE user_id = ? AND account_id <> ?`, tx.userID, accountID)
	if err != nil {
		return false, err
	}
	defer rows.Close()
	for rows.Next() {
		var owner, data string
		if err := rows.Scan(&owner, &data); err != nil {
			return false, err
		}
		var display types.AccountDisplay
		if err := json.Unmarshal([]byte(data), &display); err != nil {
			return false, err
		}
		for _, component := range display.Components {
			if component.AccountID == accountID {
				return true, nil
			}
		}
	}
	return false, rows.Err()
}

func loadAccountDisplays(q queryer, accounts []types.Account) error {
	rows, err := q.Query(`SELECT account_id, display_json FROM account_displays WHERE user_id = ?`)
	if err != nil {
		return err
	}
	defer rows.Close()
	byID := map[string]*types.Account{}
	for i := range accounts {
		byID[accounts[i].ID] = &accounts[i]
	}
	for rows.Next() {
		var id, data string
		if err := rows.Scan(&id, &data); err != nil {
			return err
		}
		if a := byID[id]; a != nil {
			if err := json.Unmarshal([]byte(data), &a.Display); err != nil {
				return fmt.Errorf("load account display: %w", err)
			}
		}
	}
	return rows.Err()
}

// SaveLoan changes all owned records in one user-scoped transaction. It
// never replaces the model, sync records, sharing grants, or history.
// Adoption writes one existing principal alongside one new interest account
// and two new rules, so update mode inserts rows it does not already own.
func (s *sqliteStore) SaveLoan(bundle types.LoanBundle, create bool) (types.Account, error) {
	if len(bundle.Accounts) != 2 || len(bundle.Schedules) != 2 {
		return types.Account{}, fmt.Errorf("invalid loan bundle")
	}
	err := withRowTx(s.db, func(tx *userTx) error {
		for i := range bundle.Accounts {
			a := &bundle.Accounts[i]
			if create {
				if err := insertAccountTx(tx, a); err != nil {
					return err
				}
			} else {
				exists, err := accountExists(tx, a.ID)
				if err != nil {
					return err
				}
				if exists {
					if err := updateAccountTx(tx, a); err != nil {
						return err
					}
				} else if err := insertAccountTx(tx, a); err != nil {
					return err
				}
			}
			if err := saveAccountDisplay(tx, *a); err != nil {
				return err
			}
		}
		for _, c := range bundle.Checkpoints {
			if err := upsertCheckpointTx(tx, c); err != nil {
				return err
			}
		}
		for i := range bundle.Schedules {
			r := &bundle.Schedules[i]
			if create {
				position, err := nextTablePosition(tx, "recurrence_rules")
				if err != nil {
					return err
				}
				if err := claimRowID(tx, r.ID, "rule"); err != nil {
					return err
				}
				if err := insertRule(tx, position, r); err != nil {
					return err
				}
				continue
			}
			var position, priority int
			if err := tx.QueryRow(`SELECT position, priority FROM recurrence_rules WHERE id = ? AND user_id = ?`, r.ID).Scan(&position, &priority); err != nil {
				if err != sql.ErrNoRows {
					return err
				}
				fresh, err := nextTablePosition(tx, "recurrence_rules")
				if err != nil {
					return err
				}
				if err := claimRowID(tx, r.ID, "rule"); err != nil {
					return err
				}
				if err := insertRule(tx, fresh, r); err != nil {
					return err
				}
				continue
			}
			r.Priority = priority
			if _, err := tx.Exec(`DELETE FROM recurrence_rules WHERE id = ? AND user_id = ?`, r.ID); err != nil {
				return err
			}
			if err := insertRule(tx, position, r); err != nil {
				return err
			}
		}
		return markProjectionDirtyTx(tx)
	})
	if err != nil {
		return types.Account{}, err
	}
	return bundle.Accounts[0], nil
}

// DeleteLoan is implemented by the shared account-deletion cascade in
// account_delete.go.
