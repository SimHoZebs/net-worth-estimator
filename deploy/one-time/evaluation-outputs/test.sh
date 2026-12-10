#!/bin/sh
# Self-test for migrate-evaluation-outputs.sh. Creates disposable databases
# with sqlite3, runs the operator script, and checks conversion correctness,
# idempotency, partial-shape refusal, and data safety.
set -eu

script_dir=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
script="$script_dir/migrate-evaluation-outputs.sh"
. "$script_dir/../../../scripts/lib/dev-tmp.sh"
work=$(mktemp -d "${TMPDIR:-/tmp}/eval-outputs-test.XXXXXX")
trap 'rm -rf "$work"' EXIT
db="$work/state.db"
fail() { printf 'test: %s\n' "$1" >&2; exit 1; }
check() { sqlite3 -readonly "$db" "$1"; }

create_old_schema() {
  sqlite3 "$db" <<'SQL'
CREATE TABLE users(id TEXT PRIMARY KEY);
INSERT INTO users(id) VALUES ('u1');
CREATE TABLE net_worth_threshold_outputs(user_id TEXT, projection_state_id TEXT, kind TEXT, instance_id TEXT, position INTEGER, name TEXT, status TEXT, diagnostics_json TEXT, built_revision INTEGER, has_deterministic INTEGER, has_probabilistic INTEGER, reached INTEGER, first_reached_date TEXT, prob_probability REAL, prob_p10_date TEXT, prob_median_date TEXT, prob_p90_date TEXT);
CREATE TABLE account_balance_outputs(user_id TEXT, projection_state_id TEXT, kind TEXT, instance_id TEXT, position INTEGER, name TEXT, status TEXT, diagnostics_json TEXT, built_revision INTEGER, has_deterministic INTEGER, has_probabilistic INTEGER, reached INTEGER, first_reached_date TEXT, prob_probability REAL, prob_p10_date TEXT, prob_median_date TEXT, prob_p90_date TEXT);
CREATE TABLE transaction_fulfillment_outputs(user_id TEXT, projection_state_id TEXT, kind TEXT, instance_id TEXT, position INTEGER, name TEXT, status TEXT, diagnostics_json TEXT, built_revision INTEGER, has_deterministic INTEGER, has_probabilistic INTEGER, requested_amount REAL, realized_amount REAL, unfulfilled_amount REAL, completion_rate REAL, first_underfulfilled_date TEXT, prob_run_count INTEGER, prob_fulfilled_count INTEGER, prob_full_probability REAL, prob_unfulfilled_p10 REAL, prob_unfulfilled_p25 REAL, prob_unfulfilled_p50 REAL, prob_unfulfilled_p75 REAL, prob_unfulfilled_p90 REAL);
CREATE TABLE cycle_fulfillment_outputs(user_id TEXT, projection_state_id TEXT, kind TEXT, instance_id TEXT, position INTEGER, name TEXT, status TEXT, diagnostics_json TEXT, built_revision INTEGER, has_deterministic INTEGER, has_probabilistic INTEGER, account_ids_json TEXT, statement_day INTEGER, budget REAL, cycle_start TEXT, cycle_end TEXT, window_start TEXT, days_total INTEGER, days_left INTEGER, recorded_spend REAL, scheduled_spend REAL, spent REAL, remaining REAL, within_budget INTEGER, shortfall REAL, prob_run_count INTEGER, prob_within_count INTEGER, prob_within_probability REAL, prob_spent_p10 REAL, prob_spent_p25 REAL, prob_spent_p50 REAL, prob_spent_p75 REAL, prob_spent_p90 REAL);
CREATE TABLE planned_purchases_outputs(user_id TEXT, projection_state_id TEXT, kind TEXT, instance_id TEXT, position INTEGER, name TEXT, status TEXT, diagnostics_json TEXT, built_revision INTEGER, has_deterministic INTEGER, has_probabilistic INTEGER, all_funded INTEGER, first_reached_date TEXT, purchases_json TEXT, prob_probability REAL, prob_p10_date TEXT, prob_median_date TEXT, prob_p90_date TEXT);
CREATE TABLE financial_independence_outputs(user_id TEXT, projection_state_id TEXT, kind TEXT, instance_id TEXT, position INTEGER, name TEXT, status TEXT, diagnostics_json TEXT, built_revision INTEGER, has_deterministic INTEGER, has_probabilistic INTEGER, first_coverage_date TEXT, first_self_sustaining_date TEXT, detail_json TEXT, prob_success REAL, prob_median_date TEXT, prob_self_sustaining_date TEXT, prob_self_sustaining_prob REAL);
CREATE TABLE whatif_outputs(user_id TEXT, projection_state_id TEXT, kind TEXT, instance_id TEXT, position INTEGER, name TEXT, status TEXT, diagnostics_json TEXT, built_revision INTEGER, has_deterministic INTEGER, has_probabilistic INTEGER, final_net_worth REAL, transaction_count INTEGER, first_unfulfilled_date TEXT, all_funded INTEGER, prob_full_probability REAL, prob_sample_count INTEGER);
SQL
}

seed_rows() {
  sqlite3 "$db" <<'SQL'
INSERT INTO net_worth_threshold_outputs VALUES ('u1','s','deterministic','t',0,'T','satisfied','[]',7,1,1,1,'2027-01-01',0.75,'2027-02-01','2027-03-01','2027-04-01');
INSERT INTO account_balance_outputs VALUES ('u1','s','stochastic','b',0,'B','not-satisfied','',8,1,0,0,NULL,NULL,NULL,NULL,NULL);
INSERT INTO transaction_fulfillment_outputs VALUES ('u1','s','deterministic','f',0,'F','satisfied','[]',9,1,1,100,80,20,0.8,'2027-05-01',3,2,0.66,1,2,3,4,5);
INSERT INTO cycle_fulfillment_outputs VALUES ('u1','s','deterministic','c',0,'C','satisfied','[]',10,1,1,'["card"]',19,500,'2027-01-01','2027-01-31','2026-12-20',31,5,400,100,300,50,1,25,4,3,0.75,1,2,3,4,5);
INSERT INTO planned_purchases_outputs VALUES ('u1','s','stochastic','p',0,'P','satisfied','[]',11,1,1,1,'2027-06-01','[{"purchaseId":"x"}]',0.5,'a','b','c');
INSERT INTO financial_independence_outputs VALUES ('u1','s','deterministic','i',0,'I','satisfied','[]',12,1,1,'2028-01-01','2028-02-01','{"milestones":{}}',0.9,'2028-03-01','2028-04-01',0.8);
INSERT INTO whatif_outputs VALUES ('u1','s','stochastic','w',0,'W','satisfied','[]',13,1,1,1000,5,'2027-07-01',1,0.9,400);
SQL
}

create_old_schema
seed_rows
before=$(sqlite3 -readonly "$db" "SELECT COUNT(*) || ':' || COALESCE(SUM(built_revision),0) FROM net_worth_threshold_outputs UNION ALL SELECT COUNT(*) || ':' || COALESCE(SUM(built_revision),0) FROM whatif_outputs;")

NET_WORTH_ESTIMATOR_DB="$db" "$script" > "$work/log" || { cat "$work/log" >&2; fail 'migration failed'; }
count=$(check 'SELECT COUNT(*) FROM evaluation_outputs;')
test "$count" -eq 7 || fail "expected 7 converted rows, got $count"

# Conversion correctness: payloads match the shapes the retired reader served.
test "$(check "SELECT deterministic_json FROM evaluation_outputs WHERE instance_id='t'")" = '{"reached":true,"firstReachedDate":"2027-01-01"}' || fail 'threshold deterministic mismatch'
test "$(check "SELECT probabilistic_json FROM evaluation_outputs WHERE instance_id='t'")" = '{"probability":0.75,"p10ReachedDate":"2027-02-01","medianReachedDate":"2027-03-01","p90ReachedDate":"2027-04-01"}' || fail 'threshold probabilistic mismatch'
test "$(check "SELECT deterministic_json FROM evaluation_outputs WHERE instance_id='b'")" = '{"reached":false,"firstReachedDate":null}' || fail 'balance deterministic mismatch'
test "$(check "SELECT probabilistic_json FROM evaluation_outputs WHERE instance_id='f'")" = '{"runCount":3,"fulfilledRunCount":2,"fullFulfillmentProbability":0.66,"unfulfilledAmountPercentiles":{"p10":1.0,"p25":2.0,"p50":3.0,"p75":4.0,"p90":5.0}}' || fail 'fulfillment probabilistic mismatch'
test "$(check "SELECT json_extract(deterministic_json,'$.withinBudget') FROM evaluation_outputs WHERE instance_id='c'")" = 1 || fail 'cycle boolean mismatch'
test "$(check "SELECT deterministic_json FROM evaluation_outputs WHERE instance_id='i'")" = '{"milestones":{}}' || fail 'FI detail mismatch'
test "$(check "SELECT probabilistic_json FROM evaluation_outputs WHERE instance_id='w'")" = '{"fullFundingProbability":0.9,"sampleCount":400}' || fail 'what-if probabilistic mismatch'
test "$(check "SELECT built_revision FROM evaluation_outputs WHERE instance_id='w'")" = 13 || fail 'revision mismatch'
test "$(check "SELECT diagnostics_json FROM evaluation_outputs WHERE instance_id='b'")" = '[]' || fail 'empty diagnostics mismatch'

# Idempotency: a retry keeps the same rows and does not rewrite legacy data.
NET_WORTH_ESTIMATOR_DB="$db" "$script" > "$work/log2" || { cat "$work/log2" >&2; fail 'retry failed'; }
test "$(check 'SELECT COUNT(*) FROM evaluation_outputs;')" -eq 7 || fail 'retry duplicated rows'
after=$(sqlite3 -readonly "$db" "SELECT COUNT(*) || ':' || COALESCE(SUM(built_revision),0) FROM net_worth_threshold_outputs UNION ALL SELECT COUNT(*) || ':' || COALESCE(SUM(built_revision),0) FROM whatif_outputs;")
test "$after" = "$before" || fail 'legacy rows changed'
ls -d "$db".eval-outputs-backup.* >/dev/null 2>&1 || fail 'no backup retained'

# Partial legacy shape fails closed and leaves the database alone.
db2="$work/partial.db"
sqlite3 "$db2" 'CREATE TABLE users(id TEXT PRIMARY KEY); CREATE TABLE net_worth_threshold_outputs(user_id TEXT);'
before_partial=$(sqlite3 -readonly "$db2" "SELECT COUNT(*) FROM sqlite_master WHERE type='table';")
if NET_WORTH_ESTIMATOR_DB="$db2" "$script" > "$work/partial.log" 2>&1; then
  fail 'partial legacy shape was accepted'
fi
after_partial=$(sqlite3 -readonly "$db2" "SELECT COUNT(*) FROM sqlite_master WHERE type='table';")
test "$after_partial" = "$before_partial" || fail 'partial failure changed the database'

# A fresh database with no legacy tables is a clean no-op.
db3="$work/fresh.db"
sqlite3 "$db3" "CREATE TABLE users(id TEXT PRIMARY KEY); CREATE TABLE evaluation_outputs(user_id TEXT, projection_state_id TEXT, kind TEXT, instance_id TEXT, position INTEGER, name TEXT, status TEXT, diagnostics_json TEXT, built_revision INTEGER, deterministic_json TEXT, probabilistic_json TEXT, PRIMARY KEY(user_id, projection_state_id, kind, instance_id));"
NET_WORTH_ESTIMATOR_DB="$db3" "$script" > "$work/fresh.log" || { cat "$work/fresh.log" >&2; fail 'fresh no-op failed'; }
test "$(sqlite3 -readonly "$db3" 'SELECT COUNT(*) FROM evaluation_outputs;')" -eq 0 || fail 'fresh no-op wrote rows'

printf 'test: all evaluation-output migration checks passed\n'
