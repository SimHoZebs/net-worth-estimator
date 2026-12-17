package sqlite

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/simhozebs/net-worth-estimator/backend/internal/domain"
	"github.com/simhozebs/net-worth-estimator/backend/internal/store"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

// RowKind identifies an ordered, ID-bearing canonical table for move
// operations. Checkpoints (date-ordered) and payment terms (account-keyed)
// have no move operation.
type RowKind string

const (
	RowAccount     RowKind = "account"
	RowTransaction RowKind = "transaction"
	RowRule        RowKind = "rule"
	RowEvaluation  RowKind = "evaluation"
	RowPreset      RowKind = "preset"
)

// newRowID generates a time-ordered unique row ID.
func newRowID() (string, error) {
	id, err := uuid.NewV7()
	if err != nil {
		return "", fmt.Errorf("generate row id: %w", err)
	}
	return id.String(), nil
}

func utcToday() string { return time.Now().UTC().Format("2006-01-02") }

// claimRowID reserves an ID in the user's registry. A conflict means the
// ID exists in an ID-bearing table in this same user.
func claimRowID(tx *userTx, id, kind string) error {
	if _, err := tx.Exec(`INSERT INTO entity_ids (id, kind, user_id) VALUES (?,?, ?)`, id, kind); err != nil {
		if isUniqueViolation(err) {
			return store.IDConflict(id)
		}
		return fmt.Errorf("claim row id %s: %w", id, err)
	}
	return nil
}

func releaseRowID(tx *userTx, id string) error {
	if _, err := tx.Exec(`DELETE FROM entity_ids WHERE id = ? AND user_id = ?`, id); err != nil {
		return fmt.Errorf("release row id %s: %w", id, err)
	}
	return nil
}

func isUniqueViolation(err error) bool {
	return err != nil && strings.Contains(err.Error(), "UNIQUE constraint failed")
}

func markModelPresent(tx *userTx) error {
	if _, err := tx.Exec(`INSERT INTO model_metadata (id, source_path, document_present, user_id) VALUES (1, '', 1, ?)
		ON CONFLICT(user_id, id) DO UPDATE SET document_present = 1`); err != nil {
		return fmt.Errorf("mark model present: %w", err)
	}
	return nil
}

func accountExists(tx *userTx, id string) (bool, error) {
	var present int
	if err := tx.QueryRow(`SELECT 1 FROM accounts WHERE id = ? AND user_id = ?`, id).Scan(&present); err != nil {
		if err == sql.ErrNoRows {
			return false, nil
		}
		return false, fmt.Errorf("check account %s: %w", id, err)
	}
	return true, nil
}

// orderedIDs loads row IDs in stored order for a move operation.
func orderedIDs(tx *userTx, kind RowKind, evaluationType string) ([]string, error) {
	var query string
	var args []any
	switch kind {
	case RowAccount:
		query = `SELECT id FROM accounts WHERE user_id = ? ORDER BY position`
	case RowTransaction:
		query = `SELECT p.id FROM transactions p LEFT JOIN transaction_sim s ON s.user_id = p.user_id AND s.transaction_id = p.id WHERE p.user_id = ? ORDER BY s.position`
	case RowRule:
		query = `SELECT id FROM recurrence_rules WHERE user_id = ? ORDER BY position`
	case RowEvaluation:
		query = `SELECT instance_id FROM evaluations WHERE type = ? AND user_id = ? ORDER BY position`
		args = append(args, evaluationType)
	case RowPreset:
		query = `SELECT id FROM amount_presets WHERE user_id = ? ORDER BY position`
	default:
		return nil, fmt.Errorf("move unsupported for %q", kind)
	}
	rows, err := tx.Query(query, args...)
	if err != nil {
		return nil, fmt.Errorf("load order for %s: %w", kind, err)
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return ids, rows.Close()
}

func rewritePositions(tx *userTx, kind RowKind, evaluationType string, ids []string) error {
	if len(ids) == 0 {
		return nil
	}
	var idColumn, table, extra string
	var extraArgs []any
	switch kind {
	case RowAccount:
		table, idColumn = "accounts", "id"
	case RowTransaction:
		table, idColumn = "transaction_sim", "transaction_id"
	case RowRule:
		table, idColumn = "recurrence_rules", "id"
	case RowEvaluation:
		table, idColumn, extra, extraArgs = "evaluations", "instance_id", " AND type = ?", []any{evaluationType}
	case RowPreset:
		table, idColumn = "amount_presets", "id"
	default:
		return fmt.Errorf("move unsupported for %q", kind)
	}
	var cases strings.Builder
	args := make([]any, 0, len(ids)*2+len(extraArgs))
	for position, id := range ids {
		if position > 0 {
			cases.WriteString(" ")
		}
		cases.WriteString("WHEN ? THEN ?")
		args = append(args, id, position)
	}
	in := make([]string, len(ids))
	for i, id := range ids {
		in[i] = "?"
		args = append(args, id)
	}
	args = append(args, extraArgs...)
	query := `UPDATE ` + table + ` SET position = CASE ` + idColumn + ` ` + cases.String() + ` END WHERE ` + idColumn + ` IN (` + strings.Join(in, ",") + `)` + extra + ` AND user_id = ?`
	if _, err := tx.Exec(query, args...); err != nil {
		return fmt.Errorf("rewrite positions for %s: %w", kind, err)
	}
	return nil
}

// moveRow positions id immediately before beforeID (or appends when
// beforeID is empty) within one ordered table.
func moveRow(tx *userTx, kind RowKind, evaluationType, id, beforeID string) error {
	ids, err := orderedIDs(tx, kind, evaluationType)
	if err != nil {
		return err
	}
	kept := make([]string, 0, len(ids)+1)
	found, placed := false, beforeID == ""
	for _, existing := range ids {
		if existing == id {
			found = true
			continue
		}
		if existing == beforeID {
			kept = append(kept, id)
			placed = true
		}
		kept = append(kept, existing)
	}
	if !found {
		return store.NotFound(id)
	}
	if beforeID == "" {
		kept = append(kept, id)
	} else if !placed {
		return store.NotFound(beforeID)
	}
	return rewritePositions(tx, kind, evaluationType, kept)
}

func withRowTx(db *userDB, fn func(tx *userTx) error) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := fn(tx); err != nil {
		return err
	}
	if err := markModelPresent(tx); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("row write commit: %w", err)
	}
	logClaimChanges(tx.claimEvents)
	return nil
}

// CreateAccount inserts one owner account. An empty ID gets a UUIDv7.
func insertAccountTx(tx *userTx, account *types.Account) error {
	if err := claimRowID(tx, account.ID, "account"); err != nil {
		return err
	}
	position, err := nextTablePosition(tx, "accounts")
	if err != nil {
		return err
	}
	minBalance := valueOr(account.MinBalance, types.NoFloor)
	maxBalance := valueOr(account.MaxBalance, types.NoCeiling)
	color := nullable(account.Color)
	// Manual creation is always owner provenance: force it regardless of
	// any authored value, so an import document cannot forge "system"
	// (which would claim a classification log that does not exist). Sync
	// provisioning never reaches this helper (EnsureLinkedAccount writes
	// system provenance itself), so nothing legitimate needs system here.
	kindSource := any(types.KindSourceOwner)
	if _, err := tx.Exec(
		`INSERT INTO accounts (id, position, name, kind, min_balance, max_balance, color, display_basis, statement_closing_day, statement_closing_day_source, kind_source, enabled, user_id) VALUES (?,?,?,?,?,?,?,?,?,?,?,?, ?)`,
		account.ID, position, account.Name, string(account.Kind), minBalance, maxBalance, color, string(types.NormalizeDisplayBasis(account.DisplayBasis)), nullable(account.StatementClosingDay), nullable(account.StatementClosingDaySource), kindSource, boolToInt(account.Enabled),
	); err != nil {
		return fmt.Errorf("insert account %s: %w", account.ID, err)
	}
	return nil
}

func updateAccountTx(tx *userTx, account *types.Account) error {
	var position int
	var storedKind string
	var storedKindSource sql.NullString
	if err := tx.QueryRow(`SELECT position, kind, kind_source FROM accounts WHERE id = ? AND user_id = ?`, account.ID).Scan(&position, &storedKind, &storedKindSource); err != nil {
		if err == sql.ErrNoRows {
			return store.NotFound(account.ID)
		}
		return fmt.Errorf("read account %s: %w", account.ID, err)
	}
	// Kind provenance is server-owned: a write that changes the kind hands
	// provenance to the owner, and a write resubmitting the same kind
	// preserves the stored provenance (the editor sends the whole model,
	// so a rename must never flip a system classification to owner).
	kindChanged := account.Kind != types.AccountKind(storedKind)
	if kindChanged {
		owner := types.KindSourceOwner
		account.KindSource = &owner
	} else if storedKindSource.Valid {
		source := storedKindSource.String
		account.KindSource = &source
	} else {
		account.KindSource = nil
	}
	minBalance := valueOr(account.MinBalance, types.NoFloor)
	maxBalance := valueOr(account.MaxBalance, types.NoCeiling)
	color := nullable(account.Color)
	if _, err := tx.Exec(
		`UPDATE accounts SET name = ?, kind = ?, min_balance = ?, max_balance = ?, color = ?, display_basis = ?, statement_closing_day = ?, statement_closing_day_source = ?, kind_source = ?, enabled = ? WHERE id = ? AND user_id = ?`,
		account.Name, string(account.Kind), minBalance, maxBalance, color, string(types.NormalizeDisplayBasis(account.DisplayBasis)), nullable(account.StatementClosingDay), nullable(account.StatementClosingDaySource), nullable(account.KindSource), boolToInt(account.Enabled), account.ID,
	); err != nil {
		return fmt.Errorf("update account %s: %w", account.ID, err)
	}
	// An owner kind change away from a system classification closes the
	// latest active classification as corrected in the same transaction.
	if kindChanged && storedKindSource.Valid && storedKindSource.String == types.KindSourceSystem {
		if err := closeLatestActiveClassificationTx(tx, account.ID, types.AccountClassificationCorrected, account.Kind, "owner"); err != nil {
			return err
		}
	}
	return nil
}

// upsertCheckpointTx writes one owner checkpoint by account/instant.
// An owner write wins over a sync-owned row on the same instant key.
func upsertCheckpointTx(tx *userTx, checkpoint types.Checkpoint) error {
	position, err := nextTablePosition(tx, "checkpoints")
	if err != nil {
		return err
	}
	id, err := nextCheckpointIDTx(tx)
	if err != nil {
		return err
	}
	result, err := tx.Exec(
		`INSERT INTO checkpoints (position, model_account_id, balance, source, provider, observed_at, id, user_id) VALUES (?,?,?,?,?,?,?, ?)
		 ON CONFLICT(user_id, model_account_id, observed_at) DO UPDATE SET balance = excluded.balance, source = excluded.source, provider = ''`,
		position, checkpoint.AccountID, checkpoint.Balance, store.SourceUser, "", checkpoint.ObservedAt, id,
	)
	if err != nil {
		return fmt.Errorf("save checkpoint %s %d: %w", checkpoint.AccountID, checkpoint.ObservedAt, err)
	}
	_ = result
	// An owner observation replaces the bank observation at this instant.
	// Available balance is bank evidence and must not survive as stale data.
	if _, err := upsertAvailableBalanceTx(tx, checkpoint.AccountID, checkpoint.ObservedAt, nil); err != nil {
		return fmt.Errorf("clear available balance %s %d: %w", checkpoint.AccountID, checkpoint.ObservedAt, err)
	}
	return nil
}

// CreateAccount inserts one owner account. An empty ID gets a UUIDv7.
// Account writes dirty from projection start: a new account changes the
// model even with no balance, so it marks dirty as the last step of its
// transaction like UpdateAccount — a clean projection published before
// the create must never be served after it.
func (s *sqliteStore) CreateAccount(account types.Account) (types.Account, error) {
	if account.ID == "" {
		id, err := newRowID()
		if err != nil {
			return types.Account{}, err
		}
		account.ID = id
	}
	account.DisplayBasis = types.NormalizeDisplayBasis(account.DisplayBasis)
	if account.Display == nil {
		account.Display = types.PassthroughDisplay(account.ID, account.Name)
	}
	err := withRowTx(s.db, func(tx *userTx) error {
		if err := createAccountTx(tx, account); err != nil {
			return err
		}
		return markProjectionDirtyTx(tx)
	})
	if err != nil {
		return types.Account{}, err
	}
	return account, nil
}

// createAccountTx inserts one account and its display inside an open
// transaction. It never marks the projection dirty; callers that dirty
// do so inside their own transaction after this succeeds.
func createAccountTx(tx *userTx, account types.Account) error {
	account.DisplayBasis = types.NormalizeDisplayBasis(account.DisplayBasis)
	if account.Display == nil {
		account.Display = types.PassthroughDisplay(account.ID, account.Name)
	}
	if err := insertAccountTx(tx, &account); err != nil {
		return err
	}
	return saveAccountDisplay(tx, account)
}

// updateAccountWithDisplayTx updates one account row and its display
// inside an open transaction, following the public UpdateAccount rules.
func updateAccountWithDisplayTx(tx *userTx, account types.Account) error {
	if err := updateAccountTx(tx, &account); err != nil {
		return err
	}
	if account.Display != nil {
		return saveAccountDisplay(tx, account)
	}
	grouped, err := existingDisplayIsGrouped(tx, account.ID)
	if err != nil {
		return err
	}
	if grouped {
		return nil
	}
	claimed, err := accountClaimedByGroupedDisplay(tx, account.ID)
	if err != nil {
		return err
	}
	if claimed {
		// A loan component (interest account) carries no display row of
		// its own; a synthesized passthrough would break loan validation.
		// Delete any stale row (for example one synthesized by an older
		// import) so the next validated read heals. The reviewed-import
		// target resolves this from the candidate model up front; this
		// scan covers the generic writer.
		return saveAccountDisplay(tx, account)
	}
	return savePassthroughDisplayTx(tx, account.ID, account.Name)
}

// CreateAccountWithBalance creates one account and records its opening
// balance observation in the same transaction: a caller that only wants
// "an account with this balance" never sees a half-written pair.
func (s *sqliteStore) CreateAccountWithBalance(account types.Account, balance *float64, observedAt int64) (types.Account, error) {
	if account.ID == "" {
		id, err := newRowID()
		if err != nil {
			return types.Account{}, err
		}
		account.ID = id
	}
	account.DisplayBasis = types.NormalizeDisplayBasis(account.DisplayBasis)
	if account.Display == nil {
		account.Display = types.PassthroughDisplay(account.ID, account.Name)
	}
	err := withRowTx(s.db, func(tx *userTx) error {
		if err := createAccountTx(tx, account); err != nil {
			return err
		}
		if balance != nil {
			if err := upsertCheckpointTx(tx, types.Checkpoint{AccountID: account.ID, Balance: *balance, Source: store.SourceUser, ObservedAt: observedAt}); err != nil {
				return err
			}
		}
		// The account itself changes the model even when no balance was
		// given, so the nil-balance branch dirties too, as the last step.
		return markProjectionDirtyTx(tx)
	})
	if err != nil {
		return types.Account{}, err
	}
	return account, nil
}

// Account writes dirty from projection start: bounds, kind, and enabled gate
// every projected event, and edits carry no date to scope a suffix.
func (s *sqliteStore) UpdateAccount(account types.Account) (types.Account, error) {
	if account.ID == "" {
		return types.Account{}, store.NotFound("")
	}
	account.DisplayBasis = types.NormalizeDisplayBasis(account.DisplayBasis)
	if err := withRowTx(s.db, func(tx *userTx) error {
		if err := updateAccountWithDisplayTx(tx, account); err != nil {
			return err
		}
		return markProjectionDirtyTx(tx)
	}); err != nil {
		return types.Account{}, err
	}
	if account.Display == nil {
		account.Display = types.PassthroughDisplay(account.ID, account.Name)
	}
	return account, nil
}

// UpdateAccountWithBalance replaces one account and, when a balance is
// given, records the balance observation in the same transaction.
func (s *sqliteStore) UpdateAccountWithBalance(account types.Account, balance *float64, observedAt int64) (types.Account, error) {
	if account.ID == "" {
		return types.Account{}, store.NotFound("")
	}
	account.DisplayBasis = types.NormalizeDisplayBasis(account.DisplayBasis)
	if err := withRowTx(s.db, func(tx *userTx) error {
		if err := updateAccountWithDisplayTx(tx, account); err != nil {
			return err
		}
		if balance != nil {
			if err := upsertCheckpointTx(tx, types.Checkpoint{AccountID: account.ID, Balance: *balance, Source: store.SourceUser, ObservedAt: observedAt}); err != nil {
				return err
			}
		}
		return markProjectionDirtyTx(tx)
	}); err != nil {
		return types.Account{}, err
	}
	if account.Display == nil {
		account.Display = types.PassthroughDisplay(account.ID, account.Name)
	}
	return account, nil
}

// MoveAccount positions one account before another (or appends).
func (s *sqliteStore) MoveAccount(id, beforeID string) error {
	return withRowTx(s.db, func(tx *userTx) error {
		return moveRow(tx, RowAccount, "", id, beforeID)
	})
}

// CreateSchedule inserts one recurrence rule. Empty IDs get a UUIDv7.
func (s *sqliteStore) CreateSchedule(rule types.Schedule) (types.Schedule, error) {
	if rule.ID == "" {
		id, err := newRowID()
		if err != nil {
			return types.Schedule{}, err
		}
		rule.ID = id
	}
	err := withRowTx(s.db, func(tx *userTx) error {
		if err := createScheduleTx(tx, rule); err != nil {
			return err
		}
		return markProjectionDirtyTx(tx)
	})
	if err != nil {
		return types.Schedule{}, err
	}
	return rule, nil
}

// createScheduleTx claims and inserts one recurrence rule inside an open
// transaction. It never marks the projection dirty; callers that dirty
// do so inside their own transaction after this succeeds.
func createScheduleTx(tx *userTx, rule types.Schedule) error {
	if err := claimRowID(tx, rule.ID, "rule"); err != nil {
		return err
	}
	position, err := nextTablePosition(tx, "recurrence_rules")
	if err != nil {
		return err
	}
	return insertRule(tx, position, &rule)
}

// UpdateSchedule replaces one recurrence rule by ID.
func (s *sqliteStore) UpdateSchedule(rule types.Schedule) (types.Schedule, error) {
	if rule.ID == "" {
		return types.Schedule{}, store.NotFound("")
	}
	err := withRowTx(s.db, func(tx *userTx) error {
		if err := replaceRuleTx(tx, &rule); err != nil {
			return err
		}
		return markProjectionDirtyTx(tx)
	})
	if err != nil {
		return types.Schedule{}, err
	}
	return rule, nil
}

// replaceRuleTx replaces one recurrence rule row by ID inside an open
// transaction, keeping its position. Reused by UpdateSchedule and by
// pattern-link writes that adjust a rule in the same write as claims.
func replaceRuleTx(tx *userTx, rule *types.Schedule) error {
	var position int
	if err := tx.QueryRow(`SELECT position FROM recurrence_rules WHERE id = ? AND user_id = ?`, rule.ID).Scan(&position); err != nil {
		if err == sql.ErrNoRows {
			return store.NotFound(rule.ID)
		}
		return fmt.Errorf("read rule %s: %w", rule.ID, err)
	}
	if _, err := tx.Exec(`DELETE FROM recurrence_rules WHERE id = ? AND user_id = ?`, rule.ID); err != nil {
		return fmt.Errorf("replace rule %s: %w", rule.ID, err)
	}
	return insertRule(tx, position, rule)
}

// DeleteSchedule removes one recurrence rule.
func (s *sqliteStore) DeleteSchedule(id string) error {
	return withRowTx(s.db, func(tx *userTx) error {
		if err := deleteRuleTx(tx, "schedule_delete", id); err != nil {
			return err
		}
		return markProjectionDirtyTx(tx)
	})
}

// MoveSchedule positions one rule before another (or appends).
func (s *sqliteStore) MoveSchedule(id, beforeID string) error {
	return withRowTx(s.db, func(tx *userTx) error {
		if err := moveRow(tx, RowRule, "", id, beforeID); err != nil {
			return err
		}
		return markProjectionDirtyTx(tx)
	})
}

// SaveCheckpoint upserts one owner checkpoint by account/instant. An owner
// write wins over a sync-owned row on the same instant key.
func (s *sqliteStore) SaveCheckpoint(checkpoint types.Checkpoint) (types.Checkpoint, error) {
	checkpoint.Source = store.SourceUser
	err := withRowTx(s.db, func(tx *userTx) error {
		if err := upsertCheckpointTx(tx, checkpoint); err != nil {
			return err
		}
		return markProjectionDirtyTx(tx)
	})
	if err != nil {
		return types.Checkpoint{}, err
	}
	return checkpoint, nil
}

// DeleteCheckpointAt removes the single checkpoint row for one
// account/instant, regardless of owner. A deleted sync row returns on
// the next sync.
func (s *sqliteStore) DeleteCheckpointAt(accountID string, observedAt int64) error {
	return withRowTx(s.db, func(tx *userTx) error {
		if err := deleteCheckpoints(tx, accountID, observedAt); err != nil {
			return err
		}
		return markProjectionDirtyTx(tx)
	})
}

func deleteCheckpoints(tx *userTx, accountID string, observedAt int64) error {
	if _, err := tx.Exec(`DELETE FROM checkpoint_available_balances WHERE model_account_id = ? AND observed_at = ? AND user_id = ?`, accountID, observedAt); err != nil {
		return fmt.Errorf("delete available balance %s %d: %w", accountID, observedAt, err)
	}
	result, err := tx.Exec(`DELETE FROM checkpoints WHERE model_account_id = ? AND observed_at = ? AND user_id = ?`, accountID, observedAt)
	if err != nil {
		return fmt.Errorf("delete checkpoint %s %d: %w", accountID, observedAt, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		return store.NotFound(fmt.Sprintf("%s/%d", accountID, observedAt))
	}
	return nil
}

// validEvaluationType asks the domain registry, the single kind authority,
// instead of a hand-kept set built from the type order.
func validEvaluationType(evalType string) bool {
	_, ok := domain.RegisteredEvaluationDefinition(evalType)
	return ok
}

// CreateEvaluation inserts one evaluation instance. Empty instance IDs
// get a UUIDv7. Instance IDs share the plan's registry.
func (s *sqliteStore) CreateEvaluation(item store.EvaluationUpdate) (store.EvaluationUpdate, error) {
	if !validEvaluationType(item.Type) {
		return store.EvaluationUpdate{}, fmt.Errorf("unknown evaluation type %q", item.Type)
	}
	if item.InstanceID == "" {
		id, err := newRowID()
		if err != nil {
			return store.EvaluationUpdate{}, err
		}
		item.InstanceID = id
	}
	if item.Config == nil {
		item.Config = map[string]any{}
	}
	err := withRowTx(s.db, func(tx *userTx) error {
		return createEvaluationTx(tx, item)
	})
	if err != nil {
		return store.EvaluationUpdate{}, err
	}
	return item, nil
}

// createEvaluationTx claims and inserts one evaluation inside an open
// transaction. Evaluations deliberately do not dirty the projection.
func createEvaluationTx(tx *userTx, item store.EvaluationUpdate) error {
	if err := claimRowID(tx, item.InstanceID, "evaluation"); err != nil {
		return err
	}
	var position int
	if err := tx.QueryRow(`SELECT COALESCE(MAX(position), -1) + 1 FROM evaluations WHERE type = ? AND user_id = ?`, item.Type).Scan(&position); err != nil {
		return fmt.Errorf("next evaluation position: %w", err)
	}
	return saveEvaluationTable(tx, item.Type, []evaluationRow{{
		instanceID: item.InstanceID, position: position, name: item.Name, enabled: item.Enabled, configValue: item.Config,
	}})
}

// UpdateEvaluation replaces one evaluation instance. The instance ID is
// immutable; a type change deletes the old row and inserts the new type
// in the single evaluations table in one transaction. Pins key on the
// instance ID, so a moved evaluation keeps its pin.
func (s *sqliteStore) UpdateEvaluation(item store.EvaluationUpdate) (store.EvaluationUpdate, error) {
	if item.InstanceID == "" {
		return store.EvaluationUpdate{}, store.NotFound("")
	}
	if item.Config == nil {
		item.Config = map[string]any{}
	}
	err := withRowTx(s.db, func(tx *userTx) error {
		return updateEvaluationTx(tx, item)
	})
	if err != nil {
		return store.EvaluationUpdate{}, err
	}
	if item.Type == "" {
		var storedType string
		if err := s.db.QueryRow(`SELECT type FROM evaluations WHERE instance_id = ? AND user_id = ?`, item.InstanceID).Scan(&storedType); err != nil {
			return store.EvaluationUpdate{}, err
		}
		item.Type = storedType
	}
	return item, nil
}

// updateEvaluationTx replaces one evaluation inside an open transaction.
func updateEvaluationTx(tx *userTx, item store.EvaluationUpdate) error {
	var position int
	var storedType string
	if err := tx.QueryRow(`SELECT type, position FROM evaluations WHERE instance_id = ? AND user_id = ?`, item.InstanceID).Scan(&storedType, &position); err != nil {
		if err == sql.ErrNoRows {
			return store.NotFound(item.InstanceID)
		}
		return fmt.Errorf("read evaluation %s: %w", item.InstanceID, err)
	}
	if item.Type != "" && item.Type != storedType {
		if !validEvaluationType(item.Type) {
			return fmt.Errorf("unknown evaluation type %q", item.Type)
		}
		// The pin keys on the instance ID, but the row delete cascades
		// it away: capture and restore it so a move keeps the pin.
		type pinnedRow struct {
			id       string
			position int
		}
		var pinned []pinnedRow
		pinRows, err := tx.Query(`SELECT instance_id, position FROM pinned_evaluations WHERE instance_id = ? AND user_id = ?`, item.InstanceID)
		if err != nil {
			return fmt.Errorf("read pin %s: %w", item.InstanceID, err)
		}
		for pinRows.Next() {
			var row pinnedRow
			if err := pinRows.Scan(&row.id, &row.position); err != nil {
				pinRows.Close()
				return fmt.Errorf("scan pin %s: %w", item.InstanceID, err)
			}
			pinned = append(pinned, row)
		}
		pinRows.Close()
		if err := pinRows.Err(); err != nil {
			return fmt.Errorf("read pins %s: %w", item.InstanceID, err)
		}
		if _, err := tx.Exec(`DELETE FROM evaluations WHERE instance_id = ? AND user_id = ?`, item.InstanceID); err != nil {
			return fmt.Errorf("move evaluation %s: %w", item.InstanceID, err)
		}
		var moved int
		if err := tx.QueryRow(`SELECT COALESCE(MAX(position), -1) + 1 FROM evaluations WHERE type = ? AND user_id = ?`, item.Type).Scan(&moved); err != nil {
			return fmt.Errorf("next evaluation position: %w", err)
		}
		if err := saveEvaluationTable(tx, item.Type, []evaluationRow{{
			instanceID: item.InstanceID, position: moved, name: item.Name, enabled: item.Enabled, configValue: item.Config,
		}}); err != nil {
			return err
		}
		for _, pin := range pinned {
			if _, err := tx.Exec(`INSERT INTO pinned_evaluations (instance_id, position, user_id) VALUES (?,?, ?)`, pin.id, pin.position); err != nil {
				return fmt.Errorf("restore pin %s: %w", pin.id, err)
			}
		}
		return nil
	}
	configJSON, err := json.Marshal(item.Config)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(
		`UPDATE evaluations SET name = ?, enabled = ?, config_json = ? WHERE instance_id = ? AND user_id = ?`,
		item.Name, boolToInt(item.Enabled), configJSON, item.InstanceID,
	); err != nil {
		return fmt.Errorf("update evaluation %s: %w", item.InstanceID, err)
	}
	return nil
}

// DeleteEvaluation removes one evaluation instance. Its pin, if any,
// is dropped in the same transaction so pins never dangle.
func (s *sqliteStore) DeleteEvaluation(instanceID string) error {
	return withRowTx(s.db, func(tx *userTx) error {
		return deleteEvaluationTx(tx, instanceID)
	})
}

// deleteEvaluationTx deletes one evaluation and its pin inside an open
// transaction. Evaluations deliberately do not dirty the projection.
func deleteEvaluationTx(tx *userTx, instanceID string) error {
	result, err := tx.Exec(`DELETE FROM evaluations WHERE instance_id = ? AND user_id = ?`, instanceID)
	if err != nil {
		return fmt.Errorf("delete evaluation %s: %w", instanceID, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		return store.NotFound(instanceID)
	}
	if _, err := tx.Exec(`DELETE FROM pinned_evaluations WHERE instance_id = ? AND user_id = ?`, instanceID); err != nil {
		return fmt.Errorf("unpin evaluation %s: %w", instanceID, err)
	}
	return releaseRowID(tx, instanceID)
}

// MoveEvaluation positions one instance before another within its type.
func (s *sqliteStore) MoveEvaluation(evalType, instanceID, beforeID string) error {
	if !validEvaluationType(evalType) {
		return fmt.Errorf("unknown evaluation type %q", evalType)
	}
	return withRowTx(s.db, func(tx *userTx) error {
		return moveRow(tx, RowEvaluation, evalType, instanceID, beforeID)
	})
}

// SavePaymentTerms upserts the terms row for one account.
func (s *sqliteStore) SavePaymentTerms(terms types.PaymentTerms) (types.PaymentTerms, error) {
	err := withRowTx(s.db, func(tx *userTx) error {
		position, err := nextTablePosition(tx, "payment_terms")
		if err != nil {
			return err
		}
		minimumPercent := nullable(terms.MinimumPercent)
		if _, err := tx.Exec(
			`INSERT INTO payment_terms (model_account_id, position, minimum_fixed, minimum_percent, due_day, user_id) VALUES (?,?,?,?,?, ?)
			 ON CONFLICT(user_id, model_account_id) DO UPDATE SET minimum_fixed = excluded.minimum_fixed, minimum_percent = excluded.minimum_percent,
			 due_day = excluded.due_day`,
			terms.AccountID, position, terms.MinimumFixed, minimumPercent, terms.DueDay,
		); err != nil {
			return fmt.Errorf("save payment terms %s: %w", terms.AccountID, err)
		}
		return markProjectionDirtyTx(tx)
	})
	if err != nil {
		return types.PaymentTerms{}, err
	}
	return terms, nil
}

// DeletePaymentTerms removes the terms row for one account.
func (s *sqliteStore) DeletePaymentTerms(accountID string) error {
	return withRowTx(s.db, func(tx *userTx) error {
		result, err := tx.Exec(`DELETE FROM payment_terms WHERE model_account_id = ? AND user_id = ?`, accountID)
		if err != nil {
			return fmt.Errorf("delete payment terms %s: %w", accountID, err)
		}
		affected, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if affected == 0 {
			return store.NotFound(accountID)
		}
		return markProjectionDirtyTx(tx)
	})
}

// ListAccountLinks returns all bridge-to-model bindings.
func (s *sqliteStore) ListAccountLinks() ([]store.AccountLink, error) {
	rows, err := s.db.Query(`SELECT bridge_account_id, model_account_id, bridge_name, institution, currency, origin, last_seen_at FROM account_links WHERE user_id = ? ORDER BY bridge_account_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	links := []store.AccountLink{}
	for rows.Next() {
		var link store.AccountLink
		if err := rows.Scan(&link.BridgeAccountID, &link.ModelAccountID, &link.BridgeName, &link.Institution, &link.Currency, &link.Origin, &link.LastSeenAt); err != nil {
			return nil, err
		}
		links = append(links, link)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return links, rows.Close()
}

// SaveAccountLink creates or replaces the binding for one bridge
// account. The model account must exist; use EnsureLinkedAccount to
// provision one first.
func (s *sqliteStore) SaveAccountLink(link store.AccountLink) (store.AccountLink, error) {
	if link.BridgeAccountID == "" {
		return store.AccountLink{}, fmt.Errorf("bridge account id is required")
	}
	if link.Origin == "" {
		link.Origin = store.LinkOriginManual
	}
	if link.Origin != store.LinkOriginManual && link.Origin != store.LinkOriginAuto {
		return store.AccountLink{}, fmt.Errorf("unknown link origin %q", link.Origin)
	}
	err := withRowTx(s.db, func(tx *userTx) error {
		exists, err := accountExists(tx, link.ModelAccountID)
		if err != nil {
			return err
		}
		if !exists {
			return store.AccountMissing(link.ModelAccountID)
		}
		if _, err := tx.Exec(
			`INSERT INTO account_links (bridge_account_id, model_account_id, bridge_name, institution, currency, origin, last_seen_at, user_id) VALUES (?,?,?,?,?,?,?, ?)
			 ON CONFLICT(user_id, bridge_account_id) DO UPDATE SET model_account_id = excluded.model_account_id, bridge_name = excluded.bridge_name,
			 institution = excluded.institution, currency = excluded.currency, origin = excluded.origin, last_seen_at = excluded.last_seen_at`,
			link.BridgeAccountID, link.ModelAccountID, link.BridgeName, link.Institution, link.Currency, link.Origin, link.LastSeenAt,
		); err != nil {
			if isUniqueViolation(err) {
				return store.IDConflict(link.ModelAccountID)
			}
			return fmt.Errorf("save account link %s: %w", link.BridgeAccountID, err)
		}
		return nil
	})
	if err != nil {
		return store.AccountLink{}, err
	}
	return link, nil
}

// DeleteAccountLink removes one binding. Data stays; the bridge account
// simply stops resolving until relinked.
func (s *sqliteStore) DeleteAccountLink(bridgeAccountID string) error {
	return withRowTx(s.db, func(tx *userTx) error {
		result, err := tx.Exec(`DELETE FROM account_links WHERE bridge_account_id = ? AND user_id = ?`, bridgeAccountID)
		if err != nil {
			return fmt.Errorf("delete account link %s: %w", bridgeAccountID, err)
		}
		affected, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if affected == 0 {
			return store.NotFound(bridgeAccountID)
		}
		return nil
	})
}

// EnsureLinkedAccount resolves a bridge account to a model account,
// provisioning both the account and an auto link when unknown. It runs
// inside the caller's sync transaction so errors roll everything back.
// A newly provisioned account is created with the caller's inferred
// kind (see accountkind.InferAccountKind); an existing linked account
// keeps its kind, and user edits stay authoritative. kind applies only
// when provisioning a new account.
func EnsureLinkedAccount(tx *userTx, bridgeAccountID, bridgeName, institution, currency string, kind types.AccountKind) (string, bool, error) {
	var modelAccountID string
	if err := tx.QueryRow(`SELECT model_account_id FROM account_links WHERE bridge_account_id = ? AND user_id = ?`, bridgeAccountID).Scan(&modelAccountID); err == nil {
		if _, err := tx.Exec(
			`UPDATE account_links SET bridge_name = ?, institution = CASE WHEN ? = '' THEN institution ELSE ? END, currency = ?, last_seen_at = ? WHERE bridge_account_id = ? AND user_id = ?`,
			bridgeName, institution, institution, currency, utcToday(), bridgeAccountID,
		); err != nil {
			return "", false, fmt.Errorf("touch account link %s: %w", bridgeAccountID, err)
		}
		return modelAccountID, false, nil
	} else if err != sql.ErrNoRows {
		return "", false, fmt.Errorf("read account link %s: %w", bridgeAccountID, err)
	}
	id, err := newRowID()
	if err != nil {
		return "", false, err
	}
	if err := claimRowID(tx, id, "account"); err != nil {
		return "", false, err
	}
	position, err := nextTablePosition(tx, "accounts")
	if err != nil {
		return "", false, err
	}
	name := bridgeName
	if strings.TrimSpace(name) == "" {
		name = "Synced account"
	}
	if _, err := tx.Exec(
		`INSERT INTO accounts (id, position, name, kind, min_balance, max_balance, color, display_basis, statement_closing_day, statement_closing_day_source, kind_source, enabled, user_id) VALUES (?,?,?,?,?,?,?,?,?,?,?,?, ?)`,
		id, position, name, string(kind), types.NoFloor, types.NoCeiling, nil, string(types.DisplayBasisAvailable), nil, nil, types.KindSourceSystem, 1,
	); err != nil {
		return "", false, fmt.Errorf("provision account for %s: %w", bridgeAccountID, err)
	}
	if err := savePassthroughDisplayTx(tx, id, name); err != nil {
		return "", false, fmt.Errorf("provision display for %s: %w", bridgeAccountID, err)
	}
	if _, err := tx.Exec(
		`INSERT INTO account_links (bridge_account_id, model_account_id, bridge_name, institution, currency, origin, last_seen_at, user_id) VALUES (?,?,?,?,?,?,?, ?)`,
		bridgeAccountID, id, bridgeName, institution, currency, store.LinkOriginAuto, utcToday(),
	); err != nil {
		return "", false, fmt.Errorf("link provisioned account %s: %w", bridgeAccountID, err)
	}
	return id, true, nil
}

// TouchAccountLink refreshes the snapshot and last-seen date.
func TouchAccountLink(tx *userTx, bridgeAccountID, bridgeName, institution, currency string) error {
	if _, err := tx.Exec(
		`UPDATE account_links SET bridge_name = ?, institution = CASE WHEN ? = '' THEN institution ELSE ? END, currency = ?, last_seen_at = ? WHERE bridge_account_id = ? AND user_id = ?`,
		bridgeName, institution, institution, currency, utcToday(), bridgeAccountID,
	); err != nil {
		return fmt.Errorf("touch account link %s: %w", bridgeAccountID, err)
	}
	return nil
}
