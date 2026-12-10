package sqlite

import (
	"database/sql"
	"fmt"

	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

// Dirty marking is coarse: any authoritative write invalidates the whole
// projection window and advances its revision. Every row writer marks
// dirty through markProjectionDirtyTx inside its own transaction, so a
// row write and its invalidation commit atomically with no clean-window
// between them and a dirty failure rolls the row write back.

// markProjectionDirtyTx sets the coarse dirty flag and bumps the revision
// inside the caller's transaction.
func markProjectionDirtyTx(tx *userTx) error {
	return markProjectionDirty(tx)
}

// sqlExec is the Exec surface shared by userDB and userTx.
type sqlExec interface {
	Exec(query string, args ...any) (sql.Result, error)
}

// markProjectionDirty provisions the projection-state row if absent and marks
// it dirty with a revision bump in one pair of statements. Only the
// primary-key conflict (user_id, id) is ignored; the update must touch
// exactly one row.
func markProjectionDirty(exec sqlExec) error {
	fresh := types.UnifiedProjectionDefaults()
	fresh.ID = defaultProjectionStateID
	if _, err := exec.Exec(`INSERT INTO projection_states (id, scope_id, revision, published_revision, dirty, projection_start, horizon_end, calendar_timezone, engine_version, trial_count, stochastic_seed, det_evaluations_json, stoch_evaluations_json, user_id)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, :user_id)
		ON CONFLICT(user_id, id) DO NOTHING`,
		fresh.ID, fresh.ScopeID, fresh.Revision, fresh.PublishedRevision, dirtyInt(fresh.Dirty), fresh.ProjectionStart, fresh.HorizonEnd, fresh.CalendarTimezone, fresh.EngineVersion, fresh.TrialCount, nullable(fresh.StochasticSeed), fresh.DetEvaluationsJSON, fresh.StochEvaluationsJSON); err != nil {
		return fmt.Errorf("ensure projection state: %w", err)
	}
	result, err := exec.Exec(`UPDATE projection_states SET revision = revision + 1, dirty = 1 WHERE id = ? AND user_id = :user_id`, defaultProjectionStateID)
	if err != nil {
		return fmt.Errorf("mark projection dirty: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("mark projection dirty: %w", err)
	}
	if affected != 1 {
		return fmt.Errorf("mark projection dirty: updated %d rows, want 1", affected)
	}
	return nil
}

// syncPlanDirtiesProjection preserves the effective pre-flatten invalidation
// predicate without computing or threading a date. Only a positive checkpoint
// instant or a positive posted/transaction instant on an applied upsert or
// conversion changes the projection; observation and void directives alone
// do not. Callers pass applied directives, not emitted ones.
func syncPlanDirtiesProjection(checkpoints []SyncCheckpoint, directives []BankDirective) bool {
	for _, checkpoint := range checkpoints {
		if checkpoint.ObservedAt > 0 {
			return true
		}
	}
	for _, directive := range directives {
		switch {
		case directive.Upsert != nil:
			if directive.Upsert.Transaction.PostedTime > 0 || directive.Upsert.Transaction.TransactionTime > 0 {
				return true
			}
		case directive.Convert != nil:
			if directive.Convert.Transaction.PostedTime > 0 || directive.Convert.Transaction.TransactionTime > 0 {
				return true
			}
		}
	}
	return false
}
