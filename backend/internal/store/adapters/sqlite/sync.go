package sqlite

import (
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/simhozebs/net-worth-estimator/backend/internal/accountkind"
	"github.com/simhozebs/net-worth-estimator/backend/internal/store"
	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

// nextTablePosition returns MAX(position)+1 for a position-ordered table, or
// 0 when empty. One position-management helper shared by the sync apply and
// model re-merge paths. Transaction display order lives in transaction_sim, so a
// "transactions" request resolves to that satellite.
// nextCheckpointIDTx returns the next per-user checkpoints.id; checkpoints
// keys on (user_id, id), so ids are assigned per user inside the caller's
// transaction. It runs as its own SELECT so the insert keeps ?
// textually last.
func nextCheckpointIDTx(tx *userTx) (int64, error) {
	var next int64
	if err := tx.QueryRow(`SELECT COALESCE(MAX(id), 0) + 1 FROM checkpoints WHERE user_id = ?`).Scan(&next); err != nil {
		return 0, fmt.Errorf("next checkpoint id: %w", err)
	}
	return next, nil
}

func nextTablePosition(tx *userTx, table string) (int, error) {
	if table == "transactions" {
		table = "transaction_sim"
	}
	var maxPosition sql.NullInt64
	if err := tx.QueryRow(`SELECT MAX(position) FROM ` + table + ` WHERE user_id = ?`).Scan(&maxPosition); err != nil {
		return 0, fmt.Errorf("next %s position: %w", table, err)
	}
	if maxPosition.Valid {
		return int(maxPosition.Int64) + 1, nil
	}
	return 0, nil
}

// remergeCheckpoints writes owner checkpoints then re-merges sync-owned rows.
// Incoming owner checkpoints win key collisions, so owners always keep an
// override path. The key carries the exact instant: several observations
// per account/day survive, and an owner row wins only at its own instant.
// syncedCheckpoint is a sync-owned checkpoint with its bridge provider.
// Provider stays store-internal: the wire Checkpoint carries authorship,
// and sync plumbing (sync keys, provider routing) never enters owner payloads.
type syncedCheckpoint struct {
	types.Checkpoint
	Provider string
}

func remergeCheckpoints(tx *userTx, incoming []types.Checkpoint, synced []syncedCheckpoint, startPosition int) (int, error) {
	incomingKeys := make(map[string]struct{}, len(incoming))
	for _, checkpoint := range incoming {
		incomingKeys[store.CheckpointMergeKey(checkpoint.AccountID, checkpoint.ObservedAt)] = struct{}{}
	}
	syncedByKey := make(map[string]syncedCheckpoint, len(synced))
	for _, checkpoint := range synced {
		syncedByKey[store.CheckpointMergeKey(checkpoint.AccountID, checkpoint.ObservedAt)] = checkpoint
	}
	position := startPosition
	untouchedSyncKeys := make(map[string]struct{})
	for _, checkpoint := range incoming {
		key := store.CheckpointMergeKey(checkpoint.AccountID, checkpoint.ObservedAt)
		if synced, ok := syncedByKey[key]; ok && synced.Balance == checkpoint.Balance && equalFloatPtr(synced.AvailableBalance, checkpoint.AvailableBalance) {
			// Byte-identical round-trip of a sync row: leave it sync-owned.
			untouchedSyncKeys[key] = struct{}{}
			continue
		}
		id, err := nextCheckpointIDTx(tx)
		if err != nil {
			return 0, fmt.Errorf("insert checkpoint: %w", err)
		}
		if _, err := tx.Exec(
			`INSERT INTO checkpoints (position, model_account_id, balance, source, observed_at, id, user_id) VALUES (?,?,?,?,?,?, ?)`,
			position, checkpoint.AccountID, checkpoint.Balance, store.SourceUser, checkpoint.ObservedAt, id,
		); err != nil {
			return 0, fmt.Errorf("insert checkpoint: %w", err)
		}
		if _, err := upsertAvailableBalanceTx(tx, checkpoint.AccountID, checkpoint.ObservedAt, nil); err != nil {
			return 0, fmt.Errorf("clear available balance: %w", err)
		}
		position++
	}
	for _, checkpoint := range synced {
		key := store.CheckpointMergeKey(checkpoint.AccountID, checkpoint.ObservedAt)
		if _, present := incomingKeys[key]; present {
			if _, untouched := untouchedSyncKeys[key]; !untouched {
				continue
			}
		}
		id, err := nextCheckpointIDTx(tx)
		if err != nil {
			return 0, fmt.Errorf("re-merge synced checkpoint: %w", err)
		}
		if _, err := tx.Exec(
			`INSERT INTO checkpoints (position, model_account_id, balance, source, provider, observed_at, id, user_id) VALUES (?,?,?,?,?,?,?, ?)`,
			position, checkpoint.AccountID, checkpoint.Balance, checkpoint.Source, checkpoint.Provider, checkpoint.ObservedAt, id,
		); err != nil {
			return 0, fmt.Errorf("re-merge synced checkpoint: %w", err)
		}
		if _, err := upsertAvailableBalanceTx(tx, checkpoint.AccountID, checkpoint.ObservedAt, checkpoint.AvailableBalance); err != nil {
			return 0, fmt.Errorf("re-merge available balance: %w", err)
		}
		position++
	}
	return position, nil
}

func equalFloatPtr(left, right *float64) bool {
	if left == nil || right == nil {
		return left == nil && right == nil
	}
	return *left == *right
}

// remergeTransactions writes owner transactions, then restores authoritative sync rows.
// Execution orders allocate once per batch instead of one MAX query per row.
func remergeTransactions(tx *userTx, incoming []types.Transaction, synced []types.Transaction, startPosition int) (int, error) {
	position := startPosition
	syncedIDs := make(map[string]bool, len(synced))
	for _, transaction := range synced {
		syncedIDs[transaction.ID] = true
	}
	var nextOrder int64
	if err := tx.QueryRow(`SELECT COALESCE(MAX(execution_order), 0) FROM transaction_sim WHERE user_id = ?`).Scan(&nextOrder); err != nil {
		return 0, fmt.Errorf("read max execution order: %w", err)
	}
	nextOrder++
	allocate := func(transaction *types.Transaction) {
		if transaction.ExecutionOrder == 0 {
			transaction.ExecutionOrder = nextOrder
			nextOrder++
		}
	}
	for i := range incoming {
		if syncedIDs[incoming[i].ID] {
			continue
		}
		allocate(&incoming[i])
		if err := insertTransaction(tx, position, &incoming[i], store.SourceUser, "model_import"); err != nil {
			return 0, err
		}
		position++
	}
	for i := range synced {
		allocate(&synced[i])
		if err := insertTransaction(tx, position, &synced[i], synced[i].Source, "sync_insert"); err != nil {
			return 0, fmt.Errorf("re-merge synced transaction: %w", err)
		}
		position++
	}
	return position, nil
}

func loadSyncedCheckpoints(tx *userTx) ([]syncedCheckpoint, error) {
	// Any non-user source is sync-owned. The source is one bank category
	// and the provider column names the supplying bridge, so metrics and
	// debugging can tell bank-data origins apart; the lifecycle treats
	// them uniformly.
	query := `SELECT c.model_account_id, c.balance, c.source, c.provider, c.observed_at, a.available_balance
		FROM checkpoints c LEFT JOIN checkpoint_available_balances a
		ON a.user_id = c.user_id AND a.model_account_id = c.model_account_id AND a.observed_at = c.observed_at
		WHERE c.source != ? AND c.user_id = ? ORDER BY c.position`
	rows, err := tx.Query(query, store.SourceUser)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var checkpoints []syncedCheckpoint
	for rows.Next() {
		var checkpoint syncedCheckpoint
		var available sql.NullFloat64
		if err := rows.Scan(&checkpoint.AccountID, &checkpoint.Balance, &checkpoint.Source, &checkpoint.Provider, &checkpoint.ObservedAt, &available); err != nil {
			return nil, err
		}
		checkpoint.AvailableBalance = scanAvailableBalance(available)
		checkpoints = append(checkpoints, checkpoint)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return checkpoints, rows.Close()
}

func loadSyncedTransactions(tx *userTx) ([]types.Transaction, error) {
	rows, err := tx.Query(`SELECT `+transactionSelect+` `+transactionJoins+` WHERE p.source != ? AND p.user_id = ? ORDER BY s.position`, store.SourceUser)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var transactions []types.Transaction
	for rows.Next() {
		transaction, err := scanTransactionRow(rows)
		if err != nil {
			return nil, err
		}
		transactions = append(transactions, transaction)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return transactions, rows.Close()
}

// validateSyncCheckpointSource rejects checkpoints without explicit
// bank provenance. Owner rows are never valid sync input, no source is
// ever defaulted, and the provider is required so same-instant refresh
// matches only the supplying bridge.
func validateSyncCheckpointSource(checkpoint store.SyncCheckpoint) error {
	if checkpoint.Source == "" {
		return fmt.Errorf("sync checkpoint for %s requires a provider source", checkpoint.AccountID)
	}
	if checkpoint.Source == store.SourceUser {
		return fmt.Errorf("sync checkpoint for %s carries owner source", checkpoint.AccountID)
	}
	if checkpoint.Source != store.SourceBankSync {
		return fmt.Errorf("sync checkpoint for %s carries unknown source %q", checkpoint.AccountID, checkpoint.Source)
	}
	if checkpoint.Provider == "" {
		return fmt.Errorf("sync checkpoint for %s requires a provider", checkpoint.AccountID)
	}
	return nil
}

// GetLastSyncTime reports the last successful sync completion time, or ""
// when no sync has completed (fresh or cleared database).
func (s *sqliteStore) GetLastSyncTime() (string, error) {
	var value string
	if err := s.db.QueryRow(`SELECT last_sync_at FROM sync_state WHERE id = 1 AND user_id = ?`).Scan(&value); err != nil {
		if err == sql.ErrNoRows {
			return "", nil
		}
		return "", fmt.Errorf("read last sync time: %w", err)
	}
	return value, nil
}

// SetLastSyncTime records a successful sync completion time.
func (s *sqliteStore) SetLastSyncTime(completedAt string) error {
	if _, err := s.db.Exec(`INSERT INTO sync_state (id, last_sync_at, user_id) VALUES (1, ?, ?)
		ON CONFLICT(user_id, id) DO UPDATE SET last_sync_at = excluded.last_sync_at`, completedAt); err != nil {
		return fmt.Errorf("record last sync time: %w", err)
	}
	return nil
}

// ProvisionSyncAccounts resolves every seen bridge account to a model
// account in one transaction: existing links get a snapshot touch,
// and unknown accounts get a provisioned account plus an auto link.
// A link whose model account no longer exists resolves to nothing and
// is reported stale: no checkpoints are written for it, nothing is
// auto-recreated, and the link stays for relinking.
func (s *sqliteStore) ProvisionSyncAccounts(items []store.SyncProvision) (map[string]string, int, []string, error) {
	resolved := map[string]string{}
	var stale []string
	provisioned := 0
	tx, err := s.db.Begin()
	if err != nil {
		return nil, 0, nil, fmt.Errorf("provision begin: %w", err)
	}
	defer tx.Rollback()
	linkByBridge := map[string]string{}
	if len(items) > 0 {
		bridgeIDs := make([]string, len(items))
		for i, item := range items {
			bridgeIDs[i] = item.BridgeID
		}
		placeholders, args := sqlArgs(bridgeIDs)
		rows, err := tx.Query(`SELECT bridge_account_id, model_account_id FROM account_links WHERE bridge_account_id IN (`+placeholders+`) AND user_id = ?`, args...)
		if err != nil {
			return nil, 0, nil, fmt.Errorf("read account links: %w", err)
		}
		for rows.Next() {
			var bridgeID, modelAccountID string
			if err := rows.Scan(&bridgeID, &modelAccountID); err != nil {
				rows.Close()
				return nil, 0, nil, err
			}
			linkByBridge[bridgeID] = modelAccountID
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return nil, 0, nil, err
		}
		rows.Close()
	}
	existingAccounts := map[string]struct{}{}
	if len(linkByBridge) > 0 {
		ids := make([]string, 0, len(linkByBridge))
		for _, modelID := range linkByBridge {
			ids = append(ids, modelID)
		}
		placeholders, args := sqlArgs(ids)
		rows, err := tx.Query(`SELECT id FROM accounts WHERE id IN (`+placeholders+`) AND user_id = ?`, args...)
		if err != nil {
			return nil, 0, nil, fmt.Errorf("check accounts: %w", err)
		}
		for rows.Next() {
			var id string
			if err := rows.Scan(&id); err != nil {
				rows.Close()
				return nil, 0, nil, err
			}
			existingAccounts[id] = struct{}{}
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return nil, 0, nil, err
		}
		rows.Close()
	}
	// One provisioning call is one sync batch: every classification it
	// decides shares this grouping key so first-sync notices group together.
	syncBatchID, err := newRowID()
	if err != nil {
		return nil, 0, nil, err
	}
	decidedAt := time.Now().Unix()
	for _, item := range items {
		if modelAccountID, ok := linkByBridge[item.BridgeID]; ok {
			if _, exists := existingAccounts[modelAccountID]; !exists {
				stale = append(stale, item.BridgeID)
				continue
			}
			if err := TouchAccountLink(tx, item.BridgeID, item.Name, item.Institution, item.Currency); err != nil {
				return nil, 0, nil, err
			}
			resolved[item.BridgeID] = modelAccountID
			continue
		}
		kind, signals := accountkind.InferAccountKindWithSignals(item.Name, item.Institution, item.TypeHint, item.Balance)
		modelAccountID, created, err := EnsureLinkedAccount(tx, item.BridgeID, item.Name, item.Institution, item.Currency, kind)
		if err != nil {
			return nil, 0, nil, err
		}
		if created {
			provisioned++
			// The classification log row rides the provisioning transaction:
			// a provisioned account always has its decision recorded.
			classificationID, err := newRowID()
			if err != nil {
				return nil, 0, nil, err
			}
			if err := insertClassificationTx(tx, types.AccountClassification{
				ID:              classificationID,
				AccountID:       modelAccountID,
				BridgeAccountID: item.BridgeID,
				DecidedAt:       decidedAt,
				Actor:           types.AccountClassificationActorSystem,
				RuleVersion:     accountkind.RuleVersion,
				ToKind:          kind,
				Signals:         signals,
				Outcome:         types.AccountClassificationActive,
				SyncBatchID:     syncBatchID,
			}); err != nil {
				return nil, 0, nil, err
			}
		}
		resolved[item.BridgeID] = modelAccountID
	}
	if err := tx.Commit(); err != nil {
		return nil, 0, nil, fmt.Errorf("provision commit: %w", err)
	}
	if provisioned > 0 {
		s.provisionedDirty.Store(true)
	}
	return resolved, provisioned, stale, nil
}

// ApplySync upserts sync checkpoints and applies reconciled bank
// directives in one transaction. Owner rows always win key conflicts. The
// directives carry fully resolved lifecycle state; the store verifies
// structural validity (keys present, non-user source, row existence) but
// never interprets provider behavior. Backdated observations are retained
// as distinct instant-keyed rows: chronological application orders them and the
// latest instant still wins, so a late arrival never rolls current state
// back. A same-instant sync row replaces idempotently; an owner row at the
// same instant keeps precedence.
func (s *sqliteStore) ApplySync(checkpoints []store.SyncCheckpoint, directives []store.BankDirective) (store.SyncApplySummary, error) {
	var summary store.SyncApplySummary
	provisionedDirty := s.provisionedDirty.Load()
	tx, err := s.db.Begin()
	if err != nil {
		return summary, fmt.Errorf("sync begin: %w", err)
	}
	defer tx.Rollback()

	nextPosition, err := nextTablePosition(tx, "checkpoints")
	if err != nil {
		return summary, err
	}
	checkpointChanged := false
	for _, checkpoint := range checkpoints {
		if err := validateSyncCheckpointSource(checkpoint); err != nil {
			return summary, err
		}
		// Owner rows win key collisions; a sync row from another provider
		// never overwrites this provider's repeat write. Only the same
		// provider refreshes its own checkpoint. Update-first
		// avoids the old insert-then-select-then-update round trips. A
		// re-delivery of the balance already stored writes nothing, so the
		// model revision does not move on an unchanged feed.
		result, err := tx.Exec(
			`UPDATE checkpoints SET balance = ? WHERE model_account_id = ? AND observed_at = ? AND source = ? AND provider = ? AND balance IS NOT ? AND user_id = ?`,
			checkpoint.Balance, checkpoint.AccountID, checkpoint.ObservedAt, checkpoint.Source, checkpoint.Provider, checkpoint.Balance,
		)
		if err != nil {
			return summary, fmt.Errorf("sync update checkpoint: %w", err)
		}
		if updated, err := result.RowsAffected(); err != nil {
			return summary, fmt.Errorf("sync checkpoint rows: %w", err)
		} else if updated > 0 {
			if _, err := upsertAvailableBalanceTx(tx, checkpoint.AccountID, checkpoint.ObservedAt, checkpoint.AvailableBalance); err != nil {
				return summary, fmt.Errorf("sync available balance: %w", err)
			}
			summary.CheckpointsUpdated++
			checkpointChanged = true
			continue
		}
		// Same balance from the same provider: only the available figure
		// can still differ. An owner row or another provider's row at this
		// key keeps its precedence and stays untouched.
		var existing int
		probeErr := tx.QueryRow(`SELECT 1 FROM checkpoints WHERE model_account_id = ? AND observed_at = ? AND source = ? AND provider = ? AND user_id = ?`,
			checkpoint.AccountID, checkpoint.ObservedAt, checkpoint.Source, checkpoint.Provider).Scan(&existing)
		if probeErr == nil {
			// The provider's own row matched on balance. Only a changed
			// available figure is a real change; an unchanged match is
			// skipped work, not an update.
			changedAvailable, err := upsertAvailableBalanceTx(tx, checkpoint.AccountID, checkpoint.ObservedAt, checkpoint.AvailableBalance)
			if err != nil {
				return summary, fmt.Errorf("sync available balance: %w", err)
			}
			if changedAvailable > 0 {
				summary.CheckpointsUpdated++
				checkpointChanged = true
			} else {
				summary.CheckpointsSkipped++
			}
			continue
		}
		if !errors.Is(probeErr, sql.ErrNoRows) {
			return summary, fmt.Errorf("sync checkpoint lookup: %w", probeErr)
		}
		id, err := nextCheckpointIDTx(tx)
		if err != nil {
			return summary, fmt.Errorf("sync insert checkpoint: %w", err)
		}
		result, err = tx.Exec(
			`INSERT OR IGNORE INTO checkpoints (position, model_account_id, balance, source, provider, observed_at, id, user_id) VALUES (?,?,?,?,?,?,?, ?)`,
			nextPosition, checkpoint.AccountID, checkpoint.Balance, checkpoint.Source, checkpoint.Provider, checkpoint.ObservedAt, id,
		)
		if err != nil {
			return summary, fmt.Errorf("sync insert checkpoint: %w", err)
		}
		inserted, err := result.RowsAffected()
		if err != nil {
			return summary, fmt.Errorf("sync checkpoint rows: %w", err)
		}
		if inserted > 0 {
			if _, err := upsertAvailableBalanceTx(tx, checkpoint.AccountID, checkpoint.ObservedAt, checkpoint.AvailableBalance); err != nil {
				return summary, fmt.Errorf("sync available balance: %w", err)
			}
			summary.CheckpointsInserted++
			checkpointChanged = true
			nextPosition++
			continue
		}
		summary.CheckpointsSkipped++
	}

	suppressed, err := loadSuppressedKeys(tx)
	if err != nil {
		return summary, err
	}
	if len(suppressed) > 0 {
		kept := directives[:0]
		for _, directive := range directives {
			if directive.Upsert != nil && suppressedUpsert(suppressed, directive.Upsert) {
				continue
			}
			kept = append(kept, directive)
		}
		// Zero the tail so the dropped directives release their references.
		for i := len(kept); i < len(directives); i++ {
			directives[i] = store.BankDirective{}
		}
		directives = kept
	}

	applied, appliedCorrection, err := applyBankDirectives(tx, directives, &summary)
	if err != nil {
		return summary, err
	}

	// The dirty mark and revision bump commit atomically with the sync
	// writes: a reader never observes a clean stored projection that
	// predates the just-committed sync. Dirty only on an applied change:
	// a checkpoint whose balance or available figure changed or was
	// inserted, an applied directive (changed upsert, conversion, void
	// flip, or settled correction, all of which land in applied), or an
	// account provisioned for this sync (provisionedDirty). An
	// unchanged re-delivery applies nothing and leaves the projection at
	// its current revision. The post-commit auto-claim sweep reuses this
	// mark instead of bumping a second time.
	changed := checkpointChanged || appliedCorrection || len(applied) > 0 || provisionedDirty
	if changed {
		if err := markProjectionDirtyTx(tx); err != nil {
			return summary, fmt.Errorf("mark projection dirty: %w", err)
		}
	}

	if err := tx.Commit(); err != nil {
		return summary, fmt.Errorf("sync commit: %w", err)
	}
	logClaimChanges(tx.claimEvents)
	// The provisioned-account mark is consumed by this commit: the single
	// dirty decision above already included it.
	s.provisionedDirty.Store(false)
	if err := s.autoClaimSweepMarked(changed); err != nil {
		return summary, err
	}
	return summary, nil
}

// DeleteSyncCheckpoints removes provider-owned checkpoints by account,
// instant, and provider. Owner-authored rows and rows from another provider
// are never removed. It returns the number of checkpoint rows deleted.
func (s *sqliteStore) DeleteSyncCheckpoints(keys []store.SyncCheckpointKey) (int, error) {
	return s.deleteSyncCheckpoints(keys, true)
}

// DeleteSyncCheckpointsUnmarked removes the same rows without marking the
// projection dirty. The ingest prune path deletes only rows inserted by
// the apply that just committed, whose single dirty decision already
// covered the sync; marking again would bump the revision a second time
// for a net-zero checkpoint.
func (s *sqliteStore) DeleteSyncCheckpointsUnmarked(keys []store.SyncCheckpointKey) (int, error) {
	return s.deleteSyncCheckpoints(keys, false)
}

func (s *sqliteStore) deleteSyncCheckpoints(keys []store.SyncCheckpointKey, markDirty bool) (int, error) {
	if len(keys) == 0 {
		return 0, nil
	}
	deleted := 0
	err := withRowTx(s.db, func(tx *userTx) error {
		dirty := false
		for _, key := range keys {
			result, err := tx.Exec(
				`DELETE FROM checkpoints WHERE model_account_id = ? AND observed_at = ? AND source != ? AND provider = ? AND user_id = ?`,
				key.AccountID, key.ObservedAt, store.SourceUser, key.Provider,
			)
			if err != nil {
				return fmt.Errorf("delete sync checkpoint %s %d: %w", key.AccountID, key.ObservedAt, err)
			}
			affected, err := result.RowsAffected()
			if err != nil {
				return err
			}
			if affected == 0 {
				continue
			}
			if _, err := tx.Exec(
				`DELETE FROM checkpoint_available_balances WHERE model_account_id = ? AND observed_at = ? AND user_id = ?`,
				key.AccountID, key.ObservedAt,
			); err != nil {
				return fmt.Errorf("delete sync checkpoint available balance %s %d: %w", key.AccountID, key.ObservedAt, err)
			}
			deleted++
			if key.ObservedAt > 0 {
				dirty = true
			}
		}
		if dirty && markDirty {
			if err := markProjectionDirtyTx(tx); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	return deleted, nil
}
