package sqlite

import (
	"fmt"

	"github.com/google/uuid"
	"github.com/simhozebs/net-worth-estimator/backend/internal/store"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

const plannedPurchaseSchema = `CREATE TABLE IF NOT EXISTS planned_purchases (
	user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	id TEXT NOT NULL,
	position INTEGER NOT NULL,
	name TEXT NOT NULL,
	funding_account_id TEXT NOT NULL,
	cost REAL NOT NULL CHECK (cost > 0),
	earliest_date TEXT NOT NULL,
	priority INTEGER NOT NULL CHECK (priority >= 0),
	enabled INTEGER NOT NULL CHECK (enabled IN (0, 1)),
	set_aside_per_paycheck REAL,
	PRIMARY KEY(user_id, id),
	FOREIGN KEY(user_id, funding_account_id) REFERENCES accounts(user_id, id) DEFERRABLE INITIALLY DEFERRED
)`

func insertPlannedPurchase(tx *userTx, position int, purchase types.PlannedPurchase) error {
	_, err := tx.Exec(`INSERT INTO planned_purchases(id, position, name, funding_account_id, cost, earliest_date, priority, enabled, set_aside_per_paycheck, user_id) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		purchase.ID, position, purchase.Name, nullable(purchase.FundingAccountID), purchase.Cost, purchase.EarliestDate, purchase.Priority, boolToInt(purchase.Enabled), nullable(purchase.SetAsidePerPaycheck))
	return err
}

func loadPlannedPurchases(q queryer) ([]types.PlannedPurchase, error) {
	rows, err := q.Query(`SELECT id, name, funding_account_id, cost, earliest_date, priority, enabled, set_aside_per_paycheck FROM planned_purchases WHERE user_id = ? ORDER BY priority, position`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	purchases := []types.PlannedPurchase{}
	for rows.Next() {
		var p types.PlannedPurchase
		var account string
		var setAside *float64
		if err := rows.Scan(&p.ID, &p.Name, &account, &p.Cost, &p.EarliestDate, &p.Priority, &p.Enabled, &setAside); err != nil {
			return nil, err
		}
		p.SetAsidePerPaycheck = setAside
		p.FundingAccountID = &account
		purchases = append(purchases, p)
	}
	return purchases, rows.Err()
}

func (s *sqliteStore) CreatePlannedPurchase(p types.PlannedPurchase) (types.PlannedPurchase, error) {
	if p.ID == "" {
		id, err := newRowID()
		if err != nil {
			return types.PlannedPurchase{}, err
		}
		p.ID = id
	}
	if id, err := uuid.Parse(p.ID); err != nil || id.String() != p.ID {
		return types.PlannedPurchase{}, store.InvalidID(p.ID)
	}
	err := withRowTx(s.db, func(tx *userTx) error {
		if err := createPlannedPurchaseTx(tx, p); err != nil {
			return err
		}
		return markProjectionDirtyTx(tx)
	})
	if err != nil {
		return types.PlannedPurchase{}, err
	}
	return p, err
}

// createPlannedPurchaseTx claims and inserts one planned purchase inside
// an open transaction; it never marks the projection dirty itself.
func createPlannedPurchaseTx(tx *userTx, p types.PlannedPurchase) error {
	if err := claimRowID(tx, p.ID, "planned-purchase"); err != nil {
		return err
	}
	position, err := nextTablePosition(tx, "planned_purchases")
	if err != nil {
		return err
	}
	return insertPlannedPurchase(tx, position, p)
}

func (s *sqliteStore) UpdatePlannedPurchase(p types.PlannedPurchase) (types.PlannedPurchase, error) {
	err := withRowTx(s.db, func(tx *userTx) error {
		if err := updatePlannedPurchaseTx(tx, p); err != nil {
			return err
		}
		return markProjectionDirtyTx(tx)
	})
	if err != nil {
		return types.PlannedPurchase{}, err
	}
	return p, err
}

// updatePlannedPurchaseTx replaces one planned purchase inside an open
// transaction; it never marks the projection dirty itself.
func updatePlannedPurchaseTx(tx *userTx, p types.PlannedPurchase) error {
	result, err := tx.Exec(`UPDATE planned_purchases SET name = ?, funding_account_id = ?, cost = ?, earliest_date = ?, priority = ?, enabled = ?, set_aside_per_paycheck = ? WHERE id = ? AND user_id = ?`,
		p.Name, nullable(p.FundingAccountID), p.Cost, p.EarliestDate, p.Priority, boolToInt(p.Enabled), nullable(p.SetAsidePerPaycheck), p.ID)
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err == nil && count == 0 {
		return store.NotFound(p.ID)
	}
	return err
}

func (s *sqliteStore) DeletePlannedPurchase(id string) error {
	return withRowTx(s.db, func(tx *userTx) error {
		if err := deletePlannedPurchaseTx(tx, id); err != nil {
			return err
		}
		return markProjectionDirtyTx(tx)
	})
}

// deletePlannedPurchaseTx deletes one planned purchase inside an open
// transaction; it never marks the projection dirty itself.
func deletePlannedPurchaseTx(tx *userTx, id string) error {
	result, err := tx.Exec(`DELETE FROM planned_purchases WHERE id = ? AND user_id = ?`, id)
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if count == 0 {
		return store.NotFound(id)
	}
	return releaseRowID(tx, id)
}

// Purchases order by priority, then position. A move normalizes both so equal
// priorities and later imports cannot undo the owner's requested queue order.
func (s *sqliteStore) MovePlannedPurchase(id, beforeID string) error {
	return withRowTx(s.db, func(tx *userTx) error {
		if err := movePlannedPurchaseTx(tx, id, beforeID); err != nil {
			return err
		}
		return markProjectionDirtyTx(tx)
	})
}

// movePlannedPurchaseTx reorders one planned purchase inside an open
// transaction; it never marks the projection dirty itself.
func movePlannedPurchaseTx(tx *userTx, id, beforeID string) error {
	purchases, err := loadPlannedPurchases(tx)
	if err != nil {
		return err
	}
	from, to := -1, len(purchases)
	for i, p := range purchases {
		if p.ID == id {
			from = i
		}
		if p.ID == beforeID {
			to = i
		}
	}
	if from < 0 {
		return store.NotFound(id)
	}
	if beforeID != "" && to == len(purchases) {
		return store.NotFound(beforeID)
	}
	if id == beforeID {
		return nil
	}
	moving := purchases[from]
	purchases = append(purchases[:from], purchases[from+1:]...)
	if from < to {
		to--
	}
	purchases = append(purchases, types.PlannedPurchase{})
	copy(purchases[to+1:], purchases[to:])
	purchases[to] = moving
	for i, p := range purchases {
		if _, err := tx.Exec(`UPDATE planned_purchases SET position = ?, priority = ? WHERE id = ? AND user_id = ?`, i, i, p.ID); err != nil {
			return fmt.Errorf("move planned purchase: %w", err)
		}
	}
	return nil
}
