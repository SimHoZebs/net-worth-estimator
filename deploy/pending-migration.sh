#!/bin/sh
# Pending migration: account-classification-v1.
#
# Additive only: adds the nullable accounts.kind_source column (existing
# rows keep NULL provenance), creates the empty account_classifications log
# table, and records the schema_migrations marker. No financial row is
# rewritten and no user's data is touched beyond the new empty/nil values.
# Full frame contract: MIGRATIONS.md.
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

# shape_counts <db> prints "<marker>|<kind_source_column>|<classifications_table>".
shape_counts() {
	sqlite3 -readonly "$1" "
		SELECT
			(SELECT COUNT(*) FROM schema_migrations WHERE name = 'account-classification-v1'),
			(SELECT COUNT(*) FROM pragma_table_info('accounts') WHERE name = 'kind_source'),
			(SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = 'account_classifications');"
}

case "${1:-}" in
check-applied)
	db=$2
	counts=$(shape_counts "$db") || exit 2
	[ "$counts" = "1|1|1" ] && exit 0
	exit 1
	;;
changed-tables)
	echo "accounts account_classifications schema_migrations"
	;;
convert)
	db=$2
	counts=$(shape_counts "$db")
	case "$counts" in
	"1|1|1")
		exit 0
		;;
	"0|0|0") ;;
	*)
		echo "pending-migration: refusing partial account-classification-v1 shape ($counts)" >&2
		exit 1
		;;
	esac
	sqlite3 "$db" <<-SQL
	.bail on
	BEGIN;
	ALTER TABLE accounts ADD COLUMN kind_source TEXT;
	$classifications_ddl;
	INSERT INTO schema_migrations(name) VALUES ('account-classification-v1');
	COMMIT;
	SQL
	;;
verify)
	db=$2
	backup=$3
	counts=$(shape_counts "$db")
	[ "$counts" = "1|1|1" ] || { echo "pending-migration: shape not applied ($counts)" >&2; exit 1; }
	# Existing accounts keep nil provenance; the conversion writes no rows.
	non_nil=$(sqlite3 -readonly "$db" "SELECT COUNT(*) FROM accounts WHERE kind_source IS NOT NULL;")
	[ "$non_nil" = 0 ] || { echo "pending-migration: existing accounts gained provenance" >&2; exit 1; }
	rows=$(sqlite3 -readonly "$db" "SELECT COUNT(*) FROM account_classifications;")
	[ "$rows" = 0 ] || { echo "pending-migration: conversion created classification rows" >&2; exit 1; }
	# Account rows are preserved count-for-count against the backup.
	preserved=$(sqlite3 -readonly "$db" "
		ATTACH DATABASE '$backup' AS before;
		SELECT (SELECT COUNT(*) FROM main.accounts) = (SELECT COUNT(*) FROM before.accounts)
			AND (SELECT COUNT(*) FROM main.schema_migrations) = (SELECT COUNT(*) FROM before.schema_migrations) + 1;")
	[ "$preserved" = 1 ] || { echo "pending-migration: account or marker rows not preserved" >&2; exit 1; }
	;;
*)
	echo "usage: $0 <check-applied|changed-tables|convert|verify> ..." >&2
	exit 2
	;;
esac
