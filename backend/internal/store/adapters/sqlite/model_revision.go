package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/simhozebs/net-worth-estimator/backend/internal/types"
)

// modelRevisionsDDL is the stored model revision counter: one row per user,
// bumped by triggers on every table that makes up the canonical model. It
// replaces the content hash that used to be recomputed from the whole model
// on every read. Setup creates it and its triggers for fresh databases and
// validates the trigger bodies on existing ones; the offline deploy
// migration provisions both on pre-existing databases.
const modelRevisionsDDL = `CREATE TABLE IF NOT EXISTS model_revisions (
	user_id TEXT PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
	revision INTEGER NOT NULL DEFAULT 0
)`

// modelRevisionTables lists every table whose rows are part of the canonical
// model: the tables loadModel reads, including its satellites. Writes to any
// other table (presets, pins, allocations, transfer links, receipts, safe
// spending settings, analysis state) never move the revision.
var modelRevisionTables = []string{
	"accounts",
	"account_displays",
	"checkpoints",
	"checkpoint_available_balances",
	"transactions",
	"transaction_sim",
	"transaction_claims",
	"planned_purchases",
	"recurrence_rules",
	"evaluations",
	"payment_terms",
	"model_metadata",
}

type modelRevisionTrigger struct {
	name string
	ddl  string
}

// modelRevisionTriggers owns the trigger definitions that maintain the
// revision counter, following the analysis_inputs precedent: setup creates
// them for fresh databases and validates their bodies for existing ones.
func modelRevisionTriggers() []modelRevisionTrigger {
	// The EXISTS guard keeps a user deletion cascade from resurrecting a
	// counter row for the user being deleted: child-table deletes fire
	// these triggers while the parent row is already gone.
	bump := func(ref string) string {
		return fmt.Sprintf(`INSERT INTO model_revisions(user_id, revision) SELECT %s.user_id, 1 WHERE EXISTS (SELECT 1 FROM users WHERE id = %s.user_id)
			ON CONFLICT(user_id) DO UPDATE SET revision = revision + 1`, ref, ref)
	}
	var triggers []modelRevisionTrigger
	for _, table := range modelRevisionTables {
		for _, event := range []struct {
			name string
			sql  string
			ref  string
		}{
			{"insert", "AFTER INSERT", "NEW"},
			{"update", "AFTER UPDATE", "NEW"},
			{"delete", "AFTER DELETE", "OLD"},
		} {
			when := ""
			ref := event.ref
			switch {
			case table == "model_metadata" && event.name == "insert":
				// Seeding the absent-model row is not a presence change;
				// only an insert that presents a model bumps.
				when = " WHEN NEW.document_present != 0"
			case table == "model_metadata" && event.name == "update":
				// Every row write marks the model present, including
				// writes outside the model, so only a real presence or
				// source-path change is a model change.
				when = " WHEN OLD.document_present IS NOT NEW.document_present OR OLD.source_path IS NOT NEW.source_path"
			}
			triggers = append(triggers, modelRevisionTrigger{
				name: fmt.Sprintf("model_revision_%s_%s", table, event.name),
				ddl: fmt.Sprintf("CREATE TRIGGER model_revision_%s_%s %s ON %s%s BEGIN\n\t\t\t%s;\n\t\tEND",
					table, event.name, event.sql, table, when, bump(ref)),
			})
		}
	}
	return triggers
}

func modelRevisionTriggerStatements() []string {
	triggers := modelRevisionTriggers()
	statements := make([]string, 0, len(triggers))
	for _, trigger := range triggers {
		statements = append(statements, strings.Replace(trigger.ddl, "CREATE TRIGGER ", "CREATE TRIGGER IF NOT EXISTS ", 1))
	}
	return statements
}

// validateModelRevisionTriggerBodies compares every stored trigger body
// exactly against the canonical DDL: SQLite stores the CREATE text as
// written (minus IF NOT EXISTS), so any drift from the definitions setup
// creates is a stale schema and fails closed.
func validateModelRevisionTriggerBodies(db queryer) error {
	for _, trigger := range modelRevisionTriggers() {
		var body string
		if err := db.QueryRow(`SELECT COALESCE(sql, '') FROM sqlite_master WHERE type = 'trigger' AND name = ?`, trigger.name).Scan(&body); err != nil {
			return err
		}
		if body != trigger.ddl {
			return fmt.Errorf("%w: stale schema trigger %s", ErrSetupRequired, trigger.name)
		}
	}
	return nil
}

// modelRevision reads the stored revision through q. The second result
// reports whether a model is present at all: no metadata row or
// document_present = 0 reads as the absent model, whose revision is `""`.
func modelRevision(q queryer) (string, bool, error) {
	var presentFlag int
	var revision sql.NullInt64
	err := q.QueryRow(`SELECT m.document_present, r.revision FROM model_metadata m
		LEFT JOIN model_revisions r ON r.user_id = m.user_id
		WHERE m.id = 1 AND m.user_id = ?`).Scan(&presentFlag, &revision)
	if errors.Is(err, sql.ErrNoRows) {
		return `""`, false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("read model revision: %w", err)
	}
	if presentFlag == 0 {
		return `""`, false, nil
	}
	value := int64(0)
	if revision.Valid {
		value = revision.Int64
	}
	return fmt.Sprintf(`"r%d"`, value), true, nil
}

// ModelRevision returns the stored revision counter as an opaque quoted
// string, or `""` when no model is present.
func (s *sqliteStore) ModelRevision() (string, error) {
	revision, _, err := modelRevision(s.db)
	return revision, err
}

// LoadModelWithRevision reads the canonical model and its revision from one
// read transaction, so the revision always describes the returned model.
func (s *sqliteStore) LoadModelWithRevision() (*types.FinancialModel, string, error) {
	tx, err := s.db.BeginTx(context.Background(), &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, "", fmt.Errorf("load model begin: %w", err)
	}
	defer tx.Rollback()
	model, err := loadModel(tx)
	if err != nil {
		return nil, "", err
	}
	revision, _, err := modelRevision(tx)
	if err != nil {
		return nil, "", err
	}
	if err := tx.Commit(); err != nil {
		return nil, "", fmt.Errorf("load model commit: %w", err)
	}
	return model, revision, nil
}
