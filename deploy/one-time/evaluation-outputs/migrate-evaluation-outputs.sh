#!/bin/sh
# One-time operator migration: copy the seven retired typed evaluation-output
# tables into the single user-scoped evaluation_outputs table. The JSON
# columns are rebuilt in the exact shape the old reader served, so served
# bytes stay identical after the runtime switches to the unified table.
#
# Run offline with every API writer stopped, against the real durable
# database, from the reviewed target image. The server never invokes this.
# See deploy/MIGRATIONS.md. Idempotent: INSERT OR IGNORE keeps a retry from
# duplicating or rewriting published rows.
set -eu
umask 077

fail() { printf 'migrate-evaluation-outputs: %s\n' "$1" >&2; exit 1; }
info() { printf 'migrate-evaluation-outputs: %s\n' "$1"; }

: "${NET_WORTH_ESTIMATOR_DB:?database path is required}"
db=$NET_WORTH_ESTIMATOR_DB
case "$db" in *"'"*) fail 'database path must not contain single quotes' ;; esac
test -f "$db" || fail "database does not exist: $db"
test ! -e "$db-journal" || fail "database is not quiescent ($db-journal exists)"

old_tables='net_worth_threshold_outputs account_balance_outputs transaction_fulfillment_outputs cycle_fulfillment_outputs planned_purchases_outputs financial_independence_outputs whatif_outputs'

# Fail closed on any partial legacy shape: all seven tables exist, or none.
present=0
for table in $old_tables; do
  count=$(sqlite3 -readonly "$db" "SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name='$table';") \
    || fail "cannot inspect $table"
  case "$count" in
    0) ;;
    1) present=$((present + 1)) ;;
    *) fail "partial schema for $table" ;;
  esac
done
case "$present" in
  0) info 'no legacy evaluation-output tables; nothing to convert' ;;
  7) ;;
  *) fail "partial legacy evaluation-output shape ($present of 7 tables); refusing to guess" ;;
esac

# Every present table must carry the current base columns and its live typed
# columns. A missing column means an unsupported older shape.
base_columns='user_id projection_state_id kind instance_id position name status diagnostics_json built_revision has_deterministic has_probabilistic'
check_columns() {
  table=$1
  shift
  sql="SELECT COUNT(*) FROM pragma_table_info('$table') WHERE name IN ("
  separator=''
  for column in "$@"; do
    sql="$sql$separator'$column'"
    separator=','
  done
  sql="$sql);"
  count=$(sqlite3 -readonly "$db" "$sql") || fail "cannot inspect columns of $table"
  test "$count" -eq "$#" || fail "$table has an incomplete current shape"
}
if test "$present" -eq 7; then
  check_columns net_worth_threshold_outputs $base_columns reached first_reached_date prob_probability prob_p10_date prob_median_date prob_p90_date
  check_columns account_balance_outputs $base_columns reached first_reached_date prob_probability prob_p10_date prob_median_date prob_p90_date
  check_columns transaction_fulfillment_outputs $base_columns requested_amount realized_amount unfulfilled_amount completion_rate first_underfulfilled_date prob_run_count prob_fulfilled_count prob_full_probability prob_unfulfilled_p10 prob_unfulfilled_p25 prob_unfulfilled_p50 prob_unfulfilled_p75 prob_unfulfilled_p90
  check_columns cycle_fulfillment_outputs $base_columns account_ids_json statement_day budget cycle_start cycle_end window_start days_total days_left recorded_spend scheduled_spend spent remaining within_budget shortfall prob_run_count prob_within_count prob_within_probability prob_spent_p10 prob_spent_p25 prob_spent_p50 prob_spent_p75 prob_spent_p90
  check_columns planned_purchases_outputs $base_columns all_funded first_reached_date purchases_json prob_probability prob_p10_date prob_median_date prob_p90_date
  check_columns financial_independence_outputs $base_columns first_coverage_date first_self_sustaining_date detail_json prob_success prob_median_date prob_self_sustaining_date prob_self_sustaining_prob
  check_columns whatif_outputs $base_columns final_net_worth transaction_count first_unfulfilled_date all_funded prob_full_probability prob_sample_count
fi

new_table_count=$(sqlite3 -readonly "$db" "SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name='evaluation_outputs';") \
  || fail 'cannot inspect evaluation_outputs'
case "$new_table_count" in
  0) ;;
  1)
    check_columns evaluation_outputs user_id projection_state_id kind instance_id position name status diagnostics_json built_revision deterministic_json probabilistic_json
    ;;
  *) fail 'partial evaluation_outputs schema' ;;
esac

integrity=$(sqlite3 -readonly "$db" 'PRAGMA integrity_check;') || fail 'integrity check failed'
test "$integrity" = ok || fail "integrity check: $integrity"
violations=$(sqlite3 -readonly "$db" 'SELECT COUNT(*) FROM pragma_foreign_key_check;') || fail 'foreign key check failed'
test "$violations" -eq 0 || fail "$violations foreign key violations"

legacy_digest() {
  db_path=$1
  sql=''
  for table in $old_tables; do
    count=$(sqlite3 -readonly "$db_path" "SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name='$table';")
    if test "$count" -eq 1; then
      if test -n "$sql"; then sql="$sql UNION ALL "; fi
      sql="$sql SELECT COUNT(*) || ':' || COALESCE(SUM(LENGTH(instance_id)),0) || ':' || COALESCE(SUM(built_revision),0) FROM $table"
    fi
  done
  if test -z "$sql"; then printf 'empty'; else sqlite3 -readonly "$db_path" "$sql"; fi
}
before_legacy=$(legacy_digest "$db") || fail 'cannot digest legacy rows'

backup_dir=$(mktemp -d "${db}.eval-outputs-backup.XXXXXX") || fail 'cannot create backup directory'
backup="$backup_dir/before.db"
candidate="$backup_dir/candidate.db"
sqlite3 -readonly "$db" ".backup '$backup'" || { rm -rf "$backup_dir"; fail 'backup failed'; }
backup_integrity=$(sqlite3 -readonly "$backup" 'PRAGMA integrity_check;') || { rm -rf "$backup_dir"; fail 'backup integrity check failed'; }
test "$backup_integrity" = ok || { rm -rf "$backup_dir"; fail 'backup integrity check failed'; }
cp "$backup" "$candidate" || { rm -rf "$backup_dir"; fail 'candidate copy failed'; }

if test "$new_table_count" -eq 0; then
  sqlite3 "$candidate" "CREATE TABLE evaluation_outputs (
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
    );" || { rm -rf "$backup_dir"; fail 'cannot create evaluation_outputs'; }
fi

if test "$present" -eq 7; then
  sqlite3 "$candidate" <<'SQL' || { rm -rf "$backup_dir"; fail 'conversion failed'; }
INSERT OR IGNORE INTO evaluation_outputs
  (user_id, projection_state_id, kind, instance_id, position, name, status,
   diagnostics_json, built_revision, deterministic_json, probabilistic_json)
SELECT user_id, projection_state_id, kind, instance_id, position, name, status,
  COALESCE(NULLIF(diagnostics_json,''),'[]'), built_revision,
  CASE WHEN has_deterministic = 0 THEN '' ELSE json_object(
    'reached', CASE WHEN reached IS NULL OR reached = 0 THEN json('false') ELSE json('true') END,
    'firstReachedDate', first_reached_date) END,
  CASE WHEN has_probabilistic = 0 THEN '' ELSE json_object(
    'probability', prob_probability,
    'p10ReachedDate', prob_p10_date,
    'medianReachedDate', prob_median_date,
    'p90ReachedDate', prob_p90_date) END
FROM net_worth_threshold_outputs;

INSERT OR IGNORE INTO evaluation_outputs
  (user_id, projection_state_id, kind, instance_id, position, name, status,
   diagnostics_json, built_revision, deterministic_json, probabilistic_json)
SELECT user_id, projection_state_id, kind, instance_id, position, name, status,
  COALESCE(NULLIF(diagnostics_json,''),'[]'), built_revision,
  CASE WHEN has_deterministic = 0 THEN '' ELSE json_object(
    'reached', CASE WHEN reached IS NULL OR reached = 0 THEN json('false') ELSE json('true') END,
    'firstReachedDate', first_reached_date) END,
  CASE WHEN has_probabilistic = 0 THEN '' ELSE json_object(
    'probability', prob_probability,
    'p10ReachedDate', prob_p10_date,
    'medianReachedDate', prob_median_date,
    'p90ReachedDate', prob_p90_date) END
FROM account_balance_outputs;

INSERT OR IGNORE INTO evaluation_outputs
  (user_id, projection_state_id, kind, instance_id, position, name, status,
   diagnostics_json, built_revision, deterministic_json, probabilistic_json)
SELECT user_id, projection_state_id, kind, instance_id, position, name, status,
  COALESCE(NULLIF(diagnostics_json,''),'[]'), built_revision,
  CASE WHEN has_deterministic = 0 THEN '' ELSE json_object(
    'requestedAmount', requested_amount,
    'realizedAmount', realized_amount,
    'unfulfilledAmount', unfulfilled_amount,
    'completionRate', completion_rate,
    'firstUnderfulfilledDate', first_underfulfilled_date) END,
  CASE WHEN has_probabilistic = 0 THEN '' ELSE json_object(
    'runCount', prob_run_count,
    'fulfilledRunCount', prob_fulfilled_count,
    'fullFulfillmentProbability', prob_full_probability,
    'unfulfilledAmountPercentiles', json_object(
      'p10', prob_unfulfilled_p10, 'p25', prob_unfulfilled_p25,
      'p50', prob_unfulfilled_p50, 'p75', prob_unfulfilled_p75,
      'p90', prob_unfulfilled_p90)) END
FROM transaction_fulfillment_outputs;

INSERT OR IGNORE INTO evaluation_outputs
  (user_id, projection_state_id, kind, instance_id, position, name, status,
   diagnostics_json, built_revision, deterministic_json, probabilistic_json)
SELECT user_id, projection_state_id, kind, instance_id, position, name, status,
  COALESCE(NULLIF(diagnostics_json,''),'[]'), built_revision,
  CASE WHEN has_deterministic = 0 THEN '' ELSE json_object(
    'accountIds', json(COALESCE(NULLIF(account_ids_json,''),'[]')),
    'statementDay', statement_day,
    'budget', budget,
    'cycleStart', cycle_start,
    'cycleEnd', cycle_end,
    'windowStart', window_start,
    'daysTotal', days_total,
    'daysLeft', days_left,
    'recordedSpend', recorded_spend,
    'scheduledSpend', scheduled_spend,
    'spent', spent,
    'remaining', remaining,
    'withinBudget', CASE WHEN within_budget IS NULL THEN NULL WHEN within_budget <> 0 THEN json('true') ELSE json('false') END,
    'shortfall', shortfall) END,
  CASE WHEN has_probabilistic = 0 THEN '' ELSE json_object(
    'runCount', prob_run_count,
    'withinBudgetRunCount', prob_within_count,
    'withinBudgetProbability', prob_within_probability,
    'spentPercentiles', json_object(
      'p10', prob_spent_p10, 'p25', prob_spent_p25,
      'p50', prob_spent_p50, 'p75', prob_spent_p75,
      'p90', prob_spent_p90)) END
FROM cycle_fulfillment_outputs;

INSERT OR IGNORE INTO evaluation_outputs
  (user_id, projection_state_id, kind, instance_id, position, name, status,
   diagnostics_json, built_revision, deterministic_json, probabilistic_json)
SELECT user_id, projection_state_id, kind, instance_id, position, name, status,
  COALESCE(NULLIF(diagnostics_json,''),'[]'), built_revision,
  CASE WHEN has_deterministic = 0 THEN '' ELSE json_object(
    'purchases', json(COALESCE(NULLIF(purchases_json,''),'[]')),
    'allFunded', CASE WHEN all_funded IS NULL THEN NULL WHEN all_funded <> 0 THEN json('true') ELSE json('false') END,
    'firstReachedDate', first_reached_date) END,
  CASE WHEN has_probabilistic = 0 THEN '' ELSE json_object(
    'probability', prob_probability,
    'p10ReachedDate', prob_p10_date,
    'medianReachedDate', prob_median_date,
    'p90ReachedDate', prob_p90_date) END
FROM planned_purchases_outputs;

INSERT OR IGNORE INTO evaluation_outputs
  (user_id, projection_state_id, kind, instance_id, position, name, status,
   diagnostics_json, built_revision, deterministic_json, probabilistic_json)
SELECT user_id, projection_state_id, kind, instance_id, position, name, status,
  COALESCE(NULLIF(diagnostics_json,''),'[]'), built_revision,
  CASE WHEN has_deterministic = 0 THEN '' ELSE COALESCE(NULLIF(detail_json,''),'{}') END,
  CASE WHEN has_probabilistic = 0 THEN '' ELSE json_object(
    'fiCycleSuccessProbability', prob_success,
    'medianCoverageDate', prob_median_date,
    'selfSustainingDate', prob_self_sustaining_date,
    'selfSustainingProbability', prob_self_sustaining_prob) END
FROM financial_independence_outputs;

INSERT OR IGNORE INTO evaluation_outputs
  (user_id, projection_state_id, kind, instance_id, position, name, status,
   diagnostics_json, built_revision, deterministic_json, probabilistic_json)
SELECT user_id, projection_state_id, kind, instance_id, position, name, status,
  COALESCE(NULLIF(diagnostics_json,''),'[]'), built_revision,
  CASE WHEN has_deterministic = 0 THEN '' ELSE json_object(
    'finalNetWorth', final_net_worth,
    'transactionCount', transaction_count,
    'firstUnfulfilledDate', first_unfulfilled_date,
    'allFunded', CASE WHEN all_funded IS NULL THEN NULL WHEN all_funded <> 0 THEN json('true') ELSE json('false') END) END,
  CASE WHEN has_probabilistic = 0 THEN '' ELSE json_object(
    'fullFundingProbability', prob_full_probability,
    'sampleCount', prob_sample_count) END
FROM whatif_outputs;
SQL
fi

# Postconditions: every legacy row is represented, legacy rows are unchanged,
# and the candidate is a healthy database.
expected=0
for table in $old_tables; do
  count=$(sqlite3 -readonly "$candidate" "SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name='$table';")
  if test "$count" -eq 1; then
    rows=$(sqlite3 -readonly "$candidate" "SELECT COUNT(*) FROM $table;")
    expected=$((expected + rows))
  fi
done
actual=$(sqlite3 -readonly "$candidate" 'SELECT COUNT(*) FROM evaluation_outputs;') || { rm -rf "$backup_dir"; fail 'cannot count converted rows'; }
test "$actual" -ge "$expected" || { rm -rf "$backup_dir"; fail "converted $actual rows, expected at least $expected"; }
after_legacy=$(legacy_digest "$candidate") || { rm -rf "$backup_dir"; fail 'cannot digest candidate legacy rows'; }
test "$after_legacy" = "$before_legacy" || { rm -rf "$backup_dir"; fail 'conversion changed legacy rows on candidate'; }
candidate_integrity=$(sqlite3 -readonly "$candidate" 'PRAGMA integrity_check;') || { rm -rf "$backup_dir"; fail 'candidate integrity check failed'; }
test "$candidate_integrity" = ok || { rm -rf "$backup_dir"; fail 'candidate integrity check failed'; }
candidate_violations=$(sqlite3 -readonly "$candidate" 'SELECT COUNT(*) FROM pragma_foreign_key_check;') || { rm -rf "$backup_dir"; fail 'candidate foreign key check failed'; }
test "$candidate_violations" -eq 0 || { rm -rf "$backup_dir"; fail 'candidate foreign key violations'; }

sqlite3 "$candidate" ".backup '$db'" || { rm -rf "$backup_dir"; fail 'publication failed'; }
after_published=$(legacy_digest "$db") || fail 'cannot digest published rows'
test "$after_published" = "$before_legacy" || fail 'published legacy rows changed'
info "published; pre-migration backup retained at $backup"
