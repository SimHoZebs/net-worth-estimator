// Package sqlite keeps retired social schema statements here so SetupDatabase
// still creates the same tables and indexes on every supported volume. No
// runtime handler, store method, or conversion reads these tables now.
package sqlite

// sharingSchemaStatements creates explicit cross-user consent rows. One row
// is one explicit intent for one transaction plus one audience: default intent
// is the row's absence, and explicit share and exclusion cannot coexist
// for the same audience because they share the primary key.
func sharingSchemaStatements() []string {
	statements := []string{
		`CREATE TABLE IF NOT EXISTS sharing_grants (
			owner_user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			transaction_id TEXT NOT NULL,
			audience_type TEXT NOT NULL CHECK (audience_type IN ('user', 'group', 'all')),
			audience_id TEXT NOT NULL DEFAULT '',
			intent TEXT NOT NULL CHECK (intent IN ('shared', 'excluded')),
			created_at INTEGER NOT NULL,
			PRIMARY KEY (owner_user_id, transaction_id, audience_type, audience_id),
			CHECK ((audience_type = 'all' AND audience_id = '' AND intent = 'excluded') OR (audience_type IN ('user', 'group') AND audience_id <> ''))
		)`,
		`CREATE INDEX IF NOT EXISTS sharing_grants_grantee ON sharing_grants(audience_type, audience_id, intent)`,
		// sharing_copies records the immutable tuple behind accept idempotency:
		// the recipient owner (recipient_user_id, copy_transaction_id) and the
		// source transaction (source_owner_id, source_transaction_id). The copy
		// itself is an ordinary transaction in the recipient's model:
		// revocation never rewrites or erases it. The remaining columns hold
		// the copy identity and the grant identifiers observed at accept time.
		`CREATE TABLE IF NOT EXISTS sharing_copies (
			recipient_user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			copy_transaction_id TEXT NOT NULL,
			source_owner_id TEXT NOT NULL,
			source_transaction_id TEXT NOT NULL,
			link_id TEXT NOT NULL,
			source_revision TEXT NOT NULL DEFAULT '',
			grant_audience_type TEXT NOT NULL DEFAULT '',
			grant_audience_id TEXT NOT NULL DEFAULT '',
			grant_reason TEXT NOT NULL DEFAULT '',
			copied_at INTEGER NOT NULL,
			refreshed_at INTEGER NOT NULL DEFAULT 0,
			PRIMARY KEY (recipient_user_id, copy_transaction_id),
			UNIQUE (link_id)
		)`,
		`CREATE INDEX IF NOT EXISTS sharing_copies_source ON sharing_copies(source_owner_id, source_transaction_id)`,
	}
	// The visibility index and audit log ship with the consent schema so
	// fresh and migrated databases gain them together.
	statements = append(statements, sharingPolicySchemaStatements()...)
	statements = append(statements, sharingVisibilitySchemaStatements()...)
	return append(statements, sharingAuditSchemaStatements()...)
}

// sharingPolicySchemaStatements creates the per-member preference table.
// Account IDs are a JSON list validated against the owner's accounts at
// write time; dangling IDs after account deletion match nothing. Group
// deletion cascades (backstopped by explicit cleanup in
// group deletion helpers); user deletion cascades with the user.
func sharingPolicySchemaStatements() []string {
	return []string{
		`CREATE TABLE IF NOT EXISTS sharing_policies (
			owner_user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			group_id TEXT NOT NULL REFERENCES user_groups(id) ON DELETE CASCADE,
			enabled INTEGER NOT NULL DEFAULT 0 CHECK (enabled IN (0, 1)),
			account_ids_json TEXT NOT NULL DEFAULT '[]',
			start_date TEXT NOT NULL DEFAULT '',
			end_date TEXT NOT NULL DEFAULT '',
			version INTEGER NOT NULL DEFAULT 1 CHECK (version >= 1),
			updated_at INTEGER NOT NULL,
			PRIMARY KEY (owner_user_id, group_id)
		)`,
		`CREATE INDEX IF NOT EXISTS sharing_policies_group ON sharing_policies(group_id, enabled)`,
	}
}

// sharingVisibilitySchemaStatements creates the reference index. Groups
// cascade as a backstop; every mutation path also deletes explicitly
// because SQLite only enforces cascades with foreign-key pragmas on.
func sharingVisibilitySchemaStatements() []string {
	return []string{
		`CREATE TABLE IF NOT EXISTS sharing_visibility (
			owner_user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			transaction_id TEXT NOT NULL,
			group_id TEXT NOT NULL REFERENCES user_groups(id) ON DELETE CASCADE,
			policy_version INTEGER NOT NULL CHECK (policy_version >= 1),
			updated_at INTEGER NOT NULL,
			PRIMARY KEY (owner_user_id, transaction_id, group_id)
		)`,
		`CREATE INDEX IF NOT EXISTS sharing_visibility_group ON sharing_visibility(group_id, owner_user_id, transaction_id)`,
	}
}

// sharingAuditSchemaStatements creates the consent audit log. Every
// policy, grant, and exclusion mutation appends one row with the actor,
// timestamp, and before/after coverage in the same transaction; idempotent
// retries that change nothing append nothing. The owner scope column is
// owner_user_id, matching the other sharing tables: the operator copy
// only carries tables with a user_id column, so audit history is never
// copied as a source reference. In scoped statements the auto-appended
// :user_id argument still binds the owner last per the placeholder
// convention; only the column name differs.
func sharingAuditSchemaStatements() []string {
	return []string{
		`CREATE TABLE IF NOT EXISTS sharing_audit (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			owner_user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			actor_user_id TEXT NOT NULL,
			kind TEXT NOT NULL CHECK (kind IN ('policy-set', 'policy-strip', 'policies-cleared', 'grant', 'revoke', 'exclude', 'unexclude', 'index-rebuild', 'copy-accepted', 'link-refreshed', 'split-created', 'split-updated', 'split-accepted')),
			transaction_id TEXT NOT NULL DEFAULT '',
			audience_type TEXT NOT NULL DEFAULT '',
			audience_id TEXT NOT NULL DEFAULT '',
			group_id TEXT NOT NULL DEFAULT '',
			detail_json TEXT NOT NULL DEFAULT '',
			created_at INTEGER NOT NULL
		)`,
		`CREATE INDEX IF NOT EXISTS sharing_audit_owner ON sharing_audit(owner_user_id, created_at)`,
	}
}

// inboxSchemaStatements creates per-recipient inbox state. One row is one
// recipient's relationship to one owner-scoped transaction: decision status,
// read and dismissed flags, sighting timestamps, and the accepted copy's
// ID for retry adoption. Rows are recipient-owned and vanish with the
// recipient; they never grant access to anyone.
func inboxSchemaStatements() []string {
	return []string{
		`CREATE TABLE IF NOT EXISTS inbox_share_state (
			recipient_user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			owner_user_id TEXT NOT NULL,
			transaction_id TEXT NOT NULL,
			status TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'accepted', 'declined')),
			unread INTEGER NOT NULL DEFAULT 1 CHECK (unread IN (0, 1)),
			dismissed INTEGER NOT NULL DEFAULT 0 CHECK (dismissed IN (0, 1)),
			received_at INTEGER NOT NULL,
			decided_at INTEGER NOT NULL DEFAULT 0,
			copy_transaction_id TEXT NOT NULL DEFAULT '',
			PRIMARY KEY (recipient_user_id, owner_user_id, transaction_id)
		)`,
		`CREATE INDEX IF NOT EXISTS inbox_share_state_recipient ON inbox_share_state(recipient_user_id, unread, dismissed)`,
	}
}

// sharingRequestsSchemaStatements creates the idempotency-key table.
// sharing_requests records one outcome row per (actor, request ID): a retry
// with the same key returns outcome_json without re-executing, while the
// same key naming a different action or target fails as a conflict. The
// outcome carries only the identities the operation already returns, never
// transaction evidence.
func sharingRequestsSchemaStatements() []string {
	return []string{
		`CREATE TABLE IF NOT EXISTS sharing_requests (
			actor_user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			request_id TEXT NOT NULL,
			action TEXT NOT NULL,
			owner_user_id TEXT NOT NULL,
			transaction_id TEXT NOT NULL,
			audience_type TEXT NOT NULL DEFAULT '',
			audience_id TEXT NOT NULL DEFAULT '',
			link_id TEXT NOT NULL DEFAULT '',
			outcome_json TEXT NOT NULL,
			created_at INTEGER NOT NULL,
			PRIMARY KEY (actor_user_id, request_id)
		)`,
	}
}
