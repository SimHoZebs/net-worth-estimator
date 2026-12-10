#!/bin/sh
# The one replaceable migration body for every deployment. See MIGRATIONS.md.
# The deployment adapter stops API writers and supplies this image's environment
# and durable data mount. Never invoke this script from server startup.
#
# This body performs one combined offline upgrade:
#   1. Legacy date-only balance checkpoints become exact UTC day-close
#      observation instants (23:59:59 UTC of their own Gregorian day), and
#      legacy default-disabled settled bank rows recover their posted-time
#      event times, all inside a single candidate transaction.
#   2. Settled bank rows whose posted instant was cleared to zero recover the
#      positive transaction instant on the candidate. Owner, pending, and void
#      rows stay unchanged.
#   3. Retired schedule frequencies convert to recurrences (daily to every
#      day, weekly to the start weekday, monthly to the clamped start day,
#      quarterly to every third month, annual to the yearly date) inside a
#      single candidate transaction with mapping postconditions.
#   4. Frozen SQL provisions Analysis on that candidate when needed, and the
#      promotion merchant-key column is added additively when absent.
#   5. The standalone purchase tool converts retired purchase policies.
#   6. The flat projection cache is provisioned when absent, or converted from
#      the legacy slice-partitioned cache by the offline projection-cache-flat
#      tool (one dirty flag, projection_results, projection_events, and Monte
#      Carlo rows keyed by state and date); a partial group fails closed.
#   7. The completed transaction-ID migration audit table is removed.
#   8. The account_links institution column is provisioned when absent.
#   9. The account_displays table is provisioned when absent.
#  10. The suppression-key and checkpoint available-balance sidecars are
#      provisioned when absent.
#  11. The card-statement, statement-allocation, and statement-allocation-event
#      tables and their marker are provisioned when absent; a partial group
#      fails closed. These tables start empty on existing databases.
#  12. Historical forward no-op bank checkpoints are pruned: posted balances
#      that match the modeled balance need no row. Owner rows, first
#      observations, and changed available balances survive.
#  13. Claimed holds that carried a provisional posted instant return to pending
#      with that instant cleared, preserving claims, amounts, and enablement;
#      the retired provisional-posting satellite is then dropped. Already
#      retired databases take the no-op path.
#  14. Legacy bank row sources normalize from simplefin to banksync while
#      provider identity stays in sync keys and checkpoint.provider.
#  15. The unread analysis_runs.input_json snapshot column is dropped.
#  16. Retired Monte Carlo summary columns are dropped, retaining as_of_at
#      and the P10-P90 bands.
#  17. Range statistics gain the persisted historical flag decided by the
#      sample accumulator. Existing rows predate the flag and cannot be
#      backfilled offline, so they are cleared for rebuild on the candidate.
#  18. The category sidecars, their indexes, and the four invalidation triggers
#      are provisioned when absent and verified to match the application schema
#      exactly. Rows a legacy runtime already self-healed are kept unchanged.
#  19. Gmail credentials and email receipts are provisioned when absent and
#      verified to match the application schema exactly. Rows a legacy runtime
#      already self-healed are kept unchanged.
#  20. Closing-day provenance is provisioned additively on accounts when
#      absent, backfilling owner for credit-card rows that already carry a
#      day, with no other row rewrites.
#  21. Financial profiles are provisioned one time only, after the Safe
#      Spending settings conversions and guarded by the
#      financial-profile-v1 schema_migrations marker: while the marker is
#      absent, each user's remaining savingsTarget becomes
#      monthlySavingsGoal in a new profile row (onboardedAt set to the run
#      timestamp for existing users), existing profile rows are never
#      overwritten, savingsTarget is stripped from every settings document,
#      and the marker is inserted in the same transaction. With the marker
#      present no profile row is ever created (a user without one has not
#      onboarded yet). A malformed financial_profiles table, and any
#      inconsistent marker shape, fail closed on the candidate before any
#      write to it.
#  22. The stored model revision counter (the model_revisions table plus
#      bump triggers on every canonical model table) is provisioned when
#      absent, seeded at 1 for every user whose model is present, and its
#      trigger bodies are refreshed to the current definitions; existing
#      counters are preserved. This runs before the no-op prune opens the
#      candidate with current-schema validation.
#      setupdb then validates the complete candidate without upgrades.
# The verified candidate is then published over the original database with
# SQLite's backup API. The original file is never mutated before publication:
# every conversion, setup, and postcondition failure leaves the original
# byte-identical with the verified backup retained for operator recovery.
# No automatic restore ever runs, journals are never removed by this body,
# and no migration registry, numbered chain, or historical-model converter
# lives in the backend.
#
# Supported sources are the full `shared-accounts-v1` base with either
# checkpoint shape (deployed date-only, or final observation instants), either
# schedule shape (retired frequency, or current recurrence columns), and
# with zero, six, or all eight Analysis tables. Partial Analysis schemas,
# partial recurrence shapes, unknown schedule frequencies, undated weekly
# schedules, unknown checkpoint shapes (including a date+observed_at mix,
# which was never deployed), pre-user-scope tables, malformed or NULL or
# normalized-invalid dates, and missing or non-integer posted instants fail
# closed before any backup or mutation. A repairable non-positive bank posted
# instant is restored on a verified candidate. A complete target without work
# to apply repeats read-only checks and never reactivates a post-upgrade owner
# disable. An absent database
# file fails: provisioning fresh storage is `setupdb` and `api-boot.sh`, not
# this hook.
#
# Friendships and the split/settlement tables are retired. On a current target
# they are absent and stay absent; on an existing volume they and their audit
# history are preserved byte-identical and never rewritten or required by this
# body. A partial or incompatible category, Gmail, or email-receipt shape fails
# closed before any backup is taken.
#
# The published `<database>.analysis-migration-pending` interlock from an
# actual previous attempt is recognized fail-closed; this body never creates
# a new interlock or registry file.
set -eu
umask 077
# Resolve this image's setupdb and sqlite3 without overriding a caller that
# deliberately shadows setupdb (for example a rehearsal failure stub).
PATH="$PATH:/app"
export PATH
: "${NET_WORTH_ESTIMATOR_DB:?migrate: NET_WORTH_ESTIMATOR_DB is required}"
db=$NET_WORTH_ESTIMATOR_DB
script_dir=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
pending="${db}.analysis-migration-pending"

fail() { printf 'migrate: %s\n' "$1" >&2; exit 1; }
info() { printf 'migrate: %s\n' "$1"; }
esc() { printf '%s' "$1" | sed "s/'/''/g"; }

test -f "$db" || fail "Migration requires an existing application database."
case "$db" in *"'"*) fail "Migration requires a database path without single quotes." ;; esac
test ! -e "$pending" || fail "Unverified prior Analysis migration. Restore or verify its backup before retry."
# A hot rollback journal means an interrupted writer: refuse. WAL sidecars
# alone are normal (this storage runs in WAL mode) and the backup API reads
# them consistently, so only the rollback journal gates startup here.
test ! -e "$db-journal" || fail "Database is not quiescent ($db-journal exists): stop every writer and retry."

table_count=$(sqlite3 -readonly "$db" "SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite_%';") \
  || fail "Cannot inspect database; refusing to guess."
case "$table_count" in ''|*[!0-9]*) fail "Cannot inspect database; refusing to guess." ;; esac
has_checkpoints=$(sqlite3 -readonly "$db" "SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = 'checkpoints';") \
  || fail "Cannot inspect database; refusing to guess."
if [ "$has_checkpoints" != "1" ]; then
  if [ "$table_count" = "0" ]; then
    fail "Database has no tables; run setupdb before migrating."
  fi
  fail "Checkpoints table is missing from a nonempty database; refusing to guess."
fi

check_integrity() {
  integrity=$(sqlite3 -readonly "$1" 'PRAGMA integrity_check;') || return 1
  test "$integrity" = ok || return 1
  violations=$(sqlite3 -readonly "$1" 'SELECT COUNT(*) FROM pragma_foreign_key_check;') || return 1
  test "$violations" = 0
}

check_posted_times() {
  bad=$(sqlite3 -readonly "$1" "SELECT COUNT(*) FROM transactions
    WHERE source NOT IN ('user', 'model', '', 'projected') AND pending = 0 AND void = 0
      AND (posted_time IS NULL OR typeof(posted_time) != 'integer' OR posted_time <= 0);") || return 1
  test "$bad" = 0
}

legacy_bank_sources() {
  sqlite3 -readonly "$1" "SELECT
    (SELECT COUNT(*) FROM transactions WHERE source = 'simplefin') +
    (SELECT COUNT(*) FROM checkpoints WHERE source = 'simplefin');"
}

analysis_input_json_count() {
  sqlite3 -readonly "$1" "SELECT COUNT(*) FROM pragma_table_info('analysis_runs') WHERE name = 'input_json';"
}

monte_carlo_summary_count() {
  sqlite3 -readonly "$1" "SELECT COUNT(*) FROM pragma_table_info('monte_carlo_statistics')
    WHERE name IN ('sample_count','mean','median','std_dev','probability_below_zero');"
}

check_retired_columns_absent() {
  test "$(legacy_bank_sources "$1")" = 0 || return 1
  test "$(analysis_input_json_count "$1")" = 0 || return 1
  test "$(monte_carlo_summary_count "$1")" = 0
}

# Exact ordered column list of one table. The SELECT probes used for the shared
# base only prove that named columns exist; these checks also reject extra or
# reordered columns, so a legacy half-shape never reaches the candidate.
exact_columns() {
  sqlite3 -readonly "$1" "SELECT group_concat(name, ',') FROM (SELECT name FROM pragma_table_info('$2') ORDER BY cid);"
}

# Shared shape check for the new mandatory tables. Absent is a supported legacy
# source that the candidate provisions; present requires the exact column set,
# primary key, foreign keys with cascade, and optional unique key. Anything
# else fails closed before a backup is taken.
#   $1 db, $2 table, $3 label, $4 exact columns,
#   $5 PK columns ("rowid:<column>" for an INTEGER PRIMARY KEY alias, "-" skips),
#   $6 FK count ("-" skips), $7 unique columns ("-" skips)
strict_table_state() {
  st_db=$1
  st_table=$2
  st_label=$3
  st_columns=$4
  st_pk=$5
  st_fk=$6
  st_unique=$7

  # Report and return rather than exit: callers use this inside command
  # substitutions, where exit would only end the subshell.
  st_bad() { printf 'migrate: %s\n' "$1" >&2; return 1; }

  st_count=$(sqlite3 -readonly "$st_db" "SELECT count(*) FROM sqlite_schema WHERE type='table' AND name='$st_table';") \
    || return 1
  case "$st_count" in
    0) echo absent; return 0 ;;
    1) ;;
    *) st_bad "Partial $st_label schema. Refusing automatic repair." || return 1 ;;
  esac
  st_actual=$(exact_columns "$st_db" "$st_table") || return 1
  test "$st_actual" = "$st_columns" \
    || { st_bad "Incompatible $st_label schema. Refusing automatic repair."; return 1; }

  case "$st_pk" in
    rowid:*)
      st_pk_column=${st_pk#rowid:}
      st_pk_ok=$(sqlite3 -readonly "$st_db" "SELECT count(*) FROM pragma_table_info('$st_table') WHERE pk = 1 AND name = '$st_pk_column';") \
        || return 1
      test "$st_pk_ok" = 1 \
        || { st_bad "Incompatible $st_label key. Refusing automatic repair."; return 1; }
      ;;
    -) ;;
    *)
      st_pk_count=0
      st_pk_conditions=""
      for st_column in $st_pk; do
        st_pk_count=$((st_pk_count + 1))
        if [ "$st_pk_count" -gt 1 ]; then
          st_pk_conditions="$st_pk_conditions AND "
        fi
        st_pk_conditions="$st_pk_conditions(SELECT name FROM pragma_index_info(i.name) WHERE seqno = $((st_pk_count - 1))) = '$st_column'"
      done
      st_pk_ok=$(sqlite3 -readonly "$st_db" "SELECT count(*) FROM pragma_index_list('$st_table') i WHERE i.origin = 'pk' AND (SELECT count(*) FROM pragma_index_info(i.name)) = $st_pk_count AND $st_pk_conditions;") \
        || return 1
      test "$st_pk_ok" = 1 \
        || { st_bad "Incompatible $st_label key. Refusing automatic repair."; return 1; }
      ;;
  esac
  if [ "$st_fk" != - ]; then
    st_fk_count=$(sqlite3 -readonly "$st_db" "SELECT count(DISTINCT id) FROM pragma_foreign_key_list('$st_table');") \
      || return 1
    test "$st_fk_count" = "$st_fk" \
      || { st_bad "Incompatible $st_label keys. Refusing automatic repair."; return 1; }
    st_fk_bad=$(sqlite3 -readonly "$st_db" "SELECT count(*) FROM pragma_foreign_key_list('$st_table') WHERE on_delete != 'CASCADE';") \
      || return 1
    test "$st_fk_bad" = 0 \
      || { st_bad "Incompatible $st_label keys. Refusing automatic repair."; return 1; }
  fi
  if [ "$st_unique" != - ]; then
    st_unique_count=0
    st_unique_conditions=""
    for st_column in $st_unique; do
      st_unique_count=$((st_unique_count + 1))
      if [ "$st_unique_count" -gt 1 ]; then
        st_unique_conditions="$st_unique_conditions AND "
      fi
      st_unique_conditions="$st_unique_conditions(SELECT name FROM pragma_index_info(i.name) WHERE seqno = $((st_unique_count - 1))) = '$st_column'"
    done
    st_unique_ok=$(sqlite3 -readonly "$st_db" "SELECT count(*) FROM pragma_index_list('$st_table') i WHERE i.origin = 'u' AND i.\"unique\" = 1 AND i.partial = 0 AND (SELECT count(*) FROM pragma_index_info(i.name)) = $st_unique_count AND $st_unique_conditions;") \
      || return 1
    test "$st_unique_ok" = 1 \
      || { st_bad "Incompatible $st_label unique key. Refusing automatic repair."; return 1; }
  fi
  echo current
}

# Presence of one named index or trigger, optionally scoped to its table.
schema_object_count() {
  if [ $# -ge 3 ]; then
    sqlite3 -readonly "$1" "SELECT count(*) FROM sqlite_master WHERE type = '$2' AND name = '$3' AND tbl_name = '$4';"
  else
    sqlite3 -readonly "$1" "SELECT count(*) FROM sqlite_master WHERE type = '$2' AND name = '$3';"
  fi
}

# The category group is one unit: every table, index, and trigger is present,
# or every one is absent. A source that already self-healed any part of it is a
# full current shape for that part and the candidate fills in the rest.
CATEGORY_TABLES="transaction_categories category_scan_progress category_evaluations category_feedback"
CATEGORY_INDEXES="transactions_category_scan category_evaluations_retry category_feedback_user_txn"
CATEGORY_TRIGGERS="category_evaluations_facts_insert category_evaluations_facts_update category_evaluations_facts_delete category_evaluations_transaction_update"

check_category_tables() {
  sqlite3 -readonly "$1" "SELECT transaction_categories.user_id, transaction_categories.transaction_id, transaction_categories.category, transaction_categories.source, transaction_categories.producer, transaction_categories.updated_at FROM transaction_categories LIMIT 0;
    SELECT user_id, posted_time, transaction_id, updated_at FROM category_scan_progress LIMIT 0;
    SELECT user_id, transaction_id, evidence_hash, classifier_version, outcome, attempts, next_attempt_at, problem_code, evaluated_at FROM category_evaluations LIMIT 0;
    SELECT user_id, seq, transaction_id, action, category, name, direction, facts_json, created_at FROM category_feedback LIMIT 0;" || return 1
  for name in $CATEGORY_TABLES; do
    case "$(strict_table_state "$1" "$name" "$name" \
      "$(case "$name" in
          transaction_categories) printf 'user_id,transaction_id,category,source,producer,updated_at' ;;
          category_scan_progress) printf 'user_id,posted_time,transaction_id,updated_at' ;;
          category_evaluations) printf 'user_id,transaction_id,evidence_hash,classifier_version,outcome,attempts,next_attempt_at,problem_code,evaluated_at' ;;
          category_feedback) printf 'user_id,seq,transaction_id,action,category,name,direction,facts_json,created_at' ;;
        esac)" \
      "$(case "$name" in
          category_feedback) printf 'rowid:seq' ;;
          category_scan_progress) printf 'user_id' ;;
          *) printf 'user_id transaction_id' ;;
        esac)" \
      "$(case "$name" in category_scan_progress) printf 1 ;; *) printf 2 ;; esac)" -)" in
      current) ;;
      *) return 1 ;;
    esac
  done
}

check_category_objects() {
  for name in $CATEGORY_INDEXES; do
    case "$name" in
      transactions_category_scan) table=transactions ;;
      category_evaluations_retry) table=category_evaluations ;;
      category_feedback_user_txn) table=category_feedback ;;
    esac
    test "$(schema_object_count "$1" index "$name" "$table")" = 1 || return 1
  done
  for name in $CATEGORY_TRIGGERS; do
    case "$name" in
      category_evaluations_transaction_update) table=transactions ;;
      *) table=transaction_source_facts ;;
    esac
    test "$(schema_object_count "$1" trigger "$name" "$table")" = 1 || return 1
    sql=$(sqlite3 -readonly "$1" "SELECT sql FROM sqlite_master WHERE type = 'trigger' AND name = '$name';") || return 1
    case "$sql" in
      *category_evaluations*transaction_categories*) ;;
      *) return 1 ;;
    esac
  done
}

check_gmail_schema() {
  test "$(strict_table_state "$1" gmail_credentials gmail_credentials \
    'user_id,id,refresh_token,access_token,access_expiry,email_address,scopes,connected_at,pending_state,pending_at,lookback_days,last_history_id,last_scan_at' \
    'user_id id' 1 -)" = current
}

check_email_schema() {
  test "$(strict_table_state "$1" email_receipts email_receipts \
    'user_id,id,gmail_message_id,thread_id,from_address,subject,message_date,verdict,merchant,receipt_date,amount_text,amount_cents,currency,reference,confidence,diagnostics_json,producer,producer_version,status,correction_json,scanned_at' \
    'user_id id' 1 'user_id gmail_message_id')" = current
}

# The stored model revision is one counter row per user plus a bump trigger
# for every write on every canonical model table. The table is provisioned
# additively on the candidate; an existing table must match the exact shape
# or the source fails closed in the preflight below. Trigger shapes are
# refreshed on the candidate, so a partial trigger set (for example after a
# supported table rebuild dropped its triggers) converges instead of
# failing: only the table shape is a preflight gate.
MODEL_REVISION_TABLES="accounts account_displays checkpoints checkpoint_available_balances transactions transaction_sim transaction_claims planned_purchases recurrence_rules evaluations payment_terms model_metadata"

model_revision_table_state() {
  strict_table_state "$1" model_revisions "model revision" 'user_id,revision' 'user_id' 1 -
}

# The canonical bump-trigger definition, byte-identical to the runtime DDL
# in backend/internal/store/adapters/sqlite/model_revision.go (SQLite
# stores the CREATE text as written, minus IF NOT EXISTS). $1 table,
# $2 event (insert|update|delete).
model_revision_trigger_ddl() {
  case "$2" in
    insert) mr_sql_event="AFTER INSERT"; mr_ref="NEW" ;;
    update) mr_sql_event="AFTER UPDATE"; mr_ref="NEW" ;;
    delete) mr_sql_event="AFTER DELETE"; mr_ref="OLD" ;;
  esac
  mr_guard=""
  if [ "$1" = model_metadata ] && [ "$2" = insert ]; then
    mr_guard=" WHEN NEW.document_present != 0"
  fi
  if [ "$1" = model_metadata ] && [ "$2" = update ]; then
    mr_guard=" WHEN OLD.document_present IS NOT NEW.document_present OR OLD.source_path IS NOT NEW.source_path"
  fi
  printf 'CREATE TRIGGER model_revision_%s_%s %s ON %s%s BEGIN\n\t\t\tINSERT INTO model_revisions(user_id, revision) SELECT %s.user_id, 1 WHERE EXISTS (SELECT 1 FROM users WHERE id = %s.user_id)\n\t\t\tON CONFLICT(user_id) DO UPDATE SET revision = revision + 1;\n\t\tEND' \
    "$1" "$2" "$mr_sql_event" "$1" "$mr_guard" "$mr_ref" "$mr_ref"
}

# Present-model users without a seeded counter row.
model_revision_missing_rows() {
  sqlite3 -readonly "$1" "SELECT COUNT(*) FROM model_metadata m WHERE m.id = 1 AND m.document_present = 1 AND NOT EXISTS (SELECT 1 FROM model_revisions r WHERE r.user_id = m.user_id);"
}

model_revision_triggers_current() {
  for mr_table in $MODEL_REVISION_TABLES; do
    for mr_event in insert update delete; do
      mr_name="model_revision_${mr_table}_${mr_event}"
      test "$(schema_object_count "$1" trigger "$mr_name" "$mr_table")" = 1 || return 1
      mr_sql=$(sqlite3 -readonly "$1" "SELECT sql FROM sqlite_master WHERE type = 'trigger' AND name = '$mr_name';") || return 1
      test "$mr_sql" = "$(model_revision_trigger_ddl "$mr_table" "$mr_event")" || return 1
    done
  done
}

# absent  = no table and no revision triggers; the candidate provisions both
# current = exact table shape and every trigger byte-identical to the DDL
# other   = anything else; the candidate provisions or refreshes triggers
model_revision_state() {
  mr_state=$(model_revision_table_state "$1") || return 1
  if [ "$mr_state" = absent ]; then
    mr_count=$(sqlite3 -readonly "$1" "SELECT COUNT(*) FROM sqlite_master WHERE type = 'trigger' AND name LIKE 'model_revision_%';") || return 1
    if [ "$mr_count" = 0 ]; then echo absent; else echo other; fi
    return 0
  fi
  if model_revision_triggers_current "$1"; then echo current; else echo other; fi
}

check_model_revision_schema() {
  test "$(model_revision_table_state "$1")" = current || return 1
  model_revision_triggers_current "$1" || return 1
  test "$(model_revision_missing_rows "$1")" = 0 || return 1
}

# Freeze the supported shared base here, not in a backend migration chain.
# Checkpoints are dispatched separately: the deployed date-only shape and
# the final observation-instant shape are both supported sources.
check_base_columns() {
  sqlite3 -readonly "$1" '
  SELECT user_id, id, transaction_id, digest, size, blob_key, revision, payload FROM receipts LIMIT 0;
  SELECT key, state, expires_at FROM blob_objects LIMIT 0;
  SELECT key, data FROM blob_data LIMIT 0;
  SELECT token, data, expiry FROM sessions LIMIT 0;
  SELECT id, issuer, subject, sid, expiry, data FROM identity_grants LIMIT 0;
  SELECT issuer, kind, identifier, seen_at, expiry FROM identity_logout_marks LIMIT 0;
  SELECT issuer, jti, expiry FROM identity_logout_tokens LIMIT 0;
  SELECT id, issuer, subject FROM users LIMIT 0;
  SELECT id, name, created_by_user_id, created_at FROM user_groups LIMIT 0;
  SELECT group_id, user_id, role, joined_at, display_name FROM group_members LIMIT 0;
  SELECT id, group_id, code_hash, created_by_user_id, expires_at, max_uses, used_count, revoked_at, created_at FROM group_invites LIMIT 0;
  SELECT user_id, id, position, name, kind, min_balance, max_balance, color, enabled FROM accounts LIMIT 0;
  SELECT user_id, id, name, source_account_id, amount_resolution_json, posted_time, transaction_time, source, pending, void FROM transactions LIMIT 0;
  SELECT user_id, provider, bridge_account_id, bank_transaction_id, transaction_id FROM transaction_sync_keys LIMIT 0;
  SELECT user_id, id, position, name, source_account_id, destinations, amount_resolution_json, recurrence_unit, recurrence_interval, recurrence_weekdays, recurrence_month_mode, start_date, end_date, annual_cap, priority, enabled FROM recurrence_rules LIMIT 0;
  SELECT user_id, type, instance_id, position, name, enabled, config_json FROM evaluations LIMIT 0;
  SELECT user_id, id, source_path, document_present FROM model_metadata LIMIT 0;
  SELECT user_id, model_account_id, position, minimum_fixed, minimum_percent, due_day FROM payment_terms LIMIT 0;
  SELECT user_id, id, kind FROM entity_ids LIMIT 0;
  SELECT user_id, bridge_account_id, model_account_id, bridge_name, currency, origin, last_seen_at FROM account_links LIMIT 0;
  SELECT user_id, instance_id, position FROM pinned_evaluations LIMIT 0;
  SELECT user_id, id, settings_json FROM safe_spending_settings LIMIT 0;
  SELECT user_id, id, last_sync_at FROM sync_state LIMIT 0;
  SELECT user_id, id, access_url, bridge_host, updated_at, cards_json FROM sync_credentials LIMIT 0;
  SELECT user_id, id, position, name, label, summary, when_use, amount_json, enabled FROM amount_presets LIMIT 0;'
}

# check_base_columns_legacy accepts the pre-recurrence base: every other table
# matches the current shape while recurrence_rules still carries the retired
# frequency column. Only the recurrence step below may consume this shape.
check_base_columns_legacy() {
  sqlite3 -readonly "$1" '
  SELECT user_id, id, transaction_id, digest, size, blob_key, revision, payload FROM receipts LIMIT 0;
  SELECT key, state, expires_at FROM blob_objects LIMIT 0;
  SELECT key, data FROM blob_data LIMIT 0;
  SELECT token, data, expiry FROM sessions LIMIT 0;
  SELECT id, issuer, subject, sid, expiry, data FROM identity_grants LIMIT 0;
  SELECT issuer, kind, identifier, seen_at, expiry FROM identity_logout_marks LIMIT 0;
  SELECT issuer, jti, expiry FROM identity_logout_tokens LIMIT 0;
  SELECT id, issuer, subject FROM users LIMIT 0;
  SELECT id, name, created_by_user_id, created_at FROM user_groups LIMIT 0;
  SELECT group_id, user_id, role, joined_at, display_name FROM group_members LIMIT 0;
  SELECT id, group_id, code_hash, created_by_user_id, expires_at, max_uses, used_count, revoked_at, created_at FROM group_invites LIMIT 0;
  SELECT user_id, id, position, name, kind, min_balance, max_balance, color, enabled FROM accounts LIMIT 0;
  SELECT user_id, id, name, source_account_id, amount_resolution_json, posted_time, transaction_time, source, pending, void FROM transactions LIMIT 0;
  SELECT user_id, provider, bridge_account_id, bank_transaction_id, transaction_id FROM transaction_sync_keys LIMIT 0;
  SELECT user_id, id, position, name, source_account_id, destinations, amount_resolution_json, frequency, start_date, end_date, annual_cap, priority, enabled FROM recurrence_rules LIMIT 0;
  SELECT user_id, type, instance_id, position, name, enabled, config_json FROM evaluations LIMIT 0;
  SELECT user_id, id, source_path, document_present FROM model_metadata LIMIT 0;
  SELECT user_id, model_account_id, position, minimum_fixed, minimum_percent, due_day FROM payment_terms LIMIT 0;
  SELECT user_id, id, kind FROM entity_ids LIMIT 0;
  SELECT user_id, bridge_account_id, model_account_id, bridge_name, currency, origin, last_seen_at FROM account_links LIMIT 0;
  SELECT user_id, instance_id, position FROM pinned_evaluations LIMIT 0;
  SELECT user_id, id, settings_json FROM safe_spending_settings LIMIT 0;
  SELECT user_id, id, last_sync_at FROM sync_state LIMIT 0;
  SELECT user_id, id, access_url, bridge_host, updated_at, cards_json FROM sync_credentials LIMIT 0;
  SELECT user_id, id, position, name, label, summary, when_use, amount_json, enabled FROM amount_presets LIMIT 0;'
}

# check_recurrence verifies the migrated recurrence columns: the retired
# frequency column is gone, every rule carries a known unit with an in-range
# interval, weekly rules carry exactly the start date's Sunday-first weekday,
# and monthly rules repeat on the clamped start day-of-month.
check_recurrence() {
  sqlite3 -readonly "$1" '
    SELECT user_id, id, position, name, source_account_id, destinations, amount_resolution_json, recurrence_unit, recurrence_interval, recurrence_weekdays, recurrence_month_mode, start_date, end_date, annual_cap, priority, enabled FROM recurrence_rules LIMIT 0;' || return 1
  test "$(sqlite3 -readonly "$1" "SELECT COUNT(*) FROM pragma_table_info('recurrence_rules') WHERE name='frequency';")" = 0 || return 1
  test "$(sqlite3 -readonly "$1" "SELECT COUNT(*) FROM recurrence_rules WHERE recurrence_unit NOT IN ('day','week','month','year') OR recurrence_interval IS NULL OR recurrence_interval < 1 OR recurrence_interval > 99;")" = 0 || return 1
  test "$(sqlite3 -readonly "$1" "SELECT COUNT(*) FROM recurrence_rules WHERE recurrence_unit = 'week' AND recurrence_weekdays != '[\"' || strftime('%w', start_date) || '\"]';")" = 0 || return 1
  test "$(sqlite3 -readonly "$1" "SELECT COUNT(*) FROM recurrence_rules WHERE recurrence_unit = 'week' AND (date(start_date) IS NULL OR date(start_date) != start_date);")" = 0 || return 1
  test "$(sqlite3 -readonly "$1" "SELECT COUNT(*) FROM recurrence_rules WHERE recurrence_unit = 'month' AND recurrence_month_mode != 'byDate';")" = 0 || return 1
  test "$(sqlite3 -readonly "$1" "SELECT COUNT(*) FROM recurrence_rules WHERE recurrence_unit != 'month' AND recurrence_month_mode IS NOT NULL;")" = 0 || return 1
  test "$(sqlite3 -readonly "$1" "SELECT COUNT(*) FROM recurrence_rules WHERE recurrence_unit != 'week' AND recurrence_weekdays != '[]';")" = 0
}

check_target() {
  sqlite3 -readonly "$1" '
    SELECT user_id, transaction_id, facts_json FROM transaction_source_facts LIMIT 0;
    SELECT user_id, revision FROM analysis_inputs LIMIT 0;
    SELECT user_id, id, type, version, input_revision, state, started_at, completed_at, lease_until, problem FROM analysis_runs LIMIT 0;
    SELECT user_id, id, analysis_type, transaction_id, kind, detection_json, run_id, first_detected_at, last_checked_at, status, dismissed, review_json, feedback_revision FROM analysis_findings LIMIT 0;
    SELECT user_id, id, request_id, finding_id, run_id, created_at, payload_json FROM analysis_feedback LIMIT 0;' || return 1
  test "$(sqlite3 -readonly "$1" "SELECT count(*) FROM sqlite_schema WHERE type='trigger' AND name IN ('analysis_facts_insert','analysis_facts_update','analysis_facts_delete','analysis_transaction_lifecycle','analysis_transaction_sim_lifecycle');")" -ge 4 || return 1
  test "$(sqlite3 -readonly "$1" "SELECT count(*) FROM schema_migrations WHERE name IN ('transaction-analysis-v1','analysis-feedback-v1');")" = 2
}

# Promotions link one confirmed pattern to its generated forecast rule.
# Sources that predate the link table carry the other five Analysis tables;
# the candidate provisions this one for them below.
check_promotions() {
  sqlite3 -readonly "$1" '
    SELECT user_id, pattern_key, rule_id, created_at FROM analysis_promotions LIMIT 0;' || return 1
}

# Transfer links wire one user-confirmed opposite-leg pair as a single
# movement. Sources that predate the link tables carry the other six
# Analysis tables; the candidate provisions these two for them below.
check_transfer_links() {
  sqlite3 -readonly "$1" '
    SELECT user_id, leg_a, leg_b, finding_id, actor, created_at FROM analysis_transfer_links LIMIT 0;
    SELECT user_id, transaction_id, leg_a, leg_b FROM analysis_transfer_link_members LIMIT 0;' || return 1
}

analysis_count() {
  sqlite3 -readonly "$1" "SELECT count(*) FROM sqlite_schema WHERE type='table' AND name IN ('transaction_source_facts','analysis_inputs','analysis_runs','analysis_findings','analysis_feedback','analysis_promotions','analysis_transfer_links','analysis_transfer_link_members');"
}

# Sharing tracks are provision-if-missing. The split and settlement tables are
# retired: a current target has none, an existing volume may still carry all
# four, and both are accepted without rewriting the retired history. Any other
# mixture fails closed before a backup is taken.
CURRENT_SHARING_TABLES="sharing_grants sharing_copies inbox_share_state sharing_policies sharing_visibility sharing_audit sharing_requests"
RETIRED_SPLIT_TABLES="splits split_allocations split_settlements split_settlement_requests"

check_sharing() {
  sqlite3 -readonly "$1" '
    SELECT owner_user_id, transaction_id, audience_type, audience_id, intent, created_at FROM sharing_grants LIMIT 0;
    SELECT recipient_user_id, copy_transaction_id, source_owner_id, source_transaction_id, link_id, source_revision, grant_audience_type, grant_audience_id, grant_reason, copied_at, refreshed_at FROM sharing_copies LIMIT 0;
    SELECT recipient_user_id, owner_user_id, transaction_id, status, unread, dismissed, received_at, decided_at, copy_transaction_id FROM inbox_share_state LIMIT 0;
    SELECT owner_user_id, group_id, enabled, account_ids_json, start_date, end_date, version, updated_at FROM sharing_policies LIMIT 0;
    SELECT owner_user_id, transaction_id, group_id, policy_version, updated_at FROM sharing_visibility LIMIT 0;
    SELECT id, owner_user_id, actor_user_id, kind, transaction_id, audience_type, audience_id, group_id, detail_json, created_at FROM sharing_audit LIMIT 0;
    SELECT actor_user_id, request_id, action, owner_user_id, transaction_id, audience_type, audience_id, link_id, outcome_json, created_at FROM sharing_requests LIMIT 0;' || return 1
}

sharing_count() {
  current=$(sqlite3 -readonly "$1" "SELECT count(*) FROM sqlite_schema WHERE type='table' AND name IN ('sharing_grants','sharing_copies','inbox_share_state','sharing_policies','sharing_visibility','sharing_audit','sharing_requests');") \
    || fail "Cannot inspect sharing schema; refusing to guess."
  retired=$(sqlite3 -readonly "$1" "SELECT count(*) FROM sqlite_schema WHERE type='table' AND name IN ('splits','split_allocations','split_settlements','split_settlement_requests');") \
    || fail "Cannot inspect retired split schema; refusing to guess."
  case "$current:$retired" in
    0:0) echo absent ;;
    7:0|7:4)
      check_sharing "$1" || fail "Incomplete sharing schema. Refusing automatic repair."
      echo current ;;
    *) fail "Partial sharing schema ($current:$retired). Refusing automatic repair." ;;
  esac
}

# Projection cache has two supported shapes. Current is the flat,
# revision-keyed cache: one dirty flag, projection_results, projection_events,
# and Monte Carlo rows keyed by projection state and date. Legacy is the
# slice-partitioned cache: dirty_from, projection_slices, projection_rows,
# generated event columns on transactions, and Monte Carlo rows keyed by slice.
# A fully absent group is provisioned flat on the candidate; any mixture of the
# two shapes fails closed before a backup is taken.
PROJECTION_SHARED_TABLES="provider_connections projection_states monte_carlo_statistics evaluation_outputs"
PROJECTION_CURRENT_TABLES="projection_results projection_events"
PROJECTION_LEGACY_TABLES="projection_slices projection_rows"

check_projection() {
  sqlite3 -readonly "$1" '
    SELECT user_id, id, provider_key, status, sync_cursor, last_synced_at FROM provider_connections LIMIT 0;
    SELECT user_id, id, scope_id, revision, published_revision, dirty, projection_start, horizon_end, calendar_timezone, engine_version, trial_count, stochastic_seed, det_evaluations_json, stoch_evaluations_json FROM projection_states LIMIT 0;
    SELECT user_id, projection_state_id, revision, payload FROM projection_results LIMIT 0;
    SELECT user_id, projection_state_id, revision, date, sequence, event_json FROM projection_events LIMIT 0;
    SELECT user_id, projection_state_id, account_id, as_of_at, p10, p25, p50, p75, p90 FROM monte_carlo_statistics LIMIT 0;
    SELECT user_id, projection_state_id, kind, instance_id, position, name, status, diagnostics_json, built_revision, deterministic_json, probabilistic_json FROM evaluation_outputs LIMIT 0;' || return 1
  test "$(sqlite3 -readonly "$1" "SELECT COUNT(*) FROM pragma_table_info('checkpoints') WHERE name='provider';")" = 1 || return 1
  test "$(sqlite3 -readonly "$1" "SELECT COUNT(*) FROM pragma_table_info('transactions') WHERE name IN ('projection_slice_id','event_json','applied_amount','outcome');")" = 0 || return 1
  test "$(sqlite3 -readonly "$1" "SELECT COUNT(*) FROM pragma_table_info('projection_states') WHERE name='dirty_from';")" = 0 || return 1
  test "$(sqlite3 -readonly "$1" "SELECT COUNT(*) FROM pragma_table_info('monte_carlo_statistics') WHERE name='projection_slice_id';")" = 0
}

check_legacy_projection() {
  sqlite3 -readonly "$1" '
    SELECT user_id, id, provider_key, status, sync_cursor, last_synced_at FROM provider_connections LIMIT 0;
    SELECT user_id, id, scope_id, revision, published_revision, dirty_from, projection_start, horizon_end, calendar_timezone, engine_version, trial_count, stochastic_seed, det_evaluations_json, stoch_evaluations_json FROM projection_states LIMIT 0;
    SELECT user_id, id, projection_state_id, from_at, to_at, built_revision, status FROM projection_slices LIMIT 0;
    SELECT user_id, projection_slice_id, date, payload FROM projection_rows LIMIT 0;
    SELECT user_id, id, projection_slice_id, account_id, as_of_at, p10, p25, p50, p75, p90 FROM monte_carlo_statistics LIMIT 0;
    SELECT user_id, projection_state_id, kind, instance_id, position, name, status, diagnostics_json, built_revision, deterministic_json, probabilistic_json FROM evaluation_outputs LIMIT 0;' || return 1
  test "$(sqlite3 -readonly "$1" "SELECT COUNT(*) FROM pragma_table_info('checkpoints') WHERE name='provider';")" = 1 || return 1
  test "$(sqlite3 -readonly "$1" "SELECT COUNT(*) FROM pragma_table_info('transactions') WHERE name IN ('projection_slice_id','event_json','applied_amount','outcome');")" = 4 || return 1
  test "$(sqlite3 -readonly "$1" "SELECT COUNT(*) FROM pragma_table_info('projection_states') WHERE name='dirty';")" = 0 || return 1
  test "$(sqlite3 -readonly "$1" "SELECT COUNT(*) FROM pragma_table_info('monte_carlo_statistics') WHERE name='projection_state_id';")" = 0
}

projection_table_count() {
  sqlite3 -readonly "$1" "SELECT count(*) FROM sqlite_schema WHERE type='table' AND name IN ($2);"
}

projection_state() {
  shared=$(projection_table_count "$1" "'provider_connections','projection_states','monte_carlo_statistics','evaluation_outputs'") \
    || fail "Cannot inspect unified projection tables; refusing to guess."
  current_tables=$(projection_table_count "$1" "'projection_results','projection_events'") \
    || fail "Cannot inspect flat projection tables; refusing to guess."
  legacy_tables=$(projection_table_count "$1" "'projection_slices','projection_rows'") \
    || fail "Cannot inspect slice projection tables; refusing to guess."
  provider=$(sqlite3 -readonly "$1" "SELECT COUNT(*) FROM pragma_table_info('checkpoints') WHERE name='provider';") \
    || fail "Cannot inspect checkpoint provider column; refusing to guess."
  generated=$(sqlite3 -readonly "$1" "SELECT COUNT(*) FROM pragma_table_info('transactions') WHERE name IN ('projection_slice_id','event_json','applied_amount','outcome');") \
    || fail "Cannot inspect transaction projection columns; refusing to guess."
  dirty_from=$(sqlite3 -readonly "$1" "SELECT COUNT(*) FROM pragma_table_info('projection_states') WHERE name='dirty_from';") \
    || fail "Cannot inspect projection state dirty column; refusing to guess."
  dirty=$(sqlite3 -readonly "$1" "SELECT COUNT(*) FROM pragma_table_info('projection_states') WHERE name='dirty';") \
    || fail "Cannot inspect projection state dirty column; refusing to guess."
  mc_slice=$(sqlite3 -readonly "$1" "SELECT COUNT(*) FROM pragma_table_info('monte_carlo_statistics') WHERE name='projection_slice_id';") \
    || fail "Cannot inspect Monte Carlo key; refusing to guess."
  mc_state=$(sqlite3 -readonly "$1" "SELECT COUNT(*) FROM pragma_table_info('monte_carlo_statistics') WHERE name='projection_state_id';") \
    || fail "Cannot inspect Monte Carlo key; refusing to guess."
  case "$shared:$current_tables:$legacy_tables:$provider:$generated:$dirty_from:$dirty:$mc_slice:$mc_state" in
    0:0:0:0:0:0:0:0:0) echo 0 ;;
    4:2:0:1:0:0:1:0:1)
      check_projection "$1" || fail "Incomplete flat projection schema. Refusing automatic repair."
      echo 1 ;;
    4:0:2:1:4:1:0:1:0)
      check_legacy_projection "$1" || fail "Incomplete legacy projection schema. Refusing automatic repair."
      echo 2 ;;
    *) fail "Partial unified projection schema. Refusing automatic repair." ;;
  esac
}

# Shared shape check for provision-if-missing sidecars. Absent sources print
# $4; present sources with the exact table, column, key, and cascade shape
# print $5. Anything partial fails closed. Per-table key targets stay explicit
# in the callers so conversion and postcondition behavior is unchanged:
#   $1 db, $2 table, $3 label, $4 absent value, $5 present value,
#   $6 probe columns, $7 quoted NOT NULL names ("-" skips),
#   $8 PK columns ("-" skips), $9 FK count ("-" skips)
sidecar_state() {
  sidecar_db=$1
  sidecar_table=$2
  sidecar_label=$3
  sidecar_absent=$4
  sidecar_present=$5
  sidecar_columns=$6
  sidecar_notnull=$7
  sidecar_pk=$8
  sidecar_fk_count=$9

  sidecar_count=$(sqlite3 -readonly "$sidecar_db" "SELECT count(*) FROM sqlite_schema WHERE type='table' AND name='$sidecar_table';") \
    || fail "Cannot inspect $sidecar_label schema; refusing to guess."
  case "$sidecar_count" in
    0) echo "$sidecar_absent"; return 0 ;;
    1) ;;
    *) fail "Partial $sidecar_label schema. Refusing automatic repair." ;;
  esac
  sqlite3 -readonly "$sidecar_db" "SELECT $sidecar_columns FROM $sidecar_table LIMIT 0;" \
    || fail "Incomplete $sidecar_label schema. Refusing automatic repair."

  if [ "$sidecar_notnull" != - ]; then
    sidecar_bad=$(sqlite3 -readonly "$sidecar_db" "SELECT COUNT(*) FROM pragma_table_info('$sidecar_table') WHERE name IN ($sidecar_notnull) AND \"notnull\" != 1;") \
      || fail "Cannot inspect $sidecar_label column constraints; refusing to guess."
    test "$sidecar_bad" = 0 || fail "Incomplete $sidecar_label schema. Refusing automatic repair."
  fi
  if [ "$sidecar_pk" != - ]; then
    sidecar_pk_count=0
    sidecar_pk_conditions=""
    for sidecar_column in $sidecar_pk; do
      sidecar_pk_count=$((sidecar_pk_count + 1))
      if [ "$sidecar_pk_count" -gt 1 ]; then
        sidecar_pk_conditions="$sidecar_pk_conditions AND "
      fi
      sidecar_pk_conditions="$sidecar_pk_conditions(SELECT name FROM pragma_index_info(i.name) WHERE seqno = $((sidecar_pk_count - 1))) = '$sidecar_column'"
    done
    sidecar_pk_ok=$(sqlite3 -readonly "$sidecar_db" "SELECT COUNT(*) FROM pragma_index_list('$sidecar_table') i WHERE i.origin = 'pk' AND (SELECT COUNT(*) FROM pragma_index_info(i.name)) = $sidecar_pk_count AND $sidecar_pk_conditions;") \
      || fail "Incomplete $sidecar_label schema. Refusing automatic repair."
    test "$sidecar_pk_ok" = 1 || fail "Incomplete $sidecar_label schema. Refusing automatic repair."
  fi
  if [ "$sidecar_fk_count" != - ]; then
    sidecar_fk=$(sqlite3 -readonly "$sidecar_db" "SELECT COUNT(*) FROM pragma_foreign_key_list('$sidecar_table');") \
      || fail "Cannot inspect $sidecar_label foreign keys; refusing to guess."
    test "$sidecar_fk" = "$sidecar_fk_count" || fail "Incomplete $sidecar_label schema. Refusing automatic repair."
    sidecar_cascade=$(sqlite3 -readonly "$sidecar_db" "SELECT COUNT(*) FROM pragma_foreign_key_list('$sidecar_table') WHERE on_delete != 'CASCADE';") \
      || fail "Cannot inspect $sidecar_label foreign keys; refusing to guess."
    test "$sidecar_cascade" = 0 || fail "Incomplete $sidecar_label schema. Refusing automatic repair."
  fi
  echo "$sidecar_present"
}

# Account displays are provision-if-missing like the other current sidecars.
# Absent is expected on pre-display databases; present requires the exact
# current shape, and anything partial fails closed. Existing loan relationships
# are never inferred here; operators link them explicitly with upgrade.py.
account_displays_state() {
  state=$(sidecar_state "$1" account_displays 'account displays' 0 1 \
    'user_id, account_id, display_json' - 'user_id account_id' 3) || return 1
  if [ "$state" != 1 ]; then echo "$state"; return 0; fi
  matched=$(sqlite3 -readonly "$1" "SELECT COUNT(*) FROM pragma_foreign_key_list('account_displays') WHERE (\"table\", \"from\", \"to\") IN (('users', 'user_id', 'id'), ('accounts', 'user_id', 'user_id'), ('accounts', 'account_id', 'id'));") \
    || fail "Incomplete account displays schema. Refusing automatic repair."
  test "$matched" = 3 || fail "Incomplete account displays schema. Refusing automatic repair."
  grouped=$(sqlite3 -readonly "$1" "SELECT COUNT(*) FROM (SELECT id FROM pragma_foreign_key_list('account_displays') WHERE \"table\" = 'accounts' GROUP BY id HAVING COUNT(*) = 2);") \
    || fail "Incomplete account displays schema. Refusing automatic repair."
  test "$grouped" = 1 || fail "Incomplete account displays schema. Refusing automatic repair."
  echo 1
}

# Suppression keys and checkpoint available balances are required current
# sidecars. Absent is the pre-sidecar source state handled by provisioning;
# present requires the exact constrained table shape.
suppressed_state() {
  state=$(sidecar_state "$1" suppressed_sync_keys suppression-key 0 1 \
    'user_id, provider, bridge_account_id, bank_transaction_id, suppressed_at' \
    "'user_id','provider','bridge_account_id','bank_transaction_id','suppressed_at'" \
    'user_id provider bridge_account_id bank_transaction_id' 1) || return 1
  if [ "$state" != 1 ]; then echo "$state"; return 0; fi
  matched=$(sqlite3 -readonly "$1" "SELECT COUNT(*) FROM pragma_foreign_key_list('suppressed_sync_keys') WHERE (\"table\", \"from\", \"to\") = ('users', 'user_id', 'id');") \
    || fail "Incomplete suppression-key schema. Refusing automatic repair."
  test "$matched" = 1 || fail "Incomplete suppression-key schema. Refusing automatic repair."
  grouped=$(sqlite3 -readonly "$1" "SELECT COUNT(*) FROM (SELECT id FROM pragma_foreign_key_list('suppressed_sync_keys') WHERE \"table\" = 'users' GROUP BY id HAVING COUNT(*) = 1);") \
    || fail "Incomplete suppression-key schema. Refusing automatic repair."
  test "$grouped" = 1 || fail "Incomplete suppression-key schema. Refusing automatic repair."
  echo 1
}

available_state() {
  state=$(sidecar_state "$1" checkpoint_available_balances available-balance 0 1 \
    'user_id, model_account_id, observed_at, available_balance' \
    "'user_id','model_account_id','observed_at','available_balance'" \
    'user_id model_account_id observed_at' 1) || return 1
  if [ "$state" != 1 ]; then echo "$state"; return 0; fi
  matched=$(sqlite3 -readonly "$1" "SELECT COUNT(*) FROM pragma_foreign_key_list('checkpoint_available_balances') WHERE (\"table\", \"from\", \"to\") = ('users', 'user_id', 'id');") \
    || fail "Incomplete available-balance schema. Refusing automatic repair."
  test "$matched" = 1 || fail "Incomplete available-balance schema. Refusing automatic repair."
  grouped=$(sqlite3 -readonly "$1" "SELECT COUNT(*) FROM (SELECT id FROM pragma_foreign_key_list('checkpoint_available_balances') WHERE \"table\" = 'users' GROUP BY id HAVING COUNT(*) = 1);") \
    || fail "Incomplete available-balance schema. Refusing automatic repair."
  test "$grouped" = 1 || fail "Incomplete available-balance schema. Refusing automatic repair."
  echo 1
}

# The provisional-posting satellite is retired. Legacy sources may still carry
# it; the candidate conversion below returns those rows to pending and drops
# the table. Current sources have no such table.
provisional_postings_state() {
  st_count=$(sqlite3 -readonly "$1" "SELECT count(*) FROM sqlite_schema WHERE type='table' AND name='transaction_provisional_postings';") \
    || fail "Cannot inspect provisional posting schema; refusing to guess."
  case "$st_count" in
    0) echo absent; return 0 ;;
    1) echo legacy; return 0 ;;
    *) fail "Partial provisional posting schema. Refusing automatic repair." ;;
  esac
}

check_no_provisional_postings() {
  test "$(sqlite3 -readonly "$1" "SELECT COUNT(*) FROM sqlite_schema WHERE type='table' AND name='transaction_provisional_postings';")" = 0
}

# Card statements are derived from closing-day cadence plus bank evidence, so
# there is no card_statements table in the current schema. Allocations carry
# the derived identity closingDate~accountId in statement_id.
#   absent  = no tables or markers; provision on the candidate
#   legacy  = old three-table group with the recorded marker; rekey every
#             allocation through the rows being dropped, then drop the table
#   current = two tables, derived marker, and no statement allocation FK
# Any partial or mixed shape fails closed before any backup is taken.
card_statements_state() {
  statements=$(sqlite3 -readonly "$1" "SELECT COUNT(*) FROM sqlite_schema WHERE type='table' AND name='card_statements';") \
    || fail "Cannot inspect card statement schema; refusing to guess."
  alloc=$(sqlite3 -readonly "$1" "SELECT COUNT(*) FROM sqlite_schema WHERE type='table' AND name='statement_allocations';") \
    || fail "Cannot inspect statement allocation schema; refusing to guess."
  events=$(sqlite3 -readonly "$1" "SELECT COUNT(*) FROM sqlite_schema WHERE type='table' AND name='statement_allocation_events';") \
    || fail "Cannot inspect statement allocation event schema; refusing to guess."
  old_marker=$(sqlite3 -readonly "$1" "SELECT COUNT(*) FROM schema_migrations WHERE name = 'recorded-card-statements-v1';") \
    || fail "Cannot inspect card statement marker; refusing to guess."
  new_marker=$(sqlite3 -readonly "$1" "SELECT COUNT(*) FROM schema_migrations WHERE name = 'derived-card-statements-v1';") \
    || fail "Cannot inspect derived card statement marker; refusing to guess."
  case "$statements:$alloc:$events:$old_marker:$new_marker" in
    0:0:0:0:0) echo absent; return 0 ;;
    1:1:1:1:0) echo legacy; return 0 ;;
    0:1:1:0:1)
      sqlite3 -readonly "$1" '
        SELECT user_id, id, position, statement_id, transaction_id, amount, state, evidence, actor, created_at, updated_at FROM statement_allocations LIMIT 0;
        SELECT user_id, id, allocation_id, action, actor, created_at FROM statement_allocation_events LIMIT 0;' \
        || fail "Incomplete derived statement schema. Refusing automatic repair."
      stale_fk=$(sqlite3 -readonly "$1" "SELECT COUNT(*) FROM pragma_foreign_key_list('statement_allocations') WHERE \"table\" = 'card_statements';") \
        || fail "Cannot inspect statement allocation keys; refusing to guess."
      test "$stale_fk" = 0 || fail "Statement allocations still key to the retired card_statements table. Refusing automatic repair."
      echo current ;;
    *) fail "Partial derived statement schema ($statements:$alloc:$events:$old_marker:$new_marker); refusing automatic repair." ;;
  esac
}

# Statement closing day is one authoritative account property. Legacy sources
# carry payment_terms.statement_day with no marker; converted sources carry
# accounts.statement_closing_day and the marker. Exactly one source column must
# exist and the marker must agree with it.
statement_closing_state() {
  legacy=$(sqlite3 -readonly "$1" "SELECT COUNT(*) FROM pragma_table_info('payment_terms') WHERE name = 'statement_day';") \
    || fail "Cannot inspect payment terms statement-day column; refusing to guess."
  current=$(sqlite3 -readonly "$1" "SELECT COUNT(*) FROM pragma_table_info('accounts') WHERE name = 'statement_closing_day';") \
    || fail "Cannot inspect accounts closing-day column; refusing to guess."
  marked=$(sqlite3 -readonly "$1" "SELECT COUNT(*) FROM schema_migrations WHERE name = 'statement-closing-day-v1';") \
    || fail "Cannot inspect statement closing day marker; refusing to guess."
  case "$legacy:$current:$marked" in
    1:0:0) echo legacy ;;
    0:1:1) echo current ;;
    *) fail "Inconsistent statement closing day shape ($legacy,$current,$marked); refusing automatic repair." ;;
  esac
}

# Statement closing day nullable shape. A converted source carries
# accounts.statement_closing_day nullable with no default, no legacy
# payment_terms.statement_day, the statement-closing-day-v1 marker, and the
# statement-closing-day-nullable-v1 marker. Anything else fails closed.
statement_closing_nullable_state() {
  current=$(sqlite3 -readonly "$1" "SELECT COUNT(*) FROM pragma_table_info('accounts') WHERE name = 'statement_closing_day';") \
    || fail "Cannot inspect accounts closing-day column; refusing to guess."
  notnull=$(sqlite3 -readonly "$1" "SELECT COUNT(*) FROM pragma_table_info('accounts') WHERE name = 'statement_closing_day' AND \"notnull\" != 0;") \
    || fail "Cannot inspect accounts closing-day nullability; refusing to guess."
  hasdefault=$(sqlite3 -readonly "$1" "SELECT COUNT(*) FROM pragma_table_info('accounts') WHERE name = 'statement_closing_day' AND \"dflt_value\" IS NOT NULL;") \
    || fail "Cannot inspect accounts closing-day default; refusing to guess."
  legacy=$(sqlite3 -readonly "$1" "SELECT COUNT(*) FROM pragma_table_info('payment_terms') WHERE name = 'statement_day';") \
    || fail "Cannot inspect payment terms statement-day column; refusing to guess."
  marked=$(sqlite3 -readonly "$1" "SELECT COUNT(*) FROM schema_migrations WHERE name = 'statement-closing-day-v1';") \
    || fail "Cannot inspect statement closing day marker; refusing to guess."
  nullable_marked=$(sqlite3 -readonly "$1" "SELECT COUNT(*) FROM schema_migrations WHERE name = 'statement-closing-day-nullable-v1';") \
    || fail "Cannot inspect statement closing day nullable marker; refusing to guess."
  bad=0
  noncard=0
  if [ "$current" = 1 ]; then
    bad=$(sqlite3 -readonly "$1" "SELECT COUNT(*) FROM accounts WHERE statement_closing_day IS NOT NULL AND (typeof(statement_closing_day) != 'integer' OR statement_closing_day < 1 OR statement_closing_day > 31);") \
      || fail "Cannot inspect statement closing day values; refusing to guess."
    noncard=$(sqlite3 -readonly "$1" "SELECT COUNT(*) FROM accounts WHERE kind != 'credit_card' AND statement_closing_day IS NOT NULL;") \
      || fail "Cannot inspect non-card closing days; refusing to guess."
  fi
  if [ "$nullable_marked" = 1 ]; then
    case "$current:$notnull:$hasdefault:$legacy:$marked:$bad:$noncard" in
      1:0:0:0:1:0:0) echo current ;;
      *) fail "Inconsistent statement closing day nullable shape ($current,$notnull,$hasdefault,$legacy,$marked,$nullable_marked,$bad,$noncard); refusing automatic repair." ;;
    esac
  else
    echo not-current
  fi
}

# Closing-day provenance is an owner-set marker: owner when the owner set or
# cleared the day, detected when detection filled an unknown day, NULL when
# never set. Fresh targets carry the column from setupdb. Existing targets
# predate it, so the candidate gains it additively with owner backfilled for
# every credit-card row that already carries a day: those days predate
# detection and must never be overwritten. current = the column exists with
# only owner, detected, or NULL values, no provenance on non-cards, no
# detected provenance without a day, and every card day carrying provenance.
# absent = the column is missing and the candidate must add it.
closing_day_source_state() {
  # A legacy source that predates the day reconciliation carries no
  # accounts.statement_closing_day at all: provenance cannot be judged
  # until the reconciliation recreates the day column on the candidate.
  day_present=$(sqlite3 -readonly "$1" "SELECT COUNT(*) FROM pragma_table_info('accounts') WHERE name = 'statement_closing_day';") \
    || fail "Cannot inspect accounts closing-day column; refusing to guess."
  case "$day_present" in
    0) echo absent; return 0 ;;
    1) ;;
    *) fail "Partial accounts closing-day schema; refusing automatic repair." ;;
  esac
  present=$(sqlite3 -readonly "$1" "SELECT COUNT(*) FROM pragma_table_info('accounts') WHERE name = 'statement_closing_day_source';") \
    || fail "Cannot inspect accounts closing-day provenance column; refusing to guess."
  case "$present" in
    0) echo absent; return 0 ;;
    1) ;;
    *) fail "Partial accounts closing-day provenance schema; refusing automatic repair." ;;
  esac
  bad=$(sqlite3 -readonly "$1" "SELECT COUNT(*) FROM accounts WHERE statement_closing_day_source IS NOT NULL AND statement_closing_day_source NOT IN ('owner','detected');") \
    || fail "Cannot inspect closing-day provenance values; refusing to guess."
  noncard=$(sqlite3 -readonly "$1" "SELECT COUNT(*) FROM accounts WHERE kind != 'credit_card' AND statement_closing_day_source IS NOT NULL;") \
    || fail "Cannot inspect non-card provenance; refusing to guess."
  detected_dayless=$(sqlite3 -readonly "$1" "SELECT COUNT(*) FROM accounts WHERE statement_closing_day_source = 'detected' AND statement_closing_day IS NULL;") \
    || fail "Cannot inspect detected provenance days; refusing to guess."
  sourceless=$(sqlite3 -readonly "$1" "SELECT COUNT(*) FROM accounts WHERE kind = 'credit_card' AND statement_closing_day IS NOT NULL AND statement_closing_day_source IS NULL;") \
    || fail "Cannot inspect card days without provenance; refusing to guess."
  case "$bad:$noncard:$detected_dayless:$sourceless" in
    0:0:0:0) echo current ;;
    *) fail "Incompatible closing-day provenance shape ($bad,$noncard,$detected_dayless,$sourceless); refusing automatic repair." ;;
  esac
}

# A document carries a payoff day when either the retired paydayDay or the
# current cardPayoffDay holds a value. The settings conversions below still
# fill a wholly missing day with 30; a document already on cardPayoffDay is
# complete and needs no fill for the day.
safe_spending_payday_missing() {
  sqlite3 -readonly "$1" "SELECT COUNT(*) FROM safe_spending_settings
    WHERE (json_type(settings_json, '\$.paydayDay') IS NULL OR json_type(settings_json, '\$.paydayDay') = 'null')
      AND (json_type(settings_json, '\$.cardPayoffDay') IS NULL OR json_type(settings_json, '\$.cardPayoffDay') = 'null');"
}

# Documents still carrying the retired savingsTarget key in any form,
# including an explicit JSON null. A converted document reads zero here:
# the goal lives in financial_profiles now, so an absent key is the current
# shape and must not count as missing anywhere outside the intermediate
# legacy fill.
safe_spending_savings_present() {
  sqlite3 -readonly "$1" "SELECT COUNT(*) FROM safe_spending_settings
    WHERE json_type(settings_json, '\$.savingsTarget') IS NOT NULL;"
}

# The one-time financial profile conversion is marked in schema_migrations,
# like statement-closing-day-nullable-v1 and derived-card-statements-v1.
# Fresh databases carry it from setupdb. Once present the conversion has run
# (or setupdb provisioned the current schema): users who signed up since and
# have not finished onboarding legitimately have no profile row, and no
# migration run may ever create one for them.
financial_profile_marker_count() {
  sqlite3 -readonly "$1" "SELECT COUNT(*) FROM schema_migrations WHERE name = 'financial-profile-v1';"
}

# Documents whose legacy goal the intermediate fill must still materialize:
# savingsTarget absent or null for a user with no profile row, while the
# marker is absent. On a database without financial_profiles every user
# lacks a profile, so absent counts; on a partially converted database a
# profiled user's goal already lives in their profile, so their absent key
# does not count. With the marker present nothing counts: the key is gone
# by design for every user, profiled or not. Callers use this only where
# the profile table is absent or exact; a malformed table is reported by
# financial_profile_state and fails on the candidate before the fill runs.
safe_spending_goal_missing() {
  fp_marker=$(financial_profile_marker_count "$1") || return 1
  if [ "$fp_marker" = 1 ]; then
    echo 0
    return 0
  fi
  has_profiles=$(sqlite3 -readonly "$1" "SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = 'financial_profiles';") || return 1
  if [ "$has_profiles" = 0 ]; then
    sqlite3 -readonly "$1" "SELECT COUNT(*) FROM safe_spending_settings
      WHERE json_type(settings_json, '\$.savingsTarget') IS NULL OR json_type(settings_json, '\$.savingsTarget') = 'null';"
  else
    sqlite3 -readonly "$1" "SELECT COUNT(*) FROM safe_spending_settings s
      WHERE (json_type(s.settings_json, '\$.savingsTarget') IS NULL OR json_type(s.settings_json, '\$.savingsTarget') = 'null')
        AND NOT EXISTS (SELECT 1 FROM financial_profiles p WHERE p.user_id = s.user_id);"
  fi
}

safe_spending_reserve_present() {
  sqlite3 -readonly "$1" "SELECT COUNT(*) FROM safe_spending_settings
    WHERE json_type(settings_json, '\$.reserve') IS NOT NULL;"
}

# Financial profiles are provision-if-missing like gmail_credentials, with
# one addition: the table also carries CHECK (id = 1), which the generic
# strict shape does not compare, so the SQL text, the column types and NOT
# NULL flags, the single users foreign key, and the absence of unique
# indexes are checked here as well. Prints absent or current for a supported
# shape and malformed for any other present shape; callers fail closed on
# malformed rather than guessing a repair.
financial_profile_state() {
  fp_state=$(strict_table_state "$1" financial_profiles financial_profiles \
    'user_id,id,profile_json' 'user_id id' 1 - 2>/dev/null) || { echo malformed; return 0; }
  if [ "$fp_state" = absent ]; then echo absent; return 0; fi
  fp_bad=$(sqlite3 -readonly "$1" "SELECT
      (SELECT COUNT(*) FROM pragma_table_info('financial_profiles')
        WHERE NOT ((name = 'user_id' AND type = 'TEXT' AND \"notnull\" = 1)
          OR (name = 'id' AND type = 'INTEGER' AND \"notnull\" = 1)
          OR (name = 'profile_json' AND type = 'TEXT' AND \"notnull\" = 1)))
      + (SELECT COUNT(*) FROM pragma_foreign_key_list('financial_profiles')
          WHERE NOT (\"table\" = 'users' AND \"from\" = 'user_id' AND \"to\" = 'id' AND on_delete = 'CASCADE'))
      + (SELECT COUNT(*) FROM pragma_index_list('financial_profiles') WHERE origin = 'u')
      + (SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = 'financial_profiles'
          AND replace(replace(replace(replace(sql, ' ', ''), char(9), ''), char(10), ''), char(13), '') NOT LIKE '%CHECK(id=1)%');") || return 1
  test "$fp_bad" = 0 || { echo malformed; return 0; }
  echo current
}

# Every profile document matches the current shape: all four keys present,
# city null or a complete geoname object, a non-negative numeric monthly
# goal, income null or non-negative numeric, and onboardedAt null or an
# RFC3339 UTC timestamp. Assumes the exact table shape above. Type
# comparisons use IS NOT (and COALESCE around NOT IN) so an absent key,
# whose json_type is NULL, reads as a mismatch instead of escaping through
# three-valued logic; the BETWEEN checks are backed by those type checks.
financial_profiles_ok() {
  fp_bad=$(sqlite3 -readonly "$1" "SELECT COUNT(*) FROM financial_profiles p
    WHERE p.id IS NOT 1
      OR NOT EXISTS (SELECT 1 FROM users u WHERE u.id = p.user_id)
      OR json_valid(p.profile_json) IS NOT 1
      OR json_type(p.profile_json) IS NOT 'object'
      OR (SELECT COUNT(*) FROM json_each(p.profile_json)) IS NOT 4
      OR json_type(p.profile_json, '\$.city') IS NULL
      OR json_type(p.profile_json, '\$.monthlySavingsGoal') IS NULL
      OR json_type(p.profile_json, '\$.statedAnnualIncome') IS NULL
      OR json_type(p.profile_json, '\$.onboardedAt') IS NULL
      OR (json_type(p.profile_json, '\$.city') IS NOT 'null'
        AND (json_type(p.profile_json, '\$.city') IS NOT 'object'
          OR (SELECT COUNT(*) FROM json_each(p.profile_json, '\$.city')) IS NOT 5
          OR json_type(p.profile_json, '\$.city.geonameId') IS NOT 'integer'
          OR json_type(p.profile_json, '\$.city.name') IS NOT 'text'
          OR json_type(p.profile_json, '\$.city.region') IS NOT 'text'
          OR json_type(p.profile_json, '\$.city.countryCode') IS NOT 'text'
          OR json_type(p.profile_json, '\$.city.country') IS NOT 'text'))
      OR COALESCE(json_type(p.profile_json, '\$.monthlySavingsGoal'), 'absent') NOT IN ('integer', 'real')
      OR json_extract(p.profile_json, '\$.monthlySavingsGoal') NOT BETWEEN 0 AND 1e15
      OR (json_type(p.profile_json, '\$.statedAnnualIncome') IS NOT 'null'
        AND (COALESCE(json_type(p.profile_json, '\$.statedAnnualIncome'), 'absent') NOT IN ('integer', 'real')
          OR json_extract(p.profile_json, '\$.statedAnnualIncome') NOT BETWEEN 0 AND 1e15))
      OR (json_type(p.profile_json, '\$.onboardedAt') IS NOT 'null'
        AND (json_type(p.profile_json, '\$.onboardedAt') IS NOT 'text'
          OR json_extract(p.profile_json, '\$.onboardedAt') NOT GLOB '[0-9][0-9][0-9][0-9]-[0-9][0-9]-[0-9][0-9]T[0-9][0-9]:[0-9][0-9]:[0-9][0-9]*'
          OR strftime('%Y-%m-%d', json_extract(p.profile_json, '\$.onboardedAt')) IS NOT substr(json_extract(p.profile_json, '\$.onboardedAt'), 1, 10)
          OR strftime('%H:%M:%S', json_extract(p.profile_json, '\$.onboardedAt')) IS NOT substr(json_extract(p.profile_json, '\$.onboardedAt'), 12, 8)));") || return 1
  test "$fp_bad" = 0
}

# Stored settings documents are valid when every recognized key that is
# present holds an in-range value. savingsTarget is validated here only
# while a legacy document still carries it; absent is the converted shape
# and passes, and the financial profile step proves the key is gone before
# publication.
safe_spending_settings_ok() {
  bad=$(sqlite3 -readonly "$1" "SELECT COUNT(*) FROM safe_spending_settings
    WHERE json_valid(settings_json) IS NOT 1 OR json_type(settings_json) != 'object'
      OR (json_type(settings_json, '\$.cycleStartDay') IS NOT NULL AND json_type(settings_json, '\$.cycleStartDay') != 'null'
        AND (json_type(settings_json, '\$.cycleStartDay') != 'integer'
          OR json_extract(settings_json, '\$.cycleStartDay') NOT BETWEEN 1 AND 31))
      OR (json_type(settings_json, '\$.paydayDay') IS NOT NULL AND json_type(settings_json, '\$.paydayDay') != 'null'
        AND (json_type(settings_json, '\$.paydayDay') != 'integer'
          OR json_extract(settings_json, '\$.paydayDay') NOT BETWEEN 1 AND 31))
      OR (json_type(settings_json, '\$.cardPayoffDay') IS NOT NULL AND json_type(settings_json, '\$.cardPayoffDay') != 'null'
        AND (json_type(settings_json, '\$.cardPayoffDay') != 'integer'
          OR json_extract(settings_json, '\$.cardPayoffDay') NOT BETWEEN 1 AND 31))
      OR (json_type(settings_json, '\$.savingsTarget') IS NOT NULL AND json_type(settings_json, '\$.savingsTarget') != 'null'
        AND (json_type(settings_json, '\$.savingsTarget') NOT IN ('integer', 'real')
          OR json_extract(settings_json, '\$.savingsTarget') NOT BETWEEN 0 AND 1.7976931348623157e308))
      OR (json_type(settings_json, '\$.reserve') IS NOT NULL AND json_type(settings_json, '\$.reserve') != 'null'
        AND (json_type(settings_json, '\$.reserve') NOT IN ('integer', 'real')
          OR json_extract(settings_json, '\$.reserve') NOT BETWEEN 0 AND 1.7976931348623157e308));") || return 1
  test "$bad" = 0
}

# Stored documents still carrying a retired key. The rename conversion clears
# exactly these rows; a converted target reads zero. The retired spending
# reset day joins the retired wire keys: current writers no longer store it.
safe_spending_legacy_keys_present() {
  sqlite3 -readonly "$1" "SELECT COUNT(*) FROM safe_spending_settings
    WHERE json_type(settings_json, '\$.paydayDay') IS NOT NULL
       OR json_type(settings_json, '\$.accountIds') IS NOT NULL
       OR json_type(settings_json, '\$.spendingAccountIds') IS NOT NULL
       OR json_type(settings_json, '\$.transactionIds') IS NOT NULL
       OR json_type(settings_json, '\$.cycleStartDay') IS NOT NULL;"
}

cp_cols() {
  sqlite3 -readonly "$1" "SELECT group_concat(name, ',') FROM (SELECT name FROM pragma_table_info('checkpoints') ORDER BY cid LIMIT -1);"
}

# Scoped row key, in order: exactly PRIMARY KEY(user_id, id).
scoped_pk() {
  sqlite3 -readonly "$1" "SELECT COUNT(*) FROM pragma_index_list('checkpoints') i WHERE i.origin = 'pk' AND (SELECT COUNT(*) FROM pragma_index_info(i.name)) = 2 AND (SELECT name FROM pragma_index_info(i.name) WHERE seqno = 0) = 'user_id' AND (SELECT name FROM pragma_index_info(i.name) WHERE seqno = 1) = 'id';"
}

# Exact non-partial unique column set, order independent.
exact_unique() {
  sqlite3 -readonly "$1" "SELECT COUNT(*) FROM pragma_index_list('checkpoints') i WHERE i.\"unique\" = 1 AND i.partial = 0 AND (SELECT COUNT(*) FROM pragma_index_info(i.name)) = 3 AND (SELECT COUNT(*) FROM pragma_index_info(i.name) WHERE name IN ('$2', '$3', '$4')) = 3;"
}

users_fk() {
  sqlite3 -readonly "$1" "SELECT COUNT(*) FROM pragma_foreign_key_list('checkpoints') WHERE \"table\" = 'users' AND \"from\" = 'user_id' AND \"to\" = 'id';"
}

final_fks_ok() {
  total=$(sqlite3 -readonly "$1" "SELECT COUNT(*) FROM pragma_foreign_key_list('checkpoints');") || return 1
  test "$total" = 3 || return 1
  matched=$(sqlite3 -readonly "$1" "SELECT COUNT(*) FROM pragma_foreign_key_list('checkpoints') WHERE (\"table\", \"from\", \"to\") IN (('users', 'user_id', 'id'), ('accounts', 'user_id', 'user_id'), ('accounts', 'model_account_id', 'id'));") || return 1
  test "$matched" = 3
}

LEGACY_COLS="user_id,id,position,date,model_account_id,balance,source"
PRE_PROVIDER_COLS="user_id,id,position,model_account_id,balance,source,observed_at"
FINAL_COLS="user_id,id,position,model_account_id,balance,source,provider,observed_at"
FINAL_APPENDED_COLS="user_id,id,position,model_account_id,balance,source,observed_at,provider"

check_integrity "$db" || fail "Application database integrity check failed."

cols=$(cp_cols "$db") || fail "Cannot inspect checkpoints shape; refusing to guess."
case "$cols" in
  *user_id*) ;;
  *) fail "Checkpoints lack user scoping; unsupported pre-user-scope database." ;;
esac

marker=$(sqlite3 -readonly "$db" "SELECT count(*) FROM schema_migrations WHERE name='shared-accounts-v1';") \
  || fail "Cannot inspect schema marker; refusing to guess."
test "$marker" = 1 || fail "Unsupported application schema."
# Schedule recurrences are the current shape; the retired frequency column is
# a supported legacy source converted below. A partial recurrence shape (new
# columns without the retired column, or vice versa) fails closed here.
recurrence="current"
if ! check_base_columns "$db" 2>/dev/null; then
  if check_base_columns_legacy "$db" 2>/dev/null; then
    recurrence="legacy"
  else
    fail "Incomplete application schema. Refusing automatic repair."
  fi
fi
if [ "$recurrence" = legacy ]; then
  unknown_frequency=$(sqlite3 -readonly "$db" "SELECT COUNT(*) FROM recurrence_rules WHERE frequency NOT IN ('daily','weekly','monthly','quarterly','annual');") \
    || fail "Cannot inspect schedule frequencies; refusing to guess."
  test "$unknown_frequency" = 0 || fail "Unknown schedule frequency; refusing automatic repair."
  undated_weekly=$(sqlite3 -readonly "$db" "SELECT COUNT(*) FROM recurrence_rules WHERE frequency = 'weekly' AND (date(start_date) IS NULL OR date(start_date) != start_date);") \
    || fail "Cannot inspect weekly schedule dates; refusing to guess."
  test "$undated_weekly" = 0 || fail "Refusing to invent weekdays: a weekly schedule lacks a calendar start date."
fi
transactions_destination=$(sqlite3 -readonly "$db" "SELECT COUNT(*) FROM pragma_table_info('transactions') WHERE name IN ('destinations','destination_account_ids');") \
  || fail "Cannot inspect transactions columns; refusing to guess."
test "$transactions_destination" -ge 1 || fail "Transactions lack a destination column; refusing automatic repair."
bad_posted=$(sqlite3 -readonly "$db" "SELECT COUNT(*) FROM transactions
  WHERE source NOT IN ('user', 'model', '', 'projected') AND pending = 0 AND void = 0
    AND (posted_time IS NULL OR typeof(posted_time) != 'integer'
      OR (posted_time <= 0 AND (transaction_time IS NULL OR typeof(transaction_time) != 'integer' OR transaction_time <= 0)));") \
  || fail "Cannot validate bank posted instants; refusing to guess."
test "$bad_posted" = 0 || fail "$bad_posted settled bank rows lack a usable posted instant; refusing to invent event times."
legacy_bank=$(legacy_bank_sources "$db") || fail "Cannot inspect legacy bank sources; refusing to guess."
analysis_input_json=$(analysis_input_json_count "$db") || fail "Cannot inspect analysis_runs.input_json; refusing to guess."
mc_summary=$(monte_carlo_summary_count "$db") || fail "Cannot inspect Monte Carlo summary columns; refusing to guess."
case "$analysis_input_json" in 0|1) ;; *) fail "Partial analysis_runs.input_json shape; refusing to guess." ;; esac
case "$mc_summary" in 0|5) ;; *) fail "Partial retired Monte Carlo summary column group; refusing to guess." ;; esac
purchases=$(sqlite3 -readonly "$db" "SELECT group_concat(name, ',') FROM (SELECT name FROM sqlite_schema WHERE type='table' AND name IN ('purchase_policies','planned_purchases') ORDER BY name);")
case "$purchases" in
  purchase_policies)
    sqlite3 -readonly "$db" 'SELECT user_id, transaction_id, priority FROM purchase_policies LIMIT 0;' || fail "Incomplete purchase schema." ;;
  planned_purchases)
    sqlite3 -readonly "$db" 'SELECT user_id, id, position, name, funding_account_id, cost, earliest_date, priority, enabled FROM planned_purchases LIMIT 0;' || fail "Incomplete purchase schema." ;;
  *) fail "Unknown or mixed purchase schema. Refusing automatic repair." ;;
esac

analysis=$(analysis_count "$db") || fail "Cannot inspect Analysis schema; refusing to guess."
case "$analysis" in
  0|5|6|8) ;;
  *) fail "Partial Analysis schema. Refusing automatic repair." ;;
esac
displays=$(account_displays_state "$db") || fail "Cannot inspect account displays schema; refusing to guess."
if [ "$displays" = 1 ]; then
  undisplayed=$(sqlite3 -readonly "$db" "SELECT COUNT(*) FROM accounts a WHERE NOT EXISTS (SELECT 1 FROM account_displays d WHERE d.user_id = a.user_id AND d.account_id = a.id) AND NOT EXISTS (SELECT 1 FROM account_displays d, json_each(d.display_json, '\$.components') WHERE d.user_id = a.user_id AND (json_each.value ->> 'accountId') = a.id);") \
    || fail "Cannot inspect account display coverage; refusing to guess."
else
  undisplayed=1
fi
suppressed=$(suppressed_state "$db") || fail "Cannot inspect suppression-key schema; refusing to guess."
available=$(available_state "$db") || fail "Cannot inspect available-balance schema; refusing to guess."
provisional_postings=$(provisional_postings_state "$db") || fail "Cannot inspect provisional posting schema; refusing to guess."
card_statements=$(card_statements_state "$db") || fail "Cannot inspect card statement schema; refusing to guess."
if [ "$analysis" = 6 ] || [ "$analysis" = 8 ]; then
  check_target "$db" || fail "Incomplete Analysis schema. Refusing automatic repair."
fi
if [ "$analysis" = 6 ] || [ "$analysis" = 8 ]; then
  check_promotions "$db" || fail "Incomplete promotion schema. Refusing automatic repair."
fi
if [ "$analysis" = 8 ]; then
  check_transfer_links "$db" || fail "Incomplete transfer-link schema. Refusing automatic repair."
fi
sharing=$(sharing_count "$db") || fail "Cannot inspect sharing schema; refusing to guess."
projection=$(projection_state "$db") || fail "Cannot inspect unified projection schema; refusing to guess."
mc_hist=$(sqlite3 -readonly "$db" "SELECT COUNT(*) FROM pragma_table_info('monte_carlo_statistics') WHERE name='is_historical';") \
  || fail "Cannot inspect range statistics schema; refusing to guess."
case "$mc_hist" in 0|1) ;; *) fail "Partial range statistics schema. Refusing automatic repair." ;; esac
transaction_audit=$(sqlite3 -readonly "$db" "SELECT count(*) FROM sqlite_schema WHERE type='table' AND name='transaction_id_migrations';") \
  || fail "Cannot inspect transaction-ID audit table."
institution_count=$(sqlite3 -readonly "$db" "SELECT COUNT(*) FROM pragma_table_info('account_links') WHERE name='institution';") \
  || fail "Cannot inspect account_links institution column."
basis_count=$(sqlite3 -readonly "$db" "SELECT COUNT(*) FROM pragma_table_info('accounts') WHERE name='display_basis';") \
  || fail "Cannot inspect accounts display_basis column."
statement_closing=$(statement_closing_state "$db") || fail "Cannot inspect statement closing day shape."
nullable=$(statement_closing_nullable_state "$db") || fail "Cannot inspect statement closing day nullable shape."
closing_day_source=$(closing_day_source_state "$db") || fail "Cannot inspect closing-day provenance shape."
safe_spending_settings_ok "$db" || fail "Invalid Safe Spending settings; refusing automatic repair."
safe_spending_payday_missing=$(safe_spending_payday_missing "$db") || fail "Cannot inspect Safe Spending settings."
safe_spending_savings=$(safe_spending_savings_present "$db") || fail "Cannot inspect Safe Spending savings targets."
financial_state=$(financial_profile_state "$db") || fail "Cannot inspect financial profile schema; refusing to guess."
financial_marker=$(financial_profile_marker_count "$db") || fail "Cannot inspect financial profile marker; refusing to guess."
case "$financial_marker" in
  0|1) ;;
  *) fail "Partial financial profile marker shape; refusing to guess." ;;
esac
if [ "$financial_state" = malformed ]; then
  # Sentinel only: no profile query runs against a malformed table here.
  # The candidate validation after the verified backup fails closed on it,
  # with the backup retained and the original database untouched.
  safe_spending_goal_missing=1
else
  safe_spending_goal_missing=$(safe_spending_goal_missing "$db") || fail "Cannot inspect Safe Spending goals; refusing to guess."
fi
safe_spending_reserve=$(safe_spending_reserve_present "$db") || fail "Cannot inspect retired Safe Spending reserve."
safe_spending_legacy_keys=$(safe_spending_legacy_keys_present "$db") || fail "Cannot inspect retired Safe Spending wire keys."
legacy_cards=$(sqlite3 -readonly "$db" "SELECT COUNT(*) FROM accounts a WHERE a.kind = 'debt' AND EXISTS (SELECT 1 FROM safe_spending_settings s, json_each(s.settings_json, '$.accountIds') j WHERE s.user_id = a.user_id AND j.value = a.id);") \
  || fail "Cannot inspect legacy card selections; refusing to guess."
transactions_split=0
if [ "$(sqlite3 -readonly "$db" "SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = 'transaction_sim';")" = 1 ] && \
   [ "$(sqlite3 -readonly "$db" "SELECT COUNT(*) FROM pragma_table_info('transactions') WHERE name = 'destination_account_ids';")" = 1 ]; then
  transactions_split=1
fi
mode=""
if [ "$cols" = "$LEGACY_COLS" ]; then
  mode="convert"
elif [ "$cols" = "$PRE_PROVIDER_COLS" ] || [ "$cols" = "$FINAL_COLS" ] || [ "$cols" = "$FINAL_APPENDED_COLS" ]; then
  mode="verify"
else
  fail "Checkpoints have unexpected shape ($cols); refusing to guess."
fi

if [ "$mode" = convert ]; then
  pk=$(scoped_pk "$db") || fail "Cannot inspect checkpoints key; refusing to guess."
  test "$pk" = 1 || fail "Checkpoints lack the scoped row key; refusing to guess."
  uniq=$(exact_unique "$db" user_id model_account_id date) || fail "Cannot inspect checkpoints index; refusing to guess."
  test "$uniq" -ge 1 || fail "Checkpoints lack the deployed date-only unique index; refusing to guess."
  fk=$(users_fk "$db") || fail "Cannot inspect checkpoints keys; refusing to guess."
  test "$fk" -ge 1 || fail "Checkpoints lack the user foreign key; refusing to guess."
  ppk=$(sqlite3 -readonly "$db" "SELECT COUNT(*) FROM pragma_index_list('transactions') i WHERE i.origin = 'pk' AND (SELECT COUNT(*) FROM pragma_index_info(i.name)) = 2 AND (SELECT name FROM pragma_index_info(i.name) WHERE seqno = 0) = 'user_id' AND (SELECT name FROM pragma_index_info(i.name) WHERE seqno = 1) = 'id';") \
    || fail "Cannot inspect transactions key; refusing to guess."
  test "$ppk" = 1 || fail "Transactions lack user scoping; refusing legacy unscoped repair."
  bad_dates=$(sqlite3 -readonly "$db" "SELECT COUNT(*) FROM checkpoints WHERE \"date\" IS NULL OR \"date\" NOT GLOB '[0-9][0-9][0-9][0-9]-[0-9][0-9]-[0-9][0-9]' OR date(\"date\") IS NULL OR date(\"date\") != \"date\" OR CAST(strftime('%s', \"date\" || ' 23:59:59') AS INTEGER) IS NULL OR CAST(strftime('%s', \"date\" || ' 23:59:59') AS INTEGER) <= 0 OR date(CAST(strftime('%s', \"date\" || ' 23:59:59') AS INTEGER), 'unixepoch') != \"date\";") \
    || fail "Cannot validate checkpoint dates; refusing to guess."
  test "$bad_dates" = 0 || fail "Refusing to invent timestamps: $bad_dates checkpoint rows lack a calendar day."
else
  pk=$(scoped_pk "$db") || fail "Cannot inspect checkpoints key; refusing to guess."
  test "$pk" = 1 || fail "Checkpoints lack the scoped row key; refusing to guess."
  uniq=$(exact_unique "$db" user_id model_account_id observed_at) || fail "Cannot inspect checkpoints index; refusing to guess."
  test "$uniq" -ge 1 || fail "Checkpoints lack the observation-instant unique index; refusing to guess."
  final_fks_ok "$db" || fail "Checkpoints lack the account foreign keys; refusing to guess."
  bad=$(sqlite3 -readonly "$db" "SELECT COUNT(*) FROM checkpoints WHERE observed_at IS NULL OR typeof(observed_at) != 'integer' OR observed_at <= 0;") \
    || fail "Cannot verify observation instants; refusing to report verified."
  test "$bad" = 0 || fail "$bad checkpoint rows have invalid observed_at; refusing to report verified."
fi

# Category, Gmail, and email-receipt objects became mandatory when setup began
# to validate the complete current schema. Each object is independent: an
# absent source is provisioned on the candidate, a current source is verified
# and preserved, and any other shape already failed inside strict_table_state.
category_missing=0
provisioned_tables=""
for table in $CATEGORY_TABLES; do
  table_state=$(strict_table_state "$db" "$table" "$table" \
    "$(case "$table" in
        transaction_categories) printf 'user_id,transaction_id,category,source,producer,updated_at' ;;
        category_scan_progress) printf 'user_id,posted_time,transaction_id,updated_at' ;;
        category_evaluations) printf 'user_id,transaction_id,evidence_hash,classifier_version,outcome,attempts,next_attempt_at,problem_code,evaluated_at' ;;
        category_feedback) printf 'user_id,seq,transaction_id,action,category,name,direction,facts_json,created_at' ;;
      esac)" \
    "$(case "$table" in
        category_feedback) printf 'rowid:seq' ;;
        category_scan_progress) printf 'user_id' ;;
        *) printf 'user_id transaction_id' ;;
      esac)" \
    "$(case "$table" in category_scan_progress) printf 1 ;; *) printf 2 ;; esac)" -) \
    || fail "Cannot inspect $table schema; refusing to guess."
  case "$table_state" in
    absent)
      category_missing=$((category_missing + 1))
      provisioned_tables="$provisioned_tables $table" ;;
    current) ;;
    *) fail "Unsupported $table schema; refusing to guess." ;;
  esac
done
category_objects=current
for name in $CATEGORY_INDEXES; do
  case "$name" in
    transactions_category_scan) table=transactions ;;
    category_evaluations_retry) table=category_evaluations ;;
    category_feedback_user_txn) table=category_feedback ;;
  esac
  count=$(schema_object_count "$db" index "$name" "$table") || fail "Cannot inspect $name index; refusing to guess."
  case "$count" in
    0) category_objects=absent ;;
    1) ;;
    *) fail "Partial $name index shape. Refusing automatic repair." ;;
  esac
done
for name in $CATEGORY_TRIGGERS; do
  case "$name" in
    category_evaluations_transaction_update) table=transactions ;;
    *) table=transaction_source_facts ;;
  esac
  count=$(schema_object_count "$db" trigger "$name" "$table") || fail "Cannot inspect $name trigger; refusing to guess."
  case "$count" in
    0) category_objects=absent ;;
    1)
      sql=$(sqlite3 -readonly "$db" "SELECT sql FROM sqlite_master WHERE type = 'trigger' AND name = '$name';") \
        || fail "Cannot inspect $name trigger; refusing to guess."
      case "$sql" in
        *category_evaluations*transaction_categories*) ;;
        *) fail "Incompatible $name trigger. Refusing automatic repair." ;;
      esac
      ;;
    *) fail "Partial $name trigger shape. Refusing automatic repair." ;;
  esac
done
gmail_state=$(strict_table_state "$db" gmail_credentials gmail_credentials \
  'user_id,id,refresh_token,access_token,access_expiry,email_address,scopes,connected_at,pending_state,pending_at,lookback_days,last_history_id,last_scan_at' \
  'user_id id' 1 -) || fail "Cannot inspect Gmail credential schema; refusing to guess."
email_state=$(strict_table_state "$db" email_receipts email_receipts \
  'user_id,id,gmail_message_id,thread_id,from_address,subject,message_date,verdict,merchant,receipt_date,amount_text,amount_cents,currency,reference,confidence,diagnostics_json,producer,producer_version,status,correction_json,scanned_at' \
  'user_id id' 1 'user_id gmail_message_id') || fail "Cannot inspect email receipt schema; refusing to guess."
model_revision=$(model_revision_state "$db") || fail "Cannot inspect model revision schema; refusing to guess."

# A complete target repeats read-only checks only: no backup, no writes,
# and post-upgrade owner disables of settled bank rows stay exactly as-is.
# A schema-complete target may still hold repairable posted times or historical
# no-op checkpoints, so all three dry runs must report zero before exiting early.
# They execute on a private read-only backup copy so the original database and
# its WAL sidecars stay byte-identical. The posted-time tool validates no
# application schema; the checkpoint tool validates the complete current schema
# at open time. A source that predates any requirement cannot be dry run, so the
# gate below carries every additive one and a failed dry run falls through to
# the full path instead of stranding the window. The full path provisions the
# candidate and keeps a verified backup either way. For financial profiles
# the gate is the marker, the exact table, valid documents for the rows that
# exist, and no savingsTarget key in any settings document. A user with no
# profile row is the legitimate not-yet-onboarded shape once the marker is
# present and must not force the full path (or gain an onboarded row from a
# release). Anything else (absent marker, absent or malformed table, a key
# still present, malformed documents) takes the full path, where the profile
# step converts or fails closed on the candidate.
# The model revision clauses likewise require the exact counter table,
# byte-identical triggers, and a seeded row for every present-model user.
if [ "$mode" = verify ] && [ "$analysis" = 8 ] && [ "$purchases" = planned_purchases ] && [ "$(sqlite3 -readonly "$db" "SELECT COUNT(*) FROM pragma_table_info('planned_purchases') WHERE name='set_aside_per_paycheck';" 2>/dev/null || echo 0)" = 1 ] && [ "$(sqlite3 -readonly "$db" "SELECT COUNT(*) FROM evaluations WHERE type='plannedPurchases';" 2>/dev/null || echo 1)" = 0 ] && [ "$(sqlite3 -readonly "$db" "SELECT COUNT(*) FROM evaluations WHERE type='whatIf';" 2>/dev/null || echo 1)" = 0 ] && [ "$transaction_audit" = 0 ] && [ "$transactions_split" = 1 ] && [ "$displays" = 1 ] && [ "$undisplayed" = 0 ] && [ "$suppressed" = 1 ] && [ "$available" = 1 ] && [ "$provisional_postings" = absent ] && [ "$card_statements" = current ] && [ "$legacy_cards" = 0 ] && [ "$legacy_bank" = 0 ] && [ "$analysis_input_json" = 0 ] && [ "$mc_summary" = 0 ] && [ "$mc_hist" = 1 ] && [ "$category_missing" = 0 ] && [ "$category_objects" = current ] && [ "$gmail_state" = current ] && [ "$email_state" = current ] && [ "$model_revision" = current ] && [ "$(model_revision_missing_rows "$db" 2>/dev/null || echo 1)" = 0 ] && [ "$sharing" = current ] && [ "$projection" = 1 ] && [ "$institution_count" = 1 ] && [ "$basis_count" = 1 ] && [ "$recurrence" = current ] && [ "$statement_closing" = current ] && [ "$nullable" = current ] && [ "$closing_day_source" = current ] && [ "$safe_spending_payday_missing" = 0 ] && [ "$safe_spending_savings" = 0 ] && [ "$financial_marker" = 1 ] && [ "$financial_state" = current ] && [ "$safe_spending_reserve" = 0 ] && [ "$safe_spending_legacy_keys" = 0 ] && financial_profiles_ok "$db"; then
  dry_dir=$(mktemp -d "${db}.noop-dry.XXXXXX") || fail "Cannot create a private dry-run directory."
  dry_copy="$dry_dir/dry.db"
  if ! sqlite3 -readonly "$db" ".backup '$(esc "$dry_copy")'" 2>/dev/null; then
    rm -rf "$dry_dir"
    fail "Candidate no-op dry-run backup failed; refusing to report verified."
  fi
  repair_out=""
  repair_ok=0
  if repair_out=$(repair-claimed-posted-time --db "$dry_copy" --dry-run 2>&1); then
    repair_ok=1
  else
    printf 'migrate: candidate no-op dry run failed, using the full path: %s\n' "$repair_out" >&2
  fi
  dry_out=""
  dry_ok=0
  if [ "$repair_ok" = 1 ] && dry_out=$(prune-noop-checkpoints --db "$dry_copy" --dry-run 2>&1); then
    dry_ok=1
  elif [ "$repair_ok" = 1 ]; then
    printf 'migrate: candidate no-op dry run failed, using the full path: %s\n' "$dry_out" >&2
  fi
  retire_out=""
  retire_ok=0
  if [ "$dry_ok" = 1 ] && retire_out=$(retire-provisional-postings --db "$dry_copy" --dry-run 2>&1); then
    retire_ok=1
  elif [ "$dry_ok" = 1 ]; then
    printf 'migrate: candidate no-op dry run failed, using the full path: %s\n' "$retire_out" >&2
  fi
  if [ "$retire_ok" = 1 ] && check_posted_times "$dry_copy" && check_no_provisional_postings "$dry_copy"; then
    case "$repair_out:$dry_out:$retire_out" in
      *"(0 rows repairable)"*" 0 deletable,"*"(0 rows to re-pend)"*) info "Application schema, posted times, and checkpoints verified, nothing to do."
        rm -rf "$dry_dir"
        exit 0 ;;
    esac
  fi
  rm -rf "$dry_dir"
fi

# Snapshot the original with the SQLite backup API into a new private
# directory on the same durable mount. The candidate is built from the
# verified snapshot; the original file is untouched until publication.
backup=$(mktemp -d "${db}.analysis-backup.XXXXXX") || fail "Cannot create a private backup directory."
before="$backup/before.db"
sqlite3 -readonly "$db" ".backup '$(esc "$before")'" || fail "Backup copy failed."
check_integrity "$before" || fail "Backup verification failed."
sha=$(sha256sum "$before") || fail "Cannot hash backup."
printf '%s\n' "$sha" > "$backup/sha256sum.txt"
info "Backup ready at $backup ($sha)"
candidate="$backup/candidate.db"
cp "$before" "$candidate" || fail "Cannot stage the migration candidate."

# A malformed financial_profiles table, and every inconsistent marker
# shape, fail here, before any candidate write: the verified backup is
# retained and the original database stays byte-identical. Absent (with no
# marker) is provisioned by the profile step after the Safe Spending
# conversions; current is verified again after that step. Validating the
# shape before the conversion (rather than in the source preflight) is what
# keeps the retained backup for these failures. With the marker present the
# conversion has already run, so a missing or malformed table, a stored
# savingsTarget key, or a stored reserve key is inconsistent and fails
# closed instead of being converted or silently dropped.
candidate_financial_state=$(financial_profile_state "$candidate") \
  || fail "Cannot inspect candidate financial profile schema. Original unchanged; backup retained at $backup. Keep the API stopped."
candidate_financial_marker=$(financial_profile_marker_count "$candidate") \
  || fail "Cannot inspect candidate financial profile marker. Original unchanged; backup retained at $backup. Keep the API stopped."
case "$candidate_financial_marker" in
  0|1) ;;
  *) fail "Partial financial-profile-v1 marker shape on the candidate. Original unchanged; backup retained at $backup. Keep the API stopped." ;;
esac
if [ "$candidate_financial_state" = malformed ]; then
  fail "Incompatible financial_profiles schema (expected absent or the current user_id, id, profile_json table with CHECK (id = 1)); refusing automatic repair. Original unchanged; backup retained at $backup. Keep the API stopped."
fi
if [ "$candidate_financial_marker" = 1 ] && { [ "$candidate_financial_state" != current ] || [ "$(safe_spending_savings_present "$candidate")" != 0 ] || [ "$(safe_spending_reserve_present "$candidate")" != 0 ]; }; then
  fail "Inconsistent financial profile shape: financial-profile-v1 marker present but the financial_profiles table is not current or a settings document still carries savingsTarget or reserve; refusing automatic repair. Original unchanged; backup retained at $backup. Keep the API stopped."
fi

# The backend accepts financial profile money only up to 1e15. On the
# marker-absent conversion, count every user without a profile whose carried
# goal (the intermediate savingsTarget after reserve carry, which the
# conversion below would insert as monthlySavingsGoal; zero for a user with
# no settings document) exceeds that bound, and refuse before any candidate
# write rather than publishing a profile the runtime refuses to decode.
# Stored profiles, which are never overwritten, are checked separately by
# financial_profiles_ok. Fails on the candidate after a verified backup
# exists; the original database is byte-identical and the backup retained.
if [ "$candidate_financial_marker" = 0 ]; then
  if [ "$candidate_financial_state" = current ]; then
    fp_unprofiled="AND NOT EXISTS (SELECT 1 FROM financial_profiles p WHERE p.user_id = u.id)"
  else
    fp_unprofiled=""
  fi
  carried_over=$(sqlite3 -readonly "$candidate" "SELECT COUNT(*) FROM users u
    WHERE 1 = 1
      $fp_unprofiled
      AND COALESCE((
        SELECT CASE
            WHEN COALESCE(json_extract(s.settings_json, '\$.savingsTarget'), 0) != 0
              THEN json_extract(s.settings_json, '\$.savingsTarget')
            ELSE COALESCE(json_extract(s.settings_json, '\$.reserve'), 0)
          END
          FROM safe_spending_settings s
          WHERE s.user_id = u.id
          ORDER BY s.id LIMIT 1
      ), 0) > 1e15;") || fail "Cannot inspect carried financial goals. Original unchanged; backup retained at $backup. Keep the API stopped."
  test "$carried_over" = 0 \
    || fail "Cannot convert financial profiles: $carried_over user(s) have a carried monthlySavingsGoal above 1e15. Original unchanged; backup retained at $backup. Keep the API stopped."
fi

# Flatten the slice-partitioned projection cache on the candidate. The offline
# tool rebuilds projection_states with a coarse dirty flag, provisions the flat
# results/events tables, removes the slice tables and generated event columns,
# and discards derived cache rows. Canonical financial rows are copied
# byte-identically. This runs before every step that opens the database with
# current-schema validation, so a converted candidate is the first one those
# steps see. A failure leaves the original byte-identical with the backup.
if [ "$projection" = 2 ]; then
  if ! projection-cache-flat --db "$candidate" > "$backup/projection-flat.log" 2>&1; then
    printf 'migrate: projection cache flatten failed: %s\n' "$(cat "$backup/projection-flat.log")" >&2
    fail "Candidate projection cache flatten failed. Original unchanged; backup retained at $backup. Keep the API stopped."
  fi
  info "$(cat "$backup/projection-flat.log")"
  check_projection "$candidate" || fail "Candidate flat projection schema is incomplete. Original unchanged; backup retained at $backup. Keep the API stopped."
  # Verify canonical transactions against the backup before any later step
  # intentionally normalizes bank sources or repairs posted instants.
  canonical_before="user_id, id, name, source_account_id, destination_account_ids, amount_resolution_json, posted_time, transaction_time, source, pending, void"
  projection_canonical_changed=$(sqlite3 "$candidate" "ATTACH DATABASE '$(esc "$before")' AS before;
    SELECT (SELECT count(*) FROM main.transactions) != (SELECT count(*) FROM before.transactions WHERE projection_slice_id IS NULL)
      OR EXISTS(SELECT $canonical_before FROM main.transactions EXCEPT SELECT $canonical_before FROM before.transactions WHERE projection_slice_id IS NULL)
      OR EXISTS(SELECT $canonical_before FROM before.transactions WHERE projection_slice_id IS NULL EXCEPT SELECT $canonical_before FROM main.transactions);") \
    || fail "Cannot verify canonical transactions after projection flatten. Original unchanged; backup retained at $backup."
  test "$projection_canonical_changed" = 0 \
    || fail "Candidate projection flatten changed canonical transactions. Original unchanged; backup retained at $backup. Keep the API stopped."
  test "$(sqlite3 -readonly "$candidate" "SELECT count(*) FROM sqlite_schema WHERE type='table' AND name IN ('projection_slices','projection_rows');")" = 0 \
    || fail "Candidate still carries retired projection slice tables. Original unchanged; backup retained at $backup."
  check_integrity "$candidate" || fail "Candidate integrity check failed after projection flatten. Original unchanged; backup retained at $backup. Keep the API stopped."
fi

# Normalize bank provenance on the candidate only. Provider identity remains in
# transaction_sync_keys, account_links, and checkpoints.provider.
if [ "$legacy_bank" != 0 ]; then
  if ! sqlite3 "$candidate" > "$backup/bank-source.log" 2>&1 <<'SQL'
.bail on
BEGIN IMMEDIATE;
UPDATE transactions SET source = 'banksync' WHERE source = 'simplefin';
UPDATE checkpoints SET source = 'banksync' WHERE source = 'simplefin';
COMMIT;
SQL
  then
    printf 'migrate: bank source normalization failed: %s\n' "$(cat "$backup/bank-source.log")" >&2
    fail "Candidate bank source normalization failed. Original unchanged; backup retained at $backup. Keep the API stopped."
  fi
  info "Normalized $legacy_bank legacy bank source value(s) to banksync on the candidate."
fi

# The Analysis claim path reloads its input snapshot at claim time. Discard the
# unread stored copy only on the candidate; retained run rows are verified below.
if [ "$analysis_input_json" = 1 ]; then
  if ! sqlite3 "$candidate" "ALTER TABLE analysis_runs DROP COLUMN input_json;" > "$backup/analysis-input-json.log" 2>&1; then
    printf 'migrate: analysis input snapshot drop failed: %s\n' "$(cat "$backup/analysis-input-json.log")" >&2
    fail "Candidate analysis_runs.input_json drop failed. Original unchanged; backup retained at $backup. Keep the API stopped."
  fi
fi

# Retain only the observation instant and P10-P90 bands. Each drop is isolated
# so a failure identifies the exact unsupported dependency on retired output.
if [ "$mc_summary" = 5 ]; then
  for column in sample_count mean median std_dev probability_below_zero; do
    if ! sqlite3 "$candidate" "ALTER TABLE monte_carlo_statistics DROP COLUMN $column;" > "$backup/mc-summary-$column.log" 2>&1; then
      printf 'migrate: Monte Carlo summary drop failed for %s: %s\n' "$column" "$(cat "$backup/mc-summary-$column.log")" >&2
      fail "Candidate Monte Carlo summary drop failed. Original unchanged; backup retained at $backup. Keep the API stopped."
    fi
  done
fi
check_retired_columns_absent "$candidate" || fail "Candidate retired-column cleanup is incomplete. Original unchanged; backup retained at $backup. Keep the API stopped."

# Split pre-split transactions into fact plus sim/claim satellites before any
# checkpoint, Analysis, or purchase work. The tool is idempotent on an
# already-split target.
if ! upgrade-transaction-sim-split --db "$candidate" > "$backup/transaction-sim.log" 2>&1; then
  printf 'migrate: transaction split failed: %s\n' "$(cat "$backup/transaction-sim.log")" >&2
  fail "Candidate transaction split failed. Original unchanged; backup retained at $backup. Keep the API stopped."
fi
# Repair the old pending-refresh damage before provisional-posting retirement
# (retire-provisional-postings) so a recovered transaction_time is already in
# place when the retirement tool compares posted_time against it.
# The tool touches only settled bank rows and publishes nothing: it mutates the
# private candidate, and every failure leaves the original byte-identical.
if ! repair-claimed-posted-time --db "$candidate" > "$backup/claimed-posted-time.log" 2>&1; then
  printf 'migrate: claimed posted time repair failed: %s\n' "$(cat "$backup/claimed-posted-time.log")" >&2
  fail "Candidate claimed posted time repair failed. Original unchanged; backup retained at $backup. Keep the API stopped."
fi
info "$(cat "$backup/claimed-posted-time.log")"
check_posted_times "$candidate" || fail "Candidate settled bank rows still lack posted instants. Original unchanged; backup retained at $backup. Keep the API stopped."
# Retire the provisional-posting satellite with the one-time tool. Rows that
# carried the marker, plus legacy pre-satellite rows whose persisted source
# facts prove pending origin, return to pending with the fabricated posted
# instant cleared, preserving claims, amounts, and enablement; the satellite
# table is then dropped. The tool is idempotent, so databases that never
# carried a marker still run it to catch facts-proven legacy rows. Financial
# row counts must match before and after.
tx_before=$(sqlite3 -readonly "$candidate" "SELECT COUNT(*) FROM transactions;") || fail "Cannot count transactions before provisional retirement."
claims_before=$(sqlite3 -readonly "$candidate" "SELECT COUNT(*) FROM transaction_claims;") || fail "Cannot count claims before provisional retirement."
if ! retire-provisional-postings --db "$candidate" > "$backup/provisional-retire.log" 2>&1; then
  printf 'migrate: provisional posting retirement failed: %s\n' "$(cat "$backup/provisional-retire.log")" >&2
  fail "Candidate provisional posting retirement failed. Original unchanged; backup retained at $backup. Keep the API stopped."
fi
info "$(cat "$backup/provisional-retire.log")"
tx_after=$(sqlite3 -readonly "$candidate" "SELECT COUNT(*) FROM transactions;") || fail "Cannot count transactions after provisional retirement."
claims_after=$(sqlite3 -readonly "$candidate" "SELECT COUNT(*) FROM transaction_claims;") || fail "Cannot count claims after provisional retirement."
test "$tx_before" = "$tx_after" || fail "Provisional retirement lost financial rows ($tx_before vs $tx_after). Original unchanged; backup retained at $backup."
test "$claims_before" = "$claims_after" || fail "Provisional retirement lost claims ($claims_before vs $claims_after). Original unchanged; backup retained at $backup."
check_no_provisional_postings "$candidate" || fail "Candidate provisional posting postconditions failed. Original unchanged; backup retained at $backup. Keep the API stopped."
# The pending flip legitimately dirties analysis for exactly the re-pended rows
# through the lifecycle trigger. Any other new dirty marker fails closed. The
# candidate only carries analysis tables when the backup did, so a missing
# table skips quietly.
if [ "$(sqlite3 -readonly "$candidate" "SELECT COUNT(*) FROM sqlite_schema WHERE type='table' AND name='analysis_fact_dirty';")" = 1 ]; then
  if [ "$(sqlite3 -readonly "$before" "SELECT COUNT(*) FROM sqlite_schema WHERE type='table' AND name='analysis_fact_dirty';")" = 1 ]; then
    dirty_base="SELECT user_id, transaction_id, kind FROM main.analysis_fact_dirty EXCEPT SELECT user_id, transaction_id, kind FROM before.analysis_fact_dirty"
  else
    dirty_base="SELECT user_id, transaction_id, kind FROM main.analysis_fact_dirty"
  fi
  retired_dirty=$(sqlite3 "$candidate" "ATTACH DATABASE '$(esc "$before")' AS before;
    SELECT COUNT(*) FROM ($dirty_base) WHERE kind != 'pending-flipped' OR (user_id, transaction_id) NOT IN (
      SELECT o.user_id, o.id FROM before.transactions o JOIN main.transactions n
        ON n.user_id = o.user_id AND n.id = o.id
      WHERE o.source NOT IN ('user', 'model', '', 'projected')
        AND EXISTS (SELECT 1 FROM main.transaction_claims c WHERE c.user_id = o.user_id AND c.transaction_id = o.id)
        AND o.pending = 0 AND o.void = 0 AND o.posted_time > 0 AND o.posted_time = o.transaction_time
        AND n.pending = 1 AND n.void = 0 AND n.posted_time = 0
    );") || fail "Cannot verify retirement analysis markers; refusing to publish."
  test "$retired_dirty" = 0 || fail "Provisional retirement dirtied unexpected analysis rows. Original unchanged; backup retained at $backup. Keep the API stopped."
fi
# Reconcile the retired household cycle start into one per-card statement
# closing day. The tool no-ops on an already-converted candidate and fails
# closed on unknown shapes before setupdb validates the candidate.
if ! upgrade-statement-closing-day --db "$candidate" > "$backup/statement-closing-day.log" 2>&1; then
  printf 'migrate: statement closing day upgrade failed: %s\n' "$(cat "$backup/statement-closing-day.log")" >&2
  fail "Candidate statement closing day upgrade failed. Original unchanged; backup retained at $backup. Keep the API stopped."
fi
# Rebuild accounts so statement_closing_day is nullable with no default:
# NULL means unknown, only credit cards may carry a day, non-credit-card
# rows are nulled, cards keep their stored value. The tool no-ops on an
# already-converted candidate and fails closed on inconsistent shapes.
if ! upgrade-statement-closing-day-nullable --db "$candidate" > "$backup/statement-closing-day-nullable.log" 2>&1; then
  printf 'migrate: statement closing day nullable upgrade failed: %s\n' "$(cat "$backup/statement-closing-day-nullable.log")" >&2
  fail "Candidate statement closing day nullable upgrade failed. Original unchanged; backup retained at $backup. Keep the API stopped."
fi
nullable=$(statement_closing_nullable_state "$candidate") || fail "Cannot inspect statement closing day nullable shape."
[ "$nullable" = current ] || fail "Statement closing day is not nullable with no default on the candidate. Original unchanged; backup retained at $backup."
# Convert legacy checkpoints and repair settled bank rows inside the
# candidate only. Every postcondition is an assertion row: a violated
# CHECK aborts the script before COMMIT, the CLI exits nonzero, and
# closing the connection rolls the candidate back. The original is
# untouched by any candidate failure.
if [ "$mode" = convert ]; then
  convert_sql="$backup/convert.sql"
  {
    printf '%s\n' ".bail on" "PRAGMA foreign_keys=ON;" "BEGIN IMMEDIATE;"
    printf '%s\n' "CREATE TEMP TABLE assert_ok(ok INTEGER CHECK(ok = 1));"
    cat <<'DDL'
CREATE TABLE checkpoints_new (
  user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  id INTEGER NOT NULL,
  position INTEGER NOT NULL,
  model_account_id TEXT NOT NULL,
  balance REAL NOT NULL,
  source TEXT NOT NULL DEFAULT 'user',
  observed_at INTEGER NOT NULL,
  PRIMARY KEY(user_id, id),
  UNIQUE(user_id, model_account_id, observed_at),
  FOREIGN KEY(user_id, model_account_id) REFERENCES accounts(user_id, id) DEFERRABLE INITIALLY DEFERRED
);
INSERT INTO checkpoints_new(user_id, id, position, model_account_id, balance, source, observed_at)
  SELECT user_id, id, position, model_account_id, balance, source, CAST(strftime('%s', "date" || ' 23:59:59') AS INTEGER)
  FROM checkpoints;
INSERT INTO assert_ok(ok) SELECT CASE WHEN (SELECT COUNT(*) FROM checkpoints) != (SELECT COUNT(*) FROM checkpoints_new) THEN 0 ELSE 1 END;
INSERT INTO assert_ok(ok) SELECT CASE WHEN EXISTS (
  SELECT 1 FROM checkpoints o WHERE NOT EXISTS (
    SELECT 1 FROM checkpoints_new n
    WHERE n.user_id = o.user_id AND n.id = o.id AND n.position = o.position
      AND n.model_account_id = o.model_account_id AND n.balance = o.balance AND n.source = o.source
      AND n.observed_at = CAST(strftime('%s', o."date" || ' 23:59:59') AS INTEGER))
) THEN 0 ELSE 1 END;
INSERT INTO assert_ok(ok) SELECT CASE WHEN EXISTS (
  SELECT 1 FROM checkpoints_new WHERE observed_at IS NULL OR typeof(observed_at) != 'integer' OR observed_at <= 0
) THEN 0 ELSE 1 END;
DROP TABLE checkpoints;
ALTER TABLE checkpoints_new RENAME TO checkpoints;
DROP TRIGGER IF EXISTS analysis_transaction_sim_lifecycle;
UPDATE transaction_sim SET enabled = 1
WHERE EXISTS (SELECT 1 FROM transactions p WHERE p.user_id = transaction_sim.user_id AND p.id = transaction_sim.transaction_id AND p.source NOT IN ('user', 'model', '', 'projected') AND p.pending = 0 AND p.void = 0 AND transaction_sim.enabled = 0);
UPDATE transactions SET transaction_time = posted_time WHERE source NOT IN ('user', 'model', '', 'projected') AND pending = 0 AND void = 0 AND transaction_time != posted_time;
CREATE TRIGGER analysis_transaction_sim_lifecycle AFTER UPDATE OF enabled ON transaction_sim
		WHEN (OLD.enabled != NEW.enabled)
		AND EXISTS(SELECT 1 FROM transaction_source_facts WHERE user_id = NEW.user_id AND transaction_id = NEW.transaction_id)
		BEGIN INSERT INTO analysis_inputs(user_id, revision) VALUES (NEW.user_id, 1)
		ON CONFLICT(user_id) DO UPDATE SET revision = revision + 1; END;
INSERT INTO assert_ok(ok) SELECT CASE WHEN EXISTS (
  SELECT 1 FROM transaction_sim s JOIN transactions p ON p.user_id = s.user_id AND p.id = s.transaction_id
  WHERE p.source NOT IN ('user', 'model', '', 'projected') AND p.pending = 0 AND p.void = 0 AND s.enabled = 0
) OR EXISTS (
  SELECT 1 FROM transactions
  WHERE source NOT IN ('user', 'model', '', 'projected') AND pending = 0 AND void = 0 AND transaction_time != posted_time
) THEN 0 ELSE 1 END;
INSERT INTO assert_ok(ok) SELECT CASE WHEN EXISTS (SELECT 1 FROM pragma_integrity_check WHERE integrity_check != 'ok') THEN 0 ELSE 1 END;
INSERT INTO assert_ok(ok) SELECT CASE WHEN (SELECT COUNT(*) FROM pragma_foreign_key_check) != 0 THEN 0 ELSE 1 END;
COMMIT;
DDL
  } > "$convert_sql"
  if ! sqlite3 "$candidate" < "$convert_sql" > "$backup/convert.log" 2>&1; then
    printf 'migrate: conversion failed: %s\n' "$(cat "$backup/convert.log")" >&2
    fail "Candidate conversion failed without committing. Original unchanged; verified backup retained at $backup. Keep the API stopped."
  fi
fi

# Frozen upgrade SQL stays outside application setup. A complete Analysis
# schema stays untouched; partial schemas already failed the source preflight.
# A source that predates promotion links keeps its five tables verified
# above and gains only the empty promotions table here. A source that
# predates transfer links keeps its six tables and gains only the two empty
# link tables below.
if [ "$analysis" = 0 ]; then
  if ! sqlite3 "$candidate" < "$script_dir/analysis-schema.sql" > "$backup/analysis.log" 2>&1; then
    fail "Candidate Analysis upgrade failed. Original unchanged; backup retained at $backup."
  fi
fi
if [ "$analysis" = 5 ]; then
  if ! sqlite3 "$candidate" "CREATE TABLE analysis_promotions (
    user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    pattern_key TEXT NOT NULL, rule_id TEXT NOT NULL, created_at INTEGER NOT NULL,
    merchant_key TEXT NOT NULL DEFAULT '',
    PRIMARY KEY(user_id, pattern_key)
  );" > "$backup/analysis.log" 2>&1; then
    fail "Candidate promotion upgrade failed. Original unchanged; backup retained at $backup."
  fi
fi
if [ "$analysis" = 5 ] || [ "$analysis" = 6 ]; then
  if ! sqlite3 "$candidate" "CREATE TABLE analysis_transfer_links (
    user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    leg_a TEXT NOT NULL,
    leg_b TEXT NOT NULL CHECK(leg_a < leg_b),
    finding_id TEXT NOT NULL,
    actor TEXT NOT NULL DEFAULT '',
    created_at INTEGER NOT NULL,
    PRIMARY KEY(user_id, leg_a, leg_b),
    FOREIGN KEY(user_id, finding_id) REFERENCES analysis_findings(user_id, id) ON DELETE CASCADE,
    FOREIGN KEY(user_id, leg_a) REFERENCES transactions(user_id, id) ON DELETE CASCADE,
    FOREIGN KEY(user_id, leg_b) REFERENCES transactions(user_id, id) ON DELETE CASCADE
  );
  CREATE TABLE analysis_transfer_link_members (
    user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    transaction_id TEXT NOT NULL,
    leg_a TEXT NOT NULL,
    leg_b TEXT NOT NULL,
    PRIMARY KEY(user_id, transaction_id),
    FOREIGN KEY(user_id, transaction_id) REFERENCES transactions(user_id, id) ON DELETE CASCADE,
    FOREIGN KEY(user_id, leg_a, leg_b) REFERENCES analysis_transfer_links(user_id, leg_a, leg_b) ON DELETE CASCADE
  );
  INSERT INTO schema_migrations(name) VALUES ('analysis-transfer-links-v1');" > "$backup/analysis-transfers.log" 2>&1; then
    fail "Candidate transfer-link upgrade failed. Original unchanged; backup retained at $backup."
  fi
fi

# Refresh the Analysis triggers to the dirty-maintenance bodies and provision
# the incremental dirty set and stream cache on candidates that predate them.
# The bodies must match deploy/analysis-schema.sql exactly; rows are never
# touched, so preexisting findings verify byte-identical below. This runs
# before verification so the later setupdb digest check stays read-only.
if [ "$analysis" = 5 ] || [ "$analysis" = 6 ]; then
  incremental_sql="$backup/analysis-incremental.sql"
  cat > "$incremental_sql" <<'DDL'
CREATE TABLE IF NOT EXISTS analysis_fact_dirty (
  user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  transaction_id TEXT NOT NULL,
  revision INTEGER NOT NULL,
  kind TEXT NOT NULL,
  PRIMARY KEY(user_id, transaction_id)
);
CREATE TABLE IF NOT EXISTS analysis_payment_streams (
  user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  stream_id TEXT NOT NULL,
  stats_json TEXT NOT NULL DEFAULT '{}',
  member_ids_json TEXT NOT NULL DEFAULT '[]',
  consumed_revision INTEGER NOT NULL DEFAULT 0,
  identity_version INTEGER NOT NULL DEFAULT 0,
  PRIMARY KEY(user_id, stream_id)
);
DDL
  if ! sqlite3 "$candidate" < "$incremental_sql" > "$backup/analysis-incremental.log" 2>&1; then
    fail "Candidate Analysis incremental upgrade failed. Original unchanged; backup retained at $backup."
  fi
  # Rewrite trigger bodies only when stale or missing. Unconditional rewrites
  # churn sqlite_master order and break byte-identical verification below, so
  # current bodies stay exactly as they are.
  stale_triggers=$(sqlite3 -readonly "$candidate" "SELECT COUNT(*) FROM sqlite_master WHERE type = 'trigger' AND name IN ('analysis_facts_insert','analysis_facts_update','analysis_facts_delete','analysis_transaction_lifecycle') AND sql NOT LIKE '%analysis_fact_dirty%';") \
    || fail "Cannot inspect Analysis triggers. Original unchanged; backup retained at $backup."
  present_triggers=$(sqlite3 -readonly "$candidate" "SELECT COUNT(*) FROM sqlite_master WHERE type = 'trigger' AND name IN ('analysis_facts_insert','analysis_facts_update','analysis_facts_delete','analysis_transaction_lifecycle');") \
    || fail "Cannot inspect Analysis triggers. Original unchanged; backup retained at $backup."
  if [ "$stale_triggers" != 0 ] || [ "$present_triggers" != 4 ]; then
    incremental_triggers="$backup/analysis-incremental-triggers.sql"
    cat > "$incremental_triggers" <<'DDL'
DROP TRIGGER IF EXISTS analysis_facts_insert;
DROP TRIGGER IF EXISTS analysis_facts_update;
DROP TRIGGER IF EXISTS analysis_facts_delete;
DROP TRIGGER IF EXISTS analysis_transaction_lifecycle;
CREATE TRIGGER analysis_facts_insert AFTER INSERT ON transaction_source_facts BEGIN
  INSERT INTO analysis_inputs(user_id, revision) VALUES (NEW.user_id, 1)
  ON CONFLICT(user_id) DO UPDATE SET revision = revision + 1;
  INSERT INTO analysis_fact_dirty(user_id, transaction_id, revision, kind)
  VALUES (NEW.user_id, NEW.transaction_id, (SELECT revision FROM analysis_inputs WHERE user_id = NEW.user_id), 'added')
  ON CONFLICT(user_id, transaction_id) DO UPDATE SET revision = excluded.revision, kind = excluded.kind;
END;
CREATE TRIGGER analysis_facts_update AFTER UPDATE ON transaction_source_facts BEGIN
  INSERT INTO analysis_inputs(user_id, revision) VALUES (NEW.user_id, 1)
  ON CONFLICT(user_id) DO UPDATE SET revision = revision + 1;
  INSERT INTO analysis_fact_dirty(user_id, transaction_id, revision, kind)
  VALUES (NEW.user_id, NEW.transaction_id, (SELECT revision FROM analysis_inputs WHERE user_id = NEW.user_id),
    CASE WHEN IFNULL(json_extract(OLD.facts_json, '$.amount'), '') != IFNULL(json_extract(NEW.facts_json, '$.amount'), '') THEN 'amount-corrected' ELSE 'facts-changed' END)
  ON CONFLICT(user_id, transaction_id) DO UPDATE SET revision = excluded.revision, kind = excluded.kind;
END;
CREATE TRIGGER analysis_facts_delete AFTER DELETE ON transaction_source_facts BEGIN
  INSERT INTO analysis_inputs(user_id, revision) VALUES (OLD.user_id, 1)
  ON CONFLICT(user_id) DO UPDATE SET revision = revision + 1;
  INSERT INTO analysis_fact_dirty(user_id, transaction_id, revision, kind)
  VALUES (OLD.user_id, OLD.transaction_id, (SELECT revision FROM analysis_inputs WHERE user_id = OLD.user_id), 'deleted')
  ON CONFLICT(user_id, transaction_id) DO UPDATE SET revision = excluded.revision, kind = excluded.kind;
END;
CREATE TRIGGER analysis_transaction_lifecycle AFTER UPDATE OF pending, void ON transactions
  WHEN (OLD.pending != NEW.pending OR OLD.void != NEW.void)
  AND EXISTS(SELECT 1 FROM transaction_source_facts WHERE user_id = NEW.user_id AND transaction_id = NEW.id)
  BEGIN INSERT INTO analysis_inputs(user_id, revision) VALUES (NEW.user_id, 1)
  ON CONFLICT(user_id) DO UPDATE SET revision = revision + 1;
  INSERT INTO analysis_fact_dirty(user_id, transaction_id, revision, kind)
  VALUES (NEW.user_id, NEW.id, (SELECT revision FROM analysis_inputs WHERE user_id = NEW.user_id),
    CASE WHEN OLD.void != NEW.void THEN 'void-flipped' ELSE 'pending-flipped' END)
  ON CONFLICT(user_id, transaction_id) DO UPDATE SET revision = excluded.revision, kind = excluded.kind; END;
DDL
    if ! sqlite3 "$candidate" < "$incremental_triggers" >> "$backup/analysis-incremental.log" 2>&1; then
      fail "Candidate Analysis trigger refresh failed. Original unchanged; backup retained at $backup."
    fi
  fi
fi

# Provision the newly mandatory category, Gmail, and email-receipt objects on
# the candidate only, after Analysis created transaction_source_facts for the
# invalidation triggers to target. CREATE TABLE IF NOT EXISTS is used throughout
# so rows a legacy runtime already self-healed are never rewritten; each table
# and each index or trigger is created only when absent. The DDL block below is
# generated from the runtime setup statements in
# backend/internal/store/adapters/sqlite: regenerate it with
# `go -C backend run ./cmd/gencurrentschema` and replace the block between the
# DDL markers. Marker inserts are runtime-only and are not generated here; this
# body reads and writes its own schema_migrations markers in its steps below.
# Every object is then checked against the same strict shape used by the source
# preflight before anything else touches the candidate.
if [ "$category_missing" != 0 ] || [ "$category_objects" != current ] || [ "$gmail_state" = absent ] || [ "$email_state" = absent ]; then
  current_sql="$backup/current-schema.sql"
  cat > "$current_sql" <<'DDL'
.bail on
CREATE TABLE IF NOT EXISTS transaction_categories (
	user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	transaction_id TEXT NOT NULL,
	category TEXT NOT NULL,
	source TEXT NOT NULL CHECK(source IN ('bank', 'inferred', 'user')),
	producer TEXT NOT NULL DEFAULT '',
	updated_at INTEGER NOT NULL,
	PRIMARY KEY (user_id, transaction_id),
	FOREIGN KEY(user_id, transaction_id) REFERENCES transactions(user_id, id) ON DELETE CASCADE
);
CREATE TABLE IF NOT EXISTS category_scan_progress (
	user_id TEXT PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
	posted_time INTEGER NOT NULL,
	transaction_id TEXT NOT NULL,
	updated_at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS category_evaluations (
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
);
CREATE INDEX IF NOT EXISTS category_evaluations_retry ON category_evaluations(user_id, outcome, next_attempt_at);
CREATE INDEX IF NOT EXISTS transactions_category_scan ON transactions(user_id, posted_time, id);
CREATE TABLE IF NOT EXISTS category_feedback (
	user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	seq INTEGER PRIMARY KEY AUTOINCREMENT,
	transaction_id TEXT NOT NULL,
	action TEXT NOT NULL CHECK(action IN ('assign', 'clear')),
	category TEXT,
	name TEXT NOT NULL DEFAULT '',
	direction TEXT NOT NULL DEFAULT '',
	facts_json TEXT,
	created_at INTEGER NOT NULL,
	FOREIGN KEY(user_id, transaction_id) REFERENCES transactions(user_id, id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS category_feedback_user_txn ON category_feedback(user_id, transaction_id, seq);
CREATE TRIGGER IF NOT EXISTS category_evaluations_facts_insert
	AFTER INSERT ON transaction_source_facts
	BEGIN
		DELETE FROM category_evaluations WHERE user_id = NEW.user_id AND transaction_id = NEW.transaction_id;
		DELETE FROM transaction_categories WHERE user_id = NEW.user_id AND transaction_id = NEW.transaction_id AND source = 'inferred';
	END;
CREATE TRIGGER IF NOT EXISTS category_evaluations_facts_update
	AFTER UPDATE OF facts_json ON transaction_source_facts
	WHEN OLD.facts_json IS NOT NEW.facts_json
	BEGIN
		DELETE FROM category_evaluations WHERE user_id = OLD.user_id AND transaction_id = OLD.transaction_id;
		DELETE FROM transaction_categories WHERE user_id = OLD.user_id AND transaction_id = OLD.transaction_id AND source = 'inferred';
	END;
CREATE TRIGGER IF NOT EXISTS category_evaluations_facts_delete
	AFTER DELETE ON transaction_source_facts
	BEGIN
		DELETE FROM category_evaluations WHERE user_id = OLD.user_id AND transaction_id = OLD.transaction_id;
		DELETE FROM transaction_categories WHERE user_id = OLD.user_id AND transaction_id = OLD.transaction_id AND source = 'inferred';
	END;
CREATE TRIGGER IF NOT EXISTS category_evaluations_transaction_update
	AFTER UPDATE OF name, source, source_account_id ON transactions
	WHEN OLD.name IS NOT NEW.name OR OLD.source IS NOT NEW.source OR OLD.source_account_id IS NOT NEW.source_account_id
	BEGIN
		DELETE FROM category_evaluations WHERE user_id = OLD.user_id AND transaction_id = OLD.id;
		DELETE FROM transaction_categories WHERE user_id = OLD.user_id AND transaction_id = OLD.id AND source = 'inferred';
	END;
CREATE TABLE IF NOT EXISTS gmail_credentials (
	user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	id INTEGER NOT NULL CHECK (id = 1),
	refresh_token TEXT NOT NULL DEFAULT '',
	access_token TEXT NOT NULL DEFAULT '',
	access_expiry INTEGER NOT NULL DEFAULT 0,
	email_address TEXT NOT NULL DEFAULT '',
	scopes TEXT NOT NULL DEFAULT '',
	connected_at TEXT NOT NULL DEFAULT '',
	pending_state TEXT NOT NULL DEFAULT '',
	pending_at INTEGER NOT NULL DEFAULT 0,
	lookback_days INTEGER NOT NULL DEFAULT 90,
	last_history_id TEXT NOT NULL DEFAULT '',
	last_scan_at TEXT NOT NULL DEFAULT '',
	PRIMARY KEY(user_id, id)
);
CREATE TABLE IF NOT EXISTS email_receipts (
	user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	id TEXT NOT NULL,
	gmail_message_id TEXT NOT NULL,
	thread_id TEXT NOT NULL DEFAULT '',
	from_address TEXT NOT NULL DEFAULT '',
	subject TEXT NOT NULL DEFAULT '',
	message_date TEXT NOT NULL DEFAULT '',
	verdict TEXT NOT NULL,
	merchant TEXT NOT NULL DEFAULT '',
	receipt_date TEXT NOT NULL DEFAULT '',
	amount_text TEXT NOT NULL DEFAULT '',
	amount_cents INTEGER,
	currency TEXT NOT NULL DEFAULT '',
	reference TEXT NOT NULL DEFAULT '',
	confidence REAL,
	diagnostics_json TEXT NOT NULL DEFAULT '[]',
	producer TEXT NOT NULL DEFAULT '',
	producer_version TEXT NOT NULL DEFAULT '',
	status TEXT NOT NULL,
	correction_json TEXT NOT NULL DEFAULT '',
	scanned_at TEXT NOT NULL DEFAULT '',
	PRIMARY KEY(user_id, id),
	UNIQUE(user_id, gmail_message_id)
);
DDL
  if ! sqlite3 "$candidate" < "$current_sql" > "$backup/current-schema.log" 2>&1; then
    printf 'migrate: current schema provisioning failed: %s\n' "$(cat "$backup/current-schema.log")" >&2
    fail "Candidate current schema provisioning failed. Original unchanged; backup retained at $backup. Keep the API stopped."
  fi
  info "Provisioned category, Gmail credential, and email receipt schema on the candidate."
fi
check_category_tables "$candidate" || fail "Candidate category schema is incomplete. Original unchanged; backup retained at $backup. Keep the API stopped."
check_category_objects "$candidate" || fail "Candidate category indexes or triggers are incomplete. Original unchanged; backup retained at $backup. Keep the API stopped."
check_gmail_schema "$candidate" || fail "Candidate Gmail credential schema is incomplete. Original unchanged; backup retained at $backup. Keep the API stopped."
check_email_schema "$candidate" || fail "Candidate email receipt schema is incomplete. Original unchanged; backup retained at $backup. Keep the API stopped."

# Provision the account displays table on pre-display candidates, then
# backfill stored 1:1 passthrough displays for accounts that lack visible
# coverage. Only single-self primary rows with empty rule IDs are inserted,
# structurally matching the application encoder (compact JSON, same key
# order; Go HTML-escapes edge-case characters this SQL path does not, which
# verification tolerates because it compares parsed structure, never bytes),
# so production never infers loan relationships. Unnamed accounts fail closed.
if [ "$displays" = 0 ]; then
  displays_sql="$backup/displays.sql"
  cat > "$displays_sql" <<'DDL'
CREATE TABLE IF NOT EXISTS account_displays (
  user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  account_id TEXT NOT NULL,
  display_json TEXT NOT NULL,
  PRIMARY KEY(user_id, account_id),
  FOREIGN KEY(user_id, account_id) REFERENCES accounts(user_id, id) ON DELETE CASCADE DEFERRABLE INITIALLY DEFERRED
);
DDL
  if ! sqlite3 "$candidate" < "$displays_sql" > "$backup/displays.log" 2>&1; then
    fail "Candidate account displays upgrade failed. Original unchanged; backup retained at $backup."
  fi
fi
uncovered="NOT EXISTS (SELECT 1 FROM account_displays d WHERE d.user_id = a.user_id AND d.account_id = a.id) AND NOT EXISTS (SELECT 1 FROM account_displays d, json_each(d.display_json, '\$.components') WHERE d.user_id = a.user_id AND (json_each.value ->> 'accountId') = a.id)"
# SQLite trim() strips spaces only; enumerate the ASCII whitespace the app
# trims so tab-only names fail closed here too. Anything more exotic still
# fails closed later at application validation, never silently backfilled.
unnamed_ws="trim(a.name, ' ' || char(9) || char(10) || char(13) || char(11) || char(12))"
unnamed=$(sqlite3 "$candidate" "SELECT COUNT(*) FROM accounts a WHERE (a.name IS NULL OR $unnamed_ws = '') AND $uncovered;") \
  || fail "Cannot inspect account names for display backfill. Original unchanged; backup retained at $backup."
test "$unnamed" = 0 || fail "Cannot backfill a display for an unnamed account. Original unchanged; backup retained at $backup."
if ! sqlite3 "$candidate" "INSERT INTO account_displays (user_id, account_id, display_json) SELECT a.user_id, a.id, json_object('name', a.name, 'components', json_array(json_object('accountId', a.id, 'role', 'primary')), 'interestScheduleId', '', 'paymentScheduleId', '') FROM accounts a WHERE $uncovered;" > "$backup/displays-backfill.log" 2>&1; then
  fail "Candidate display backfill failed. Original unchanged; backup retained at $backup."
fi

# Provision required suppression-key and available-balance sidecars on
# pre-sidecar candidates. Provisioned tables stay empty; preexisting rows
# verify byte-identical (or through the SimpleFIN v2 key rewrite) below.
if [ "$suppressed" = 0 ] || [ "$available" = 0 ]; then
  sidecars_sql="$backup/sidecars.sql"
  cat > "$sidecars_sql" <<'DDL'
CREATE TABLE IF NOT EXISTS suppressed_sync_keys (
  user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  provider TEXT NOT NULL,
  bridge_account_id TEXT NOT NULL,
  bank_transaction_id TEXT NOT NULL,
  suppressed_at INTEGER NOT NULL,
  PRIMARY KEY (user_id, provider, bridge_account_id, bank_transaction_id)
);
CREATE TABLE IF NOT EXISTS checkpoint_available_balances (
  user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  model_account_id TEXT NOT NULL,
  observed_at INTEGER NOT NULL,
  available_balance REAL NOT NULL,
  PRIMARY KEY (user_id, model_account_id, observed_at)
);
DDL
  if ! sqlite3 "$candidate" < "$sidecars_sql" > "$backup/sidecars.log" 2>&1; then
    fail "Candidate sidecar upgrade failed. Original unchanged; backup retained at $backup."
  fi
fi
suppressed_state "$candidate" || fail "Candidate suppression-key schema is incomplete. Original unchanged; backup retained at $backup. Keep the API stopped."
available_state "$candidate" || fail "Candidate available-balance schema is incomplete. Original unchanged; backup retained at $backup. Keep the API stopped."

# Provision the statement-allocation and allocation-event tables and their
# marker on sources that predate derived card statements. This is purely
# additive: every table starts empty and no financial row is touched. The DDL
# mirrors the application schema exactly; allocations key to the derived
# identity closingDate~accountId, so there is no card_statements table and no
# statement allocation FK. Any partial source shape already failed preflight.
if [ "$card_statements" = absent ]; then
  card_statements_sql="$backup/card-statements.sql"
  cat > "$card_statements_sql" <<'DDL'
CREATE TABLE IF NOT EXISTS statement_allocations (
  user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  id TEXT NOT NULL,
  position INTEGER NOT NULL,
  statement_id TEXT NOT NULL,
  transaction_id TEXT NOT NULL,
  amount REAL NOT NULL,
  state TEXT NOT NULL DEFAULT 'confirmed' CHECK (state IN ('confirmed','dismissed')),
  evidence TEXT NOT NULL DEFAULT '',
  actor TEXT NOT NULL DEFAULT '',
  created_at INTEGER NOT NULL,
  updated_at INTEGER NOT NULL,
  PRIMARY KEY (user_id, id),
  UNIQUE (user_id, transaction_id),
  FOREIGN KEY (user_id, transaction_id) REFERENCES transactions(user_id, id) DEFERRABLE INITIALLY DEFERRED
);
CREATE TABLE IF NOT EXISTS statement_allocation_events (
  user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  id INTEGER NOT NULL,
  allocation_id TEXT NOT NULL,
  action TEXT NOT NULL CHECK (action IN ('created','dismissed','confirmed')),
  actor TEXT NOT NULL DEFAULT '',
  created_at INTEGER NOT NULL,
  PRIMARY KEY (user_id, id),
  FOREIGN KEY (user_id, allocation_id) REFERENCES statement_allocations(user_id, id) ON DELETE CASCADE
);
INSERT OR IGNORE INTO schema_migrations(name) VALUES ('derived-card-statements-v1');
DDL
  if ! sqlite3 "$candidate" < "$card_statements_sql" > "$backup/card-statements.log" 2>&1; then
    printf 'migrate: derived card statement upgrade failed: %s\n' "$(cat "$backup/card-statements.log")" >&2
    fail "Candidate derived card statement upgrade failed. Original unchanged; backup retained at $backup."
  fi
fi

# Convert a legacy recorded-statement schema. Every allocation is mapped
# through the card_statements row it points at before that table is dropped:
# statement_id becomes closingDate~accountId. Unmapped allocations fail closed
# rather than silently losing their statement identity. The allocations table
# is rebuilt without the now-dangling statement FK while FK enforcement is
# off, preserving every row and its audit trail.
if [ "$card_statements" = legacy ]; then
  unmapped=$(sqlite3 -readonly "$candidate" "SELECT COUNT(*) FROM statement_allocations a WHERE NOT EXISTS (SELECT 1 FROM card_statements s WHERE s.user_id = a.user_id AND s.id = a.statement_id);") \
    || fail "Cannot verify allocation mapping; refusing to guess."
  test "$unmapped" = 0 || fail "Found $unmapped allocations without a recorded statement row; refusing to rekey."
  rekey_sql="$backup/derived-card-statements.sql"
  cat > "$rekey_sql" <<'DDL'
PRAGMA foreign_keys=OFF;
BEGIN IMMEDIATE;
UPDATE statement_allocations
  SET statement_id = (
    SELECT s.closing_date || '~' || s.account_id FROM card_statements s
    WHERE s.user_id = statement_allocations.user_id AND s.id = statement_allocations.statement_id
  )
  WHERE EXISTS (
    SELECT 1 FROM card_statements s
    WHERE s.user_id = statement_allocations.user_id AND s.id = statement_allocations.statement_id
  );
DROP TABLE card_statements;
CREATE TABLE statement_allocations_rekey (
  user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  id TEXT NOT NULL,
  position INTEGER NOT NULL,
  statement_id TEXT NOT NULL,
  transaction_id TEXT NOT NULL,
  amount REAL NOT NULL,
  state TEXT NOT NULL DEFAULT 'confirmed' CHECK (state IN ('confirmed','dismissed')),
  evidence TEXT NOT NULL DEFAULT '',
  actor TEXT NOT NULL DEFAULT '',
  created_at INTEGER NOT NULL,
  updated_at INTEGER NOT NULL,
  PRIMARY KEY (user_id, id),
  UNIQUE (user_id, transaction_id),
  FOREIGN KEY (user_id, transaction_id) REFERENCES transactions(user_id, id) DEFERRABLE INITIALLY DEFERRED
);
INSERT INTO statement_allocations_rekey(user_id, id, position, statement_id, transaction_id, amount, state, evidence, actor, created_at, updated_at)
  SELECT user_id, id, position, statement_id, transaction_id, amount, state, evidence, actor, created_at, updated_at FROM statement_allocations;
DROP TABLE statement_allocations;
ALTER TABLE statement_allocations_rekey RENAME TO statement_allocations;
DELETE FROM schema_migrations WHERE name = 'recorded-card-statements-v1';
INSERT OR IGNORE INTO schema_migrations(name) VALUES ('derived-card-statements-v1');
COMMIT;
DDL
  if ! sqlite3 "$candidate" < "$rekey_sql" > "$backup/derived-card-statements.log" 2>&1; then
    printf 'migrate: derived statement rekey failed: %s\n' "$(cat "$backup/derived-card-statements.log")" >&2
    fail "Candidate derived statement rekey failed. Original unchanged; backup retained at $backup."
  fi
fi
card_statements_state "$candidate" || fail "Candidate card statement schema is incomplete. Original unchanged; backup retained at $backup. Keep the API stopped."

# Provision the current sharing tracks on pre-sharing candidates. The DDL
# mirrors the application schema exactly; rows are never touched, so preexisting
# sharing rows verify byte-identical below. Retired split and settlement tables
# are intentionally absent from this DDL: a legacy volume that still carries
# them keeps its history untouched.
if [ "$sharing" = absent ]; then
  sharing_sql="$backup/sharing.sql"
  cat > "$sharing_sql" <<'DDL'
CREATE TABLE IF NOT EXISTS sharing_grants (
  owner_user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  transaction_id TEXT NOT NULL,
  audience_type TEXT NOT NULL CHECK (audience_type IN ('user', 'group', 'all')),
  audience_id TEXT NOT NULL DEFAULT '',
  intent TEXT NOT NULL CHECK (intent IN ('shared', 'excluded')),
  created_at INTEGER NOT NULL,
  PRIMARY KEY (owner_user_id, transaction_id, audience_type, audience_id),
  CHECK ((audience_type = 'all' AND audience_id = '' AND intent = 'excluded') OR (audience_type IN ('user', 'group') AND audience_id <> ''))
);
CREATE INDEX IF NOT EXISTS sharing_grants_grantee ON sharing_grants(audience_type, audience_id, intent);
CREATE TABLE IF NOT EXISTS sharing_copies (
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
);
CREATE INDEX IF NOT EXISTS sharing_copies_source ON sharing_copies(source_owner_id, source_transaction_id);
CREATE TABLE IF NOT EXISTS inbox_share_state (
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
);
CREATE INDEX IF NOT EXISTS inbox_share_state_recipient ON inbox_share_state(recipient_user_id, unread, dismissed);
CREATE TABLE IF NOT EXISTS sharing_policies (
  owner_user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  group_id TEXT NOT NULL REFERENCES user_groups(id) ON DELETE CASCADE,
  enabled INTEGER NOT NULL DEFAULT 0 CHECK (enabled IN (0, 1)),
  account_ids_json TEXT NOT NULL DEFAULT '[]',
  start_date TEXT NOT NULL DEFAULT '',
  end_date TEXT NOT NULL DEFAULT '',
  version INTEGER NOT NULL DEFAULT 1 CHECK (version >= 1),
  updated_at INTEGER NOT NULL,
  PRIMARY KEY (owner_user_id, group_id)
);
CREATE INDEX IF NOT EXISTS sharing_policies_group ON sharing_policies(group_id, enabled);
CREATE TABLE IF NOT EXISTS sharing_visibility (
  owner_user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  transaction_id TEXT NOT NULL,
  group_id TEXT NOT NULL REFERENCES user_groups(id) ON DELETE CASCADE,
  policy_version INTEGER NOT NULL CHECK (policy_version >= 1),
  updated_at INTEGER NOT NULL,
  PRIMARY KEY (owner_user_id, transaction_id, group_id)
);
CREATE INDEX IF NOT EXISTS sharing_visibility_group ON sharing_visibility(group_id, owner_user_id, transaction_id);
CREATE TABLE IF NOT EXISTS sharing_audit (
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
CREATE INDEX IF NOT EXISTS sharing_audit_owner ON sharing_audit(owner_user_id, created_at);
CREATE TABLE IF NOT EXISTS sharing_requests (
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
);
DDL
  if ! sqlite3 "$candidate" < "$sharing_sql" > "$backup/sharing.log" 2>&1; then
    fail "Candidate sharing upgrade failed. Original unchanged; backup retained at $backup."
  fi
fi

# Convert retired schedule frequencies to recurrences on the candidate. The
# mapping is daily to every day, weekly to the start date's Sunday-first
# weekday (strftime %w already yields 0 for Sunday), monthly to the clamped
# start day-of-month, quarterly to every third month, and annual to the yearly
# date. A table rebuild carries the exact current DDL including its CHECK
# constraints, so the retired frequency column cannot survive and no SQLite
# DROP COLUMN support is required. Foreign keys stay off across the
# drop-and-rename only; the candidate integrity and foreign-key checks below
# plus verify_recurrence prove the result. A conversion failure leaves the
# original byte-identical.
if [ "$recurrence" = legacy ]; then
  recurrence_sql="$backup/recurrence.sql"
  cat > "$recurrence_sql" <<'DDL'
.bail on
PRAGMA foreign_keys=OFF;
BEGIN IMMEDIATE;
CREATE TEMP TABLE assert_ok(ok INTEGER CHECK(ok = 1));
CREATE TABLE recurrence_rules_new (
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
);
INSERT INTO recurrence_rules_new(user_id, id, position, name, source_account_id, destinations, amount_resolution_json, recurrence_unit, recurrence_interval, recurrence_weekdays, recurrence_month_mode, start_date, end_date, annual_cap, priority, enabled)
  SELECT user_id, id, position, name, source_account_id, destinations, amount_resolution_json,
    CASE frequency WHEN 'daily' THEN 'day' WHEN 'weekly' THEN 'week' WHEN 'monthly' THEN 'month' WHEN 'quarterly' THEN 'month' WHEN 'annual' THEN 'year' END,
    CASE frequency WHEN 'quarterly' THEN 3 ELSE 1 END,
    CASE frequency WHEN 'weekly' THEN '["' || strftime('%w', start_date) || '"]' ELSE '[]' END,
    CASE frequency WHEN 'monthly' THEN 'byDate' WHEN 'quarterly' THEN 'byDate' ELSE NULL END,
    start_date, end_date, annual_cap, priority, enabled
  FROM recurrence_rules;
INSERT INTO assert_ok(ok) SELECT CASE WHEN (SELECT COUNT(*) FROM recurrence_rules) != (SELECT COUNT(*) FROM recurrence_rules_new) THEN 0 ELSE 1 END;
INSERT INTO assert_ok(ok) SELECT CASE WHEN EXISTS (
  SELECT 1 FROM recurrence_rules o WHERE NOT EXISTS (
    SELECT 1 FROM recurrence_rules_new n
    WHERE n.user_id = o.user_id AND n.id = o.id AND n.recurrence_unit = CASE o.frequency WHEN 'daily' THEN 'day' WHEN 'weekly' THEN 'week' WHEN 'monthly' THEN 'month' WHEN 'quarterly' THEN 'month' WHEN 'annual' THEN 'year' END)
) THEN 0 ELSE 1 END;
INSERT INTO assert_ok(ok) SELECT CASE WHEN EXISTS (
  SELECT 1 FROM recurrence_rules_new WHERE recurrence_unit NOT IN ('day', 'week', 'month', 'year') OR recurrence_interval < 1 OR recurrence_interval > 99
) THEN 0 ELSE 1 END;
INSERT INTO assert_ok(ok) SELECT CASE WHEN EXISTS (
  SELECT 1 FROM recurrence_rules_new WHERE recurrence_unit = 'week' AND recurrence_weekdays != '["' || strftime('%w', start_date) || '"]'
) THEN 0 ELSE 1 END;
INSERT INTO assert_ok(ok) SELECT CASE WHEN EXISTS (
  SELECT 1 FROM recurrence_rules_new WHERE recurrence_unit = 'month' AND recurrence_month_mode != 'byDate'
) THEN 0 ELSE 1 END;
INSERT INTO assert_ok(ok) SELECT CASE WHEN EXISTS (
  SELECT 1 FROM recurrence_rules_new WHERE recurrence_unit != 'month' AND recurrence_month_mode IS NOT NULL
) THEN 0 ELSE 1 END;
INSERT INTO assert_ok(ok) SELECT CASE WHEN EXISTS (
  SELECT 1 FROM recurrence_rules_new WHERE recurrence_unit != 'week' AND recurrence_weekdays != '[]'
) THEN 0 ELSE 1 END;
DROP TABLE recurrence_rules;
ALTER TABLE recurrence_rules_new RENAME TO recurrence_rules;
COMMIT;
PRAGMA foreign_keys=ON;
DDL
  if ! sqlite3 "$candidate" < "$recurrence_sql" > "$backup/recurrence.log" 2>&1; then
    printf 'migrate: recurrence conversion failed: %s\n' "$(cat "$backup/recurrence.log")" >&2
    fail "Candidate recurrence conversion failed without committing. Original unchanged; verified backup retained at $backup. Keep the API stopped."
  fi
  check_recurrence "$candidate" || fail "Candidate schedule recurrence schema is incomplete. Original unchanged; backup retained at $backup. Keep the API stopped."
fi

# Verify the full candidate before publication: target schema, integrity,
# foreign keys, and every preserved table against the backup. Only the
# checkpoint date-to-instant conversion, the settled-bank repair, and the
# passthrough display backfill may differ; Analysis rows for preexisting
# Analysis must be byte-identical.
check_target "$candidate" || fail "Candidate Analysis verification failed. Original unchanged; backup retained at $backup. Keep the API stopped."
check_category_tables "$candidate" || fail "Candidate category verification failed. Original unchanged; backup retained at $backup. Keep the API stopped."
check_category_objects "$candidate" || fail "Candidate category index or trigger verification failed. Original unchanged; backup retained at $backup. Keep the API stopped."
check_gmail_schema "$candidate" || fail "Candidate Gmail credential verification failed. Original unchanged; backup retained at $backup. Keep the API stopped."
check_email_schema "$candidate" || fail "Candidate email receipt verification failed. Original unchanged; backup retained at $backup. Keep the API stopped."
# Newly created tables start empty. A table that was already present in the
# backup is excluded here and verified byte-identical by the generic pass.
for table in $provisioned_tables; do
  test "$(sqlite3 -readonly "$candidate" "SELECT COUNT(*) FROM $table;")" = 0 \
    || fail "Provisioned $table is not empty. Original unchanged; backup retained at $backup. Keep the API stopped."
done
if [ "$gmail_state" = absent ]; then
  test "$(sqlite3 -readonly "$candidate" "SELECT COUNT(*) FROM gmail_credentials;")" = 0 \
    || fail "Provisioned Gmail credentials are not empty. Original unchanged; backup retained at $backup. Keep the API stopped."
fi
if [ "$email_state" = absent ]; then
  test "$(sqlite3 -readonly "$candidate" "SELECT COUNT(*) FROM email_receipts;")" = 0 \
    || fail "Provisioned email receipts are not empty. Original unchanged; backup retained at $backup. Keep the API stopped."
fi
check_promotions "$candidate" || fail "Candidate promotion verification failed. Original unchanged; backup retained at $backup. Keep the API stopped."
check_transfer_links "$candidate" || fail "Candidate transfer-link verification failed. Original unchanged; backup retained at $backup. Keep the API stopped."
check_sharing "$candidate" || fail "Candidate sharing verification failed. Original unchanged; backup retained at $backup. Keep the API stopped."
check_integrity "$candidate" || fail "Candidate integrity check failed. Original unchanged; backup retained at $backup. Keep the API stopped."
candidate_cols=$(cp_cols "$candidate")
{ [ "$candidate_cols" = "$PRE_PROVIDER_COLS" ] || [ "$candidate_cols" = "$FINAL_COLS" ] || [ "$candidate_cols" = "$FINAL_APPENDED_COLS" ]; } &&
  test "$(scoped_pk "$candidate")" = 1 &&
  test "$(exact_unique "$candidate" user_id model_account_id observed_at)" -ge 1 &&
  final_fks_ok "$candidate" &&
  test "$(sqlite3 -readonly "$candidate" "SELECT COUNT(*) FROM checkpoints WHERE typeof(observed_at) != 'integer' OR observed_at <= 0;")" = 0 \
  || fail "Candidate checkpoint schema verification failed. Original unchanged; backup retained at $backup. Keep the API stopped."

verify_same() {
  table=$1
  snapshot=${2:-$before}
  changed=$(sqlite3 "$candidate" "ATTACH DATABASE '$(esc "$snapshot")' AS before;
    SELECT (SELECT count(*) FROM main.\"$table\") != (SELECT count(*) FROM before.\"$table\")
      OR EXISTS(SELECT * FROM main.\"$table\" EXCEPT SELECT * FROM before.\"$table\")
      OR EXISTS(SELECT * FROM before.\"$table\" EXCEPT SELECT * FROM main.\"$table\");") || return 1
  test "$changed" = 0
}

verify_analysis_runs_retained() {
  changed=$(sqlite3 "$candidate" "ATTACH DATABASE '$(esc "$before")' AS before;
    SELECT (SELECT count(*) FROM main.analysis_runs) != (SELECT count(*) FROM before.analysis_runs)
      OR EXISTS(SELECT user_id,id,type,version,input_revision,state,started_at,completed_at,lease_until,problem
        FROM main.analysis_runs EXCEPT SELECT user_id,id,type,version,input_revision,state,started_at,completed_at,lease_until,problem FROM before.analysis_runs)
      OR EXISTS(SELECT user_id,id,type,version,input_revision,state,started_at,completed_at,lease_until,problem
        FROM before.analysis_runs EXCEPT SELECT user_id,id,type,version,input_revision,state,started_at,completed_at,lease_until,problem FROM main.analysis_runs);") || return 1
  test "$changed" = 0
}

verify_monte_carlo_retained() {
  changed=$(sqlite3 "$candidate" "ATTACH DATABASE '$(esc "$before")' AS before;
    SELECT (SELECT count(*) FROM main.monte_carlo_statistics) != (SELECT count(*) FROM before.monte_carlo_statistics)
      OR EXISTS(SELECT user_id,projection_state_id,account_id,as_of_at,p10,p25,p50,p75,p90
        FROM main.monte_carlo_statistics EXCEPT SELECT user_id,projection_state_id,account_id,as_of_at,p10,p25,p50,p75,p90 FROM before.monte_carlo_statistics)
      OR EXISTS(SELECT user_id,projection_state_id,account_id,as_of_at,p10,p25,p50,p75,p90
        FROM before.monte_carlo_statistics EXCEPT SELECT user_id,projection_state_id,account_id,as_of_at,p10,p25,p50,p75,p90 FROM main.monte_carlo_statistics);") || return 1
  test "$changed" = 0
}

verify_final_checkpoints() {
  if [ "$cols" = "$PRE_PROVIDER_COLS" ]; then
    retained="user_id,id,position,model_account_id,balance,source,observed_at"
    normalized="user_id,id,position,model_account_id,balance,CASE source WHEN 'simplefin' THEN 'banksync' ELSE source END,observed_at"
  else
    retained="user_id,id,position,model_account_id,balance,source,observed_at,provider"
    normalized="user_id,id,position,model_account_id,balance,CASE source WHEN 'simplefin' THEN 'banksync' ELSE source END,observed_at,provider"
  fi
  changed=$(sqlite3 "$candidate" "ATTACH DATABASE '$(esc "$before")' AS before;
    SELECT (SELECT count(*) FROM main.checkpoints) != (SELECT count(*) FROM before.checkpoints)
      OR EXISTS(SELECT $retained FROM main.checkpoints EXCEPT SELECT $normalized FROM before.checkpoints)
      OR EXISTS(SELECT $normalized FROM before.checkpoints EXCEPT SELECT $retained FROM main.checkpoints);") || return 1
  test "$changed" = 0
}

# Accounts, payment terms and safe-spending settings are the tables this body
# edits for the closing-day reconciliation, so the generic byte-identical check
# does not apply to them. Every account keeps its identity and profile; an
# authored card statement day carries straight over, and every other account
# (including cards with no terms) gets the household-derived day or 19.
verify_statement_closing_day() {
  nullable=$(statement_closing_nullable_state "$candidate") || return 1
  [ "$nullable" = current ] || return 1
  # every original account row preserved with every non-closing-day column
  # byte-equal; non-cards carry no closing day; no invented day on a card.
  sqlite3 "$candidate" "ATTACH DATABASE '$(esc "$before")' AS before;
    SELECT (SELECT COUNT(*) FROM main.accounts) != (SELECT COUNT(*) FROM before.accounts)
      OR EXISTS(
        SELECT 1 FROM before.accounts o
        WHERE NOT EXISTS (
          SELECT 1 FROM main.accounts n
          WHERE n.user_id = o.user_id AND n.id = o.id
            AND n.position IS o.position AND n.name IS o.name AND n.kind IS o.kind
            AND n.min_balance IS o.min_balance AND n.max_balance IS o.max_balance
            AND n.color IS o.color AND n.enabled IS o.enabled
        )
      )
      OR EXISTS(SELECT 1 FROM main.accounts WHERE kind != 'credit_card' AND statement_closing_day IS NOT NULL);" || return 1
  sqlite3 "$candidate" "ATTACH DATABASE '$(esc "$before")' AS before;
    SELECT (SELECT COUNT(*) FROM main.payment_terms) != (SELECT COUNT(*) FROM before.payment_terms)
      OR (SELECT COUNT(*) FROM pragma_table_info('payment_terms') WHERE name = 'statement_day') != 0
      OR EXISTS(
        SELECT 1 FROM before.payment_terms o
        WHERE NOT EXISTS (SELECT 1 FROM main.payment_terms n
          WHERE n.user_id = o.user_id AND n.model_account_id = o.model_account_id
            AND n.position IS o.position AND n.minimum_fixed IS o.minimum_fixed
            AND n.minimum_percent IS o.minimum_percent AND n.due_day IS o.due_day)
      );" || return 1
  sqlite3 "$candidate" "ATTACH DATABASE '$(esc "$before")' AS before;
    SELECT (SELECT COUNT(*) FROM main.safe_spending_settings) != (SELECT COUNT(*) FROM before.safe_spending_settings)
      OR EXISTS(SELECT 1 FROM main.safe_spending_settings
        WHERE settings_json LIKE '%"statementDay"%' OR settings_json LIKE '%"statementDaySet"%')
      OR EXISTS(
        SELECT 1 FROM before.safe_spending_settings o
        WHERE NOT EXISTS (SELECT 1 FROM main.safe_spending_settings n
          WHERE n.user_id = o.user_id AND n.id = o.id
            AND json_extract(n.settings_json, '\$.reserve') IS json_extract(o.settings_json, '\$.reserve'))
      );" || return 1
}

verify_simplefin_keys() {
  sqlite3 "$candidate" "ATTACH DATABASE '$(esc "$before")' AS before;
    SELECT (SELECT COUNT(*) FROM main.account_links) != (SELECT COUNT(*) FROM before.account_links)
      OR EXISTS(SELECT 1 FROM before.account_links o WHERE NOT EXISTS (
        SELECT 1 FROM main.account_links n WHERE n.user_id = o.user_id AND n.model_account_id = o.model_account_id
          AND n.bridge_name IS o.bridge_name AND n.currency IS o.currency AND n.origin IS o.origin AND n.last_seen_at IS o.last_seen_at))
      OR EXISTS(SELECT 1 FROM main.account_links WHERE bridge_account_id NOT LIKE 'sf2.%');" || return 1
  sqlite3 "$candidate" "ATTACH DATABASE '$(esc "$before")' AS before;
    SELECT (SELECT COUNT(*) FROM main.transaction_sync_keys) != (SELECT COUNT(*) FROM before.transaction_sync_keys)
      OR EXISTS(SELECT 1 FROM before.transaction_sync_keys o WHERE NOT EXISTS (
        SELECT 1 FROM main.transaction_sync_keys n WHERE n.user_id = o.user_id AND n.transaction_id = o.transaction_id
          AND n.provider = o.provider AND n.bank_transaction_id = o.bank_transaction_id))
      OR EXISTS(SELECT 1 FROM main.transaction_sync_keys WHERE provider = 'simplefin' AND bridge_account_id NOT LIKE 'sf2.%');" || return 1
  has_before=$(sqlite3 -readonly "$before" "SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name='suppressed_sync_keys';") || return 1
  has_main=$(sqlite3 -readonly "$candidate" "SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name='suppressed_sync_keys';") || return 1
  if [ "$has_before" = 0 ]; then
    test "$has_main" = 1 || return 1
    test "$(sqlite3 -readonly "$candidate" "SELECT COUNT(*) FROM suppressed_sync_keys;")" = 0 || return 1
  elif [ "$has_main" = 1 ]; then
    sqlite3 "$candidate" "ATTACH DATABASE '$(esc "$before")' AS before;
      SELECT (SELECT COUNT(*) FROM main.suppressed_sync_keys) != (SELECT COUNT(*) FROM before.suppressed_sync_keys)
        OR EXISTS(SELECT 1 FROM before.suppressed_sync_keys o WHERE NOT EXISTS (
          SELECT 1 FROM main.suppressed_sync_keys n WHERE n.user_id = o.user_id AND n.provider = o.provider
            AND n.bank_transaction_id = o.bank_transaction_id AND n.suppressed_at = o.suppressed_at))
        OR EXISTS(SELECT 1 FROM main.suppressed_sync_keys WHERE provider = 'simplefin' AND bridge_account_id NOT LIKE 'sf2.%');" || return 1
  else
    return 1
  fi
}

# A legacy statement conversion deliberately drops card_statements and rekeys
# statement_allocations; those two are verified by card_statements_state instead
# of the byte-identical preserved-table pass.
statement_exclude=""
if [ "$card_statements" = legacy ]; then
  statement_exclude=",'card_statements','statement_allocations'"
fi
# The flat cache conversion rebuilds these derived tables and discards their
# rows, and verifies canonical transactions separately against the backup.
projection_exclude=""
before_tx_cond="1=1"
if [ "$projection" = 2 ]; then
  projection_exclude=",'projection_states','projection_slices','projection_rows','monte_carlo_statistics','evaluation_outputs'"
  # The flatten removes generated events from transactions. Later row checks
  # compare canonical rows only, so the backup side excludes those events.
  before_tx_cond="projection_slice_id IS NULL"
fi
# The provisional-posting retirement legitimately flips pending on the re-pended
# rows, which dirties analysis for exactly those rows through the lifecycle
# trigger. analysis_fact_dirty is verified by the dedicated retirement check
# below instead of this byte-identical pass. financial_profiles is excluded
# for the same reason: the profile step below inserts rows for users who
# have none and is verified by its dedicated check against the snapshot it
# takes before converting. model_revisions is likewise excluded: conversion
# writes on a source that already carries the counter legitimately bump it,
# and the dedicated model revision verification below proves its shape,
# triggers, and seeded rows instead.
tables=$(sqlite3 -readonly "$before" "SELECT name FROM sqlite_schema WHERE type='table' AND name NOT LIKE 'sqlite_%' AND name NOT IN ('schema_migrations','checkpoints','transactions','transaction_sim','transaction_claims','transaction_source_facts','analysis_inputs','analysis_runs','analysis_findings','analysis_feedback','analysis_promotions','account_links','transaction_sync_keys','suppressed_sync_keys','account_displays','recurrence_rules','accounts','payment_terms','safe_spending_settings','transaction_provisional_postings','financial_profiles','analysis_fact_dirty','model_revisions'$statement_exclude$projection_exclude) ORDER BY name;") \
  || fail "Cannot list backup tables; refusing to publish."
for table in $tables; do
  case "$table" in *[!a-z0-9_]*) fail "Unsupported application table name." ;; esac
  # Derived range rows without the historical flag are cleared when the
  # column is provisioned below, so the byte-identical check cannot apply.
  if [ "$table" = monte_carlo_statistics ] && [ "$mc_hist" = 0 ]; then
    continue
  fi
  if [ "$table" = monte_carlo_statistics ] && [ "$mc_summary" = 5 ]; then
    verify_monte_carlo_retained || fail "Candidate changed retained Monte Carlo rows. Original unchanged; backup retained at $backup. Keep the API stopped."
  else
    verify_same "$table" || fail "Candidate changed preserved table $table. Original unchanged; backup retained at $backup. Keep the API stopped."
  fi
done
verify_statement_closing_day || fail "Candidate statement closing day verification failed. Original unchanged; backup retained at $backup. Keep the API stopped."

# Carry the retired reserve into the monthly savings goal and strip the
# retired key, after the closing-day conversion has been verified against the
# original. Only a saved document is edited: an authored nonzero goal wins,
# otherwise the saved reserve becomes the goal, and a missing goal with no
# reserve stays zero. Retries leave the converted document alone. No row is
# created for an unsaved user, and other authored keys are untouched. The
# retired spending reset day is not filled here; the wire-key rename below
# strips it instead. While the financial-profile-v1 marker is absent, the
# savingsTarget written here is only the intermediate the profile step below
# reads: that step runs after the rename, carries this value into
# monthlySavingsGoal for every user without a profile, strips the key from
# every document, and inserts the marker in the same transaction. The fill
# is therefore skipped when the key is already gone by design (the marker is
# present, or every such user already has a profile), the payoff day is
# present, and no reserve remains; when it does run for another document,
# profiled documents may gain the intermediate key for that step and lose it
# again there, profiles intact. With the marker present the profile step
# never runs, so this fill must never write savingsTarget at all: only the
# payoff-day fill below runs, for documents carrying neither day.
if [ "$safe_spending_payday_missing" != 0 ] || [ "$safe_spending_goal_missing" != 0 ] || [ "$safe_spending_reserve" != 0 ]; then
  if [ "$candidate_financial_marker" = 1 ]; then
    if ! sqlite3 "$candidate" > "$backup/safe-spending-payday.log" 2>&1 <<'SQL'
.bail on
BEGIN IMMEDIATE;
UPDATE safe_spending_settings
SET settings_json = json_set(settings_json,
  '$.paydayDay', COALESCE(json_extract(settings_json, '$.paydayDay'), 30))
WHERE (json_type(settings_json, '$.paydayDay') IS NULL OR json_type(settings_json, '$.paydayDay') = 'null')
  AND (json_type(settings_json, '$.cardPayoffDay') IS NULL OR json_type(settings_json, '$.cardPayoffDay') = 'null');
COMMIT;
SQL
    then
      fail "Candidate Safe Spending payoff-day conversion failed. Original unchanged; backup retained at $backup."
    fi
  elif ! sqlite3 "$candidate" > "$backup/safe-spending.log" 2>&1 <<'SQL'
.bail on
BEGIN IMMEDIATE;
UPDATE safe_spending_settings
SET settings_json = json_remove(
  json_set(settings_json,
    '$.paydayDay', CASE WHEN json_type(settings_json, '$.cardPayoffDay') = 'integer'
      THEN json_extract(settings_json, '$.paydayDay')
      ELSE COALESCE(json_extract(settings_json, '$.paydayDay'), 30) END,
    '$.savingsTarget', CASE
      WHEN COALESCE(json_extract(settings_json, '$.savingsTarget'), 0) != 0
        THEN json_extract(settings_json, '$.savingsTarget')
      ELSE COALESCE(json_extract(settings_json, '$.reserve'), 0)
    END),
  '$.reserve')
WHERE json_type(settings_json, '$.paydayDay') IS NULL OR json_type(settings_json, '$.paydayDay') = 'null'
   OR json_type(settings_json, '$.savingsTarget') IS NULL OR json_type(settings_json, '$.savingsTarget') = 'null'
   OR json_type(settings_json, '$.reserve') IS NOT NULL;
COMMIT;
SQL
  then
    fail "Candidate Safe Spending goal conversion failed. Original unchanged; backup retained at $backup."
  fi
fi
verify_safe_spending_goal() {
  # Intermediate postcondition, checked against the backup before the
  # profile step strips savingsTarget. With the marker present every
  # document must still read absent for savingsTarget (the payday-only fill
  # above never writes it). Without the marker, on a partially converted
  # source a document whose user already had a profile may legitimately
  # still read absent here (the fill was skipped for it); every other
  # document must read the carried value (authored nonzero goal, else
  # reserve, else zero).
  if [ "$financial_marker" = 1 ]; then
    changed=$(sqlite3 "$candidate" "ATTACH DATABASE '$(esc "$before")' AS before;
      SELECT (SELECT COUNT(*) FROM main.safe_spending_settings) != (SELECT COUNT(*) FROM before.safe_spending_settings)
        OR EXISTS(
          SELECT 1 FROM before.safe_spending_settings o
          WHERE NOT EXISTS (
            SELECT 1 FROM main.safe_spending_settings n
            WHERE n.user_id = o.user_id AND n.id = o.id
              AND json_type(n.settings_json, '\$.reserve') IS NULL
              AND json_type(n.settings_json, '\$.savingsTarget') IS NULL
              AND json_extract(n.settings_json, '\$.paydayDay') IS CASE WHEN json_type(o.settings_json, '\$.cardPayoffDay') = 'integer' THEN json_extract(o.settings_json, '\$.paydayDay') ELSE COALESCE(json_extract(o.settings_json, '\$.paydayDay'), 30) END
              AND json_remove(n.settings_json, '\$.paydayDay', '\$.savingsTarget', '\$.reserve', '\$.statementDay', '\$.statementDaySet', '\$.cycleStartDay')
                IS json_remove(o.settings_json, '\$.paydayDay', '\$.savingsTarget', '\$.reserve', '\$.statementDay', '\$.statementDaySet', '\$.cycleStartDay')
          )
        );") || return 1
  elif [ "$financial_state" = current ]; then
    changed=$(sqlite3 "$candidate" "ATTACH DATABASE '$(esc "$before")' AS before;
      SELECT (SELECT COUNT(*) FROM main.safe_spending_settings) != (SELECT COUNT(*) FROM before.safe_spending_settings)
        OR EXISTS(
          SELECT 1 FROM before.safe_spending_settings o
          WHERE NOT EXISTS (
            SELECT 1 FROM main.safe_spending_settings n
            WHERE n.user_id = o.user_id AND n.id = o.id
              AND json_type(n.settings_json, '\$.reserve') IS NULL
              AND (json_extract(n.settings_json, '\$.savingsTarget') IS
                CASE WHEN COALESCE(json_extract(o.settings_json, '\$.savingsTarget'), 0) != 0
                  THEN json_extract(o.settings_json, '\$.savingsTarget')
                  ELSE COALESCE(json_extract(o.settings_json, '\$.reserve'), 0) END
                OR (json_type(n.settings_json, '\$.savingsTarget') IS NULL
                  AND EXISTS (SELECT 1 FROM before.financial_profiles p WHERE p.user_id = o.user_id)))
              AND json_extract(n.settings_json, '\$.paydayDay') IS CASE WHEN json_type(o.settings_json, '\$.cardPayoffDay') = 'integer' THEN json_extract(o.settings_json, '\$.paydayDay') ELSE COALESCE(json_extract(o.settings_json, '\$.paydayDay'), 30) END
              AND json_remove(n.settings_json, '\$.paydayDay', '\$.savingsTarget', '\$.reserve', '\$.statementDay', '\$.statementDaySet', '\$.cycleStartDay')
                IS json_remove(o.settings_json, '\$.paydayDay', '\$.savingsTarget', '\$.reserve', '\$.statementDay', '\$.statementDaySet', '\$.cycleStartDay')
          )
        );") || return 1
  else
    changed=$(sqlite3 "$candidate" "ATTACH DATABASE '$(esc "$before")' AS before;
      SELECT (SELECT COUNT(*) FROM main.safe_spending_settings) != (SELECT COUNT(*) FROM before.safe_spending_settings)
        OR EXISTS(
          SELECT 1 FROM before.safe_spending_settings o
          WHERE NOT EXISTS (
            SELECT 1 FROM main.safe_spending_settings n
            WHERE n.user_id = o.user_id AND n.id = o.id
              AND json_type(n.settings_json, '\$.reserve') IS NULL
              AND json_extract(n.settings_json, '\$.savingsTarget') IS
                CASE WHEN COALESCE(json_extract(o.settings_json, '\$.savingsTarget'), 0) != 0
                  THEN json_extract(o.settings_json, '\$.savingsTarget')
                  ELSE COALESCE(json_extract(o.settings_json, '\$.reserve'), 0) END
              AND json_extract(n.settings_json, '\$.paydayDay') IS CASE WHEN json_type(o.settings_json, '\$.cardPayoffDay') = 'integer' THEN json_extract(o.settings_json, '\$.paydayDay') ELSE COALESCE(json_extract(o.settings_json, '\$.paydayDay'), 30) END
              AND json_remove(n.settings_json, '\$.paydayDay', '\$.savingsTarget', '\$.reserve', '\$.statementDay', '\$.statementDaySet', '\$.cycleStartDay')
                IS json_remove(o.settings_json, '\$.paydayDay', '\$.savingsTarget', '\$.reserve', '\$.statementDay', '\$.statementDaySet', '\$.cycleStartDay')
          )
        );") || return 1
  fi
  test "$changed" = 0
}
safe_spending_settings_ok "$candidate" &&
  test "$(safe_spending_payday_missing "$candidate")" = 0 &&
  test "$(safe_spending_goal_missing "$candidate")" = 0 &&
  test "$(safe_spending_reserve_present "$candidate")" = 0 &&
  verify_safe_spending_goal \
  || fail "Candidate Safe Spending settings verification failed. Original unchanged; backup retained at $backup."

# Rename the retired settings wire keys to the Go field names, after the goal
# conversion has filled the missing days. Each guarded update moves one key's
# value and drops the retired key, so retries leave converted documents alone
# and a crash between updates resumes cleanly. The retired spending reset day
# has no Go field anymore and is dropped outright. No row is created for an
# unsaved user, and keys already on the new names are never rewritten.
if [ "$(safe_spending_legacy_keys_present "$candidate")" != 0 ]; then
  if ! sqlite3 "$candidate" > "$backup/safe-spending-rename.log" 2>&1 <<'SQL'
.bail on
BEGIN IMMEDIATE;
UPDATE safe_spending_settings
SET settings_json = json_remove(json_set(settings_json, '$.cardPayoffDay', json_extract(settings_json, '$.paydayDay')), '$.paydayDay')
WHERE json_type(settings_json, '$.paydayDay') = 'integer';
UPDATE safe_spending_settings
SET settings_json = json_remove(settings_json, '$.paydayDay')
WHERE json_type(settings_json, '$.paydayDay') = 'null';
UPDATE safe_spending_settings
SET settings_json = json_remove(json_set(settings_json, '$.cardAccountIds', json_extract(settings_json, '$.accountIds')), '$.accountIds')
WHERE json_type(settings_json, '$.accountIds') IS NOT NULL;
UPDATE safe_spending_settings
SET settings_json = json_remove(json_set(settings_json, '$.cashAccountIds', json_extract(settings_json, '$.spendingAccountIds')), '$.spendingAccountIds')
WHERE json_type(settings_json, '$.spendingAccountIds') IS NOT NULL;
UPDATE safe_spending_settings
SET settings_json = json_remove(json_set(settings_json, '$.billScheduleIds', json_extract(settings_json, '$.transactionIds')), '$.transactionIds')
WHERE json_type(settings_json, '$.transactionIds') IS NOT NULL;
UPDATE safe_spending_settings
SET settings_json = json_remove(settings_json, '$.cycleStartDay')
WHERE json_type(settings_json, '$.cycleStartDay') IS NOT NULL;
COMMIT;
SQL
  then
    fail "Candidate Safe Spending wire-key rename failed. Original unchanged; backup retained at $backup."
  fi
fi
verify_safe_spending_rename() {
  # The goal conversion ran first, so the expected payoff day is the saved
  # value with the goal fill applied, and the day, goal, and reserve keys are
  # owned by verify_safe_spending_goal. Only a non-null paydayDay sets
  # cardPayoffDay; a null paydayDay is dropped while an authored cardPayoffDay
  # is kept. The retired spending reset day is dropped outright. This check
  # proves every settings row survived the rename with its selections carried
  # over and no other row or key changed.
  sqlite3 "$candidate" "ATTACH DATABASE '$(esc "$before")' AS before;
    SELECT (SELECT COUNT(*) FROM main.safe_spending_settings) != (SELECT COUNT(*) FROM before.safe_spending_settings)
      OR EXISTS(SELECT 1 FROM main.safe_spending_settings
        WHERE json_type(settings_json, '\$.paydayDay') IS NOT NULL
           OR json_type(settings_json, '\$.accountIds') IS NOT NULL
           OR json_type(settings_json, '\$.spendingAccountIds') IS NOT NULL
           OR json_type(settings_json, '\$.transactionIds') IS NOT NULL
           OR json_type(settings_json, '\$.cycleStartDay') IS NOT NULL)
      OR EXISTS(
        SELECT 1 FROM before.safe_spending_settings o
        WHERE NOT EXISTS (SELECT 1 FROM main.safe_spending_settings n
          WHERE n.user_id = o.user_id AND n.id = o.id
            AND ((json_type(o.settings_json, '\$.paydayDay') = 'integer'
              AND json_extract(n.settings_json, '\$.cardPayoffDay') IS json_extract(o.settings_json, '\$.paydayDay'))
              OR (COALESCE(json_type(o.settings_json, '\$.paydayDay'), 'absent') != 'integer'
                AND json_extract(n.settings_json, '\$.cardPayoffDay') IS json_extract(o.settings_json, '\$.cardPayoffDay')))
            AND json_extract(n.settings_json, '\$.cardAccountIds') IS json_extract(o.settings_json, '\$.accountIds')
            AND json_extract(n.settings_json, '\$.cashAccountIds') IS json_extract(o.settings_json, '\$.spendingAccountIds')
            AND json_extract(n.settings_json, '\$.billScheduleIds') IS json_extract(o.settings_json, '\$.transactionIds')
            AND json_remove(n.settings_json, '\$.cardPayoffDay', '\$.cardAccountIds', '\$.cashAccountIds', '\$.billScheduleIds', '\$.cycleStartDay', '\$.savingsTarget')
              IS json_remove(o.settings_json, '\$.paydayDay', '\$.accountIds', '\$.spendingAccountIds', '\$.transactionIds', '\$.cycleStartDay', '\$.savingsTarget', '\$.reserve'))
      );" || return 1
}
safe_spending_settings_ok "$candidate" &&
  test "$(safe_spending_legacy_keys_present "$candidate")" = 0 &&
  verify_safe_spending_rename \
  || fail "Candidate Safe Spending wire-key verification failed. Original unchanged; backup retained at $backup."

# Financial profiles: a one-time conversion guarded by the
# financial-profile-v1 marker, like the other schema_migrations markers.
# While the marker is absent this step carries the intermediate
# savingsTarget into a new profile row per user who has none, strips the
# retired key from every settings document, and inserts the marker, all in
# one transaction. It runs last among the settings conversions so it
# consumes the reserve carry, the payoff-day fill, and the wire-key rename
# above: the goal read here is already the authored nonzero goal, else the
# reserve, else zero, and it is carried unchanged; only its meaning
# changes, from a whole-cycle target to a monthly goal split across
# paychecks.
#
# Partial shapes, reasoned explicitly:
# - Marker absent, table absent (legacy): every user gains a profile. The
#   goal is the intermediate savingsTarget, or zero when the user saved no
#   document.
# - Marker absent, table current with some documents still carrying
#   savingsTarget (a partially converted target): users without a profile
#   gain one from that document; users with a profile keep it
#   byte-identical and never read the stale key, which is stripped like
#   every other document. A malformed pre-existing profile document fails
#   closed below instead of being overwritten or preserved silently.
# - Marker absent, table current with no savingsTarget anywhere: every
#   user gains a profile with goal zero (or the reserve carry already
#   applied to the intermediate by the fill above, when it ran), and the
#   marker is inserted. This is the pre-marker converted shape converging
#   to the marked one; it is not the already-current shape below.
# - Marker present (converted, or fresh from setupdb): this step never
#   runs and never creates a row. A user with no profile row signed up
#   after the conversion and has not finished or skipped onboarding yet;
#   stamping onboardedAt on them from a release would hide onboarding
#   forever, and gating releases on their missing row would pay the full
#   candidate-copy cost every time. The no-op gate normally keeps such a
#   target off the full path entirely; on the full path for unrelated work
#   only the shape checks in the else branch below run.
# Existing users are onboarded by the marker-inserting run (city and
# income null, onboardedAt set to the run timestamp) because they are
# already set up and must not be shown first-run onboarding again. A
# database with no users gains the empty table, no rows, and the marker;
# fresh databases receive the table and marker from setupdb instead. The
# conversion is verified against a snapshot taken immediately before it, so
# the strip is proven against the already-verified intermediate documents
# above, and the profile-count-equals-user-count postcondition applies only
# to this marker-inserting run.
if [ "$candidate_financial_marker" = 0 ]; then
financial_snapshot="$backup/before-financial.db"
sqlite3 "$candidate" ".backup '$(esc "$financial_snapshot")'" \
  || fail "Cannot snapshot candidate before financial profile conversion. Original unchanged; backup retained at $backup."
if [ "$candidate_financial_state" = current ]; then
  financial_profiles_ok "$candidate" \
    || fail "Candidate carries an invalid financial profile document; refusing automatic repair. Original unchanged; backup retained at $backup. Keep the API stopped."
fi
if ! sqlite3 "$candidate" > "$backup/financial-profiles.log" 2>&1 <<'SQL'
.bail on
PRAGMA foreign_keys=ON;
BEGIN IMMEDIATE;
CREATE TABLE IF NOT EXISTS financial_profiles (
    user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    id INTEGER NOT NULL CHECK (id = 1),
    profile_json TEXT NOT NULL,
    PRIMARY KEY (user_id, id)
);
INSERT INTO financial_profiles (user_id, id, profile_json)
SELECT u.id, 1, json_object(
    'city', NULL,
    'monthlySavingsGoal', COALESCE(json_extract(s.settings_json, '$.savingsTarget'), 0),
    'statedAnnualIncome', NULL,
    'onboardedAt', strftime('%Y-%m-%dT%H:%M:%SZ', 'now'))
  FROM users u
  LEFT JOIN safe_spending_settings s ON s.user_id = u.id
  WHERE NOT EXISTS (SELECT 1 FROM financial_profiles p WHERE p.user_id = u.id);
UPDATE safe_spending_settings
SET settings_json = json_remove(settings_json, '$.savingsTarget')
WHERE json_type(settings_json, '$.savingsTarget') IS NOT NULL;
INSERT OR IGNORE INTO schema_migrations(name) VALUES ('financial-profile-v1');
COMMIT;
SQL
then
  printf 'migrate: financial profile conversion failed: %s\n' "$(cat "$backup/financial-profiles.log")" >&2
  fail "Candidate financial profile conversion failed. Original unchanged; backup retained at $backup. Keep the API stopped."
fi
verify_financial_profiles() {
  test "$(financial_profile_state "$candidate")" = current || return 1
  financial_profiles_ok "$candidate" || return 1
  if [ "$candidate_financial_state" = current ]; then
    changed=$(sqlite3 "$candidate" "ATTACH DATABASE '$(esc "$financial_snapshot")' AS before;
      SELECT (SELECT COUNT(*) FROM main.schema_migrations WHERE name = 'financial-profile-v1') != 1
        OR (SELECT COUNT(*) FROM before.schema_migrations WHERE name = 'financial-profile-v1') != 0
        OR (SELECT COUNT(*) FROM main.users) != (SELECT COUNT(*) FROM main.financial_profiles)
        OR EXISTS(SELECT 1 FROM main.users u WHERE NOT EXISTS (SELECT 1 FROM main.financial_profiles p WHERE p.user_id = u.id))
        OR EXISTS(SELECT 1 FROM main.financial_profiles p WHERE NOT EXISTS (SELECT 1 FROM main.users u WHERE u.id = p.user_id))
        OR EXISTS(SELECT 1 FROM main.safe_spending_settings WHERE json_type(settings_json, '\$.savingsTarget') IS NOT NULL)
        OR (SELECT COUNT(*) FROM main.safe_spending_settings) != (SELECT COUNT(*) FROM before.safe_spending_settings)
        OR EXISTS(SELECT 1 FROM before.safe_spending_settings o WHERE NOT EXISTS (
          SELECT 1 FROM main.safe_spending_settings n
          WHERE n.user_id = o.user_id AND n.id = o.id
            AND json_remove(n.settings_json, '\$.savingsTarget') IS json_remove(o.settings_json, '\$.savingsTarget')))
        OR EXISTS(SELECT 1 FROM before.financial_profiles o WHERE NOT EXISTS (
          SELECT 1 FROM main.financial_profiles n
          WHERE n.user_id = o.user_id AND n.id = o.id AND n.profile_json IS o.profile_json))
        OR EXISTS(SELECT 1 FROM main.users u WHERE NOT EXISTS (SELECT 1 FROM before.financial_profiles bp WHERE bp.user_id = u.id)
          AND NOT EXISTS (SELECT 1 FROM main.financial_profiles n
            WHERE n.user_id = u.id AND n.id = 1
              AND json_type(n.profile_json, '\$.city') = 'null'
              AND json_type(n.profile_json, '\$.statedAnnualIncome') = 'null'
              AND json_type(n.profile_json, '\$.onboardedAt') = 'text'
              AND json_extract(n.profile_json, '\$.monthlySavingsGoal') IS COALESCE((SELECT json_extract(o.settings_json, '\$.savingsTarget') FROM before.safe_spending_settings o WHERE o.user_id = u.id ORDER BY o.id LIMIT 1), 0)));") || return 1
  else
    changed=$(sqlite3 "$candidate" "ATTACH DATABASE '$(esc "$financial_snapshot")' AS before;
      SELECT (SELECT COUNT(*) FROM main.schema_migrations WHERE name = 'financial-profile-v1') != 1
        OR (SELECT COUNT(*) FROM before.schema_migrations WHERE name = 'financial-profile-v1') != 0
        OR (SELECT COUNT(*) FROM main.users) != (SELECT COUNT(*) FROM main.financial_profiles)
        OR EXISTS(SELECT 1 FROM main.users u WHERE NOT EXISTS (SELECT 1 FROM main.financial_profiles p WHERE p.user_id = u.id))
        OR EXISTS(SELECT 1 FROM main.financial_profiles p WHERE NOT EXISTS (SELECT 1 FROM main.users u WHERE u.id = p.user_id))
        OR EXISTS(SELECT 1 FROM main.safe_spending_settings WHERE json_type(settings_json, '\$.savingsTarget') IS NOT NULL)
        OR (SELECT COUNT(*) FROM main.safe_spending_settings) != (SELECT COUNT(*) FROM before.safe_spending_settings)
        OR EXISTS(SELECT 1 FROM before.safe_spending_settings o WHERE NOT EXISTS (
          SELECT 1 FROM main.safe_spending_settings n
          WHERE n.user_id = o.user_id AND n.id = o.id
            AND json_remove(n.settings_json, '\$.savingsTarget') IS json_remove(o.settings_json, '\$.savingsTarget')))
        OR EXISTS(SELECT 1 FROM main.users u WHERE
          NOT EXISTS (SELECT 1 FROM main.financial_profiles n
            WHERE n.user_id = u.id AND n.id = 1
              AND json_type(n.profile_json, '\$.city') = 'null'
              AND json_type(n.profile_json, '\$.statedAnnualIncome') = 'null'
              AND json_type(n.profile_json, '\$.onboardedAt') = 'text'
              AND json_extract(n.profile_json, '\$.monthlySavingsGoal') IS COALESCE((SELECT json_extract(o.settings_json, '\$.savingsTarget') FROM before.safe_spending_settings o WHERE o.user_id = u.id ORDER BY o.id LIMIT 1), 0)));") || return 1
  fi
  test "$changed" = 0
}
safe_spending_settings_ok "$candidate" &&
  test "$(safe_spending_reserve_present "$candidate")" = 0 &&
  verify_financial_profiles \
  || fail "Candidate financial profile verification failed. Original unchanged; backup retained at $backup. Keep the API stopped."
else
  # Marker present: the conversion already ran. Never create a profile row
  # here; a user without one has not onboarded yet and must stay that way
  # until they do. Only the current shape is re-proven (the early candidate
  # check already failed closed on a missing/malformed table or a stored
  # savingsTarget/reserve key before any candidate write).
  test "$(financial_profile_state "$candidate")" = current &&
    test "$(financial_profile_marker_count "$candidate")" = 1 &&
    financial_profiles_ok "$candidate" &&
    test "$(safe_spending_savings_present "$candidate")" = 0 &&
    test "$(safe_spending_reserve_present "$candidate")" = 0 \
    || fail "Candidate financial profile verification failed. Original unchanged; backup retained at $backup. Keep the API stopped."
fi
check_integrity "$candidate" || fail "Candidate integrity check failed after financial profile conversion. Original unchanged; backup retained at $backup. Keep the API stopped."

# Schedule frequencies convert to recurrences, so the generic byte-identical
# check cannot apply to that table on a legacy source. Every preexisting rule
# must survive with its identity and terms intact, and every converted
# recurrence must match the retired frequency: daily to every day, weekly to
# its start weekday, monthly to the clamped start day-of-month, quarterly to
# every third month, and annual to the yearly date. Unknown stored frequencies
# never reach this point: the source preflight fails closed before any backup.
# A source that already carries recurrences verifies byte-identical instead.
verify_recurrence() {
  same_count=$(sqlite3 "$candidate" "ATTACH DATABASE '$(esc "$before")' AS before; SELECT (SELECT COUNT(*) FROM main.recurrence_rules) != (SELECT COUNT(*) FROM before.recurrence_rules);") \
    || return 1
  test "$same_count" = 0 || return 1
  if [ "$recurrence" != legacy ]; then
    verify_same recurrence_rules || return 1
  else
  mapped=$(sqlite3 "$candidate" "ATTACH DATABASE '$(esc "$before")' AS before; SELECT EXISTS (
    SELECT 1 FROM before.recurrence_rules o WHERE NOT EXISTS (
      SELECT 1 FROM main.recurrence_rules n
      WHERE n.user_id = o.user_id AND n.id = o.id AND n.position = o.position AND n.name = o.name
        AND n.source_account_id IS o.source_account_id AND n.destinations IS o.destinations
        AND n.amount_resolution_json = o.amount_resolution_json AND n.start_date = o.start_date
        AND n.end_date IS o.end_date AND n.annual_cap IS o.annual_cap AND n.priority = o.priority AND n.enabled = o.enabled
        AND n.recurrence_unit = CASE o.frequency WHEN 'daily' THEN 'day' WHEN 'weekly' THEN 'week' WHEN 'monthly' THEN 'month' WHEN 'quarterly' THEN 'month' WHEN 'annual' THEN 'year' END
        AND n.recurrence_interval = CASE o.frequency WHEN 'quarterly' THEN 3 ELSE 1 END
        AND n.recurrence_weekdays = CASE o.frequency WHEN 'weekly' THEN '[\"' || strftime('%w', o.start_date) || '\"]' ELSE '[]' END
        AND n.recurrence_month_mode IS CASE o.frequency WHEN 'monthly' THEN 'byDate' WHEN 'quarterly' THEN 'byDate' ELSE NULL END));") \
    || return 1
  test "$mapped" = 0 || return 1
  fi
  check_recurrence "$candidate" || return 1
}
verify_recurrence || fail "Candidate schedule recurrence conversion is incomplete or overreached. Original unchanged; backup retained at $backup. Keep the API stopped."

# Account displays gain stored 1:1 passthrough rows for uncovered accounts,
# so the generic byte-identical check cannot apply. Every preexisting row
# must survive byte-identical, and every added row must be a well-formed
# passthrough (single self primary component, empty rule IDs, the owning
# account's own name) for an account the backup left uncovered.
verify_displays_backfill() {
  has_before=$(sqlite3 -readonly "$before" "SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name='account_displays';") || return 1
  if [ "$has_before" = 1 ]; then
    preexisting=$(sqlite3 "$candidate" "ATTACH DATABASE '$(esc "$before")' AS before;
      SELECT EXISTS(SELECT * FROM before.account_displays EXCEPT SELECT * FROM main.account_displays);") || return 1
    test "$preexisting" = 0 || return 1
    newfilter="AND NOT EXISTS (SELECT 1 FROM before.account_displays o WHERE o.user_id = m.user_id AND o.account_id = m.account_id AND o.display_json = m.display_json)"
  else
    newfilter=""
  fi
  malformed=$(sqlite3 "$candidate" "ATTACH DATABASE '$(esc "$before")' AS before;
    SELECT COUNT(*) FROM main.account_displays m WHERE 1 = 1 $newfilter
    AND ((SELECT a.name FROM main.accounts a WHERE a.user_id = m.user_id AND a.id = m.account_id) IS NULL
      OR json_extract(m.display_json, '\$.name') != (SELECT a.name FROM main.accounts a WHERE a.user_id = m.user_id AND a.id = m.account_id)
      OR json_array_length(m.display_json, '\$.components') != 1
      OR json_extract(m.display_json, '\$.components[0].accountId') != m.account_id
      OR json_extract(m.display_json, '\$.components[0].role') != 'primary'
      OR json_extract(m.display_json, '\$.interestScheduleId') != ''
      OR json_extract(m.display_json, '\$.paymentScheduleId') != '');") || return 1
  test "$malformed" = 0 || return 1
  doublecovered=$(sqlite3 "$candidate" "SELECT COUNT(*) FROM account_displays d, json_each(d.display_json, '\$.components') WHERE json_each.value ->> 'accountId' != d.account_id AND EXISTS (SELECT 1 FROM account_displays o WHERE o.user_id = d.user_id AND o.account_id = (json_each.value ->> 'accountId'));") || return 1
  test "$doublecovered" = 0 || return 1
}
verify_displays_backfill || fail "Candidate display backfill is not limited to well-formed passthrough rows. Original unchanged; backup retained at $backup. Keep the API stopped."

if [ "$mode" = convert ]; then
  same_count=$(sqlite3 "$candidate" "ATTACH DATABASE '$(esc "$before")' AS before; SELECT (SELECT COUNT(*) FROM main.checkpoints) != (SELECT COUNT(*) FROM before.checkpoints);") \
    || fail "Cannot verify candidate checkpoints; refusing to publish."
  test "$same_count" = 0 || fail "Candidate changed checkpoint row count. Original unchanged; backup retained at $backup. Keep the API stopped."
  mapped=$(sqlite3 "$candidate" "ATTACH DATABASE '$(esc "$before")' AS before; SELECT EXISTS (SELECT 1 FROM before.checkpoints o WHERE NOT EXISTS (SELECT 1 FROM main.checkpoints n WHERE n.user_id = o.user_id AND n.id = o.id AND n.position = o.position AND n.model_account_id = o.model_account_id AND n.balance = o.balance AND n.source = CASE o.source WHEN 'simplefin' THEN 'banksync' ELSE o.source END AND n.observed_at = CAST(strftime('%s', o.\"date\" || ' 23:59:59') AS INTEGER)));") \
    || fail "Cannot verify candidate checkpoints; refusing to publish."
  test "$mapped" = 0 || fail "Candidate changed checkpoint values beyond day-close conversion. Original unchanged; backup retained at $backup. Keep the API stopped."
  post_count=$(sqlite3 "$candidate" "ATTACH DATABASE '$(esc "$before")' AS before; SELECT (SELECT COUNT(*) FROM main.transactions) != (SELECT COUNT(*) FROM before.transactions WHERE $before_tx_cond);") \
    || fail "Cannot verify candidate transactions; refusing to publish."
  test "$post_count" = 0 || fail "Candidate changed transaction row count. Original unchanged; backup retained at $backup. Keep the API stopped."
  post_same=$(sqlite3 "$candidate" "ATTACH DATABASE '$(esc "$before")' AS before;
    SELECT EXISTS (
      SELECT user_id, id, name, source_account_id, amount_resolution_json, posted_time, transaction_time, source, pending, void
      FROM main.transactions WHERE source IN ('user', 'model', '', 'projected') OR pending != 0 OR void != 0
      EXCEPT
      SELECT user_id, id, name, source_account_id, amount_resolution_json, posted_time, transaction_time, CASE source WHEN 'simplefin' THEN 'banksync' ELSE source END, pending, void
      FROM before.transactions WHERE $before_tx_cond AND (source IN ('user', 'model', '', 'projected') OR pending != 0 OR void != 0))
        OR EXISTS (
      SELECT user_id, id, name, source_account_id, amount_resolution_json, posted_time, transaction_time, CASE source WHEN 'simplefin' THEN 'banksync' ELSE source END, pending, void
      FROM before.transactions WHERE $before_tx_cond AND (source IN ('user', 'model', '', 'projected') OR pending != 0 OR void != 0)
      EXCEPT
      SELECT user_id, id, name, source_account_id, amount_resolution_json, posted_time, transaction_time, source, pending, void
      FROM main.transactions WHERE source IN ('user', 'model', '', 'projected') OR pending != 0 OR void != 0);") \
    || fail "Cannot verify candidate transactions; refusing to publish."
  test "$post_same" = 0 || fail "Candidate changed non-settled transactions. Original unchanged; backup retained at $backup. Keep the API stopped."
  post_repair=$(sqlite3 "$candidate" "ATTACH DATABASE '$(esc "$before")' AS before; SELECT EXISTS (
    SELECT 1 FROM before.transactions o LEFT JOIN main.transactions n ON n.user_id = o.user_id AND n.id = o.id
    LEFT JOIN main.transaction_sim s ON s.user_id = o.user_id AND s.transaction_id = o.id
    WHERE $before_tx_cond AND o.source NOT IN ('user', 'model', '', 'projected') AND o.pending = 0 AND o.void = 0
      AND (n.id IS NULL OR n.transaction_time != n.posted_time
        OR n.name IS NOT o.name
        OR n.source_account_id IS NOT o.source_account_id
        OR n.amount_resolution_json IS NOT o.amount_resolution_json
        OR n.posted_time IS NOT CASE WHEN o.posted_time <= 0 THEN o.transaction_time ELSE o.posted_time END
        OR n.source IS NOT CASE o.source WHEN 'simplefin' THEN 'banksync' ELSE o.source END OR n.pending IS NOT o.pending OR n.void IS NOT o.void
        OR s.transaction_id IS NULL OR s.enabled != 1));") \
    || fail "Cannot verify candidate transactions; refusing to publish."
  test "$post_repair" = 0 || fail "Candidate bank repair is incomplete or overreached. Original unchanged; backup retained at $backup. Keep the API stopped."
else
  verify_final_checkpoints || fail "Candidate changed final checkpoints beyond bank-source normalization. Original unchanged; backup retained at $backup. Keep the API stopped."
  post_count=$(sqlite3 "$candidate" "ATTACH DATABASE '$(esc "$before")' AS before; SELECT (SELECT COUNT(*) FROM main.transactions) != (SELECT COUNT(*) FROM before.transactions WHERE $before_tx_cond);") \
    || fail "Cannot verify candidate transactions; refusing to publish."
  test "$post_count" = 0 || fail "Candidate changed transaction row count. Original unchanged; backup retained at $backup. Keep the API stopped."
  post_repair=$(sqlite3 "$candidate" "ATTACH DATABASE '$(esc "$before")' AS before;
    SELECT EXISTS (
      SELECT 1 FROM before.transactions o LEFT JOIN main.transactions n ON n.user_id = o.user_id AND n.id = o.id
      LEFT JOIN main.transaction_claims mc ON mc.user_id = o.user_id AND mc.transaction_id = o.id
      WHERE $before_tx_cond AND NOT (
        o.source NOT IN ('user', 'model', '', 'projected') AND mc.transaction_id IS NOT NULL
        AND o.pending = 0 AND o.void = 0 AND o.posted_time > 0 AND o.posted_time = o.transaction_time
        AND n.pending = 1 AND n.void = 0 AND n.posted_time = 0
        AND n.name IS o.name AND n.source_account_id IS o.source_account_id
        AND n.amount_resolution_json IS o.amount_resolution_json
        AND n.transaction_time IS o.transaction_time
        AND n.source IS CASE o.source WHEN 'simplefin' THEN 'banksync' ELSE o.source END
      )
      AND (n.id IS NULL OR n.name IS NOT o.name
        OR n.source_account_id IS NOT o.source_account_id
        OR n.amount_resolution_json IS NOT o.amount_resolution_json
        OR n.transaction_time IS NOT o.transaction_time
        OR n.posted_time IS NOT CASE
          WHEN o.source NOT IN ('user', 'model', '', 'projected') AND o.pending = 0 AND o.void = 0 AND o.posted_time <= 0
          THEN o.transaction_time ELSE o.posted_time END
        OR n.source IS NOT CASE o.source WHEN 'simplefin' THEN 'banksync' ELSE o.source END OR n.pending IS NOT o.pending OR n.void IS NOT o.void));") \
    || fail "Cannot verify candidate transactions; refusing to publish."
  test "$post_repair" = 0 || fail "Candidate posted-time repair is incomplete or overreached. Original unchanged; backup retained at $backup. Keep the API stopped."
fi

if [ "$analysis" = 5 ] || [ "$analysis" = 6 ] || [ "$analysis" = 8 ]; then
  for table in transaction_source_facts analysis_inputs analysis_runs analysis_findings analysis_feedback; do
    if [ "$table" = analysis_runs ] && [ "$analysis_input_json" = 1 ]; then
      verify_analysis_runs_retained || fail "Candidate changed retained Analysis run rows. Original unchanged; backup retained at $backup. Keep the API stopped."
    elif [ "$table" = analysis_inputs ]; then
      # The retirement lifecycle trigger bumps the revision once per re-pended
      # row that carries bank facts; any other drift fails closed.
      inputs_drift=$(sqlite3 "$candidate" "ATTACH DATABASE '$(esc "$before")' AS before;
        SELECT COUNT(*) FROM (
          SELECT mi.user_id AS u, mi.revision - IFNULL(bi.revision, 0) AS d
          FROM main.analysis_inputs mi LEFT JOIN before.analysis_inputs bi ON bi.user_id = mi.user_id
          UNION ALL
          SELECT bi.user_id AS u, -1 AS d
          FROM before.analysis_inputs bi LEFT JOIN main.analysis_inputs mi ON mi.user_id = bi.user_id
          WHERE mi.user_id IS NULL
        ) WHERE d != (
          SELECT COUNT(*) FROM before.transactions o JOIN main.transactions n
            ON n.user_id = o.user_id AND n.id = o.id
          WHERE o.user_id = u AND o.source NOT IN ('user', 'model', '', 'projected')
            AND EXISTS (SELECT 1 FROM main.transaction_claims c WHERE c.user_id = o.user_id AND c.transaction_id = o.id)
            AND o.pending = 0 AND o.void = 0 AND o.posted_time > 0 AND o.posted_time = o.transaction_time
            AND n.pending = 1 AND n.void = 0 AND n.posted_time = 0
            AND EXISTS (SELECT 1 FROM main.transaction_source_facts f WHERE f.user_id = o.user_id AND f.transaction_id = o.id)
        );") || fail "Cannot verify retirement analysis revisions; refusing to publish."
      test "$inputs_drift" = 0 || fail "Provisional retirement moved unexpected analysis revisions. Original unchanged; backup retained at $backup. Keep the API stopped."
    else
      verify_same "$table" || fail "Candidate changed preexisting Analysis table $table. Original unchanged; backup retained at $backup. Keep the API stopped."
    fi
  done
  if [ "$analysis" = 6 ] || [ "$analysis" = 8 ]; then
    verify_same analysis_promotions || fail "Candidate changed preexisting Analysis table analysis_promotions. Original unchanged; backup retained at $backup. Keep the API stopped."
  fi
  if [ "$analysis" = 8 ]; then
    for table in analysis_transfer_links analysis_transfer_link_members; do
      verify_same "$table" || fail "Candidate changed preexisting Analysis table $table. Original unchanged; backup retained at $backup. Keep the API stopped."
    done
  fi
  triggers_same=$(sqlite3 "$candidate" "ATTACH DATABASE '$(esc "$before")' AS before;
    SELECT EXISTS (SELECT sql FROM main.sqlite_master WHERE type = 'trigger' AND SUBSTR(name, 1, 15) != 'model_revision_' AND name NOT IN ('analysis_transaction_sim_lifecycle','analysis_facts_insert','analysis_facts_update','analysis_facts_delete','analysis_transaction_lifecycle','category_evaluations_facts_insert','category_evaluations_facts_update','category_evaluations_facts_delete','category_evaluations_transaction_update') EXCEPT SELECT sql FROM before.sqlite_master WHERE type = 'trigger' AND SUBSTR(name, 1, 15) != 'model_revision_' AND name NOT IN ('analysis_transaction_sim_lifecycle','analysis_facts_insert','analysis_facts_update','analysis_facts_delete','analysis_transaction_lifecycle','category_evaluations_facts_insert','category_evaluations_facts_update','category_evaluations_facts_delete','category_evaluations_transaction_update'))
        OR EXISTS (SELECT sql FROM before.sqlite_master WHERE type = 'trigger' AND SUBSTR(name, 1, 15) != 'model_revision_' AND name NOT IN ('analysis_facts_insert','analysis_facts_update','analysis_facts_delete','analysis_transaction_lifecycle','category_evaluations_facts_insert','category_evaluations_facts_update','category_evaluations_facts_delete','category_evaluations_transaction_update') EXCEPT SELECT sql FROM main.sqlite_master WHERE type = 'trigger' AND SUBSTR(name, 1, 15) != 'model_revision_');") \
    || fail "Cannot verify candidate triggers; refusing to publish."
  test "$triggers_same" = 0 || fail "Candidate changed Analysis triggers. Original unchanged; backup retained at $backup. Keep the API stopped."
  test "$(sqlite3 -readonly "$candidate" "SELECT COUNT(*) FROM sqlite_master WHERE type = 'trigger' AND name IN ('analysis_facts_insert','analysis_facts_update','analysis_facts_delete','analysis_transaction_lifecycle') AND sql LIKE '%analysis_fact_dirty%';")" = 4 \
    || fail "Candidate Analysis triggers lack dirty maintenance. Original unchanged; backup retained at $backup. Keep the API stopped."
else
  empty=$(sqlite3 -readonly "$candidate" "SELECT (SELECT COUNT(*) FROM transaction_source_facts) + (SELECT COUNT(*) FROM analysis_inputs) + (SELECT COUNT(*) FROM analysis_runs) + (SELECT COUNT(*) FROM analysis_findings) + (SELECT COUNT(*) FROM analysis_feedback) + (SELECT COUNT(*) FROM analysis_promotions) + (SELECT COUNT(*) FROM analysis_transfer_links) + (SELECT COUNT(*) FROM analysis_transfer_link_members) + (SELECT COUNT(*) FROM analysis_fact_dirty) + (SELECT COUNT(*) FROM analysis_payment_streams);") \
    || fail "Cannot verify provisioned Analysis tables; refusing to publish."
  test "$empty" = 0 || fail "Provisioned Analysis tables are not empty. Original unchanged; backup retained at $backup. Keep the API stopped."
fi
if [ "$sharing" = absent ]; then
  empty_sharing=$(sqlite3 -readonly "$candidate" "SELECT (SELECT COUNT(*) FROM sharing_grants) + (SELECT COUNT(*) FROM sharing_copies) + (SELECT COUNT(*) FROM inbox_share_state) + (SELECT COUNT(*) FROM sharing_policies) + (SELECT COUNT(*) FROM sharing_visibility) + (SELECT COUNT(*) FROM sharing_audit) + (SELECT COUNT(*) FROM sharing_requests);") \
    || fail "Cannot verify provisioned sharing tables; refusing to publish."
  test "$empty_sharing" = 0 || fail "Provisioned sharing tables are not empty. Original unchanged; backup retained at $backup. Keep the API stopped."
fi
# The legacy statement conversion replaces the recorded marker with the
# derived one, so the retired name is intentionally absent from the candidate.
marker_filter=""
if [ "$card_statements" = legacy ]; then
  marker_filter=" WHERE name != 'recorded-card-statements-v1'"
fi
markers_kept=$(sqlite3 "$candidate" "ATTACH DATABASE '$(esc "$before")' AS before; SELECT EXISTS (SELECT name FROM before.schema_migrations$marker_filter EXCEPT SELECT name FROM main.schema_migrations);") \
  || fail "Cannot verify schema markers; refusing to publish."
test "$markers_kept" = 0 || fail "Candidate dropped schema markers. Original unchanged; backup retained at $backup. Keep the API stopped."
if [ "$suppressed" = 0 ]; then
  test "$(sqlite3 -readonly "$candidate" "SELECT COUNT(*) FROM suppressed_sync_keys;")" = 0 \
    || fail "Provisioned suppression keys are not empty. Original unchanged; backup retained at $backup. Keep the API stopped."
fi
if [ "$available" = 0 ]; then
  test "$(sqlite3 -readonly "$candidate" "SELECT COUNT(*) FROM checkpoint_available_balances;")" = 0 \
    || fail "Provisioned available balances are not empty. Original unchanged; backup retained at $backup. Keep the API stopped."
fi
if [ "$card_statements" = absent ]; then
  empty_card=$(sqlite3 -readonly "$candidate" "SELECT (SELECT COUNT(*) FROM statement_allocations) + (SELECT COUNT(*) FROM statement_allocation_events);") \
    || fail "Cannot verify provisioned derived statement tables. Original unchanged; backup retained at $backup."
  test "$empty_card" = 0 || fail "Provisioned derived statement tables are not empty. Original unchanged; backup retained at $backup. Keep the API stopped."
fi
if [ "$card_statements" = legacy ]; then
  stale_key=$(sqlite3 -readonly "$candidate" "SELECT COUNT(*) FROM statement_allocations WHERE statement_id NOT LIKE '%~%';") \
    || fail "Cannot verify rekeyed statement allocations. Original unchanged; backup retained at $backup."
  test "$stale_key" = 0 || fail "Rekeyed allocations still carry a recorded statement row id. Original unchanged; backup retained at $backup. Keep the API stopped."
fi

# Verify purchase conversion separately against the already-verified timestamp
# candidate. The original database still has no writes at this point.
if [ "$purchases" = purchase_policies ]; then
  purchase_before="$backup/before-purchases.db"
  sqlite3 "$candidate" ".backup '$(esc "$purchase_before")'"
  if ! upgrade-planned-purchases --db "$candidate" > "$backup/purchases.log" 2>&1; then
    printf 'migrate: purchase conversion failed: %s\n' "$(cat "$backup/purchases.log")" >&2
    fail "Candidate purchase conversion failed. Original unchanged; backup retained at $backup."
  fi
  purchase_tables=$(sqlite3 -readonly "$purchase_before" "SELECT name FROM sqlite_schema WHERE type='table' AND name NOT LIKE 'sqlite_%' AND name NOT IN ('purchase_policies','transactions','transaction_sim','transaction_claims','entity_ids','model_revisions') ORDER BY name;") \
    || fail "Cannot list backup tables; refusing to publish."
  for table in $purchase_tables; do
    case "$table" in *[!a-z0-9_]*) fail "Unsupported application table name." ;; esac
    verify_same "$table" "$purchase_before" || fail "Purchase conversion changed preserved table $table. Original unchanged; backup retained at $backup."
  done
  purchase_delta=$(sqlite3 -readonly "$candidate" "ATTACH DATABASE '$(esc "$purchase_before")' AS original;
    SELECT (SELECT count(*) FROM main.planned_purchases)!=(SELECT count(*) FROM original.purchase_policies)
      OR EXISTS(SELECT * FROM main.transactions EXCEPT SELECT p.* FROM original.transactions p WHERE NOT EXISTS(SELECT 1 FROM original.purchase_policies q WHERE q.user_id=p.user_id AND q.transaction_id=p.id))
      OR EXISTS(SELECT p.* FROM original.transactions p WHERE NOT EXISTS(SELECT 1 FROM original.purchase_policies q WHERE q.user_id=p.user_id AND q.transaction_id=p.id) EXCEPT SELECT * FROM main.transactions)
      OR EXISTS(SELECT * FROM main.entity_ids WHERE kind!='planned-purchase' EXCEPT SELECT e.* FROM original.entity_ids e WHERE NOT EXISTS(SELECT 1 FROM original.purchase_policies q WHERE q.user_id=e.user_id AND q.transaction_id=e.id))
      OR EXISTS(SELECT e.* FROM original.entity_ids e WHERE NOT EXISTS(SELECT 1 FROM original.purchase_policies q WHERE q.user_id=e.user_id AND q.transaction_id=e.id) EXCEPT SELECT * FROM main.entity_ids WHERE kind!='planned-purchase')
      OR EXISTS(SELECT 1 FROM original.purchase_policies q JOIN original.transactions p ON p.user_id=q.user_id AND p.id=q.transaction_id JOIN original.transaction_sim s ON s.user_id=p.user_id AND s.transaction_id=p.id LEFT JOIN main.planned_purchases n ON n.user_id=p.user_id AND n.id=p.id LEFT JOIN main.entity_ids e ON e.user_id=p.user_id AND e.id=p.id
        WHERE n.id IS NULL OR e.kind IS NOT 'planned-purchase' OR n.name IS NOT p.name OR n.position IS NOT s.position OR n.funding_account_id IS NOT p.source_account_id OR n.cost IS NOT CAST(json_extract(p.amount_resolution_json,'$.config.expression') AS REAL) OR n.earliest_date IS NOT date(CASE WHEN p.transaction_time>0 THEN p.transaction_time ELSE p.posted_time END,'unixepoch') OR n.priority IS NOT q.priority OR n.enabled IS NOT s.enabled);")
  test "$purchase_delta" = 0 || fail "Purchase conversion changed unexpected rows. Original unchanged; backup retained at $backup."
fi

# Convert SimpleFIN bridge identity from bare v1 account IDs to
# connection-scoped v2 keys. The tool is a no-op when no SimpleFIN rows
# exist. A live mapping supplied through the private environment is required
# only when bare keys exist; when every key is already current the tool
# records the marker without a mapping. The conversion itself is offline
# and transactional.
if ! simplefin-v2-keys --db "$candidate" --mapping "${SIMPLEFIN_V2_MAPPING:-}" > "$backup/simplefin-v2-keys.log" 2>&1; then
  printf 'migrate: SimpleFIN v2 key conversion failed: %s\n' "$(cat "$backup/simplefin-v2-keys.log")" >&2
  fail "Candidate SimpleFIN v2 key conversion failed. Original unchanged; backup retained at $backup."
fi
verify_simplefin_keys || fail "Candidate SimpleFIN v2 key verification failed. Original unchanged; backup retained at $backup. Keep the API stopped."

# Retire completed upgrade bookkeeping only in the verified offline candidate.
if [ "$transaction_audit" = 1 ]; then
  sqlite3 "$candidate" 'DROP TABLE transaction_id_migrations;' \
    || fail "Cannot remove transaction-ID audit table. Original unchanged; backup retained at $backup."
fi

# Provision the flat projection cache additively on a source that predates the
# whole group. Every statement matches the current application DDL exactly.
# A slice-partitioned source was already converted by projection-cache-flat
# above; no preexisting table or row is touched here.
if [ "$projection" = 0 ]; then
  projection_sql="$backup/projection.sql"
  cat > "$projection_sql" <<'DDL'
CREATE TABLE IF NOT EXISTS provider_connections (
	user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	id TEXT NOT NULL,
	provider_key TEXT NOT NULL,
	status TEXT NOT NULL DEFAULT '',
	sync_cursor TEXT NOT NULL DEFAULT '',
	last_synced_at TEXT NOT NULL DEFAULT '',
	PRIMARY KEY(user_id, id)
);
CREATE TABLE IF NOT EXISTS projection_states (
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
);
CREATE TABLE IF NOT EXISTS projection_results (
	user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	projection_state_id TEXT NOT NULL,
	revision INTEGER NOT NULL,
	payload TEXT NOT NULL,
	PRIMARY KEY(user_id, projection_state_id, revision)
);
CREATE TABLE IF NOT EXISTS projection_events (
	user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	projection_state_id TEXT NOT NULL,
	revision INTEGER NOT NULL,
	date TEXT NOT NULL,
	sequence INTEGER NOT NULL DEFAULT 0,
	event_json TEXT NOT NULL,
	PRIMARY KEY(user_id, projection_state_id, revision, date, sequence)
);
CREATE TABLE IF NOT EXISTS monte_carlo_statistics (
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
);
CREATE TABLE IF NOT EXISTS evaluation_outputs (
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
);
ALTER TABLE checkpoints ADD COLUMN provider TEXT NOT NULL DEFAULT '';
DDL
  if ! sqlite3 "$candidate" < "$projection_sql" > "$backup/projection.log" 2>&1; then
    printf 'migrate: projection upgrade failed: %s\n' "$(cat "$backup/projection.log")" >&2
    fail "Candidate unified projection upgrade failed. Original unchanged; backup retained at $backup. Keep the API stopped."
  fi
  check_projection "$candidate" || fail "Candidate flat projection schema is incomplete. Original unchanged; backup retained at $backup. Keep the API stopped."
fi

# A source from before evaluation outputs were unified keeps seven retired
# typed tables. The standalone operator tool copies those rows into the single
# table before validation. It is idempotent, backup-first, and no-ops when the
# typed tables are absent. It runs after the flat cache conversion, so derived
# rows it restores are rebuilt against the current projection schema.
if ! NET_WORTH_ESTIMATOR_DB="$candidate" "$script_dir/one-time/evaluation-outputs/migrate-evaluation-outputs.sh" > "$backup/evaluation-outputs.log" 2>&1; then
  printf 'migrate: evaluation output conversion failed: %s\n' "$(cat "$backup/evaluation-outputs.log")" >&2
  fail "Candidate evaluation output conversion failed. Original unchanged; backup retained at $backup. Keep the API stopped."
fi
info "$(cat "$backup/evaluation-outputs.log")"
check_projection "$candidate" || fail "Candidate flat projection schema is incomplete. Original unchanged; backup retained at $backup. Keep the API stopped."

# Provision the account_links institution column additively on the
# candidate. Fresh databases already carry it from setupdb; existing
# deployments gain it here with an empty default, filled by next sync.
institution_count=$(sqlite3 -readonly "$candidate" "SELECT COUNT(*) FROM pragma_table_info('account_links') WHERE name='institution';") \
  || fail "Cannot inspect account_links institution column. Original unchanged; backup retained at $backup. Keep the API stopped."
case "$institution_count" in
  0)
    sqlite3 "$candidate" "ALTER TABLE account_links ADD COLUMN institution TEXT NOT NULL DEFAULT '';" \
      || fail "Cannot add account_links institution column. Original unchanged; backup retained at $backup. Keep the API stopped."
    ;;
  1) ;;
  *) fail "Unexpected account_links institution count. Original unchanged; backup retained at $backup. Keep the API stopped." ;;
esac
test "$(sqlite3 -readonly "$candidate" "SELECT COUNT(*) FROM pragma_table_info('account_links') WHERE name='institution';")" = 1 \
  || fail "Candidate account_links institution column is missing. Original unchanged; backup retained at $backup. Keep the API stopped."

# Provision the account display-basis column additively on the candidate.
# Fresh databases already carry it from setupdb; existing deployments gain
# it here defaulting to available, so every current balance keeps showing
# the available figure until the owner switches one account to posted.
basis_count=$(sqlite3 -readonly "$candidate" "SELECT COUNT(*) FROM pragma_table_info('accounts') WHERE name='display_basis';") \
  || fail "Cannot inspect accounts display_basis column. Original unchanged; backup retained at $backup. Keep the API stopped."
case "$basis_count" in
  0)
    sqlite3 "$candidate" "ALTER TABLE accounts ADD COLUMN display_basis TEXT NOT NULL DEFAULT 'available';" \
      || fail "Cannot add accounts display_basis column. Original unchanged; backup retained at $backup. Keep the API stopped."
    ;;
  1) ;;
  *) fail "Unexpected accounts display_basis count. Original unchanged; backup retained at $backup. Keep the API stopped." ;;
esac
# Defensive normalization: only the two known bases may be stored. The
# column default covers existing rows, so this updates nothing on a normal
# run and fails closed on unexpected content.
if ! sqlite3 "$candidate" "UPDATE accounts SET display_basis = 'available' WHERE display_basis IS NULL OR display_basis NOT IN ('available','posted');" > "$backup/display-basis.log" 2>&1; then
  printf 'migrate: display basis normalization failed: %s\n' "$(cat "$backup/display-basis.log")" >&2
  fail "Candidate display basis normalization failed. Original unchanged; backup retained at $backup. Keep the API stopped."
fi
test "$(sqlite3 -readonly "$candidate" "SELECT COUNT(*) FROM pragma_table_info('accounts') WHERE name='display_basis';")" = 1 \
  || fail "Candidate accounts display_basis column is missing. Original unchanged; backup retained at $backup. Keep the API stopped."
test "$(sqlite3 -readonly "$candidate" "SELECT COUNT(*) FROM accounts WHERE display_basis IS NULL OR display_basis NOT IN ('available','posted');")" = 0 \
  || fail "Candidate accounts carry an unknown display basis. Original unchanged; backup retained at $backup. Keep the API stopped."

# Provision the analysis_promotions merchant-key column additively on the
# candidate. Fresh databases already carry it from setupdb and the frozen
# offline DDL; existing deployments gain it here defaulting to the empty key,
# so every preexisting promotion stays linked only by its pattern key until
# the owner claims a merchant for it. This runs after verify_same above and
# before the prune tool opens the candidate, which validates current schema.
merchant_key_count=$(sqlite3 -readonly "$candidate" "SELECT COUNT(*) FROM pragma_table_info('analysis_promotions') WHERE name='merchant_key';") \
  || fail "Cannot inspect analysis_promotions merchant_key column. Original unchanged; backup retained at $backup. Keep the API stopped."
case "$merchant_key_count" in
  0)
    sqlite3 "$candidate" "ALTER TABLE analysis_promotions ADD COLUMN merchant_key TEXT NOT NULL DEFAULT '';" \
      || fail "Cannot add analysis_promotions merchant_key column. Original unchanged; backup retained at $backup. Keep the API stopped."
    ;;
  1) ;;
  *) fail "Unexpected analysis_promotions merchant_key count. Original unchanged; backup retained at $backup. Keep the API stopped." ;;
esac
test "$(sqlite3 -readonly "$candidate" "SELECT COUNT(*) FROM pragma_table_info('analysis_promotions') WHERE name='merchant_key';")" = 1 \
  || fail "Candidate analysis_promotions merchant_key column is missing. Original unchanged; backup retained at $backup. Keep the API stopped."
test "$(sqlite3 -readonly "$candidate" "SELECT COUNT(*) FROM analysis_promotions WHERE merchant_key IS NULL;")" = 0 \
  || fail "Candidate promotions carry a NULL merchant key. Original unchanged; backup retained at $backup. Keep the API stopped."

# Provision the range statistics historical flag additively on the candidate.
# Fresh databases already carry it from setupdb; existing deployments gain
# it here, and their derived rows are cleared because existing rows predate
# the flag and cannot be backfilled offline. The next range request rebuilds
# them with the accumulator's boundary decision. This runs after the
# preserved-table checks above and before the prune tool opens the
# candidate, which validates current schema.
hist_count=$(sqlite3 -readonly "$candidate" "SELECT COUNT(*) FROM pragma_table_info('monte_carlo_statistics') WHERE name='is_historical';") \
  || fail "Cannot inspect range statistics historical flag. Original unchanged; backup retained at $backup. Keep the API stopped."
case "$hist_count" in
  0)
    sqlite3 "$candidate" "ALTER TABLE monte_carlo_statistics ADD COLUMN is_historical INTEGER NOT NULL DEFAULT 0;" \
      || fail "Cannot add range statistics historical flag. Original unchanged; backup retained at $backup. Keep the API stopped."
    sqlite3 "$candidate" "DELETE FROM monte_carlo_statistics;" \
      || fail "Cannot clear flagless range statistics. Original unchanged; backup retained at $backup. Keep the API stopped."
    info "Provisioned the range statistics historical flag and cleared derived rows for rebuild on the candidate."
    ;;
  1) ;;
  *) fail "Unexpected range statistics historical flag count. Original unchanged; backup retained at $backup. Keep the API stopped." ;;
esac
test "$(sqlite3 -readonly "$candidate" "SELECT COUNT(*) FROM pragma_table_info('monte_carlo_statistics') WHERE name='is_historical';")" = 1 \
  || fail "Candidate range statistics historical flag is missing. Original unchanged; backup retained at $backup. Keep the API stopped."
if [ "$mc_hist" = 0 ]; then
  test "$(sqlite3 -readonly "$candidate" "SELECT COUNT(*) FROM monte_carlo_statistics;")" = 0 \
    || fail "Candidate kept flagless range statistics. Original unchanged; backup retained at $backup. Keep the API stopped."
fi

# Provision the planned-purchases set-aside column additively on the
# candidate. Fresh databases already carry it from setupdb; existing
# deployments gain it here with no row rewrites; a nullable column keeps
# every preexisting purchase unchanged (null means buy from one paycheck).
set_aside_count=$(sqlite3 -readonly "$candidate" "SELECT COUNT(*) FROM pragma_table_info('planned_purchases') WHERE name='set_aside_per_paycheck';") \
  || fail "Cannot inspect planned_purchases set_aside_per_paycheck column. Original unchanged; backup retained at $backup. Keep the API stopped."
case "$set_aside_count" in
  0)
    sqlite3 "$candidate" "ALTER TABLE planned_purchases ADD COLUMN set_aside_per_paycheck REAL;" \
      || fail "Cannot add planned_purchases set_aside_per_paycheck column. Original unchanged; backup retained at $backup. Keep the API stopped."
    ;;
  1) ;;
  *) fail "Unexpected planned_purchases set_aside_per_paycheck count. Original unchanged; backup retained at $backup. Keep the API stopped." ;;
esac
test "$(sqlite3 -readonly "$candidate" "SELECT COUNT(*) FROM pragma_table_info('planned_purchases') WHERE name='set_aside_per_paycheck';")" = 1 \
  || fail "Candidate planned_purchases set_aside_per_paycheck column is missing. Original unchanged; backup retained at $backup. Keep the API stopped."

# Provision the closing-day provenance column additively on the candidate.
# Fresh databases already carry it from setupdb; existing deployments gain it
# here with one column plus one targeted backfill and no row rewrites.
# Every credit-card row that already carries a day is marked owner: those
# days predate detection and must never be overwritten. A nullable column
# keeps every other row unchanged (NULL means never set).
source_count=$(sqlite3 -readonly "$candidate" "SELECT COUNT(*) FROM pragma_table_info('accounts') WHERE name='statement_closing_day_source';") \
  || fail "Cannot inspect accounts closing-day provenance column. Original unchanged; backup retained at $backup. Keep the API stopped."
case "$source_count" in
  0)
    sqlite3 "$candidate" "ALTER TABLE accounts ADD COLUMN statement_closing_day_source TEXT;" \
      || fail "Cannot add accounts statement_closing_day_source column. Original unchanged; backup retained at $backup. Keep the API stopped."
    info "Provisioned the closing-day provenance column on the candidate."
    ;;
  1) ;;
  *) fail "Unexpected accounts statement_closing_day_source count. Original unchanged; backup retained at $backup. Keep the API stopped." ;;
esac
# Backfill owner for every credit-card row that already carries a day: those
# days predate detection and must never be overwritten. The update touches
# only sourceless rows, so converted and current targets converge idempotently.
sqlite3 "$candidate" "UPDATE accounts SET statement_closing_day_source = 'owner' WHERE kind = 'credit_card' AND statement_closing_day IS NOT NULL AND statement_closing_day_source IS NULL;" \
  || fail "Cannot backfill closing-day provenance. Original unchanged; backup retained at $backup. Keep the API stopped."
test "$(closing_day_source_state "$candidate")" = current \
  || fail "Candidate closing-day provenance is not current. Original unchanged; backup retained at $backup. Keep the API stopped."

# Retire the removed plannedPurchases projection evaluation. Stored rows of
# type plannedPurchases (pinned rows cascade) are deleted on the candidate;
# production has none, but Compose and dev might. Postcondition reads zero.
if ! sqlite3 "$candidate" "PRAGMA foreign_keys=ON; DELETE FROM evaluations WHERE type = 'plannedPurchases';" > "$backup/retire-planned-purchases-evaluations.log" 2>&1; then
  printf 'migrate: plannedPurchases evaluation retirement failed: %s\n' "$(cat "$backup/retire-planned-purchases-evaluations.log")" >&2
  fail "Candidate plannedPurchases evaluation retirement failed. Original unchanged; backup retained at $backup. Keep the API stopped."
fi
test "$(sqlite3 -readonly "$candidate" "SELECT COUNT(*) FROM evaluations WHERE type = 'plannedPurchases';")" = 0 \
  || fail "Candidate still carries plannedPurchases evaluation rows. Original unchanged; backup retained at $backup. Keep the API stopped."

# Retire the removed whatIf projection evaluation. Stored rows of type
# whatIf are captured first so their evaluation_outputs rows can be
# deleted by (user_id, instance_id): outputs have no foreign key to
# evaluations, and their kind column is deterministic or stochastic,
# never the evaluation type. The evaluations rows are then deleted
# (pinned rows cascade). Output rows left behind by earlier instance
# deletes have no evaluation row to identify their type; they are
# derived cache rows the reader ignores, so they stay in place.
# Production has none, but Compose and dev might.
if ! sqlite3 "$candidate" <<'SQL' > "$backup/retire-whatif-evaluations.log" 2>&1
.bail on
PRAGMA foreign_keys=ON;
BEGIN;
CREATE TABLE _retired_whatif_instances (
  user_id TEXT NOT NULL,
  instance_id TEXT NOT NULL
);
INSERT INTO _retired_whatif_instances
  SELECT user_id, instance_id FROM evaluations WHERE type = 'whatIf';
DELETE FROM evaluation_outputs
WHERE EXISTS (
  SELECT 1 FROM _retired_whatif_instances r
  WHERE r.user_id = evaluation_outputs.user_id
    AND r.instance_id = evaluation_outputs.instance_id
);
DELETE FROM evaluations WHERE type = 'whatIf';
COMMIT;
SQL
then
  printf 'migrate: whatIf evaluation retirement failed: %s\n' "$(cat "$backup/retire-whatif-evaluations.log")" >&2
  fail "Candidate whatIf evaluation retirement failed. Original unchanged; backup retained at $backup. Keep the API stopped."
fi
test "$(sqlite3 -readonly "$candidate" "SELECT COUNT(*) FROM evaluations WHERE type = 'whatIf';")" = 0 \
  || fail "Candidate still carries whatIf evaluation rows. Original unchanged; backup retained at $backup. Keep the API stopped."
test "$(sqlite3 -readonly "$candidate" "SELECT COUNT(*) FROM evaluation_outputs o JOIN _retired_whatif_instances r ON r.user_id = o.user_id AND r.instance_id = o.instance_id;")" = 0 \
  || fail "Candidate still carries whatIf evaluation output rows. Original unchanged; backup retained at $backup. Keep the API stopped."
sqlite3 "$candidate" "DROP TABLE _retired_whatif_instances;" \
  || fail "Cannot drop the captured whatIf instance table. Original unchanged; backup retained at $backup. Keep the API stopped."
test "$(sqlite3 -readonly "$candidate" "SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = '_retired_whatif_instances';")" = 0 \
  || fail "Candidate still carries the captured whatIf instance table. Original unchanged; backup retained at $backup. Keep the API stopped."

# Provision the stored model revision counter on the candidate. The table
# starts empty on pre-revision sources and is seeded at 1 for every user
# whose model is present; existing counters are preserved. A bump trigger
# that is missing or stale is dropped and recreated with the current body
# (mirroring the runtime DDL in
# backend/internal/store/adapters/sqlite/model_revision.go), so a partial
# or stale trigger set converges while current definitions stay
# byte-identical. The model_metadata triggers fire only on presence or
# source-path changes, because every row write marks the model present.
# This runs after every table-rebuilding step above and before the prune
# tool opens the candidate with current-schema validation.
model_revision_table=$(model_revision_table_state "$candidate") \
  || fail "Cannot inspect candidate model revision table. Original unchanged; backup retained at $backup. Keep the API stopped."
case "$model_revision_table" in
  absent|current) ;;
  *) fail "Incompatible candidate model revision table. Original unchanged; backup retained at $backup. Keep the API stopped." ;;
esac
sqlite3 "$candidate" <<'SQL' > "$backup/model-revision.log" 2>&1 \
  || fail "Candidate model revision provisioning failed. Original unchanged; backup retained at $backup. Keep the API stopped."
.bail on
CREATE TABLE IF NOT EXISTS model_revisions (
	user_id TEXT PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
	revision INTEGER NOT NULL DEFAULT 0
);
INSERT OR IGNORE INTO model_revisions(user_id, revision)
  SELECT user_id, 1 FROM model_metadata WHERE id = 1 AND document_present = 1;
SQL
for mr_table in $MODEL_REVISION_TABLES; do
  for mr_event in insert update delete; do
    # A trigger whose stored body is already byte-identical to the
    # canonical definition keeps it; only a missing or stale one is
    # dropped and recreated with the canonical text.
    mr_canonical=$(model_revision_trigger_ddl "$mr_table" "$mr_event")
    mr_sql=$(sqlite3 -readonly "$candidate" "SELECT COALESCE(sql, '') FROM sqlite_master WHERE type = 'trigger' AND name = 'model_revision_${mr_table}_${mr_event}';") \
      || fail "Cannot inspect candidate model revision triggers. Original unchanged; backup retained at $backup. Keep the API stopped."
    if [ "$mr_sql" = "$mr_canonical" ]; then
      continue
    fi
    sqlite3 "$candidate" "DROP TRIGGER IF EXISTS model_revision_${mr_table}_${mr_event}; ${mr_canonical};" >> "$backup/model-revision.log" 2>&1 \
      || fail "Candidate model revision trigger provisioning failed. Original unchanged; backup retained at $backup. Keep the API stopped."
  done
done
check_model_revision_schema "$candidate" \
  || fail "Candidate model revision schema is incomplete. Original unchanged; backup retained at $backup. Keep the API stopped."
info "Provisioned the stored model revision counter on the candidate."

# Prune historical forward no-op bank checkpoints on the candidate. The
# runtime sync path already skips these rows; this removes rows that predate
# that guard. Owner rows, first observations, and changed available balances
# survive; an unpreparable model prunes nothing for that user.
owner_before=$(sqlite3 -readonly "$candidate" "SELECT COUNT(*) FROM checkpoints WHERE source = 'user';") \
  || fail "Cannot count owner checkpoints before prune. Original unchanged; backup retained at $backup. Keep the API stopped."
if ! prune-noop-checkpoints --db "$candidate" > "$backup/noop-checkpoints.log" 2>&1; then
  printf 'migrate: no-op checkpoint prune failed: %s\n' "$(cat "$backup/noop-checkpoints.log")" >&2
  fail "Candidate no-op prune failed. Original unchanged; backup retained at $backup. Keep the API stopped."
fi
info "$(cat "$backup/noop-checkpoints.log")"
owner_after=$(sqlite3 -readonly "$candidate" "SELECT COUNT(*) FROM checkpoints WHERE source = 'user';") \
  || fail "Cannot count owner checkpoints after prune. Original unchanged; backup retained at $backup. Keep the API stopped."
test "$owner_before" = "$owner_after" || fail "Candidate deleted owner checkpoints ($owner_before -> $owner_after). Original unchanged; backup retained at $backup. Keep the API stopped."
if ! prune-noop-checkpoints --db "$candidate" --dry-run > "$backup/noop-checkpoints-dry.log" 2>&1; then
  printf 'migrate: no-op checkpoint verification failed: %s\n' "$(cat "$backup/noop-checkpoints-dry.log")" >&2
  fail "Candidate no-op verification failed. Original unchanged; backup retained at $backup. Keep the API stopped."
fi
case "$(cat "$backup/noop-checkpoints-dry.log")" in
  *" 0 deletable,"*) ;;
  *) fail "Candidate still holds deletable no-op checkpoints. Original unchanged; backup retained at $backup. Keep the API stopped." ;;
esac
check_integrity "$candidate" || fail "Candidate integrity check failed after no-op prune. Original unchanged; backup retained at $backup. Keep the API stopped."
check_retired_columns_absent "$candidate" || fail "Candidate still carries retired bank sources or columns. Original unchanged; backup retained at $backup. Keep the API stopped."

# Setup validates the final shape only. A digest of the logical database also
# proves that the validator did not rewrite any candidate rows or schema.
validation_before=$(sqlite3 "$candidate" .dump | sha256sum)
if ! setupdb --db "$candidate" > "$backup/setup.log" 2>&1; then
  printf 'migrate: setupdb failed: %s\n' "$(cat "$backup/setup.log")" >&2
  fail "Candidate setup failed. Original unchanged; verified backup retained at $backup. Keep the API stopped."
fi
validation_after=$(sqlite3 "$candidate" .dump | sha256sum)
test "$validation_before" = "$validation_after" || fail "Candidate setup changed schema or rows. Original unchanged; backup retained at $backup."
check_integrity "$candidate" || fail "Candidate integrity check failed after purchase conversion. Original unchanged; backup retained at $backup."

# Promote explicitly selected legacy cards to the first-class credit_card
# kind. This runs after every row-preservation check so those checks still
# compare the original rows, and before publication. Only an account named in
# a saved cardAccountIds selection and still labelled debt changes; this never
# guesses from account names or from the generic debt fallback.
legacy_card_count=$(sqlite3 -readonly "$candidate" "
  SELECT COUNT(*) FROM accounts a
  WHERE a.kind = 'debt'
    AND EXISTS (
      SELECT 1 FROM safe_spending_settings s, json_each(s.settings_json, '$.cardAccountIds') j
      WHERE s.user_id = a.user_id AND j.value = a.id
    );") || fail "Cannot inspect legacy card selections; refusing to guess."
if ! sqlite3 "$candidate" <<'SQL' > "$backup/card-kind.log" 2>&1
UPDATE accounts
SET kind = 'credit_card'
WHERE kind = 'debt'
  AND EXISTS (
    SELECT 1 FROM safe_spending_settings s, json_each(s.settings_json, '$.cardAccountIds') j
    WHERE s.user_id = accounts.user_id AND j.value = accounts.id
  );
SQL
then
  printf 'migrate: credit card kind promotion failed: %s\n' "$(cat "$backup/card-kind.log")" >&2
  fail "Candidate credit card kind promotion failed. Original unchanged; backup retained at $backup. Keep the API stopped."
fi
remaining_legacy_cards=$(sqlite3 -readonly "$candidate" "
  SELECT COUNT(*) FROM accounts a
  WHERE a.kind = 'debt'
    AND EXISTS (
      SELECT 1 FROM safe_spending_settings s, json_each(s.settings_json, '$.cardAccountIds') j
      WHERE s.user_id = a.user_id AND j.value = a.id
    );") || fail "Cannot verify credit card kind promotion; refusing to publish."
if [ "$remaining_legacy_cards" != 0 ]; then
  fail "Candidate still has explicitly selected debt accounts. Original unchanged; backup retained at $backup. Keep the API stopped."
fi
# A debt account that only looks like a card by name and was never explicitly
# selected cannot be classified safely. Flag it for the operator instead.
ambiguous_cards=$(sqlite3 -readonly "$candidate" "
  SELECT COUNT(*) FROM accounts a
  WHERE a.kind = 'debt' AND a.id LIKE '%_card'
    AND EXISTS (
      SELECT 1 FROM safe_spending_settings s
      WHERE s.user_id = a.user_id AND json_extract(s.settings_json, '$.cardAccountIds') IS NULL
    );") || fail "Cannot check ambiguous legacy cards; refusing to publish."
if [ "$ambiguous_cards" != 0 ]; then
  printf 'migrate: warning: %s debt account(s) look like cards but were never explicitly selected; review them before the next release.\n' "$ambiguous_cards"
fi
printf 'migrate: promoted %s explicitly selected legacy card(s) to credit_card.\n' "$legacy_card_count"
check_integrity "$candidate" || fail "Candidate integrity check failed after card kind promotion. Original unchanged; backup retained at $backup."

# Publish the verified candidate over the original with the backup API.
# The destination file keeps its path, permissions, and ownership.
sqlite3 "$candidate" ".backup main '$(esc "$db")'" \
  || fail "Publication failed. Original may need recovery from the verified backup at $backup. Keep the API stopped."
check_target "$db" || fail "Published database failed Analysis verification. Recover from the verified backup at $backup. Keep the API stopped."
check_category_tables "$db" || fail "Published database failed category verification. Recover from the verified backup at $backup. Keep the API stopped."
check_category_objects "$db" || fail "Published database failed category index or trigger verification. Recover from the verified backup at $backup. Keep the API stopped."
check_gmail_schema "$db" || fail "Published database failed Gmail credential verification. Recover from the verified backup at $backup. Keep the API stopped."
check_email_schema "$db" || fail "Published database failed email receipt verification. Recover from the verified backup at $backup. Keep the API stopped."
check_model_revision_schema "$db" || fail "Published database failed model revision verification. Recover from the verified backup at $backup. Keep the API stopped."
check_projection "$db" || fail "Published database failed unified projection verification. Recover from the verified backup at $backup. Keep the API stopped."
check_retired_columns_absent "$db" || fail "Published database still carries retired bank sources or columns. Recover from the verified backup at $backup. Keep the API stopped."
suppressed_state "$db" || fail "Published database failed suppression-key verification. Recover from the verified backup at $backup. Keep the API stopped."
available_state "$db" || fail "Published database failed available-balance verification. Recover from the verified backup at $backup. Keep the API stopped."
card_statements_state "$db" || fail "Published database failed card statement verification. Recover from the verified backup at $backup. Keep the API stopped."
test "$(sqlite3 -readonly "$db" "SELECT COUNT(*) FROM pragma_table_info('account_links') WHERE name='institution';")" = 1 \
  || fail "Published database is missing the account_links institution column. Recover from the verified backup at $backup. Keep the API stopped."
test "$(sqlite3 -readonly "$db" "SELECT COUNT(*) FROM pragma_table_info('accounts') WHERE name='display_basis';")" = 1 \
  || fail "Published database is missing the accounts display_basis column. Recover from the verified backup at $backup. Keep the API stopped."
test "$(sqlite3 -readonly "$db" "SELECT COUNT(*) FROM accounts WHERE display_basis IS NULL OR display_basis NOT IN ('available','posted');")" = 0 \
  || fail "Published database carries an unknown display basis. Recover from the verified backup at $backup. Keep the API stopped."
test "$(sqlite3 -readonly "$db" "SELECT COUNT(*) FROM pragma_table_info('analysis_promotions') WHERE name='merchant_key';")" = 1 \
  || fail "Published database is missing the analysis_promotions merchant_key column. Recover from the verified backup at $backup. Keep the API stopped."
test "$(sqlite3 -readonly "$db" "SELECT COUNT(*) FROM pragma_table_info('planned_purchases') WHERE name='set_aside_per_paycheck';")" = 1 \
  || fail "Published database is missing the planned_purchases set_aside_per_paycheck column. Recover from the verified backup at $backup. Keep the API stopped."
test "$(closing_day_source_state "$db")" = current \
  || fail "Published database failed closing-day provenance verification. Recover from the verified backup at $backup. Keep the API stopped."
test "$(financial_profile_state "$db")" = current \
  || fail "Published database failed financial profile schema verification. Recover from the verified backup at $backup. Keep the API stopped."
test "$(financial_profile_marker_count "$db")" = 1 \
  || fail "Published database is missing the financial-profile-v1 marker. Recover from the verified backup at $backup. Keep the API stopped."
financial_profiles_ok "$db" \
  || fail "Published database failed financial profile verification. Recover from the verified backup at $backup. Keep the API stopped."
# A profile row per user is proven only by the run that inserted the marker.
# When the marker was already present, a user without a row has simply not
# onboarded yet and is the current shape, so no such check runs.
if [ "$financial_marker" = 0 ]; then
  test "$(sqlite3 -readonly "$db" "SELECT COUNT(*) FROM users u WHERE NOT EXISTS (SELECT 1 FROM financial_profiles p WHERE p.user_id = u.id);")" = 0 \
    || fail "Published database is missing a financial profile row for a user. Recover from the verified backup at $backup. Keep the API stopped."
fi
test "$(safe_spending_savings_present "$db")" = 0 \
  || fail "Published database still carries savingsTarget in Safe Spending settings. Recover from the verified backup at $backup. Keep the API stopped."
test "$(sqlite3 -readonly "$db" "SELECT COUNT(*) FROM evaluations WHERE type = 'plannedPurchases';")" = 0 \
  || fail "Published database still carries plannedPurchases evaluation rows. Recover from the verified backup at $backup. Keep the API stopped."
test "$(sqlite3 -readonly "$db" "SELECT COUNT(*) FROM evaluations WHERE type = 'whatIf';")" = 0 \
  || fail "Published database still carries whatIf evaluation rows. Recover from the verified backup at $backup. Keep the API stopped."
test "$(sqlite3 -readonly "$db" "SELECT COUNT(*) FROM pragma_table_info('monte_carlo_statistics') WHERE name='is_historical';")" = 1 \
  || fail "Published database is missing the range statistics historical flag. Recover from the verified backup at $backup. Keep the API stopped."
check_recurrence "$db" || fail "Published database failed schedule recurrence verification. Recover from the verified backup at $backup. Keep the API stopped."
check_posted_times "$db" || fail "Published database failed settled bank posted-time verification. Recover from the verified backup at $backup. Keep the API stopped."
check_integrity "$db" || fail "Published database failed integrity check. Recover from the verified backup at $backup. Keep the API stopped."

if [ "$recurrence" = legacy ]; then
  info "Converted schedule frequencies to recurrences from $backup."
fi
if [ "$mode" = convert ]; then
  info "Converted legacy checkpoints to UTC day-close instants, repaired settled bank rows, pruned no-op checkpoints, and provisioned Analysis, unified projection, account institution, account display-basis, promotion merchant-key, and financial profile schema from $backup."
else
  info "Completed current application, unified projection, account institution, account display-basis, promotion merchant-key, and financial profile schema with no-op checkpoint prune on final checkpoints from $backup."
fi
