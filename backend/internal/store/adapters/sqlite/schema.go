package sqlite

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/simhozebs/net-worth-estimator/backend/internal/amountrecipes"
	blobsqlite "github.com/simhozebs/net-worth-estimator/backend/internal/blobstore/adapters/sqlite"
)

// Schema owns the current SQLite DDL. Row methods operate on tables but never
// define them. SetupDatabase alone creates the shared schema.

// seedUserTables runs only in the transaction that first creates a user.
// A later ensure never restores factory presets that the owner deleted.
func seedUserTables(tx *userTx) error {
	if _, err := tx.Exec(`INSERT OR IGNORE INTO model_metadata (user_id, id, source_path, document_present) VALUES (?, 1, '', 0)`); err != nil {
		return fmt.Errorf("ensure model metadata: %w", err)
	}
	if _, err := tx.Exec(`INSERT OR IGNORE INTO sync_state (user_id, id, last_sync_at) VALUES (?, 1, '')`); err != nil {
		return fmt.Errorf("ensure sync state: %w", err)
	}
	if _, err := tx.Exec(`INSERT OR IGNORE INTO sync_credentials (user_id, id, access_url, bridge_host, updated_at) VALUES (?, 1, '', '', '')`); err != nil {
		return fmt.Errorf("ensure sync credentials: %w", err)
	}
	var presetCount int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM amount_presets WHERE user_id = ?`).Scan(&presetCount); err != nil {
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
				`INSERT INTO amount_presets (id, position, name, label, summary, when_use, amount_json, enabled, user_id) VALUES (?,?,?,?,?,?,?,?, ?)`,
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

// accountClassificationsDDL is the append-only provisioning classification
// log: one row per sync-provisioned account, written in the same
// transaction as the account. Outcome columns close the row when the owner
// reverts, corrects, or supersedes the decision; dismissed_at records only
// that the Inbox notice was dismissed, never a label. Model account ids are
// deliberately not foreign keys: the log outlives account deletion and
// model replacement as history.
const accountClassificationsDDL = `CREATE TABLE IF NOT EXISTS account_classifications (
	user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	id TEXT NOT NULL,
	model_account_id TEXT NOT NULL,
	bridge_account_id TEXT NOT NULL,
	decided_at INTEGER NOT NULL,
	actor TEXT NOT NULL DEFAULT 'system',
	rule_version TEXT NOT NULL,
	from_kind TEXT,
	to_kind TEXT NOT NULL,
	signals_json TEXT NOT NULL DEFAULT '[]',
	outcome TEXT NOT NULL DEFAULT 'active' CHECK (outcome IN ('active', 'reverted', 'corrected', 'superseded')),
	outcome_kind TEXT,
	outcome_at INTEGER,
	outcome_actor TEXT NOT NULL DEFAULT '',
	dismissed_at INTEGER,
	sync_batch_id TEXT NOT NULL,
	PRIMARY KEY (user_id, id)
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
		`CREATE TABLE IF NOT EXISTS financial_profiles (
			user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			id INTEGER NOT NULL CHECK (id = 1),
			profile_json TEXT NOT NULL,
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
			statement_closing_day INTEGER,
			statement_closing_day_source TEXT,
			kind_source TEXT,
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
		accountClassificationsDDL,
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
		modelRevisionsDDL,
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
		`CREATE TABLE IF NOT EXISTS provider_connections (
			user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			id TEXT NOT NULL,
			provider_key TEXT NOT NULL,
			status TEXT NOT NULL DEFAULT '',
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
			engine_version TEXT NOT NULL DEFAULT 'v4',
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
		// Dormant: retained for schema and migration compatibility. No runtime
		// path reads or writes stochastic band statistics any more.
		`CREATE TABLE IF NOT EXISTS monte_carlo_statistics (
			user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			projection_state_id TEXT NOT NULL,
			account_id TEXT NOT NULL,
			as_of_at TEXT NOT NULL,
			is_historical INTEGER NOT NULL DEFAULT 0,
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

// schemaMigrationMarkers is the one list of fresh-database
// schema_migrations rows. Runtime setup inserts them from
// allSetupStatements; a pending deploy migration may read them but never
// generates them.
var schemaMigrationMarkers = []string{
	"receipt-evidence-v1",
	"statement-closing-day-v1",
	"statement-closing-day-nullable-v1",
	"derived-card-statements-v1",
	"financial-profile-v1",
	"transaction-analysis-v1",
	"analysis-transfer-links-v1",
	"analysis-feedback-v1",
	"account-classification-v1",
	"card-total-shares-v1",
	"sync-dead-columns-v1",
	"receipt-blobs-v1",
	sharedSchemaVersion,
}

// allSetupStatements returns every DDL statement SetupDatabase executes for
// a fresh database, in order. Schema validation derives its required lists
// from these statements, so adding or dropping a table, index, or trigger
// is a single-place edit here. Fresh-database migration markers are
// appended here, after every table they could reference exists.
func allSetupStatements() []string {
	statements := schemaStatements()
	statements = append(statements, analysisSchemaStatements()...)
	statements = append(statements, analysisFeedbackSchemaStatements...)
	statements = append(statements, receiptBlobSchemaObjects...)
	statements = append(statements, modelRevisionTriggerStatements()...)
	for _, marker := range schemaMigrationMarkers {
		statements = append(statements, "INSERT OR IGNORE INTO schema_migrations(name) VALUES ('"+marker+"')")
	}
	return statements
}

// schemaRequirements holds the derived validation lists: every table with
// its DDL-ordered columns, every explicit index with its table, and every
// trigger with its table.
type schemaRequirements struct {
	columns  map[string]string
	indexes  map[string]string
	triggers map[string]string
}

// mustDeriveSchemaRequirements builds a fresh in-memory database from the
// setup DDL and reads sqlite_master plus pragma_table_info so the required
// lists cannot drift from the DDL. It panics on failure because the DDL is
// static: a failure is a programmer error caught at build or test time.
func mustDeriveSchemaRequirements() schemaRequirements {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		panic(fmt.Sprintf("derive schema requirements: %v", err))
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	for _, statement := range allSetupStatements() {
		if _, err := db.Exec(statement); err != nil {
			panic(fmt.Sprintf("derive schema requirements: %v", err))
		}
	}
	columns := map[string]string{}
	tableRows, err := db.Query(`SELECT name FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite_%'`)
	if err != nil {
		panic(fmt.Sprintf("derive schema requirements: %v", err))
	}
	var tables []string
	for tableRows.Next() {
		var name string
		if err := tableRows.Scan(&name); err != nil {
			tableRows.Close()
			panic(fmt.Sprintf("derive schema requirements: %v", err))
		}
		tables = append(tables, name)
	}
	if err := tableRows.Err(); err != nil {
		tableRows.Close()
		panic(fmt.Sprintf("derive schema requirements: %v", err))
	}
	tableRows.Close()
	for _, table := range tables {
		quoted := `"` + strings.ReplaceAll(table, `"`, `""`) + `"`
		columnRows, err := db.Query(`SELECT name FROM pragma_table_info(` + quoted + `) ORDER BY cid`)
		if err != nil {
			panic(fmt.Sprintf("derive schema requirements: %v", err))
		}
		var names []string
		for columnRows.Next() {
			var name string
			if err := columnRows.Scan(&name); err != nil {
				columnRows.Close()
				panic(fmt.Sprintf("derive schema requirements: %v", err))
			}
			names = append(names, name)
		}
		if err := columnRows.Err(); err != nil {
			columnRows.Close()
			panic(fmt.Sprintf("derive schema requirements: %v", err))
		}
		columnRows.Close()
		columns[table] = strings.Join(names, ", ")
	}
	indexes := map[string]string{}
	indexRows, err := db.Query(`SELECT name, tbl_name FROM sqlite_master WHERE type = 'index' AND name NOT LIKE 'sqlite_autoindex%'`)
	if err != nil {
		panic(fmt.Sprintf("derive schema requirements: %v", err))
	}
	for indexRows.Next() {
		var name, table string
		if err := indexRows.Scan(&name, &table); err != nil {
			indexRows.Close()
			panic(fmt.Sprintf("derive schema requirements: %v", err))
		}
		indexes[name] = table
	}
	if err := indexRows.Err(); err != nil {
		indexRows.Close()
		panic(fmt.Sprintf("derive schema requirements: %v", err))
	}
	indexRows.Close()
	triggers := map[string]string{}
	triggerRows, err := db.Query(`SELECT name, tbl_name FROM sqlite_master WHERE type = 'trigger'`)
	if err != nil {
		panic(fmt.Sprintf("derive schema requirements: %v", err))
	}
	for triggerRows.Next() {
		var name, table string
		if err := triggerRows.Scan(&name, &table); err != nil {
			triggerRows.Close()
			panic(fmt.Sprintf("derive schema requirements: %v", err))
		}
		triggers[name] = table
	}
	if err := triggerRows.Err(); err != nil {
		triggerRows.Close()
		panic(fmt.Sprintf("derive schema requirements: %v", err))
	}
	triggerRows.Close()
	return schemaRequirements{columns: columns, indexes: indexes, triggers: triggers}
}

var derivedSchemaRequirements = mustDeriveSchemaRequirements()

// requiredSchemaColumns covers every application table, including identity.
// It is derived from the setup DDL at init time, so a schema edit cannot
// leave validation behind. Validation prepares read-only queries; it never
// executes DDL or repairs shape.
var requiredSchemaColumns = derivedSchemaRequirements.columns

var requiredSchemaIndexes = derivedSchemaRequirements.indexes

var requiredSchemaTriggers = derivedSchemaRequirements.triggers

func validateSchemaObjects(db queryer) error {
	// The current shape stores unknown closing days as NULL; the column is
	// nullable with no default and the superseding marker is provisioned.
	// A NOT NULL or DEFAULT 19 shape is rejected.
	var marked int
	if err := db.QueryRow(`SELECT COUNT(*) FROM schema_migrations WHERE name = 'statement-closing-day-nullable-v1'`).Scan(&marked); err != nil {
		return err
	}
	if marked != 1 {
		return fmt.Errorf("%w: missing statement-closing-day-nullable-v1 marker", ErrSetupRequired)
	}
	// A fresh database records financial-profile-v1 to show it needs no
	// profile conversion; the offline migration provisions the marker on
	// upgraded databases. Runtime requires it like every other marker.
	if err := db.QueryRow(`SELECT COUNT(*) FROM schema_migrations WHERE name = 'financial-profile-v1'`).Scan(&marked); err != nil {
		return err
	}
	if marked != 1 {
		return fmt.Errorf("%w: missing financial-profile-v1 marker", ErrSetupRequired)
	}
	var notNull int
	if err := db.QueryRow(`SELECT COUNT(*) FROM pragma_table_info('accounts') WHERE name = 'statement_closing_day' AND "notnull" != 0`).Scan(&notNull); err != nil {
		return err
	}
	if notNull != 0 {
		return fmt.Errorf("%w: accounts.statement_closing_day must be nullable", ErrSetupRequired)
	}
	var hasDefault int
	if err := db.QueryRow(`SELECT COUNT(*) FROM pragma_table_info('accounts') WHERE name = 'statement_closing_day' AND "dflt_value" IS NOT NULL`).Scan(&hasDefault); err != nil {
		return err
	}
	if hasDefault != 0 {
		return fmt.Errorf("%w: accounts.statement_closing_day must have no default", ErrSetupRequired)
	}
	var sourceNotNull int
	if err := db.QueryRow(`SELECT COUNT(*) FROM pragma_table_info('accounts') WHERE name = 'statement_closing_day_source' AND "notnull" != 0`).Scan(&sourceNotNull); err != nil {
		return err
	}
	if sourceNotNull != 0 {
		return fmt.Errorf("%w: accounts.statement_closing_day_source must be nullable", ErrSetupRequired)
	}
	var sourceDefault int
	if err := db.QueryRow(`SELECT COUNT(*) FROM pragma_table_info('accounts') WHERE name = 'statement_closing_day_source' AND "dflt_value" IS NOT NULL`).Scan(&sourceDefault); err != nil {
		return err
	}
	if sourceDefault != 0 {
		return fmt.Errorf("%w: accounts.statement_closing_day_source must have no default", ErrSetupRequired)
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM schema_migrations WHERE name = 'account-classification-v1'`).Scan(&marked); err != nil {
		return err
	}
	if marked != 1 {
		return fmt.Errorf("%w: missing account-classification-v1 marker", ErrSetupRequired)
	}
	// The pending conversion rebuilds sharing_audit with the widened
	// card-total kind CHECK and writes this marker in the same
	// transaction. The marker is the only runtime-visible proof of the
	// CHECK: table/column/index validation cannot see CHECK drift, and
	// CREATE TABLE IF NOT EXISTS never rewrites an existing audit table.
	if err := db.QueryRow(`SELECT COUNT(*) FROM schema_migrations WHERE name = 'card-total-shares-v1'`).Scan(&marked); err != nil {
		return err
	}
	if marked != 1 {
		return fmt.Errorf("%w: missing card-total-shares-v1 marker", ErrSetupRequired)
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM schema_migrations WHERE name = 'sync-dead-columns-v1'`).Scan(&marked); err != nil {
		return err
	}
	if marked != 1 {
		return fmt.Errorf("%w: missing sync-dead-columns-v1 marker", ErrSetupRequired)
	}
	// The dead sync columns are dropped by the offline pending migration;
	// a database still carrying any of them is not the current schema.
	for _, dead := range []string{
		`SELECT COUNT(*) FROM pragma_table_info('sync_credentials') WHERE name = 'cards_json'`,
		`SELECT COUNT(*) FROM pragma_table_info('provider_connections') WHERE name = 'sync_cursor'`,
		`SELECT COUNT(*) FROM pragma_table_info('provider_connections') WHERE name = 'last_synced_at'`,
	} {
		var deadCount int
		if err := db.QueryRow(dead).Scan(&deadCount); err != nil {
			return err
		}
		if deadCount != 0 {
			return fmt.Errorf("%w: dead sync column still present (%s)", ErrSetupRequired, dead)
		}
	}
	var kindSourceNotNull int
	if err := db.QueryRow(`SELECT COUNT(*) FROM pragma_table_info('accounts') WHERE name = 'kind_source' AND "notnull" != 0`).Scan(&kindSourceNotNull); err != nil {
		return err
	}
	if kindSourceNotNull != 0 {
		return fmt.Errorf("%w: accounts.kind_source must be nullable", ErrSetupRequired)
	}
	var kindSourceDefault int
	if err := db.QueryRow(`SELECT COUNT(*) FROM pragma_table_info('accounts') WHERE name = 'kind_source' AND "dflt_value" IS NOT NULL`).Scan(&kindSourceDefault); err != nil {
		return err
	}
	if kindSourceDefault != 0 {
		return fmt.Errorf("%w: accounts.kind_source must have no default", ErrSetupRequired)
	}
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
	if err := validateIncrementalTriggerBodies(db); err != nil {
		return err
	}
	return validateModelRevisionTriggerBodies(db)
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
