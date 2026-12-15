package sqlite

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/simhozebs/net-worth-estimator/backend/internal/store"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

// Narrow per-table model reads. Each method reads its rows and the revision
// from one read transaction, so a response never mixes rows from one model
// state with the revision of another. An absent model reads as empty rows
// with revision `""`, matching LoadModel returning nil.

func (s *sqliteStore) readModelRevisionTx() (*userTx, string, bool, error) {
	tx, err := s.db.BeginTx(context.Background(), &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, "", false, fmt.Errorf("begin read: %w", err)
	}
	revision, present, err := modelRevision(tx)
	if err != nil {
		tx.Rollback()
		return nil, "", false, err
	}
	return tx, revision, present, nil
}

func commitRead(tx *userTx) error {
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("read commit: %w", err)
	}
	return nil
}

func (s *sqliteStore) ListTransactions(accountID string) ([]types.Transaction, string, error) {
	tx, revision, present, err := s.readModelRevisionTx()
	if err != nil {
		return nil, "", err
	}
	defer tx.Rollback()
	if !present {
		return []types.Transaction{}, revision, commitRead(tx)
	}
	transactions, err := loadTransactions(tx, accountID)
	if err != nil {
		return nil, "", err
	}
	return transactions, revision, commitRead(tx)
}

func (s *sqliteStore) ListSchedules(accountID string) ([]types.Schedule, string, error) {
	tx, revision, present, err := s.readModelRevisionTx()
	if err != nil {
		return nil, "", err
	}
	defer tx.Rollback()
	if !present {
		return []types.Schedule{}, revision, commitRead(tx)
	}
	schedules, err := loadSchedules(tx, accountID)
	if err != nil {
		return nil, "", err
	}
	return schedules, revision, commitRead(tx)
}

// GetSchedule reads one schedule and the revision from one transaction.
func (s *sqliteStore) GetSchedule(id string) (types.Schedule, string, error) {
	tx, revision, present, err := s.readModelRevisionTx()
	if err != nil {
		return types.Schedule{}, "", err
	}
	defer tx.Rollback()
	if present {
		rows, err := tx.Query(`SELECT `+scheduleColumns+` FROM recurrence_rules WHERE id = ? AND user_id = ?`, id)
		if err != nil {
			return types.Schedule{}, "", err
		}
		if rows.Next() {
			schedule, err := scanRuleRow(rows)
			if err != nil {
				rows.Close()
				return types.Schedule{}, "", err
			}
			if err := rows.Err(); err != nil {
				rows.Close()
				return types.Schedule{}, "", err
			}
			if err := rows.Close(); err != nil {
				return types.Schedule{}, "", err
			}
			if err := commitRead(tx); err != nil {
				return types.Schedule{}, "", err
			}
			return schedule, revision, nil
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return types.Schedule{}, "", err
		}
		rows.Close()
	}
	return types.Schedule{}, "", store.NotFound(id)
}

func (s *sqliteStore) ListCheckpoints(accountID, since, until string) ([]types.Checkpoint, string, error) {
	tx, revision, present, err := s.readModelRevisionTx()
	if err != nil {
		return nil, "", err
	}
	defer tx.Rollback()
	if !present {
		return []types.Checkpoint{}, revision, commitRead(tx)
	}
	checkpoints, err := loadCheckpoints(tx, accountID, since, until)
	if err != nil {
		return nil, "", err
	}
	return checkpoints, revision, commitRead(tx)
}

func (s *sqliteStore) ListPlannedPurchases() ([]types.PlannedPurchase, string, error) {
	tx, revision, present, err := s.readModelRevisionTx()
	if err != nil {
		return nil, "", err
	}
	defer tx.Rollback()
	if !present {
		return []types.PlannedPurchase{}, revision, commitRead(tx)
	}
	purchases, err := loadPlannedPurchases(tx)
	if err != nil {
		return nil, "", err
	}
	return purchases, revision, commitRead(tx)
}

func (s *sqliteStore) ListPaymentTerms() ([]types.PaymentTerms, string, error) {
	tx, revision, present, err := s.readModelRevisionTx()
	if err != nil {
		return nil, "", err
	}
	defer tx.Rollback()
	if !present {
		return []types.PaymentTerms{}, revision, commitRead(tx)
	}
	terms, err := loadPaymentTerms(tx)
	if err != nil {
		return nil, "", err
	}
	return terms, revision, commitRead(tx)
}

func (s *sqliteStore) ListEvaluations() (types.EvaluationTables, string, error) {
	tx, revision, present, err := s.readModelRevisionTx()
	if err != nil {
		return types.EvaluationTables{}, "", err
	}
	defer tx.Rollback()
	if !present {
		return types.EmptyEvaluationTables(), revision, commitRead(tx)
	}
	tables, err := loadEvaluations(tx)
	if err != nil {
		return types.EvaluationTables{}, "", err
	}
	return tables, revision, commitRead(tx)
}

func (s *sqliteStore) ListTransactionCatalog() ([]store.TransactionCatalogItem, string, error) {
	tx, revision, present, err := s.readModelRevisionTx()
	if err != nil {
		return nil, "", err
	}
	defer tx.Rollback()
	items := []store.TransactionCatalogItem{}
	if present {
		schedules, err := loadSchedules(tx, "")
		if err != nil {
			return nil, "", err
		}
		for _, schedule := range schedules {
			items = append(items, store.TransactionCatalogItem{ID: schedule.ID, Kind: "schedule", Name: schedule.Name})
		}
		transactions, err := loadTransactions(tx, "")
		if err != nil {
			return nil, "", err
		}
		for _, transaction := range transactions {
			items = append(items, store.TransactionCatalogItem{ID: transaction.ID, Kind: "transaction", Name: transaction.Name})
		}
	}
	return items, revision, commitRead(tx)
}
