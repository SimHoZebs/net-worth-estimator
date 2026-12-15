#!/bin/sh
# Pending migrations (cumulative frame):
#   account-classification-v1 - nullable accounts.kind_source column,
#     empty account_classifications log table, marker.
#   card-total-shares-v1 - empty card_total_shares consent table plus its
#     indexes, marker, and the widened sharing_audit kind CHECK (the
#     CREATE TABLE IF NOT EXISTS in setupdb never migrates an existing
#     audit table, so existing databases need the table rebuilt with the
#     card-total-share-set / card-total-share-revoked kinds).
#   sync-dead-columns-v1 - drops the never-read sync_credentials.cards_json
#     and provider_connections.sync_cursor / last_synced_at columns, marker.
#
# account-classification-v1 already applied in production (released; its
# marker is present there), so this script is cumulative until all three
# conversions retire together through MIGRATIONS.md:
#   - v1 marker/shape present: the v1 part is a no-op.
#   - v1 absent (pre-v1 databases): all conversions apply, in one
#     transaction.
#   - v1+v2 applied but sharing_audit still carries the old CHECK (the
#     state the first card-total-shares script left on existing
#     databases): repairable — convert rebuilds sharing_audit only and
#     every v1/v2 object stays untouched.
#   - any conversion half-applied, or v2 applied without v1: refuse
#     without writing.
# Additive only apart from the audit rebuild (which preserves every audit
# row and the AUTOINCREMENT sequence) and the dead-column drops (which
# preserve every remaining column of both sync tables). Full frame
# contract:
# MIGRATIONS.md.
set -eu

classifications_ddl="CREATE TABLE account_classifications (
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
)"

card_total_shares_ddl="CREATE TABLE card_total_shares (
	id TEXT PRIMARY KEY,
	user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	group_id TEXT NOT NULL REFERENCES user_groups(id) ON DELETE CASCADE,
	account_id TEXT NOT NULL,
	created_at INTEGER NOT NULL,
	revoked_at INTEGER
)"

card_total_shares_index_ddl="CREATE UNIQUE INDEX card_total_shares_active ON card_total_shares(user_id, group_id, account_id) WHERE revoked_at IS NULL;
CREATE INDEX card_total_shares_group ON card_total_shares(group_id, user_id);"

# The sharing_audit rebuild, copied from the current runtime DDL in
# sharingAuditSchemaStatements (old kinds plus the two card-total kinds),
# with the legacy-shape guard first so a database missing the table gets
# an empty old-shape table to rebuild from. FK-safe: foreign_keys is
# turned OFF before BEGIN by convert, the sequence is captured in a temp
# table before the drop (inserting explicit ids only restores max(id),
# which loses an advanced sequence), and a foreign_key_check guard row
# aborts the transaction under .bail if any FK would break.
audit_rebuild_sql="CREATE TABLE IF NOT EXISTS sharing_audit (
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
);
CREATE TEMP TABLE audit_sequence_guard(seq INTEGER NOT NULL);
INSERT INTO audit_sequence_guard(seq) SELECT COALESCE((SELECT seq FROM sqlite_sequence WHERE name = 'sharing_audit'), (SELECT COALESCE(MAX(id), 0) FROM sharing_audit));
CREATE TABLE sharing_audit_new (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	owner_user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	actor_user_id TEXT NOT NULL,
	kind TEXT NOT NULL CHECK (kind IN ('policy-set', 'policy-strip', 'policies-cleared', 'grant', 'revoke', 'exclude', 'unexclude', 'index-rebuild', 'copy-accepted', 'link-refreshed', 'split-created', 'split-updated', 'split-accepted', 'card-total-share-set', 'card-total-share-revoked')),
	transaction_id TEXT NOT NULL DEFAULT '',
	audience_type TEXT NOT NULL DEFAULT '',
	audience_id TEXT NOT NULL DEFAULT '',
	group_id TEXT NOT NULL DEFAULT '',
	detail_json TEXT NOT NULL DEFAULT '',
	created_at INTEGER NOT NULL
);
INSERT INTO sharing_audit_new(id, owner_user_id, actor_user_id, kind, transaction_id, audience_type, audience_id, group_id, detail_json, created_at)
	SELECT id, owner_user_id, actor_user_id, kind, transaction_id, audience_type, audience_id, group_id, detail_json, created_at FROM sharing_audit;
DROP TABLE sharing_audit;
ALTER TABLE sharing_audit_new RENAME TO sharing_audit;
CREATE INDEX sharing_audit_owner ON sharing_audit(owner_user_id, created_at);
INSERT INTO sqlite_sequence(name, seq) SELECT 'sharing_audit', (SELECT seq FROM audit_sequence_guard) WHERE NOT EXISTS (SELECT 1 FROM sqlite_sequence WHERE name = 'sharing_audit');
UPDATE sqlite_sequence SET seq = MAX(seq, (SELECT seq FROM audit_sequence_guard)) WHERE name = 'sharing_audit';
DROP TABLE audit_sequence_guard;
CREATE TEMP TABLE audit_fk_guard(x INTEGER NOT NULL CHECK (x = 0));
INSERT INTO audit_fk_guard(x) SELECT COUNT(*) FROM pragma_foreign_key_check;
DROP TABLE audit_fk_guard;"

# shape_counts <db> prints "<v1 marker>|<kind_source column>|<classifications
# table>|<v2 marker>|<card_total_shares table>|<audit CHECK widened>|<v3
# marker>|<dead sync columns present>". The audit component probes
# sqlite_master sql for the new kinds: 1 only when the stored CHECK already
# admits them. The dead-column component counts cards_json, sync_cursor,
# and last_synced_at still present: 3 before the v3 conversion, 0 after.
shape_counts() {
	sqlite3 -readonly "$1" "
		SELECT
			(SELECT COUNT(*) FROM schema_migrations WHERE name = 'account-classification-v1'),
			(SELECT COUNT(*) FROM pragma_table_info('accounts') WHERE name = 'kind_source'),
			(SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = 'account_classifications'),
			(SELECT COUNT(*) FROM schema_migrations WHERE name = 'card-total-shares-v1'),
			(SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = 'card_total_shares'),
			(SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = 'sharing_audit' AND sql LIKE '%card-total-share-set%' AND sql LIKE '%card-total-share-revoked%'),
			(SELECT COUNT(*) FROM schema_migrations WHERE name = 'sync-dead-columns-v1'),
			(SELECT COUNT(*) FROM pragma_table_info('sync_credentials') WHERE name = 'cards_json')
				+ (SELECT COUNT(*) FROM pragma_table_info('provider_connections') WHERE name = 'sync_cursor')
				+ (SELECT COUNT(*) FROM pragma_table_info('provider_connections') WHERE name = 'last_synced_at');"
}

# partial_shape <counts> names the half-applied conversion. The audit
# component is never itself partial: old CHECK is repairable in place.
partial_shape() {
	v1_marker=$(printf '%s' "$1" | cut -d'|' -f1)
	v1_column=$(printf '%s' "$1" | cut -d'|' -f2)
	v1_table=$(printf '%s' "$1" | cut -d'|' -f3)
	v2_marker=$(printf '%s' "$1" | cut -d'|' -f4)
	v2_table=$(printf '%s' "$1" | cut -d'|' -f5)
	case "$v1_marker$v1_column$v1_table" in
	000|111) ;;
	*) echo "account-classification-v1"; return ;;
	esac
	case "$v2_marker$v2_table" in
	00|11) ;;
	*) echo "card-total-shares-v1"; return ;;
	esac
	v3_marker=$(printf '%s' "$1" | cut -d'|' -f7)
	dead_columns=$(printf '%s' "$1" | cut -d'|' -f8)
	case "$v3_marker|$dead_columns" in
	"1|0"|"0|3") ;;
	*) echo "sync-dead-columns-v1"; return ;;
	esac
	echo "inconsistent cumulative"
}

# audit_preserved <db> <backup> prints 1 when sharing_audit rows and its
# AUTOINCREMENT sequence are identical between the two databases.
audit_preserved() {
	sqlite3 -readonly "$1" "
		ATTACH DATABASE '$2' AS before;
		SELECT (SELECT COUNT(*) FROM main.sharing_audit) = (SELECT COUNT(*) FROM before.sharing_audit)
			AND NOT EXISTS(SELECT * FROM main.sharing_audit EXCEPT SELECT * FROM before.sharing_audit)
			AND NOT EXISTS(SELECT * FROM before.sharing_audit EXCEPT SELECT * FROM main.sharing_audit)
			AND COALESCE((SELECT seq FROM main.sqlite_sequence WHERE name = 'sharing_audit'), 0) = COALESCE((SELECT seq FROM before.sqlite_sequence WHERE name = 'sharing_audit'), 0);"
}

case "${1:-}" in
check-applied)
	db=$2
	counts=$(shape_counts "$db") || exit 2
	[ "$counts" = "1|1|1|1|1|1|1|0" ] && exit 0
	exit 1
	;;
changed-tables)
	echo "accounts account_classifications card_total_shares provider_connections schema_migrations sharing_audit sync_credentials"
	;;
convert)
	db=$2
	counts=$(shape_counts "$db")
	v1_marker=$(printf '%s' "$counts" | cut -d'|' -f1)
	v1_column=$(printf '%s' "$counts" | cut -d'|' -f2)
	v1_table=$(printf '%s' "$counts" | cut -d'|' -f3)
	v2_marker=$(printf '%s' "$counts" | cut -d'|' -f4)
	v2_table=$(printf '%s' "$counts" | cut -d'|' -f5)
	audit_widened=$(printf '%s' "$counts" | cut -d'|' -f6)
	v3_marker=$(printf '%s' "$counts" | cut -d'|' -f7)
	dead_columns=$(printf '%s' "$counts" | cut -d'|' -f8)
	case "$v1_marker$v1_column$v1_table" in
	000|111) ;;
	*)
		echo "pending-migration: refusing partial $(partial_shape "$counts") shape ($counts)" >&2
		exit 1
		;;
	esac
	case "$v2_marker$v2_table" in
	00|11) ;;
	*)
		echo "pending-migration: refusing partial $(partial_shape "$counts") shape ($counts)" >&2
		exit 1
		;;
	esac
	case "$v3_marker|$dead_columns" in
	"1|0"|"0|3") ;;
	*)
		echo "pending-migration: refusing partial $(partial_shape "$counts") shape ($counts)" >&2
		exit 1
		;;
	esac
	if [ "$v1_marker$v1_column$v1_table" = "000" ] && [ "$v2_marker$v2_table" = "11" ]; then
		echo "pending-migration: refusing partial $(partial_shape "$counts") shape ($counts)" >&2
		exit 1
	fi
	apply_v1=0
	[ "$v1_marker$v1_column$v1_table" = "000" ] && apply_v1=1
	apply_v2=0
	[ "$v2_marker$v2_table" = "00" ] && apply_v2=1
	rebuild_audit=0
	[ "$audit_widened" = "0" ] && rebuild_audit=1
	apply_v3=0
	[ "$v3_marker|$dead_columns" = "0|3" ] && apply_v3=1
	if [ "$apply_v1" = 0 ] && [ "$apply_v2" = 0 ] && [ "$rebuild_audit" = 0 ] && [ "$apply_v3" = 0 ]; then
		exit 0
	fi
	sql=".bail on"
	if [ "$rebuild_audit" = 1 ]; then
		sql="$sql
PRAGMA foreign_keys=OFF;"
	fi
	sql="$sql
BEGIN;"
	if [ "$apply_v1" = 1 ]; then
		sql="$sql
ALTER TABLE accounts ADD COLUMN kind_source TEXT;
$classifications_ddl;
INSERT INTO schema_migrations(name) VALUES ('account-classification-v1');"
	fi
	if [ "$apply_v2" = 1 ]; then
		sql="$sql
$card_total_shares_ddl;
$card_total_shares_index_ddl
INSERT INTO schema_migrations(name) VALUES ('card-total-shares-v1');"
	fi
	if [ "$rebuild_audit" = 1 ]; then
		sql="$sql
$audit_rebuild_sql"
	fi
	if [ "$apply_v3" = 1 ]; then
		sql="$sql
ALTER TABLE sync_credentials DROP COLUMN cards_json;
ALTER TABLE provider_connections DROP COLUMN sync_cursor;
ALTER TABLE provider_connections DROP COLUMN last_synced_at;
INSERT INTO schema_migrations(name) VALUES ('sync-dead-columns-v1');"
	fi
	sql="$sql
COMMIT;"
	if [ "$rebuild_audit" = 1 ]; then
		sql="$sql
PRAGMA foreign_keys=ON;"
	fi
	printf '%s\n' "$sql" | sqlite3 "$db"
	;;
verify)
	db=$2
	backup=$3
	counts=$(shape_counts "$db")
	[ "$counts" = "1|1|1|1|1|1|1|0" ] || { echo "pending-migration: shape not applied ($counts)" >&2; exit 1; }
	before_counts=$(shape_counts "$backup")
	before6=$(printf '%s' "$before_counts" | cut -d'|' -f1-6)
	v3_marker_before=$(printf '%s' "$before_counts" | cut -d'|' -f7)
	dead_before=$(printf '%s' "$before_counts" | cut -d'|' -f8)
	case "$v3_marker_before|$dead_before" in
	"1|0"|"0|3") ;;
	*)
		echo "pending-migration: refusing partial $(partial_shape "$before_counts") shape in backup ($before_counts)" >&2
		exit 1
		;;
	esac
	v3_delta=0
	[ "$v3_marker_before|$dead_before" = "0|3" ] && v3_delta=1
	case "$before6" in
	"0|0|0|0|0|0"|"0|0|0|0|0|1")
		# The v1/v2 conversions newly applied: keep the original
		# account-classification-v1 provenance invariants, and
		# require the new table to start empty.
		non_nil=$(sqlite3 -readonly "$db" "SELECT COUNT(*) FROM accounts WHERE kind_source IS NOT NULL;")
		[ "$non_nil" = 0 ] || { echo "pending-migration: existing accounts gained provenance" >&2; exit 1; }
		rows=$(sqlite3 -readonly "$db" "SELECT COUNT(*) FROM account_classifications;")
		[ "$rows" = 0 ] || { echo "pending-migration: conversion created classification rows" >&2; exit 1; }
		shares=$(sqlite3 -readonly "$db" "SELECT COUNT(*) FROM card_total_shares;")
		[ "$shares" = 0 ] || { echo "pending-migration: conversion created card-total share rows" >&2; exit 1; }
		preserved=$(sqlite3 -readonly "$db" "
			ATTACH DATABASE '$backup' AS before;
			SELECT (SELECT COUNT(*) FROM main.accounts) = (SELECT COUNT(*) FROM before.accounts)
				AND (SELECT COUNT(*) FROM main.schema_migrations) = (SELECT COUNT(*) FROM before.schema_migrations) + $((2 + v3_delta));")
		[ "$preserved" = 1 ] || { echo "pending-migration: account or marker rows not preserved" >&2; exit 1; }
		;;
	"1|1|1|0|0|0"|"1|1|1|0|0|1")
		# Only card-total-shares-v1 newly applied: the v1 tables
		# must be row-identical to the backup (their data, which
		# may already carry provenance and classifications, is
		# untouched), and the new table starts empty.
		shares=$(sqlite3 -readonly "$db" "SELECT COUNT(*) FROM card_total_shares;")
		[ "$shares" = 0 ] || { echo "pending-migration: conversion created card-total share rows" >&2; exit 1; }
		preserved=$(sqlite3 -readonly "$db" "
			ATTACH DATABASE '$backup' AS before;
			SELECT (SELECT COUNT(*) FROM main.accounts) = (SELECT COUNT(*) FROM before.accounts)
				AND NOT EXISTS(SELECT * FROM main.accounts EXCEPT SELECT * FROM before.accounts)
				AND NOT EXISTS(SELECT * FROM before.accounts EXCEPT SELECT * FROM main.accounts)
				AND (SELECT COUNT(*) FROM main.account_classifications) = (SELECT COUNT(*) FROM before.account_classifications)
				AND NOT EXISTS(SELECT * FROM main.account_classifications EXCEPT SELECT * FROM before.account_classifications)
				AND NOT EXISTS(SELECT * FROM before.account_classifications EXCEPT SELECT * FROM main.account_classifications)
				AND (SELECT COUNT(*) FROM main.schema_migrations) = (SELECT COUNT(*) FROM before.schema_migrations) + $((1 + v3_delta));")
		[ "$preserved" = 1 ] || { echo "pending-migration: v1 data changed while adding card_total_shares" >&2; exit 1; }
		;;
	"1|1|1|1|1|0")
		# Audit-rebuild repair only: every v1/v2 object and marker
		# is untouched; only sharing_audit's CHECK widened (its
		# rows and sequence are proven by the common check below).
		preserved=$(sqlite3 -readonly "$db" "
			ATTACH DATABASE '$backup' AS before;
			SELECT (SELECT COUNT(*) FROM main.accounts) = (SELECT COUNT(*) FROM before.accounts)
				AND NOT EXISTS(SELECT * FROM main.accounts EXCEPT SELECT * FROM before.accounts)
				AND NOT EXISTS(SELECT * FROM before.accounts EXCEPT SELECT * FROM main.accounts)
				AND (SELECT COUNT(*) FROM main.account_classifications) = (SELECT COUNT(*) FROM before.account_classifications)
				AND NOT EXISTS(SELECT * FROM main.account_classifications EXCEPT SELECT * FROM before.account_classifications)
				AND NOT EXISTS(SELECT * FROM before.account_classifications EXCEPT SELECT * FROM main.account_classifications)
				AND (SELECT COUNT(*) FROM main.card_total_shares) = (SELECT COUNT(*) FROM before.card_total_shares)
				AND NOT EXISTS(SELECT * FROM main.card_total_shares EXCEPT SELECT * FROM before.card_total_shares)
				AND NOT EXISTS(SELECT * FROM before.card_total_shares EXCEPT SELECT * FROM main.card_total_shares)
				AND (SELECT COUNT(*) FROM main.schema_migrations) = (SELECT COUNT(*) FROM before.schema_migrations) + $v3_delta;")
		[ "$preserved" = 1 ] || { echo "pending-migration: v1/v2 data changed while rebuilding sharing_audit" >&2; exit 1; }
		;;
	"1|1|1|1|1|1")
		# Already fully applied (direct verify of a no-op): both
		# conversion tables keep their backup row counts.
		preserved=$(sqlite3 -readonly "$db" "
			ATTACH DATABASE '$backup' AS before;
			SELECT (SELECT COUNT(*) FROM main.account_classifications) = (SELECT COUNT(*) FROM before.account_classifications)
				AND (SELECT COUNT(*) FROM main.card_total_shares) = (SELECT COUNT(*) FROM before.card_total_shares)
				AND (SELECT COUNT(*) FROM main.schema_migrations) = (SELECT COUNT(*) FROM before.schema_migrations) + $v3_delta;")
		[ "$preserved" = 1 ] || { echo "pending-migration: applied tables changed against the backup" >&2; exit 1; }
		;;
	*)
		echo "pending-migration: refusing partial $(partial_shape "$before_counts") shape in backup ($before_counts)" >&2
		exit 1
		;;
	esac
	# Every path proves the audit log itself: rows byte-identical and
	# the AUTOINCREMENT sequence unchanged, whether the rebuild ran in
	# this conversion or the table was already widened.
	audit_ok=$(audit_preserved "$db" "$backup")
	[ "$audit_ok" = 1 ] || { echo "pending-migration: sharing_audit rows or sequence not preserved" >&2; exit 1; }
	# Every path proves the sync tables: all remaining columns identical
	# to the backup, whether the dead-column drops ran here or the table
	# already carried the current shape.
	sync_ok=$(sqlite3 -readonly "$db" "
		ATTACH DATABASE '$backup' AS before;
		SELECT (SELECT COUNT(*) FROM main.sync_credentials) = (SELECT COUNT(*) FROM before.sync_credentials)
			AND NOT EXISTS(SELECT user_id, id, access_url, bridge_host, updated_at FROM main.sync_credentials EXCEPT SELECT user_id, id, access_url, bridge_host, updated_at FROM before.sync_credentials)
			AND NOT EXISTS(SELECT user_id, id, access_url, bridge_host, updated_at FROM before.sync_credentials EXCEPT SELECT user_id, id, access_url, bridge_host, updated_at FROM main.sync_credentials)
			AND (SELECT COUNT(*) FROM main.provider_connections) = (SELECT COUNT(*) FROM before.provider_connections)
			AND NOT EXISTS(SELECT user_id, id, provider_key, status FROM main.provider_connections EXCEPT SELECT user_id, id, provider_key, status FROM before.provider_connections)
			AND NOT EXISTS(SELECT user_id, id, provider_key, status FROM before.provider_connections EXCEPT SELECT user_id, id, provider_key, status FROM main.provider_connections);")
	[ "$sync_ok" = 1 ] || { echo "pending-migration: sync credential or connection rows not preserved" >&2; exit 1; }
	;;
*)
	echo "usage: $0 <check-applied|changed-tables|convert|verify> ..." >&2
	exit 2
	;;
esac
