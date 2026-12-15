package sqlite

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/simhozebs/net-worth-estimator/backend/internal/accountkind"
	"github.com/simhozebs/net-worth-estimator/backend/internal/domain"
	"github.com/simhozebs/net-worth-estimator/backend/internal/store"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

// Classification log helpers. Rows are append-only at provisioning; the
// outcome and dismissed_at columns are the only fields later writes touch.

const classificationColumns = `id, model_account_id, bridge_account_id, decided_at, actor, rule_version, from_kind, to_kind, signals_json, outcome, outcome_kind, outcome_at, outcome_actor, dismissed_at, sync_batch_id`

func scanClassificationRow(scan func(...any) error) (types.AccountClassification, error) {
	var c types.AccountClassification
	var fromKind, outcomeKind sql.NullString
	var outcomeAt, dismissedAt sql.NullInt64
	var signalsJSON string
	if err := scan(&c.ID, &c.AccountID, &c.BridgeAccountID, &c.DecidedAt, &c.Actor, &c.RuleVersion,
		&fromKind, &c.ToKind, &signalsJSON, &c.Outcome, &outcomeKind, &outcomeAt, &c.OutcomeActor,
		&dismissedAt, &c.SyncBatchID); err != nil {
		return types.AccountClassification{}, err
	}
	if fromKind.Valid {
		kind := types.AccountKind(fromKind.String)
		c.FromKind = &kind
	}
	if outcomeKind.Valid {
		kind := types.AccountKind(outcomeKind.String)
		c.OutcomeKind = &kind
	}
	if outcomeAt.Valid {
		c.OutcomeAt = &outcomeAt.Int64
	}
	if dismissedAt.Valid {
		c.DismissedAt = &dismissedAt.Int64
	}
	c.Signals = []string{}
	if signalsJSON != "" {
		if err := json.Unmarshal([]byte(signalsJSON), &c.Signals); err != nil {
			return types.AccountClassification{}, fmt.Errorf("parse classification signals %s: %w", c.ID, err)
		}
	}
	if c.Signals == nil {
		c.Signals = []string{}
	}
	return c, nil
}

func insertClassificationTx(tx *userTx, c types.AccountClassification) error {
	signals := c.Signals
	if signals == nil {
		signals = []string{}
	}
	signalsJSON, err := json.Marshal(signals)
	if err != nil {
		return fmt.Errorf("marshal classification signals %s: %w", c.ID, err)
	}
	if _, err := tx.Exec(
		`INSERT INTO account_classifications (id, model_account_id, bridge_account_id, decided_at, actor, rule_version, from_kind, to_kind, signals_json, outcome, outcome_kind, outcome_at, outcome_actor, dismissed_at, sync_batch_id, user_id) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?, ?)`,
		c.ID, c.AccountID, c.BridgeAccountID, c.DecidedAt, c.Actor, c.RuleVersion,
		nullable(c.FromKind), string(c.ToKind), string(signalsJSON), c.Outcome,
		nullable(c.OutcomeKind), nullable(c.OutcomeAt), c.OutcomeActor,
		nullable(c.DismissedAt), c.SyncBatchID,
	); err != nil {
		return fmt.Errorf("insert classification %s: %w", c.ID, err)
	}
	return nil
}

func loadClassificationTx(tx *userTx, id string) (types.AccountClassification, bool, error) {
	row := tx.QueryRow(`SELECT `+classificationColumns+` FROM account_classifications WHERE id = ? AND user_id = ?`, id)
	c, err := scanClassificationRow(row.Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return types.AccountClassification{}, false, nil
	}
	if err != nil {
		return types.AccountClassification{}, false, fmt.Errorf("read classification %s: %w", id, err)
	}
	return c, true, nil
}

// closeLatestActiveClassificationTx closes the newest active classification
// for one account with an outcome. It is a no-op when none is active.
func closeLatestActiveClassificationTx(tx *userTx, accountID, outcome string, outcomeKind types.AccountKind, actor string) error {
	var id string
	err := tx.QueryRow(`SELECT id FROM account_classifications WHERE model_account_id = ? AND outcome = 'active' AND user_id = ? ORDER BY decided_at DESC, id DESC LIMIT 1`, accountID).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read active classification for %s: %w", accountID, err)
	}
	now := time.Now().Unix()
	if _, err := tx.Exec(
		`UPDATE account_classifications SET outcome = ?, outcome_kind = ?, outcome_at = ?, outcome_actor = ? WHERE id = ? AND user_id = ?`,
		outcome, string(outcomeKind), now, actor, id,
	); err != nil {
		return fmt.Errorf("close classification %s: %w", id, err)
	}
	return nil
}

// ListAccountClassificationNotices returns active, non-dismissed credit-card
// classifications joined to the account's current name and kind, grouped by
// sync batch with the newest batch first.
func (s *sqliteStore) ListAccountClassificationNotices() ([]types.AccountClassificationNoticeBatch, error) {
	rows, err := s.db.Query(`
		SELECT c.id, c.model_account_id, c.bridge_account_id, c.decided_at, c.actor, c.rule_version, c.from_kind, c.to_kind, c.signals_json, c.outcome, c.outcome_kind, c.outcome_at, c.outcome_actor, c.dismissed_at, c.sync_batch_id, a.name, a.kind, a.enabled, a.color
		FROM account_classifications c
		JOIN accounts a ON a.user_id = c.user_id AND a.id = c.model_account_id
		WHERE c.outcome = 'active' AND c.dismissed_at IS NULL
			AND c.to_kind = 'credit_card' AND a.kind = c.to_kind
			AND a.kind_source = 'system' AND c.user_id = ?
		ORDER BY c.decided_at DESC, c.sync_batch_id DESC, c.id DESC`)
	if err != nil {
		return nil, fmt.Errorf("list classification notices: %w", err)
	}
	defer rows.Close()
	batches := []types.AccountClassificationNoticeBatch{}
	indexByBatch := map[string]int{}
	for rows.Next() {
		var accountName string
		var accountKindVal string
		var accountEnabled int
		var accountColor sql.NullString
		c, err := scanClassificationRow(func(dest ...any) error {
			return rows.Scan(append(dest, &accountName, &accountKindVal, &accountEnabled, &accountColor)...)
		})
		if err != nil {
			return nil, err
		}
		reasons := make([]string, 0, len(c.Signals))
		for _, signal := range c.Signals {
			reasons = append(reasons, accountkind.SignalReason(signal))
		}
		notice := types.AccountClassificationNotice{
			ClassificationID: c.ID,
			AccountID:        c.AccountID,
			AccountName:      accountName,
			AccountKind:      types.AccountKind(accountKindVal),
			Enabled:          accountEnabled != 0,
			ToKind:           c.ToKind,
			Signals:          c.Signals,
			Reasons:          reasons,
			DecidedAt:        c.DecidedAt,
			SyncBatchID:      c.SyncBatchID,
		}
		if accountColor.Valid {
			color := accountColor.String
			notice.Color = &color
		}
		index, ok := indexByBatch[c.SyncBatchID]
		if !ok {
			index = len(batches)
			indexByBatch[c.SyncBatchID] = index
			batches = append(batches, types.AccountClassificationNoticeBatch{
				SyncBatchID: c.SyncBatchID,
				DecidedAt:   c.DecidedAt,
				Notices:     []types.AccountClassificationNotice{},
			})
		}
		batches[index].Notices = append(batches[index].Notices, notice)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate classification notices: %w", err)
	}
	return batches, rows.Close()
}

// DismissAccountClassification records dismissed_at on one notice. An
// already-dismissed classification returns success unchanged.
func (s *sqliteStore) DismissAccountClassification(classificationID string) (types.AccountClassification, error) {
	var result types.AccountClassification
	err := withRowTx(s.db, func(tx *userTx) error {
		c, found, err := loadClassificationTx(tx, classificationID)
		if err != nil {
			return err
		}
		if !found {
			return store.NotFound(classificationID)
		}
		if c.DismissedAt != nil {
			result = c
			return nil
		}
		now := time.Now().Unix()
		if _, err := tx.Exec(`UPDATE account_classifications SET dismissed_at = ? WHERE id = ? AND user_id = ?`, now, c.ID); err != nil {
			return fmt.Errorf("dismiss classification %s: %w", c.ID, err)
		}
		c.DismissedAt = &now
		result = c
		return nil
	})
	if err != nil {
		return types.AccountClassification{}, err
	}
	return result, nil
}

// GetAccountClassification returns one classification log row by id.
func (s *sqliteStore) GetAccountClassification(classificationID string) (types.AccountClassification, error) {
	row := s.db.QueryRow(`SELECT `+classificationColumns+` FROM account_classifications WHERE id = ? AND user_id = ?`, classificationID)
	c, err := scanClassificationRow(row.Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return types.AccountClassification{}, store.NotFound(classificationID)
	}
	if err != nil {
		return types.AccountClassification{}, fmt.Errorf("read classification %s: %w", classificationID, err)
	}
	return c, nil
}

// DismissAccountClassificationBatch dismisses every not-yet-dismissed
// active credit-card notice in one sync batch and returns the rows it
// dismissed. Non-notice log rows (other kinds, closed outcomes) keep their
// dismissed_at untouched.
func (s *sqliteStore) DismissAccountClassificationBatch(syncBatchID string) ([]types.AccountClassification, error) {
	dismissed := []types.AccountClassification{}
	err := withRowTx(s.db, func(tx *userTx) error {
		rows, err := tx.Query(`SELECT `+classificationColumns+` FROM account_classifications WHERE sync_batch_id = ? AND outcome = 'active' AND to_kind = 'credit_card' AND dismissed_at IS NULL AND user_id = ? ORDER BY id`, syncBatchID)
		if err != nil {
			return fmt.Errorf("read classification batch %s: %w", syncBatchID, err)
		}
		var pending []types.AccountClassification
		for rows.Next() {
			c, err := scanClassificationRow(rows.Scan)
			if err != nil {
				rows.Close()
				return err
			}
			pending = append(pending, c)
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return fmt.Errorf("iterate classification batch %s: %w", syncBatchID, err)
		}
		if err := rows.Close(); err != nil {
			return err
		}
		now := time.Now().Unix()
		for _, c := range pending {
			if _, err := tx.Exec(`UPDATE account_classifications SET dismissed_at = ? WHERE id = ? AND user_id = ?`, now, c.ID); err != nil {
				return fmt.Errorf("dismiss classification %s: %w", c.ID, err)
			}
			c.DismissedAt = &now
			dismissed = append(dismissed, c)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return dismissed, nil
}

// RevertAccountClassification undoes one system classification. It succeeds
// only while the outcome is active, the account still sits at the
// classified kind, and provenance is still system. A retry of an applied
// revert is idempotent success, decided from the stored outcome kind and
// outcome even when the account no longer exists; when the account does
// exist the retry still requires the outcome kind with owner provenance.
// The kind change reuses the ordinary finance validation on the candidate
// model before committing, and a candidate that fails it reports
// ErrAccountClassificationInvalid (422) rather than a stale conflict. The
// live-allocation guard for leaving a card lives in the API handler, which
// owns derived-statement evidence the store cannot see.
func (s *sqliteStore) RevertAccountClassification(classificationID, actor string) (types.AccountClassification, error) {
	if actor == "" {
		actor = "owner"
	}
	var result types.AccountClassification
	err := withRowTx(s.db, func(tx *userTx) error {
		c, found, err := loadClassificationTx(tx, classificationID)
		if err != nil {
			return err
		}
		if !found {
			return store.NotFound(classificationID)
		}
		target := types.AccountKindCash
		if c.FromKind != nil {
			target = *c.FromKind
		}
		// An already-applied revert is decided from the stored outcome
		// kind before the account lookup: a retry after the account was
		// deleted still returns the recorded outcome as idempotent success.
		alreadyReverted := c.Outcome == types.AccountClassificationReverted &&
			c.OutcomeKind != nil && *c.OutcomeKind == target
		var currentKind string
		var currentSource sql.NullString
		if err := tx.QueryRow(`SELECT kind, kind_source FROM accounts WHERE id = ? AND user_id = ?`, c.AccountID).Scan(&currentKind, &currentSource); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				if alreadyReverted {
					result = c
					return nil
				}
				return store.ErrAccountClassificationConflict
			}
			return fmt.Errorf("read classified account %s: %w", c.AccountID, err)
		}
		source := ""
		if currentSource.Valid {
			source = currentSource.String
		}
		if alreadyReverted &&
			types.AccountKind(currentKind) == target && source == types.KindSourceOwner {
			result = c
			return nil
		}
		if c.Outcome != types.AccountClassificationActive ||
			types.AccountKind(currentKind) != c.ToKind ||
			source != types.KindSourceSystem {
			return store.ErrAccountClassificationConflict
		}
		owner := types.KindSourceOwner
		if target == types.AccountKindCreditCard {
			if _, err := tx.Exec(`UPDATE accounts SET kind = ?, kind_source = ? WHERE id = ? AND user_id = ?`,
				string(target), owner, c.AccountID); err != nil {
				return fmt.Errorf("revert account %s kind: %w", c.AccountID, err)
			}
		} else {
			if _, err := tx.Exec(`UPDATE accounts SET kind = ?, kind_source = ?, statement_closing_day = NULL, statement_closing_day_source = NULL WHERE id = ? AND user_id = ?`,
				string(target), owner, c.AccountID); err != nil {
				return fmt.Errorf("revert account %s kind: %w", c.AccountID, err)
			}
		}
		now := time.Now().Unix()
		if _, err := tx.Exec(`UPDATE account_classifications SET outcome = ?, outcome_kind = ?, outcome_at = ?, outcome_actor = ? WHERE id = ? AND user_id = ?`,
			types.AccountClassificationReverted, string(target), now, actor, c.ID); err != nil {
			return fmt.Errorf("close reverted classification %s: %w", c.ID, err)
		}
		candidate, err := loadModel(tx)
		if err != nil {
			return err
		}
		if candidate == nil || hasValidationErrors(domain.ValidateFinanceWriteChange(candidate)) {
			return store.ErrAccountClassificationInvalid
		}
		c.Outcome = types.AccountClassificationReverted
		c.OutcomeKind = &target
		c.OutcomeAt = &now
		c.OutcomeActor = actor
		result = c
		return markProjectionDirtyTx(tx)
	})
	if err != nil {
		return types.AccountClassification{}, err
	}
	return result, nil
}
