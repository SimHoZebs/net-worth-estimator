package sqlite

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"sort"

	"github.com/simhozebs/net-worth-estimator/backend/internal/amountrecipes"
	blobsqlite "github.com/simhozebs/net-worth-estimator/backend/internal/blobstore/adapters/sqlite"
)

// Schema owns the current SQLite DDL. Row methods operate on tables but never
// define them. SetupDatabase alone creates the shared schema.

// seedUserTables runs only in the transaction that first creates a user.
// A later ensure never restores factory presets that the owner deleted.
func seedUserTables(tx *userTx) error {
	if _, err := tx.Exec(`INSERT OR IGNORE INTO model_metadata (user_id, id, source_path, document_present) VALUES (:user_id, 1, '', 0)`); err != nil {
		return fmt.Errorf("ensure model metadata: %w", err)
	}
	if _, err := tx.Exec(`INSERT OR IGNORE INTO sync_state (user_id, id, last_sync_at) VALUES (:user_id, 1, '')`); err != nil {
		return fmt.Errorf("ensure sync state: %w", err)
	}
	if _, err := tx.Exec(`INSERT OR IGNORE INTO sync_credentials (user_id, id, access_url, bridge_host, updated_at, cards_json) VALUES (:user_id, 1, '', '', '', '[]')`); err != nil {
		return fmt.Errorf("ensure sync credentials: %w", err)
	}
	var presetCount int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM amount_presets WHERE user_id = :user_id`).Scan(&presetCount); err != nil {
		return fmt.Errorf("count amount presets: %w", err)
	}
	if presetCount == 0 {
		seeds, err := amountrecipes.Presets()
		if err != nil {
			return fmt.Errorf("load built-in amount recipes: %w", err)
		}
		for position, seed := range seeds {
			amountJSON, err := json.Marshal(seed.Amount)
			if err != nil {
				return fmt.Errorf("marshal preset %s: %w", seed.Name, err)
			}
			id, err := newRowID()
			if err != nil {
				return err
			}
			if _, err := tx.Exec(
				`INSERT INTO amount_presets (id, position, name, label, summary, when_use, amount_json, enabled, user_id) VALUES (?,?,?,?,?,?,?,?, :user_id)`,
				id, position, seed.Name, seed.Label, seed.Summary, seed.WhenUse, string(amountJSON), boolToInt(seed.Enabled),
			); err != nil {
				return fmt.Errorf("seed preset %s: %w", seed.Name, err)
			}
		}
	}
	return nil
}

// suppressedSyncKeysDDL is the do-not-import list: bank ids the owner
// removed stay removed. Fresh and migrated databases receive it from
// schemaStatements; unmigrated databases fail current-schema validation.
const suppressedSyncKeysDDL = `CREATE TABLE IF NOT EXISTS suppressed_sync_keys (
	user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	provider TEXT NOT NULL,
	bridge_account_id TEXT NOT NULL,
	bank_transaction_id TEXT NOT NULL,
	suppressed_at INTEGER NOT NULL,
	PRIMARY KEY (user_id, provider, bridge_account_id, bank_transaction_id)
)`

// transactionProvisionalPostingsDDL marks claimed bank holds whose positive
// posted instant was copied from occurred time until the bank reports a real
// posting. Presence of the satellite row is the explicit provisional state.
const transactionProvisionalPostingsDDL = `CREATE TABLE IF NOT EXISTS transaction_provisional_postings (
	user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	transaction_id TEXT NOT NULL,
	PRIMARY KEY (user_id, transaction_id),
	FOREIGN KEY (user_id, transaction_id) REFERENCES transactions(user_id, id) ON DELETE CASCADE
)`

// transactionCategoriesDDL is one assignment per transaction. It is a sidecar
// table, not a taxonomy: the supported keys live in Go. Setup creates it for
// fresh databases and requires it for existing databases.
const transactionCategoriesDDL = `CREATE TABLE IF NOT EXISTS transaction_categories (
	user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	transaction_id TEXT NOT NULL,
	category TEXT NOT NULL,
	source TEXT NOT NULL CHECK(source IN ('bank', 'inferred', 'user')),
	producer TEXT NOT NULL DEFAULT '',
	updated_at INTEGER NOT NULL,
	PRIMARY KEY (user_id, transaction_id),
	FOREIGN KEY(user_id, transaction_id) REFERENCES transactions(user_id, id) ON DELETE CASCADE
)`

// categoryScanProgressDDL is the durable keyset cursor for one user's category
// scan. The transaction ID is deliberately not a foreign key: the cursor remains
// a valid ordering position after its row is deleted.
const categoryScanProgressDDL = `CREATE TABLE IF NOT EXISTS category_scan_progress (
	user_id TEXT PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
	posted_time INTEGER NOT NULL,
	transaction_id TEXT NOT NULL,
	updated_at INTEGER NOT NULL
)`

// categoryEvaluationsDDL records the terminal or retryable outcome for the
// exact evidence fingerprint. It stores no descriptors, facts, or amounts.
const categoryEvaluationsDDL = `CREATE TABLE IF NOT EXISTS category_evaluations (
	user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	transaction_id TEXT NOT NULL,
	evidence_hash TEXT NOT NULL,
	classifier_version TEXT NOT NULL,
	outcome TEXT NOT NULL CHECK(outcome IN ('assigned', 'evaluated', 'deferred')),
	attempts INTEGER NOT NULL CHECK(attempts >= 1),
	next_attempt_at INTEGER NOT NULL DEFAULT 0,
	problem_code TEXT NOT NULL DEFAULT '',
	evaluated_at INTEGER NOT NULL,
	PRIMARY KEY (user_id, transaction_id),
	FOREIGN KEY(user_id, transaction_id) REFERENCES transactions(user_id, id) ON DELETE CASCADE
)`

const categoryEvaluationsRetryIndexDDL = `CREATE INDEX IF NOT EXISTS category_evaluations_retry ON category_evaluations(user_id, outcome, next_attempt_at)`

const transactionsCategoryScanIndexDDL = `CREATE INDEX IF NOT EXISTS transactions_category_scan ON transactions(user_id, posted_time, id)`

// Evidence changes invalidate both the evaluation and an inferred assignment.
// User and bank assignments retain precedence and are never removed by these
// triggers. Clearing inferred sidecars on changed evidence makes the row
// eligible again without reprocessing legacy inferred rows that predate the
// evaluation table.
const categoryEvaluationsFactsInsertTriggerDDL = `CREATE TRIGGER IF NOT EXISTS category_evaluations_facts_insert
	AFTER INSERT ON transaction_source_facts
	BEGIN
		DELETE FROM category_evaluations WHERE user_id = NEW.user_id AND transaction_id = NEW.transaction_id;
		DELETE FROM transaction_categories WHERE user_id = NEW.user_id AND transaction_id = NEW.transaction_id AND source = 'inferred';
	END`

const categoryEvaluationsFactsUpdateTriggerDDL = `CREATE TRIGGER IF NOT EXISTS category_evaluations_facts_update
	AFTER UPDATE OF facts_json ON transaction_source_facts
	WHEN OLD.facts_json IS NOT NEW.facts_json
	BEGIN
		DELETE FROM category_evaluations WHERE user_id = OLD.user_id AND transaction_id = OLD.transaction_id;
		DELETE FROM transaction_categories WHERE user_id = OLD.user_id AND transaction_id = OLD.transaction_id AND source = 'inferred';
	END`

const categoryEvaluationsFactsDeleteTriggerDDL = `CREATE TRIGGER IF NOT EXISTS category_evaluations_facts_delete
	AFTER DELETE ON transaction_source_facts
	BEGIN
		DELETE FROM category_evaluations WHERE user_id = OLD.user_id AND transaction_id = OLD.transaction_id;
		DELETE FROM transaction_categories WHERE user_id = OLD.user_id AND transaction_id = OLD.transaction_id AND source = 'inferred';
	END`

const categoryEvaluationsTransactionUpdateTriggerDDL = `CREATE TRIGGER IF NOT EXISTS category_evaluations_transaction_update
	AFTER UPDATE OF name, source, source_account_id ON transactions
	WHEN OLD.name IS NOT NEW.name OR OLD.source IS NOT NEW.source OR OLD.source_account_id IS NOT NEW.source_account_id
	BEGIN
		DELETE FROM category_evaluations WHERE user_id = OLD.user_id AND transaction_id = OLD.id;
		DELETE FROM transaction_categories WHERE user_id = OLD.user_id AND transaction_id = OLD.id AND source = 'inferred';
	END`

var categorySchemaTableNames = []string{
	"transaction_categories",
	"category_scan_progress",
	"category_evaluations",
	"category_feedback",
}

var categoryTriggerNames = []string{
	"category_evaluations_facts_insert",
	"category_evaluations_facts_update",
	"category_evaluations_facts_delete",
	"category_evaluations_transaction_update",
}

func categorySchemaTriggerDDLs() []string {
	return []string{
		categoryEvaluationsFactsInsertTriggerDDL,
		categoryEvaluationsFactsUpdateTriggerDDL,
		categoryEvaluationsFactsDeleteTriggerDDL,
		categoryEvaluationsTransactionUpdateTriggerDDL,
	}
}

// checkpointAvailableBalancesDDL is bank evidence tied to one checkpoint.
// It is additive metadata: fresh and migrated databases receive it from
// schemaStatements; unmigrated databases fail current-schema validation.
// The posted balance stays the financial authority; this table only records
// the Bridge's separate available figure.
const checkpointAvailableBalancesDDL = `CREATE TABLE IF NOT EXISTS checkpoint_available_balances (
	user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	model_account_id TEXT NOT NULL,
	observed_at INTEGER NOT NULL,
	available_balance REAL NOT NULL,
	PRIMARY KEY (user_id, model_account_id, observed_at)
)`

// statementAllocationsDDL records an owner's explicit decision that one
// posted payment settles part of one derived statement. A statement is not a
// stored row: statement_id carries its derived identity (closingDate~accountId).
// The payment stays a cash transfer in the model; an allocation annotates it
// and never moves money. UNIQUE(user_id, transaction_id) keeps one real
// payment from backing two allocations, so both legs of a transfer are never
// counted twice.
const statementAllocationsDDL = `CREATE TABLE IF NOT EXISTS statement_allocations (
	user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	id TEXT NOT NULL,
	position INTEGER NOT NULL,
	statement_id TEXT NOT NULL,
	transaction_id TEXT NOT NULL,
	amount REAL NOT NULL,
	state TEXT NOT NULL DEFAULT 'confirmed' CHECK (state IN ('confirmed', 'dismissed')),
	evidence TEXT NOT NULL DEFAULT '',
	actor TEXT NOT NULL DEFAULT '',
	created_at INTEGER NOT NULL,
	updated_at INTEGER NOT NULL,
	PRIMARY KEY (user_id, id),
	UNIQUE (user_id, transaction_id),
	FOREIGN KEY (user_id, transaction_id) REFERENCES transactions(user_id, id) DEFERRABLE INITIALLY DEFERRED
)`

// statementAllocationEventsDDL is the append-only audit trail for allocation
// state changes: creation, dismissal, and undo (confirm). It records who acted
// and when; never transaction evidence.
const statementAllocationEventsDDL = `CREATE TABLE IF NOT EXISTS statement_allocation_events (
	user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	id INTEGER NOT NULL,
	allocation_id TEXT NOT NULL,
	action TEXT NOT NULL CHECK (action IN ('created', 'dismissed', 'confirmed')),
	actor TEXT NOT NULL DEFAULT '',
	created_at INTEGER NOT NULL,
	PRIMARY KEY (user_id, id),
	FOREIGN KEY (user_id, allocation_id) REFERENCES statement_allocations(user_id, id) ON DELETE CASCADE
)`

func schemaStatements() []string {
	statements := []string{
		accountDisplaysDDL,
		`CREATE TABLE IF NOT EXISTS sessions (
			token TEXT PRIMARY KEY,
			data BLOB NOT NULL,
			expiry INTEGER NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS identity_grants (
			id TEXT PRIMARY KEY,
			issuer TEXT NOT NULL,
			subject TEXT NOT NULL,
			sid TEXT NOT NULL,
			expiry INTEGER NOT NULL,
			data BLOB NOT NULL
		)`,
		`CREATE INDEX IF NOT EXISTS identity_grant_subject ON identity_grants(issuer, subject, sid)`,
		`CREATE TABLE IF NOT EXISTS identity_logout_marks (
			issuer TEXT NOT NULL,
			kind TEXT NOT NULL,
			identifier TEXT NOT NULL,
			seen_at INTEGER NOT NULL,
			expiry INTEGER NOT NULL,
			PRIMARY KEY(issuer, kind, identifier)
		)`,
		`CREATE TABLE IF NOT EXISTS identity_logout_tokens (
			issuer TEXT NOT NULL,
			jti TEXT NOT NULL,
			expiry INTEGER NOT NULL,
			PRIMARY KEY(issuer, jti)
		)`,
		`CREATE TABLE IF NOT EXISTS users (
			id TEXT PRIMARY KEY,
			issuer TEXT NOT NULL,
			subject TEXT NOT NULL,
			UNIQUE(issuer, subject)
		)`,
		`CREATE TABLE IF NOT EXISTS safe_spending_settings (
			user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			id INTEGER NOT NULL CHECK (id = 1),
			settings_json TEXT NOT NULL,
			PRIMARY KEY (user_id, id)
		)`,
		`CREATE TABLE IF NOT EXISTS accounts (
			user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			id TEXT NOT NULL,
			position INTEGER NOT NULL,
			name TEXT NOT NULL,
			kind TEXT NOT NULL DEFAULT 'cash',
			min_balance REAL,
			max_balance REAL,
			color TEXT,
			display_basis TEXT NOT NULL DEFAULT 'available',
			statement_closing_day INTEGER NOT NULL DEFAULT 19,
			enabled INTEGER NOT NULL,
			PRIMARY KEY (user_id, id)
		)`,
		`CREATE TABLE IF NOT EXISTS checkpoints (
			user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			id INTEGER NOT NULL,
			position INTEGER NOT NULL,
			model_account_id TEXT NOT NULL,
			balance REAL NOT NULL,
			source TEXT NOT NULL DEFAULT 'user',
			provider TEXT NOT NULL DEFAULT '',
			observed_at INTEGER NOT NULL,
			PRIMARY KEY(user_id, id),
			UNIQUE(user_id, model_account_id, observed_at),
			FOREIGN KEY(user_id, model_account_id) REFERENCES accounts(user_id, id) DEFERRABLE INITIALLY DEFERRED
		)`,
		checkpointAvailableBalancesDDL,
		statementAllocationsDDL,
		statementAllocationEventsDDL,
		`CREATE TABLE IF NOT EXISTS transactions (
			user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			id TEXT NOT NULL,
			name TEXT NOT NULL,
			source_account_id TEXT,
			destination_account_ids TEXT,
			amount_resolution_json TEXT NOT NULL,
			posted_time INTEGER NOT NULL,
			transaction_time INTEGER NOT NULL,
			source TEXT NOT NULL DEFAULT 'user',
			pending INTEGER NOT NULL DEFAULT 0 CHECK (pending IN (0, 1)),
			void INTEGER NOT NULL DEFAULT 0 CHECK (void IN (0, 1)),
			PRIMARY KEY (user_id, id),
			FOREIGN KEY(user_id, source_account_id) REFERENCES accounts(user_id, id) DEFERRABLE INITIALLY DEFERRED
		)`,
		transactionsCategoryScanIndexDDL,
		transactionProvisionalPostingsDDL,
		`CREATE TABLE IF NOT EXISTS transaction_sim (
			user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			transaction_id TEXT NOT NULL,
			position INTEGER NOT NULL,
			enabled INTEGER NOT NULL CHECK(enabled IN (0,1)),
			execution_order INTEGER NOT NULL DEFAULT 0 CHECK(execution_order >= 0),
			PRIMARY KEY(user_id, transaction_id),
			FOREIGN KEY(user_id, transaction_id) REFERENCES transactions(user_id, id) ON DELETE CASCADE
		)`,
		`CREATE TABLE IF NOT EXISTS transaction_claims (
			user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			transaction_id TEXT NOT NULL,
			fulfills_rule_id TEXT NOT NULL,
			fulfills_occurrence_date TEXT NOT NULL,
			PRIMARY KEY(user_id, transaction_id),
			FOREIGN KEY(user_id, transaction_id) REFERENCES transactions(user_id, id) ON DELETE CASCADE,
			FOREIGN KEY(user_id, fulfills_rule_id) REFERENCES recurrence_rules(user_id, id) DEFERRABLE INITIALLY DEFERRED
		)`,
		`CREATE TABLE IF NOT EXISTS transaction_sync_keys (
			user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			provider TEXT NOT NULL,
			bridge_account_id TEXT NOT NULL,
			bank_transaction_id TEXT NOT NULL,
			transaction_id TEXT NOT NULL,
			UNIQUE(user_id, transaction_id),
			FOREIGN KEY(user_id, transaction_id) REFERENCES transactions(user_id, id) ON DELETE CASCADE,
			PRIMARY KEY (user_id, provider, bridge_account_id, bank_transaction_id)
		)`,
		suppressedSyncKeysDDL,
		transactionCategoriesDDL,
		categoryScanProgressDDL,
		categoryEvaluationsDDL,
		categoryEvaluationsRetryIndexDDL,
		categoryFeedbackDDL,
		categoryFeedbackIndexDDL,
		`CREATE TABLE IF NOT EXISTS schema_migrations (
			name TEXT PRIMARY KEY
		)`,
		plannedPurchaseSchema,
		`CREATE TABLE IF NOT EXISTS recurrence_rules (
			user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			id TEXT NOT NULL,
			position INTEGER NOT NULL,
			name TEXT NOT NULL,
			source_account_id TEXT,
			destinations TEXT,
			amount_resolution_json TEXT NOT NULL,
			recurrence_unit TEXT NOT NULL CHECK(recurrence_unit IN ('day', 'week', 'month', 'year')),
			recurrence_interval INTEGER NOT NULL CHECK(recurrence_interval >= 1 AND recurrence_interval <= 99),
			recurrence_weekdays TEXT NOT NULL DEFAULT '[]',
			recurrence_month_mode TEXT CHECK(recurrence_month_mode IN ('byDate', 'byNthWeekday')),
			start_date TEXT NOT NULL,
			end_date TEXT,
			annual_cap REAL,
			priority INTEGER NOT NULL,
			enabled INTEGER NOT NULL,
			PRIMARY KEY (user_id, id),
			FOREIGN KEY(user_id, source_account_id) REFERENCES accounts(user_id, id) DEFERRABLE INITIALLY DEFERRED
		)`,
		`CREATE TABLE IF NOT EXISTS evaluations (
			user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			type TEXT NOT NULL,
			instance_id TEXT NOT NULL,
			position INTEGER NOT NULL,
			name TEXT NOT NULL,
			enabled INTEGER NOT NULL,
			config_json TEXT NOT NULL,
			PRIMARY KEY (user_id, type, instance_id),
			UNIQUE(user_id, instance_id)
		)`,
		`CREATE TABLE IF NOT EXISTS model_metadata (
			user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			id INTEGER NOT NULL CHECK (id = 1),
			source_path TEXT NOT NULL,
			document_present INTEGER NOT NULL CHECK (document_present IN (0, 1)),
			PRIMARY KEY(user_id, id)
		)`,
		`CREATE TABLE IF NOT EXISTS payment_terms (
			user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			model_account_id TEXT NOT NULL,
			position INTEGER NOT NULL,
			minimum_fixed REAL NOT NULL,
			minimum_percent REAL,
			due_day INTEGER NOT NULL,
			PRIMARY KEY(user_id, model_account_id),
			FOREIGN KEY(user_id, model_account_id) REFERENCES accounts(user_id, id) DEFERRABLE INITIALLY DEFERRED
		)`,
		`CREATE TABLE IF NOT EXISTS entity_ids (
			user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			id TEXT NOT NULL,
			kind TEXT NOT NULL,
			PRIMARY KEY(user_id, id)
		)`,
		`CREATE TABLE IF NOT EXISTS account_links (
			user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			bridge_account_id TEXT NOT NULL,
			model_account_id TEXT NOT NULL,
			bridge_name TEXT NOT NULL DEFAULT '',
			institution TEXT NOT NULL DEFAULT '',
			currency TEXT NOT NULL DEFAULT '',
			origin TEXT NOT NULL DEFAULT 'manual',
			last_seen_at TEXT NOT NULL DEFAULT '',
			PRIMARY KEY(user_id, bridge_account_id),
			UNIQUE(user_id, model_account_id)
		)`,
		`CREATE TABLE IF NOT EXISTS pinned_evaluations (
			user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			instance_id TEXT NOT NULL,
			position INTEGER NOT NULL,
			PRIMARY KEY(user_id, instance_id),
			FOREIGN KEY(user_id, instance_id) REFERENCES evaluations(user_id, instance_id) ON DELETE CASCADE
		)`,
		`CREATE TABLE IF NOT EXISTS sync_state (
			user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			id INTEGER NOT NULL CHECK (id = 1),
			last_sync_at TEXT NOT NULL DEFAULT '',
			PRIMARY KEY(user_id, id)
		)`,
		`CREATE TABLE IF NOT EXISTS sync_credentials (
			user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			id INTEGER NOT NULL CHECK (id = 1),
			access_url TEXT NOT NULL DEFAULT '',
			bridge_host TEXT NOT NULL DEFAULT '',
			updated_at TEXT NOT NULL DEFAULT '',
			cards_json TEXT NOT NULL DEFAULT '[]',
			PRIMARY KEY(user_id, id)
		)`,
		gmailCredentialsDDL,
		emailReceiptsDDL,
		`CREATE TABLE IF NOT EXISTS amount_presets (
			user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			id TEXT NOT NULL,
			position INTEGER NOT NULL,
			name TEXT NOT NULL,
			label TEXT NOT NULL,
			summary TEXT NOT NULL DEFAULT '',
			when_use TEXT NOT NULL DEFAULT '',
			amount_json TEXT NOT NULL,
			enabled INTEGER NOT NULL,
			PRIMARY KEY(user_id, id),
			UNIQUE(user_id, name)
		)`,
		blobObjectSchema,
		blobsqlite.Schema,
		receiptSchema,
		`INSERT OR IGNORE INTO schema_migrations(name) VALUES ('receipt-evidence-v1')`,
		`INSERT OR IGNORE INTO schema_migrations(name) VALUES ('statement-closing-day-v1')`,
		`INSERT OR IGNORE INTO schema_migrations(name) VALUES ('derived-card-statements-v1')`,
		`CREATE TABLE IF NOT EXISTS provider_connections (
			user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			id TEXT NOT NULL,
			provider_key TEXT NOT NULL,
			status TEXT NOT NULL DEFAULT '',
			sync_cursor TEXT NOT NULL DEFAULT '',
			last_synced_at TEXT NOT NULL DEFAULT '',
			PRIMARY KEY(user_id, id)
		)`,
		`CREATE TABLE IF NOT EXISTS projection_states (
			user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			id TEXT NOT NULL,
			scope_id TEXT NOT NULL,
			revision INTEGER NOT NULL DEFAULT 0,
			published_revision INTEGER NOT NULL DEFAULT 0,
			dirty INTEGER NOT NULL DEFAULT 0 CHECK (dirty IN (0, 1)),
			projection_start TEXT NOT NULL DEFAULT '',
			horizon_end TEXT NOT NULL DEFAULT '',
			calendar_timezone TEXT NOT NULL DEFAULT 'UTC',
			engine_version TEXT NOT NULL DEFAULT 'v1',
			trial_count INTEGER NOT NULL DEFAULT 400,
			stochastic_seed INTEGER,
			det_evaluations_json TEXT NOT NULL DEFAULT '',
			stoch_evaluations_json TEXT NOT NULL DEFAULT '',
			PRIMARY KEY(user_id, id)
		)`,
		`CREATE TABLE IF NOT EXISTS projection_results (
			user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			projection_state_id TEXT NOT NULL,
			revision INTEGER NOT NULL,
			payload TEXT NOT NULL,
			PRIMARY KEY(user_id, projection_state_id, revision)
		)`,
		`CREATE TABLE IF NOT EXISTS projection_events (
			user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			projection_state_id TEXT NOT NULL,
			revision INTEGER NOT NULL,
			date TEXT NOT NULL,
			sequence INTEGER NOT NULL DEFAULT 0,
			event_json TEXT NOT NULL,
			PRIMARY KEY(user_id, projection_state_id, revision, date, sequence)
		)`,
		`CREATE TABLE IF NOT EXISTS monte_carlo_statistics (
			user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			projection_state_id TEXT NOT NULL,
			account_id TEXT NOT NULL,
			as_of_at TEXT NOT NULL,
			p10 REAL NOT NULL DEFAULT 0,
			p25 REAL NOT NULL DEFAULT 0,
			p50 REAL NOT NULL DEFAULT 0,
			p75 REAL NOT NULL DEFAULT 0,
			p90 REAL NOT NULL DEFAULT 0,
			PRIMARY KEY(user_id, projection_state_id, account_id, as_of_at)
		)`,
		`CREATE TABLE IF NOT EXISTS evaluation_outputs (
			user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			projection_state_id TEXT NOT NULL,
			kind TEXT NOT NULL,
			instance_id TEXT NOT NULL,
			position INTEGER NOT NULL,
			name TEXT NOT NULL DEFAULT '',
			status TEXT NOT NULL DEFAULT '',
			diagnostics_json TEXT NOT NULL DEFAULT '[]',
			built_revision INTEGER NOT NULL DEFAULT 0,
			deterministic_json TEXT NOT NULL DEFAULT '',
			probabilistic_json TEXT NOT NULL DEFAULT '',
			PRIMARY KEY(user_id, projection_state_id, kind, instance_id)
		)`,
		`CREATE TABLE IF NOT EXISTS user_groups (
			id TEXT PRIMARY KEY,
			name TEXT NOT NULL,
			created_by_user_id TEXT NOT NULL REFERENCES users(id),
			created_at INTEGER NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS group_members (
			group_id TEXT NOT NULL REFERENCES user_groups(id) ON DELETE CASCADE,
			user_id TEXT NOT NULL REFERENCES users(id),
			role TEXT NOT NULL CHECK (role IN ('owner', 'admin', 'member')),
			joined_at INTEGER NOT NULL,
			display_name TEXT NOT NULL DEFAULT '',
			PRIMARY KEY(group_id, user_id)
		)`,
		`CREATE INDEX IF NOT EXISTS group_members_account ON group_members(user_id, group_id)`,
		`CREATE TABLE IF NOT EXISTS group_invites (
			id TEXT PRIMARY KEY,
			group_id TEXT NOT NULL REFERENCES user_groups(id) ON DELETE CASCADE,
			code_hash TEXT NOT NULL UNIQUE,
			created_by_user_id TEXT NOT NULL REFERENCES users(id),
			expires_at INTEGER NOT NULL,
			max_uses INTEGER NOT NULL DEFAULT 1 CHECK (max_uses >= 1),
			used_count INTEGER NOT NULL DEFAULT 0 CHECK (used_count >= 0),
			revoked_at INTEGER,
			created_at INTEGER NOT NULL
		)`,
	}
	return append(append(append(statements, sharingSchemaStatements()...), inboxSchemaStatements()...), sharingRequestsSchemaStatements()...)
}

// requiredSchemaColumns covers every application table, including identity.
// Validation prepares read-only queries; it never executes DDL or repairs shape.
var requiredSchemaColumns = map[string]string{
	"transaction_source_facts":         "user_id, transaction_id, facts_json",
	"analysis_inputs":                  "user_id, revision",
	"analysis_runs":                    "user_id, id, type, version, input_revision, state, started_at, completed_at, lease_until, problem",
	"analysis_findings":                "user_id, id, analysis_type, transaction_id, kind, detection_json, run_id, first_detected_at, last_checked_at, status, dismissed, review_json, feedback_revision",
	"analysis_feedback":                "user_id, id, request_id, finding_id, run_id, created_at, payload_json",
	"analysis_promotions":              "user_id, pattern_key, rule_id, created_at, merchant_key",
	"analysis_transfer_links":          "user_id, leg_a, leg_b, finding_id, actor, created_at",
	"analysis_transfer_link_members":   "user_id, transaction_id, leg_a, leg_b",
	"analysis_fact_dirty":              "user_id, transaction_id, revision, kind",
	"analysis_payment_streams":         "user_id, stream_id, stats_json, member_ids_json, consumed_revision, identity_version",
	"receipts":                         receiptColumns,
	"blob_objects":                     "key, state, expires_at",
	"blob_data":                        "key, data",
	"sessions":                         "token, data, expiry",
	"identity_grants":                  "id, issuer, subject, sid, expiry, data",
	"identity_logout_marks":            "issuer, kind, identifier, seen_at, expiry",
	"identity_logout_tokens":           "issuer, jti, expiry",
	"users":                            "id, issuer, subject",
	"user_groups":                      "id, name, created_by_user_id, created_at",
	"group_members":                    "group_id, user_id, role, joined_at, display_name",
	"group_invites":                    "id, group_id, code_hash, created_by_user_id, expires_at, max_uses, used_count, revoked_at, created_at",
	"sharing_grants":                   "owner_user_id, transaction_id, audience_type, audience_id, intent, created_at",
	"sharing_copies":                   "recipient_user_id, copy_transaction_id, source_owner_id, source_transaction_id, link_id, source_revision, grant_audience_type, grant_audience_id, grant_reason, copied_at, refreshed_at",
	"inbox_share_state":                "recipient_user_id, owner_user_id, transaction_id, status, unread, dismissed, received_at, decided_at, copy_transaction_id",
	"sharing_policies":                 "owner_user_id, group_id, enabled, account_ids_json, start_date, end_date, version, updated_at",
	"sharing_visibility":               "owner_user_id, transaction_id, group_id, policy_version, updated_at",
	"sharing_audit":                    "id, owner_user_id, actor_user_id, kind, transaction_id, audience_type, audience_id, group_id, detail_json, created_at",
	"sharing_requests":                 "actor_user_id, request_id, action, owner_user_id, transaction_id, audience_type, audience_id, link_id, outcome_json, created_at",
	"accounts":                         "user_id, id, position, name, kind, min_balance, max_balance, color, display_basis, statement_closing_day, enabled",
	"account_displays":                 "user_id, account_id, display_json",
	"checkpoints":                      "user_id, id, position, model_account_id, balance, source, provider, observed_at",
	"checkpoint_available_balances":    "user_id, model_account_id, observed_at, available_balance",
	"statement_allocations":            "user_id, id, position, statement_id, transaction_id, amount, state, evidence, actor, created_at, updated_at",
	"statement_allocation_events":      "user_id, id, allocation_id, action, actor, created_at",
	"transactions":                     "user_id, id, name, source_account_id, destination_account_ids, amount_resolution_json, posted_time, transaction_time, source, pending, void",
	"transaction_provisional_postings": "user_id, transaction_id",
	"transaction_sim":                  "user_id, transaction_id, position, enabled, execution_order",
	"transaction_claims":               "user_id, transaction_id, fulfills_rule_id, fulfills_occurrence_date",
	"transaction_sync_keys":            "user_id, provider, bridge_account_id, bank_transaction_id, transaction_id",
	"suppressed_sync_keys":             "user_id, provider, bridge_account_id, bank_transaction_id, suppressed_at",
	"transaction_categories":           "user_id, transaction_id, category, source, producer, updated_at",
	"category_scan_progress":           "user_id, posted_time, transaction_id, updated_at",
	"category_evaluations":             "user_id, transaction_id, evidence_hash, classifier_version, outcome, attempts, next_attempt_at, problem_code, evaluated_at",
	"category_feedback":                "user_id, seq, transaction_id, action, category, name, direction, facts_json, created_at",
	"schema_migrations":                "name",
	"planned_purchases":                "user_id, id, position, name, funding_account_id, cost, earliest_date, priority, enabled",
	"recurrence_rules":                 "user_id, id, position, name, source_account_id, destinations, amount_resolution_json, recurrence_unit, recurrence_interval, recurrence_weekdays, recurrence_month_mode, start_date, end_date, annual_cap, priority, enabled",
	"evaluations":                      "user_id, type, instance_id, position, name, enabled, config_json",
	"model_metadata":                   "user_id, id, source_path, document_present",
	"payment_terms":                    "user_id, model_account_id, position, minimum_fixed, minimum_percent, due_day",
	"entity_ids":                       "user_id, id, kind",
	"account_links":                    "user_id, bridge_account_id, model_account_id, bridge_name, institution, currency, origin, last_seen_at",
	"pinned_evaluations":               "user_id, instance_id, position",
	"safe_spending_settings":           "user_id, id, settings_json",
	"sync_state":                       "user_id, id, last_sync_at",
	"sync_credentials":                 "user_id, id, access_url, bridge_host, updated_at, cards_json",
	"gmail_credentials":                "user_id, id, refresh_token, access_token, access_expiry, email_address, scopes, connected_at, pending_state, pending_at, lookback_days, last_history_id, last_scan_at",
	"email_receipts":                   "user_id, id, gmail_message_id, thread_id, from_address, subject, message_date, verdict, merchant, receipt_date, amount_text, amount_cents, currency, reference, confidence, diagnostics_json, producer, producer_version, status, correction_json, scanned_at",
	"amount_presets":                   "user_id, id, position, name, label, summary, when_use, amount_json, enabled",
	"provider_connections":             "user_id, id, provider_key, status, sync_cursor, last_synced_at",
	"projection_states":                "user_id, id, scope_id, revision, published_revision, dirty, projection_start, horizon_end, calendar_timezone, engine_version, trial_count, stochastic_seed, det_evaluations_json, stoch_evaluations_json",
	"projection_results":               "user_id, projection_state_id, revision, payload",
	"projection_events":                "user_id, projection_state_id, revision, date, sequence, event_json",
	"monte_carlo_statistics":           "user_id, projection_state_id, account_id, as_of_at, p10, p25, p50, p75, p90",
	"evaluation_outputs":               "user_id, projection_state_id, kind, instance_id, position, name, status, diagnostics_json, built_revision, deterministic_json, probabilistic_json",
}

var requiredSchemaIndexes = map[string]string{
	"identity_grant_subject":        "identity_grants",
	"transactions_category_scan":    "transactions",
	"category_evaluations_retry":    "category_evaluations",
	"category_feedback_user_txn":    "category_feedback",
	"group_members_account":         "group_members",
	"sharing_grants_grantee":        "sharing_grants",
	"sharing_copies_source":         "sharing_copies",
	"sharing_policies_group":        "sharing_policies",
	"sharing_audit_owner":           "sharing_audit",
	"inbox_share_state_recipient":   "inbox_share_state",
	"analysis_runs_latest":          "analysis_runs",
	"analysis_findings_transaction": "analysis_findings",
	"analysis_feedback_finding":     "analysis_feedback",
	"blob_cleanup":                  "blob_objects",
	"receipt_blob_key":              "receipts",
}

var requiredSchemaTriggers = map[string]string{
	"analysis_facts_insert":                   "transaction_source_facts",
	"analysis_facts_update":                   "transaction_source_facts",
	"analysis_facts_delete":                   "transaction_source_facts",
	"analysis_transaction_lifecycle":          "transactions",
	"analysis_transaction_sim_lifecycle":      "transaction_sim",
	"category_evaluations_facts_insert":       "transaction_source_facts",
	"category_evaluations_facts_update":       "transaction_source_facts",
	"category_evaluations_facts_delete":       "transaction_source_facts",
	"category_evaluations_transaction_update": "transactions",
	"receipt_blob_insert":                     "receipts",
	"receipt_blob_update":                     "receipts",
	"receipt_blob_delete":                     "receipts",
	"receipt_blob_replace":                    "receipts",
}

func validateSchemaObjects(db queryer) error {
	for table, columns := range requiredSchemaColumns {
		var count int
		if err := db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = ?`, table).Scan(&count); err != nil {
			return err
		}
		if count != 1 {
			return fmt.Errorf("%w: missing table %s", ErrSetupRequired, table)
		}
		err := db.QueryRow(`SELECT ` + columns + ` FROM ` + table + ` LIMIT 0`).Scan()
		if !errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("%w: incomplete table %s: %v", ErrSetupRequired, table, err)
		}
	}
	var count int
	for name, table := range requiredSchemaIndexes {
		if err := db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type = 'index' AND name = ? AND tbl_name = ?`, name, table).Scan(&count); err != nil {
			return err
		}
		if count != 1 {
			return fmt.Errorf("%w: missing %s index", ErrSetupRequired, name)
		}
	}
	for name, table := range requiredSchemaTriggers {
		if err := db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type = 'trigger' AND name = ? AND tbl_name = ?`, name, table).Scan(&count); err != nil {
			return err
		}
		if count != 1 {
			return fmt.Errorf("%w: missing schema trigger %s", ErrSetupRequired, name)
		}
	}
	return validateIncrementalTriggerBodies(db)
}

// expectedSchemaTables lists every current table SetupDatabase manages.
func expectedSchemaTables() []string {
	tables := make([]string, 0, len(requiredSchemaColumns))
	for table := range requiredSchemaColumns {
		tables = append(tables, table)
	}
	sort.Strings(tables)
	return tables
}
