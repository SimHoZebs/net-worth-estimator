import assert from "node:assert/strict";
import { createHash } from "node:crypto";
import { mkdir, mkdtemp, readFile, rm, stat, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import { delimiter, join } from "node:path";
import test from "node:test";
import { FINANCIAL_PROFILES_DDL, backups, migrate, migrateScript, profileOf, rows, run, sha256File, sqlite, tools } from "./migration-test-fixture.mjs";

const readJSON = async (path) => JSON.parse(await readFile(new URL(path, import.meta.url), "utf8"));

const migrateFails = async (db, extraEnv) => {
  const error = await migrate(db, extraEnv).then(
    () => null,
    (failure) => failure,
  );
  assert.ok(error, `migration unexpectedly succeeded for ${db}`);
  return error;
};

const DAY_CLOSE_0310 = 1773187199; // 2026-03-10 23:59:59 UTC
const DAY_CLOSE_0311 = 1773273599; // 2026-03-11 23:59:59 UTC

// Full current base from this image's setupdb, with one owner user.
async function fullBase(directory, name = "application.db") {
  const db = join(directory, name);
  await run(join(tools, "setupdb"), ["--db", db, "--issuer", "https://fixture.invalid", "--subject", "owner"]);
  const owner = await rows(db, "SELECT id FROM users;");
  return { db, owner };
}

// Remove the additive unified projection schema, modelling a source from
// before that release. Columns are dropped only when present.
async function removeProjection(db) {
  const provider = await rows(db, "SELECT COUNT(*) FROM pragma_table_info('checkpoints') WHERE name='provider';");
  const transactionCols = Number(await rows(db, "SELECT COUNT(*) FROM pragma_table_info('transactions') WHERE name IN ('projection_slice_id','event_json','applied_amount','outcome');"));
  const drops = [
    "DROP INDEX IF EXISTS transactions_projection_slice;",
    "DROP INDEX IF EXISTS projection_slices_state;",
    "DROP INDEX IF EXISTS monte_carlo_statistics_slice;",
    "DROP TABLE IF EXISTS evaluation_outputs;",
    "DROP TABLE IF EXISTS projection_events;",
    "DROP TABLE IF EXISTS projection_results;",
    "DROP TABLE IF EXISTS monte_carlo_statistics;",
    "DROP TABLE IF EXISTS projection_rows;",
    "DROP TABLE IF EXISTS projection_slices;",
    "DROP TABLE IF EXISTS projection_states;",
    "DROP TABLE IF EXISTS provider_connections;",
  ];
  if (transactionCols > 0) {
    drops.push(
      "ALTER TABLE transactions DROP COLUMN projection_slice_id;",
      "ALTER TABLE transactions DROP COLUMN event_json;",
      "ALTER TABLE transactions DROP COLUMN applied_amount;",
      "ALTER TABLE transactions DROP COLUMN outcome;",
    );
  }
  if (provider === "1") drops.push("ALTER TABLE checkpoints DROP COLUMN provider;");
  await sqlite(db, drops.join("\n"));
}

// Rebuild the flat cache into the supported legacy slice-partitioned shape.
// Canonical rows stay put; only derived projection shape changes.
async function toLegacyProjection(db) {
  await sqlite(db, `PRAGMA foreign_keys=OFF;
    BEGIN IMMEDIATE;
    DROP TABLE projection_results;
    DROP TABLE projection_events;
    CREATE TABLE projection_states_legacy (
      user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
      id TEXT NOT NULL,
      scope_id TEXT NOT NULL,
      revision INTEGER NOT NULL DEFAULT 0,
      published_revision INTEGER NOT NULL DEFAULT 0,
      dirty_from INTEGER NOT NULL DEFAULT 0,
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
    INSERT INTO projection_states_legacy SELECT user_id, id, scope_id, revision, published_revision, 0, projection_start, horizon_end, calendar_timezone, engine_version, trial_count, stochastic_seed, det_evaluations_json, stoch_evaluations_json FROM projection_states;
    DROP TABLE projection_states;
    ALTER TABLE projection_states_legacy RENAME TO projection_states;
    CREATE TABLE projection_slices (
      user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
      id TEXT NOT NULL,
      projection_state_id TEXT NOT NULL,
      from_at INTEGER NOT NULL,
      to_at INTEGER NOT NULL,
      built_revision INTEGER NOT NULL DEFAULT 0,
      status TEXT NOT NULL DEFAULT '',
      PRIMARY KEY(user_id, id)
    );
    CREATE INDEX projection_slices_state ON projection_slices(user_id, projection_state_id, from_at);
    CREATE TABLE projection_rows (
      user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
      projection_slice_id TEXT NOT NULL,
      date TEXT NOT NULL,
      payload TEXT NOT NULL,
      PRIMARY KEY(user_id, projection_slice_id, date)
    );
    DROP TABLE monte_carlo_statistics;
    CREATE TABLE monte_carlo_statistics (
      user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
      id TEXT NOT NULL,
      projection_slice_id TEXT NOT NULL,
      account_id TEXT NOT NULL,
      as_of_at TEXT NOT NULL,
      p10 REAL NOT NULL DEFAULT 0,
      p25 REAL NOT NULL DEFAULT 0,
      p50 REAL NOT NULL DEFAULT 0,
      p75 REAL NOT NULL DEFAULT 0,
      p90 REAL NOT NULL DEFAULT 0,
      PRIMARY KEY(user_id, id)
    );
    CREATE INDEX monte_carlo_statistics_slice ON monte_carlo_statistics(user_id, projection_slice_id, account_id, as_of_at);
    ALTER TABLE transactions ADD COLUMN projection_slice_id TEXT;
    ALTER TABLE transactions ADD COLUMN event_json TEXT;
    ALTER TABLE transactions ADD COLUMN applied_amount REAL;
    ALTER TABLE transactions ADD COLUMN outcome TEXT;
    CREATE INDEX transactions_projection_slice ON transactions(user_id, projection_slice_id);
    COMMIT;
    PRAGMA foreign_keys=ON;`);
}

// Rebuild checkpoints into the exact deployed date-only shape (date 4th),
// keeping the readable fields. With strip=false the Analysis schema stays,
// modelling an already-Analysis date source.
async function toLegacyCheckpoints(db, stripAnalysis = true) {
  const analysis = stripAnalysis ? `DROP TRIGGER IF EXISTS analysis_transaction_lifecycle;
    DROP TRIGGER IF EXISTS analysis_transaction_sim_lifecycle;
    DROP TRIGGER IF EXISTS analysis_facts_insert;
    DROP TRIGGER IF EXISTS analysis_facts_update;
    DROP TRIGGER IF EXISTS analysis_facts_delete;
    DROP TABLE IF EXISTS analysis_transfer_link_members; DROP TABLE IF EXISTS analysis_transfer_links;
    DROP TABLE IF EXISTS analysis_feedback; DROP TABLE IF EXISTS analysis_findings;
    DROP TABLE IF EXISTS analysis_runs; DROP TABLE IF EXISTS transaction_source_facts;
    DROP TABLE IF EXISTS analysis_inputs; DROP TABLE IF EXISTS analysis_promotions;
    DROP TABLE IF EXISTS analysis_fact_dirty; DROP TABLE IF EXISTS analysis_payment_streams;
    DELETE FROM schema_migrations WHERE name IN ('transaction-analysis-v1','analysis-feedback-v1','analysis-transfer-links-v1');` : "";
  await sqlite(db, `${analysis}
    DROP TABLE checkpoints;
    CREATE TABLE checkpoints(user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE, id INTEGER NOT NULL, position INTEGER NOT NULL, date TEXT NOT NULL, model_account_id TEXT NOT NULL, balance REAL NOT NULL, source TEXT NOT NULL DEFAULT 'user', PRIMARY KEY(user_id, id), UNIQUE(user_id, model_account_id, date));`);
  await removeProjection(db);
}

async function seedBankRows(db, owner, extraUser) {
  await sqlite(db, `INSERT INTO accounts(user_id, id, position, name, kind, enabled) VALUES
    ('${owner}', 'checking', 0, 'Checking', 'cash', 1),
    ('${extraUser}', 'checking', 0, 'Checking', 'cash', 1);`);
  await sqlite(db, `INSERT INTO checkpoints(user_id, id, position, date, model_account_id, balance, source) VALUES
    ('${owner}', 1, 0, '2026-03-10', 'checking', 100, 'user'),
    ('${extraUser}', 1, 0, '2026-03-10', 'checking', 300, 'banksync'),
    ('${owner}', 3, 2, '2026-03-11', 'checking', 150, 'user');`);
  await sqlite(db, `INSERT INTO transactions(user_id, id, name, source_account_id, destination_account_ids, amount_resolution_json, posted_time, transaction_time, source, pending, void) VALUES
    ('${owner}', 'settled-a', 'Groceries', 'checking', 'null', '{}', 1773140400, 1773129600, 'banksync', 0, 0),
    ('${owner}', 'pending-a', 'Hold', 'checking', 'null', '{}', 1773140400, 1773129600, 'banksync', 1, 0),
    ('${owner}', 'void-a', 'Vanished', 'checking', 'null', '{}', 1773140400, 1773129600, 'banksync', 0, 1),
    ('${owner}', 'manual-a', 'Owner', 'checking', 'null', '{}', 1773140400, 1773129600, 'user', 0, 0),
    ('${extraUser}', 'settled-b', 'Fuel', 'checking', 'null', '{}', 1773140400, 1773129600, 'banksync', 0, 0);`);
  await sqlite(db, `INSERT INTO transaction_sim(user_id, transaction_id, position, enabled, execution_order) VALUES
    ('${owner}', 'settled-a', 0, 0, 1),
    ('${owner}', 'pending-a', 1, 0, 2),
    ('${owner}', 'void-a', 2, 0, 3),
    ('${owner}', 'manual-a', 3, 0, 4),
    ('${extraUser}', 'settled-b', 0, 0, 1);`);
  await sqlite(db, `INSERT INTO transaction_sync_keys(user_id, provider, bridge_account_id, bank_transaction_id, transaction_id) VALUES
    ('${owner}', 'simplefin', 'bridge-checking', 'tx1', 'settled-a'),
    ('${extraUser}', 'simplefin', 'bridge-checking', 'tx2', 'settled-b');`);
  await sqlite(db, `INSERT INTO blob_objects(key,state,expires_at) VALUES ('receipt-blob','live',0);
    INSERT INTO blob_data(key,data) VALUES ('receipt-blob',X'000102FF');
    INSERT INTO receipts(user_id,id,transaction_id,digest,size,blob_key,revision,payload) VALUES ('${owner}','receipt-1','settled-a','synthetic-digest',4,'receipt-blob',3,'{"privateNote":"retained synthetic attachment"}');
    `);
}

const privateAttachments = (db) => rows(db, `SELECT user_id,id,transaction_id,digest,size,blob_key,revision,payload FROM receipts ORDER BY user_id,id;
  SELECT key,state,expires_at FROM blob_objects ORDER BY key;
  SELECT key,hex(data) FROM blob_data ORDER BY key;`);

// Remove the objects that strict setup now requires, modelling a source from
// before the category, Gmail, and email-receipt schema became mandatory.
async function stripCurrentObjects(db) {
  await sqlite(db, `DROP TABLE IF EXISTS transaction_categories;
    DROP TABLE IF EXISTS category_scan_progress;
    DROP TABLE IF EXISTS category_evaluations;
    DROP TABLE IF EXISTS category_feedback;
    DROP INDEX IF EXISTS transactions_category_scan;
    DROP TRIGGER IF EXISTS category_evaluations_facts_insert;
    DROP TRIGGER IF EXISTS category_evaluations_facts_update;
    DROP TRIGGER IF EXISTS category_evaluations_facts_delete;
    DROP TRIGGER IF EXISTS category_evaluations_transaction_update;
    DROP TABLE IF EXISTS gmail_credentials;
    DROP TABLE IF EXISTS email_receipts;`);
}

const currentObjectSnapshot = (db) => rows(db, `SELECT name, tbl_name, sql FROM sqlite_master WHERE type = 'table' AND name IN ('transaction_categories','category_scan_progress','category_evaluations','category_feedback','gmail_credentials','email_receipts') ORDER BY name;
  SELECT name, tbl_name, sql FROM sqlite_master WHERE type = 'index' AND name IN ('transactions_category_scan','category_evaluations_retry','category_feedback_user_txn') ORDER BY name;
  SELECT name, tbl_name, sql FROM sqlite_master WHERE type = 'trigger' AND name IN ('category_evaluations_facts_insert','category_evaluations_facts_update','category_evaluations_facts_delete','category_evaluations_transaction_update') ORDER BY name;`);

const currentObjectRows = (db) => rows(db, `SELECT user_id, transaction_id, category, source, producer, updated_at FROM transaction_categories ORDER BY 1, 2;
  SELECT user_id, posted_time, transaction_id, updated_at FROM category_scan_progress ORDER BY 1, 2;
  SELECT user_id, transaction_id, evidence_hash, classifier_version, outcome, attempts, next_attempt_at, problem_code, evaluated_at FROM category_evaluations ORDER BY 1, 2;
  SELECT user_id, seq, transaction_id, action, category, name, direction, facts_json, created_at FROM category_feedback ORDER BY 1, 2;
  SELECT user_id, id, refresh_token, access_token, access_expiry, email_address, scopes, connected_at, pending_state, pending_at, lookback_days, last_history_id, last_scan_at FROM gmail_credentials ORDER BY 1, 2;
  SELECT user_id, id, gmail_message_id, thread_id, from_address, subject, message_date, verdict, merchant, receipt_date, amount_text, amount_cents, currency, reference, confidence, diagnostics_json, producer, producer_version, status, correction_json, scanned_at FROM email_receipts ORDER BY 1, 2;`);

// Model the pre-profile and already-current financial profile shapes,
// whatever this image's setupdb already provisions.
async function dropFinancialProfiles(db) {
  await sqlite(db, "DROP TABLE IF EXISTS financial_profiles;");
}

async function createFinancialProfiles(db) {
  await sqlite(db, FINANCIAL_PROFILES_DDL);
}

// Model the pre-conversion marker state, whatever this image's setupdb
// already provisions: legacy fixtures delete it, current ones insert it.
async function dropFinancialProfileMarker(db) {
  await sqlite(db, "DELETE FROM schema_migrations WHERE name = 'financial-profile-v1';");
}

async function addFinancialProfileMarker(db) {
  await sqlite(db, "INSERT OR IGNORE INTO schema_migrations(name) VALUES ('financial-profile-v1');");
}

const financialProfileMarkerCount = (db) =>
  rows(db, "SELECT COUNT(*) FROM schema_migrations WHERE name = 'financial-profile-v1';");

async function secondUser(db) {
  await sqlite(db, "INSERT INTO users(id, issuer, subject) VALUES ('user:b', 'https://fixture.invalid', 'guest');");
  return "user:b";
}

async function seedAnalysisChain(db, owner) {
  await sqlite(db, `INSERT INTO transaction_source_facts(user_id, transaction_id, facts_json) VALUES ('${owner}', 'settled-a', '{"bridge":"facts"}');`);
  // The facts trigger already seeds this user's inputs row; set the revision.
  await sqlite(db, `UPDATE analysis_inputs SET revision = 3 WHERE user_id = '${owner}';`);
  await sqlite(db, `INSERT INTO analysis_runs(user_id, id, type, version, input_revision, state, started_at, completed_at, lease_until, problem)
    VALUES ('${owner}', 'run-1', 'bnpl', 'v1', 3, 'complete', 100, 200, 0, '');`);
  await sqlite(db, `INSERT INTO analysis_findings(user_id, id, analysis_type, transaction_id, kind, detection_json, run_id, first_detected_at, last_checked_at, status, dismissed, review_json, feedback_revision)
    VALUES ('${owner}', 'f-1', 'bnpl', 'settled-a', 'bnpl', '{}', 'run-1', 100, 150, 'active', 0, 'null', 0);`);
  await sqlite(db, `INSERT INTO analysis_feedback(user_id, id, request_id, finding_id, run_id, created_at, payload_json)
    VALUES ('${owner}', 'fb-1', 'req-1', 'f-1', 'run-1', 160, '{"verdict":"confirm"}');`);
}

async function seedLegacyBankRow(db, owner) {
  await sqlite(db, `INSERT INTO accounts(user_id,id,position,name,kind,enabled) VALUES ('${owner}','checking',0,'Checking','cash',1);
    INSERT INTO checkpoints(user_id,id,position,model_account_id,balance,source,provider,observed_at)
      VALUES ('${owner}',1,0,'checking',100,'simplefin','simplefin',1773187199);
    INSERT INTO transactions(user_id,id,name,source_account_id,destination_account_ids,amount_resolution_json,posted_time,transaction_time,source,pending,void)
      VALUES ('${owner}','settled-legacy','Groceries','checking','null','{}',1773140400,1773129600,'simplefin',0,0);
    INSERT INTO transaction_sim(user_id,transaction_id,position,enabled,execution_order)
      VALUES ('${owner}','settled-legacy',0,1,0);`);
}

async function seedRetiredOutputColumns(db, owner) {
  await sqlite(db, `ALTER TABLE analysis_runs ADD COLUMN input_json TEXT NOT NULL DEFAULT '{"legacy":true}';
    ALTER TABLE monte_carlo_statistics ADD COLUMN sample_count INTEGER NOT NULL DEFAULT 400;
    ALTER TABLE monte_carlo_statistics ADD COLUMN mean REAL NOT NULL DEFAULT 0;
    ALTER TABLE monte_carlo_statistics ADD COLUMN median REAL NOT NULL DEFAULT 0;
    ALTER TABLE monte_carlo_statistics ADD COLUMN std_dev REAL NOT NULL DEFAULT 0;
    ALTER TABLE monte_carlo_statistics ADD COLUMN probability_below_zero REAL NOT NULL DEFAULT 0;
    INSERT INTO analysis_runs(user_id,id,type,version,input_revision,state,started_at,completed_at,lease_until,problem,input_json)
      VALUES ('${owner}','legacy-run','bnpl','v1',1,'complete',100,200,0,'','{"discarded":"snapshot"}');
    INSERT INTO monte_carlo_statistics(user_id,projection_state_id,account_id,as_of_at,p10,p25,p50,p75,p90,sample_count,mean,median,std_dev,probability_below_zero)
      VALUES ('${owner}','state-1','','2026-03-10',90,95,100,105,110,400,100,100,5,0.1);`);
}

const analysisSnapshot = async (db) => rows(db, `SELECT user_id, transaction_id, facts_json FROM transaction_source_facts ORDER BY 1, 2;
  SELECT user_id, revision FROM analysis_inputs ORDER BY 1;
  SELECT user_id, id, type, version, input_revision, state, started_at, completed_at, lease_until, problem FROM analysis_runs ORDER BY 1, 2;
  SELECT user_id, id, analysis_type, transaction_id, kind, detection_json, run_id, first_detected_at, last_checked_at, status, dismissed, review_json, feedback_revision FROM analysis_findings ORDER BY 1, 2;
  SELECT user_id, id, request_id, finding_id, run_id, created_at, payload_json FROM analysis_feedback ORDER BY 1, 2;
  SELECT user_id, pattern_key, rule_id, created_at FROM analysis_promotions ORDER BY 1, 2;`);

test("one-time audit-table removal preserves all current data and the backup", async (t) => {
  const directory = await mkdtemp(join(tmpdir(), "waypoint-migration-audit-"));
  t.after(() => rm(directory, { recursive: true, force: true }));
  const { db, owner } = await fullBase(directory);
  await sqlite(db, `INSERT INTO accounts(user_id,id,position,name,kind,enabled) VALUES ('${owner}','checking',0,'Checking','cash',1);
    INSERT INTO sessions VALUES('session',X'0102',999);`);
  await sqlite(db, `INSERT INTO account_displays(user_id,account_id,display_json) VALUES ('${owner}','checking','{"name":"Checking","components":[{"accountId":"checking","role":"primary"}],"interestScheduleId":"","paymentScheduleId":""}');`);
  const expected = (await sqlite(db, ".dump")).stdout;
  await sqlite(db, `CREATE TABLE transaction_id_migrations(user_id TEXT NOT NULL, old_id TEXT NOT NULL, new_id TEXT NOT NULL, PRIMARY KEY(user_id,old_id));
    INSERT INTO transaction_id_migrations VALUES ('${owner}','opening','01900000-0000-7000-8000-000000000001');`);

  await migrate(db);

  // The stored revision counter is derived state: conversion writes bump it
  // through its triggers, so its row is normalized out of the preservation
  // comparison and checked separately below.
  const withoutRevisionCounters = (dump) => dump.replace(/^INSERT INTO model_revisions VALUES.*;\n/gm, "");
  assert.equal(withoutRevisionCounters((await sqlite(db, ".dump")).stdout), withoutRevisionCounters(expected));
  assert.match(await rows(db, "SELECT revision FROM model_revisions;"), /^[0-9]+$/);
  const saved = await backups(directory);
  assert.equal(saved.length, 1);
  assert.equal(await rows(join(directory, saved[0], "before.db"), "SELECT count(*) FROM transaction_id_migrations;"), "1");
  const completed = await sha256File(db);
  await migrate(db);
  assert.equal(await sha256File(db), completed);
  assert.deepEqual(await backups(directory), saved);
});

test("shared candidate cleanup normalizes bank sources and drops retired output columns safely", async (t) => {
  const directory = await mkdtemp(join(tmpdir(), "waypoint-migration-retired-outputs-"));
  t.after(() => rm(directory, { recursive: true, force: true }));
  const { db, owner } = await fullBase(directory);
  await seedLegacyBankRow(db, owner);
  await seedRetiredOutputColumns(db, owner);
  const originalHash = await sha256File(db);
  const retainedRuns = "SELECT user_id,id,type,version,input_revision,state,started_at,completed_at,lease_until,problem FROM analysis_runs;";
  const retainedStats = "SELECT user_id,projection_state_id,account_id,as_of_at,p10,p25,p50,p75,p90 FROM monte_carlo_statistics;";
  const runsBefore = await rows(db, retainedRuns);
  const statsBefore = await rows(db, retainedStats);

  const result = await migrate(db);

  assert.match(result.stdout, /Normalized 2 legacy bank source value\(s\) to banksync/);
  assert.equal(await rows(db, "SELECT source,provider FROM checkpoints;"), "banksync|simplefin");
  assert.equal(await rows(db, "SELECT source FROM transactions;"), "banksync");
  assert.equal(await rows(db, "SELECT COUNT(*) FROM pragma_table_info('analysis_runs') WHERE name='input_json';"), "0");
  assert.equal(await rows(db, "SELECT COUNT(*) FROM pragma_table_info('monte_carlo_statistics') WHERE name IN ('sample_count','mean','median','std_dev','probability_below_zero');"), "0");
  assert.equal(await rows(db, retainedRuns), runsBefore);
  assert.equal(await rows(db, retainedStats), statsBefore);
  assert.equal(await rows(db, "PRAGMA integrity_check;"), "ok");
  assert.equal(await rows(db, "SELECT COUNT(*) FROM pragma_foreign_key_check;"), "0");
  assert.notEqual(await sha256File(db), originalHash);
  const saved = await backups(directory);
  assert.equal(saved.length, 1);
  const backup = join(directory, saved[0], "before.db");
  assert.equal(await rows(backup, "SELECT source FROM checkpoints; SELECT source FROM transactions;"), "simplefin\nsimplefin");
  assert.equal(await rows(backup, "SELECT COUNT(*) FROM pragma_table_info('analysis_runs') WHERE name='input_json';"), "1");
  assert.equal(await rows(backup, "SELECT COUNT(*) FROM pragma_table_info('monte_carlo_statistics') WHERE name IN ('sample_count','mean','median','std_dev','probability_below_zero');"), "5");

  const completedHash = await sha256File(db);
  const repeat = await migrate(db);
  assert.match(repeat.stdout, /verified, nothing to do/);
  assert.equal(await sha256File(db), completedHash);
  assert.deepEqual(await backups(directory), saved);
});

test("partial retired Monte Carlo columns fail before backup with the original unchanged", async (t) => {
  const directory = await mkdtemp(join(tmpdir(), "waypoint-migration-mc-partial-"));
  t.after(() => rm(directory, { recursive: true, force: true }));
  const { db } = await fullBase(directory);
  await sqlite(db, "ALTER TABLE monte_carlo_statistics ADD COLUMN sample_count INTEGER NOT NULL DEFAULT 400;");
  const before = await sha256File(db);
  const error = await migrateFails(db);
  assert.match(error.stderr, /Partial retired Monte Carlo summary column group/);
  assert.equal(await sha256File(db), before);
  assert.deepEqual(await backups(directory), []);
});

test("flagless range statistics gain the historical flag and rebuild", async (t) => {
  const directory = await mkdtemp(join(tmpdir(), "waypoint-migration-mc-historical-"));
  t.after(() => rm(directory, { recursive: true, force: true }));
  const { db, owner } = await fullBase(directory);
  await sqlite(db, `ALTER TABLE monte_carlo_statistics DROP COLUMN is_historical;
    INSERT INTO monte_carlo_statistics(user_id,projection_state_id,account_id,as_of_at,p10,p25,p50,p75,p90)
      VALUES ('${owner}','default','','2026-06-01T00:00:00Z',90,95,100,105,110);`);

  const result = await migrate(db);
  assert.match(result.stdout, /Provisioned the range statistics historical flag/);

  assert.equal(await rows(db, "SELECT COUNT(*) FROM pragma_table_info('monte_carlo_statistics') WHERE name='is_historical';"), "1");
  assert.equal(await rows(db, "SELECT COUNT(*) FROM monte_carlo_statistics;"), "0");
  assert.equal(await rows(db, "PRAGMA integrity_check;"), "ok");
  assert.equal(await rows(db, "SELECT COUNT(*) FROM pragma_foreign_key_check;"), "0");

  const completedHash = await sha256File(db);
  const saved = await backups(directory);
  const repeat = await migrate(db);
  assert.match(repeat.stdout, /verified, nothing to do/);
  assert.equal(await sha256File(db), completedHash);
  assert.deepEqual(await backups(directory), saved);
});

test("candidate analysis-column drop failure retains the original and verified backup", async (t) => {
  const directory = await mkdtemp(join(tmpdir(), "waypoint-migration-input-json-failure-"));
  t.after(() => rm(directory, { recursive: true, force: true }));
  const { db } = await fullBase(directory);
  await sqlite(db, `ALTER TABLE analysis_runs ADD COLUMN input_json TEXT NOT NULL DEFAULT '{}';
    CREATE INDEX analysis_runs_legacy_input ON analysis_runs(input_json);`);
  const before = await sha256File(db);
  const error = await migrateFails(db);
  assert.match(error.stderr, /Candidate analysis_runs\.input_json drop failed/);
  assert.equal(await sha256File(db), before);
  assert.equal(await rows(db, "SELECT COUNT(*) FROM pragma_table_info('analysis_runs') WHERE name='input_json';"), "1");
  const saved = await backups(directory);
  assert.equal(saved.length, 1);
  assert.equal(await rows(join(directory, saved[0], "before.db"), "SELECT COUNT(*) FROM pragma_table_info('analysis_runs') WHERE name='input_json';"), "1");
});

test("candidate bank-source failure retains the original and verified backup", async (t) => {
  const directory = await mkdtemp(join(tmpdir(), "waypoint-migration-bank-source-failure-"));
  t.after(() => rm(directory, { recursive: true, force: true }));
  const { db, owner } = await fullBase(directory);
  await seedLegacyBankRow(db, owner);
  await sqlite(db, `CREATE TRIGGER reject_legacy_bank_source BEFORE UPDATE OF source ON transactions
    WHEN OLD.source = 'simplefin' BEGIN SELECT RAISE(ABORT, 'fixture rejects source normalization'); END;`);
  const before = await sha256File(db);
  const error = await migrateFails(db);
  assert.match(error.stderr, /Candidate bank source normalization failed/);
  assert.equal(await sha256File(db), before);
  assert.equal(await rows(db, "SELECT source FROM transactions;"), "simplefin");
  assert.equal((await backups(directory)).length, 1);
});

test("legacy date checkpoints convert and Analysis provisions on a full base", async (t) => {
  const directory = await mkdtemp(join(tmpdir(), "waypoint-migration-convert-"));
  t.after(() => rm(directory, { recursive: true, force: true }));
  const { db, owner } = await fullBase(directory);
  const guest = await secondUser(db);
  await toLegacyCheckpoints(db);
  await seedBankRows(db, owner, guest);
  const metaBefore = await rows(db, "SELECT id, issuer, subject FROM users ORDER BY id; SELECT * FROM model_metadata;");
  const keysBefore = await rows(db, "SELECT user_id, provider, bridge_account_id, bank_transaction_id, transaction_id FROM transaction_sync_keys ORDER BY 1, 2, 3, 4;");
  const keysBeforeNonKey = await rows(db, "SELECT user_id, provider, bank_transaction_id, transaction_id FROM transaction_sync_keys ORDER BY 1, 2, 3, 4;");
  const attachmentsBefore = await privateAttachments(db);

  const result = await migrate(db);
  assert.match(result.stdout, /Converted legacy checkpoints/);

  assert.equal(await rows(db, "SELECT observed_at FROM checkpoints WHERE user_id = 'user:b';"), `${DAY_CLOSE_0310}`);
  assert.deepEqual((await rows(db, "SELECT user_id, id, position, model_account_id, balance, source, observed_at FROM checkpoints ORDER BY user_id, id;")).split("\n"), [
    `user:b|1|0|checking|300.0|banksync|${DAY_CLOSE_0310}`,
    `${owner}|1|0|checking|100.0|user|${DAY_CLOSE_0310}`,
    `${owner}|3|2|checking|150.0|user|${DAY_CLOSE_0311}`,
  ]);
  assert.deepEqual((await rows(db, "SELECT p.user_id || '/' || p.id, s.enabled || '/' || p.transaction_time FROM transactions p JOIN transaction_sim s ON s.user_id=p.user_id AND s.transaction_id=p.id ORDER BY 1;")).split("\n"), [
    `user:b/settled-b|1/1773140400`,
    `${owner}/manual-a|0/1773129600`,
    `${owner}/pending-a|0/1773129600`,
    `${owner}/settled-a|1/1773140400`,
    `${owner}/void-a|0/1773129600`,
  ]);
  assert.equal(await rows(db, "SELECT user_id, provider, bank_transaction_id, transaction_id FROM transaction_sync_keys ORDER BY 1, 2, 3, 4;"), keysBeforeNonKey);
  for (const key of (await rows(db, "SELECT bridge_account_id FROM transaction_sync_keys;")).split("\n")) {
    assert.match(key, /^sf2\./);
  }
  assert.notEqual(await rows(db, "SELECT user_id, provider, bridge_account_id, bank_transaction_id, transaction_id FROM transaction_sync_keys ORDER BY 1, 2, 3, 4;"), keysBefore);
  assert.equal(await privateAttachments(db), attachmentsBefore);
  assert.equal(await rows(db, "SELECT id, issuer, subject FROM users ORDER BY id; SELECT * FROM model_metadata;"), metaBefore);
  assert.equal(await rows(db, "PRAGMA integrity_check;"), "ok");
  assert.equal(await rows(db, "SELECT COUNT(*) FROM pragma_foreign_key_check;"), "0");
  assert.equal(await rows(db, "SELECT COUNT(*) FROM analysis_feedback;"), "0");
  assert.equal(await rows(db, "SELECT COUNT(*) FROM schema_migrations WHERE name IN ('transaction-analysis-v1','analysis-feedback-v1','analysis-transfer-links-v1');"), "3");

  const names = await backups(directory);
  assert.equal(names.length, 1);
  const backup = join(directory, names[0], "before.db");
  assert.equal((await stat(backup)).mode & 0o077, 0);
  assert.equal(await privateAttachments(backup), attachmentsBefore);
});

test("already-Analysis date source converts with byte-identical Analysis rows", async (t) => {
  const directory = await mkdtemp(join(tmpdir(), "waypoint-migration-analyzed-"));
  t.after(() => rm(directory, { recursive: true, force: true }));
  const { db, owner } = await fullBase(directory);
  const guest = await secondUser(db);
  await toLegacyCheckpoints(db, false);
  await seedBankRows(db, owner, guest);
  await seedAnalysisChain(db, owner);
  const analysisBefore = await analysisSnapshot(db);

  await migrate(db);

  assert.equal(await rows(db, "SELECT observed_at FROM checkpoints ORDER BY user_id, id LIMIT 1;"), `${DAY_CLOSE_0310}`);
  assert.equal(await rows(db, "SELECT s.enabled, p.transaction_time FROM transactions p JOIN transaction_sim s ON s.user_id=p.user_id AND s.transaction_id=p.id WHERE p.id = 'settled-a';"), "1|1773140400");
  assert.equal(await analysisSnapshot(db), analysisBefore);
  assert.equal(await rows(db, "PRAGMA integrity_check;"), "ok");
  assert.equal(await rows(db, "SELECT COUNT(*) FROM pragma_foreign_key_check;"), "0");
});

test("pre-promotion Analysis source gains only the empty promotion and transfer link tables", async (t) => {
  const directory = await mkdtemp(join(tmpdir(), "waypoint-migration-promotions-"));
  t.after(() => rm(directory, { recursive: true, force: true }));
  const { db, owner } = await fullBase(directory);
  await sqlite(db, `DROP TABLE analysis_transfer_link_members; DROP TABLE analysis_transfer_links; DROP TABLE analysis_promotions;
    DELETE FROM schema_migrations WHERE name = 'analysis-transfer-links-v1';`);
  await sqlite(db, `INSERT INTO accounts(user_id,id,position,name,kind,enabled) VALUES ('${owner}','checking',0,'Checking','cash',1);`);
  await sqlite(db, `INSERT INTO checkpoints(user_id,id,position,model_account_id,balance,source,observed_at) VALUES ('${owner}',1,0,'checking',100,'user',${DAY_CLOSE_0310});`);
  await sqlite(db, `INSERT INTO transactions(user_id,id,name,source_account_id,destination_account_ids,amount_resolution_json,posted_time,transaction_time,source,pending,void) VALUES ('${owner}','settled-a','Grocer','checking','null','{}',1773140400,1773129600,'banksync',0,0);`);
  await sqlite(db, `INSERT INTO transaction_sim(user_id,transaction_id,position,enabled,execution_order) VALUES ('${owner}','settled-a',0,1,0);`);
  await sqlite(db, `INSERT INTO entity_ids(user_id,id,kind) VALUES ('${owner}','settled-a','transaction');`);
  await seedAnalysisChain(db, owner);
  const fiveTableSnapshot = `SELECT user_id, transaction_id, facts_json FROM transaction_source_facts ORDER BY 1, 2;
    SELECT user_id, revision FROM analysis_inputs ORDER BY 1;
    SELECT user_id, id, type, version, input_revision, state, started_at, completed_at, lease_until, problem FROM analysis_runs ORDER BY 1, 2;
    SELECT user_id, id, analysis_type, transaction_id, kind, detection_json, run_id, first_detected_at, last_checked_at, status, dismissed, review_json, feedback_revision FROM analysis_findings ORDER BY 1, 2;
    SELECT user_id, id, request_id, finding_id, run_id, created_at, payload_json FROM analysis_feedback ORDER BY 1, 2;`;
  const analysisBefore = await rows(db, fiveTableSnapshot);

  await migrate(db);

  assert.equal(await rows(db, fiveTableSnapshot), analysisBefore);
  assert.equal(await rows(db, "SELECT COUNT(*) FROM analysis_promotions;"), "0");
  assert.equal(await rows(db, "SELECT COUNT(*) FROM analysis_transfer_links; SELECT COUNT(*) FROM analysis_transfer_link_members;"), "0\n0");
  assert.equal(await rows(db, "PRAGMA integrity_check;"), "ok");
  assert.equal(await rows(db, "SELECT COUNT(*) FROM pragma_foreign_key_check;"), "0");

  const backupsBefore = await backups(directory);
  const result = await migrate(db);
  assert.match(result.stdout, /verified, nothing to do/);
  assert.deepEqual(await backups(directory), backupsBefore);
  assert.equal(await analysisSnapshot(db), analysisBefore);
});

test("old four-column promotions gain merchant_key and keep their rows", async (t) => {
  const directory = await mkdtemp(join(tmpdir(), "waypoint-migration-merchant-key-"));
  t.after(() => rm(directory, { recursive: true, force: true }));
  const { db, owner } = await fullBase(directory);
  // Model the deployed table that predates merchant_key. Assert the DROP so
  // the fixture really starts with the old four columns on this SQLite build.
  assert.equal(await rows(db, "SELECT COUNT(*) FROM pragma_table_info('analysis_promotions') WHERE name='merchant_key';"), "1");
  await sqlite(db, "ALTER TABLE analysis_promotions DROP COLUMN merchant_key;");
  assert.equal(await rows(db, "SELECT COUNT(*) FROM pragma_table_info('analysis_promotions') WHERE name='merchant_key';"), "0");
  await sqlite(db, `INSERT INTO analysis_promotions(user_id, pattern_key, rule_id, created_at) VALUES
    ('${owner}','pattern-a','rule-a',1773140400),
    ('${owner}','pattern-b','rule-b',1773140800);`);
  const baseBefore = await rows(db, "SELECT user_id, pattern_key, rule_id, created_at FROM analysis_promotions ORDER BY pattern_key;");

  const result = await migrate(db);
  assert.doesNotMatch(result.stdout, /verified, nothing to do/);
  assert.equal(await rows(db, "PRAGMA integrity_check;"), "ok");
  assert.equal(await rows(db, "SELECT COUNT(*) FROM pragma_foreign_key_check;"), "0");
  assert.equal(await rows(db, "SELECT COUNT(*) FROM pragma_table_info('analysis_promotions') WHERE name='merchant_key';"), "1");
  assert.equal(await rows(db, "SELECT user_id, pattern_key, rule_id, created_at, merchant_key FROM analysis_promotions ORDER BY pattern_key;"),
    `${owner}|pattern-a|rule-a|1773140400|\n${owner}|pattern-b|rule-b|1773140800|`);
  assert.equal(await rows(db, "SELECT user_id, pattern_key, rule_id, created_at FROM analysis_promotions ORDER BY pattern_key;"), baseBefore);
  assert.equal((await backups(directory)).length, 1);

  const hashAfter = await sha256File(db);
  const repeat = await migrate(db);
  assert.match(repeat.stdout, /verified, nothing to do/);
  assert.equal(await sha256File(db), hashAfter);
});

test("legacy schedule frequencies convert to recurrences", async (t) => {
  const directory = await mkdtemp(join(tmpdir(), "waypoint-migration-recurrence-"));
  t.after(() => rm(directory, { recursive: true, force: true }));
  const { db, owner } = await fullBase(directory);
  // Model the deployed table that predates recurrence columns. Assert the
  // DROP so the fixture really starts with the retired frequency shape on
  // this SQLite build.
  assert.equal(await rows(db, "SELECT COUNT(*) FROM pragma_table_info('recurrence_rules') WHERE name='frequency';"), "0");
  await sqlite(db, `ALTER TABLE recurrence_rules DROP COLUMN recurrence_unit;
    ALTER TABLE recurrence_rules DROP COLUMN recurrence_interval;
    ALTER TABLE recurrence_rules DROP COLUMN recurrence_weekdays;
    ALTER TABLE recurrence_rules DROP COLUMN recurrence_month_mode;
    ALTER TABLE recurrence_rules ADD COLUMN frequency TEXT NOT NULL DEFAULT 'monthly';`);
  assert.equal(await rows(db, "SELECT COUNT(*) FROM pragma_table_info('recurrence_rules') WHERE name='frequency';"), "1");
  await sqlite(db, `INSERT INTO recurrence_rules(user_id, id, position, name, source_account_id, destinations, amount_resolution_json, frequency, start_date, end_date, annual_cap, priority, enabled) VALUES
    ('${owner}','r-annual','0','Annual',NULL,'null','{}','annual','2026-06-30',NULL,NULL,0,1),
    ('${owner}','r-daily','1','Daily',NULL,'null','{}','daily','2026-01-01',NULL,NULL,1,1),
    ('${owner}','r-monthly','2','Monthly',NULL,'null','{}','monthly','2026-01-15',NULL,NULL,2,1),
    ('${owner}','r-quarterly','3','Quarterly',NULL,'null','{}','quarterly','2026-01-15',NULL,NULL,3,1),
    ('${owner}','r-weekly','4','Weekly',NULL,'null','{}','weekly','2026-01-06',NULL,NULL,4,1);`);

  const result = await migrate(db);
  assert.match(result.stdout, /Converted schedule frequencies to recurrences/);
  assert.doesNotMatch(result.stdout, /verified, nothing to do/);
  assert.equal(await rows(db, "PRAGMA integrity_check;"), "ok");
  assert.equal(await rows(db, "SELECT COUNT(*) FROM pragma_foreign_key_check;"), "0");
  assert.equal(await rows(db, "SELECT COUNT(*) FROM pragma_table_info('recurrence_rules') WHERE name='frequency';"), "0");
  assert.equal(await rows(db, "SELECT id, recurrence_unit, recurrence_interval, recurrence_weekdays, recurrence_month_mode FROM recurrence_rules ORDER BY id;"),
    `r-annual|year|1|[]|\nr-daily|day|1|[]|\nr-monthly|month|1|[]|byDate\nr-quarterly|month|3|[]|byDate\nr-weekly|week|1|["2"]|`);
  assert.equal(await rows(db, "SELECT id, position, name, amount_resolution_json, start_date, priority, enabled FROM recurrence_rules ORDER BY id;"),
    `r-annual|0|Annual|{}|2026-06-30|0|1\nr-daily|1|Daily|{}|2026-01-01|1|1\nr-monthly|2|Monthly|{}|2026-01-15|2|1\nr-quarterly|3|Quarterly|{}|2026-01-15|3|1\nr-weekly|4|Weekly|{}|2026-01-06|4|1`);
  assert.equal((await backups(directory)).length, 1);

  const hashAfter = await sha256File(db);
  const repeat = await migrate(db);
  assert.match(repeat.stdout, /verified, nothing to do/);
  assert.equal(await sha256File(db), hashAfter);
});

test("retired cycle start becomes each card's closing day", async (t) => {
  const directory = await mkdtemp(join(tmpdir(), "waypoint-migration-closing-day-"));
  t.after(() => rm(directory, { recursive: true, force: true }));
  const { db, owner } = await fullBase(directory);
  assert.equal(await rows(db, "SELECT COUNT(*) FROM pragma_table_info('accounts') WHERE name='statement_closing_day';"), "1");
  await sqlite(db, `ALTER TABLE accounts DROP COLUMN statement_closing_day;
    ALTER TABLE payment_terms ADD COLUMN statement_day INTEGER;
    DELETE FROM schema_migrations WHERE name = 'statement-closing-day-v1';
    DELETE FROM schema_migrations WHERE name = 'statement-closing-day-nullable-v1';
    DELETE FROM schema_migrations WHERE name = 'financial-profile-v1';
    INSERT INTO accounts(user_id, id, position, name, kind, enabled) VALUES ('${owner}','card-a',0,'A','credit_card',1),('${owner}','card-b',1,'B','credit_card',1),('${owner}','card-c',2,'C','credit_card',1),('${owner}','card-no-terms',3,'D','credit_card',1),('${owner}','checking',4,'E','cash',1);
    INSERT INTO safe_spending_settings(user_id, id, settings_json) VALUES ('${owner}',1,'{"statementDay":22,"statementDaySet":true,"reserve":100}');
    INSERT INTO payment_terms(user_id, model_account_id, position, minimum_fixed, due_day, statement_day) VALUES
      ('${owner}','card-a',0,25,10,NULL),('${owner}','card-b',1,25,10,15),('${owner}','card-c',2,25,10,1);`);

  const result = await migrate(db);
  assert.doesNotMatch(result.stdout, /verified, nothing to do/);
  assert.equal(await rows(db, "PRAGMA integrity_check;"), "ok");
  assert.equal(await rows(db, "SELECT COUNT(*) FROM pragma_foreign_key_check;"), "0");
  assert.equal(await rows(db, "SELECT COUNT(*) FROM pragma_table_info('payment_terms') WHERE name='statement_day';"), "0");
  assert.equal(await rows(db, "SELECT id || ':' || COALESCE(statement_closing_day, '') FROM accounts ORDER BY id;"),
    "card-a:21\ncard-b:15\ncard-c:1\ncard-no-terms:21\nchecking:");
  // non-credit-card accounts carry no closing day; column nullable with no default
  assert.equal(await rows(db, "SELECT COUNT(*) FROM accounts WHERE kind != 'credit_card' AND statement_closing_day IS NOT NULL;"), "0");
  assert.equal(await rows(db, "SELECT COUNT(*) FROM pragma_table_info('accounts') WHERE name='statement_closing_day' AND \"notnull\"=0 AND \"dflt_value\" IS NULL;"), "1");
  const settings = await rows(db, `SELECT settings_json FROM safe_spending_settings WHERE user_id = '${owner}' AND id = 1;`);
  assert.doesNotMatch(settings, /statementDay/);
  assert.doesNotMatch(settings, /"reserve"/);
  assert.deepEqual(JSON.parse(settings), { cardPayoffDay: 30 });
  // The reserve reached the goal through savingsTarget into the profile.
  const profile = await profileOf(db, owner);
  assert.equal(profile.monthlySavingsGoal, 100);
  assert.equal(profile.city, null);
  assert.equal(profile.statedAnnualIncome, null);
  assert.match(profile.onboardedAt, /^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}Z$/);
  assert.equal((await backups(directory)).length, 1);

  const hashAfter = await sha256File(db);
  const repeat = await migrate(db);
  assert.match(repeat.stdout, /verified, nothing to do/);
  assert.equal(await sha256File(db), hashAfter);
});

test("Safe Spending carries the reserve into a missing or zero goal and preserves an authored goal", async (t) => {
  const directory = await mkdtemp(join(tmpdir(), "waypoint-migration-safe-spending-"));
  t.after(() => rm(directory, { recursive: true, force: true }));
  const { db, owner } = await fullBase(directory);
  const guest = await secondUser(db);
  await sqlite(db, "INSERT INTO users(id, issuer, subject) VALUES ('user:c', 'https://fixture.invalid', 'both');");
  await run(join(tools, "setupdb"), ["--db", db, "--issuer", "https://fixture.invalid", "--subject", "unsaved"]);
  await dropFinancialProfileMarker(db);
  const authored = '{ "cycleStartDay": 1, "paydayDay": 31, "savingsTarget": 105.75 }';
  await sqlite(db, `INSERT INTO safe_spending_settings(user_id, id, settings_json) VALUES
    ('${owner}',1,'{"reserve":100,"accountIds":["card"],"spendingAccountIds":null,"paydayDay":28}'),
    ('${guest}',1,'${authored}'),
    ('user:c',1,'{"reserve":999,"savingsTarget":250}');`);

  await migrate(db);
  assert.equal(await rows(db, "SELECT COUNT(*) FROM safe_spending_settings;"), "3");
  // savingsTarget is gone from every document; the goals live in profiles.
  assert.deepEqual(JSON.parse(await rows(db, `SELECT settings_json FROM safe_spending_settings WHERE user_id = '${owner}';`)),
    { cardAccountIds: ["card"], cashAccountIds: null, cardPayoffDay: 28 });
  assert.deepEqual(JSON.parse(await rows(db, `SELECT settings_json FROM safe_spending_settings WHERE user_id = '${guest}';`)),
    { cardPayoffDay: 31 });
  assert.deepEqual(JSON.parse(await rows(db, `SELECT settings_json FROM safe_spending_settings WHERE user_id = 'user:c';`)),
    { cardPayoffDay: 30 });
  assert.equal((await profileOf(db, owner)).monthlySavingsGoal, 100);
  assert.equal((await profileOf(db, guest)).monthlySavingsGoal, 105.75);
  assert.equal((await profileOf(db, "user:c")).monthlySavingsGoal, 250);
  assert.equal(await rows(db, "SELECT COUNT(*) FROM safe_spending_settings WHERE json_type(settings_json, '$.savingsTarget') IS NOT NULL;"), "0");
  assert.equal((await backups(directory)).length, 1);
  const hashAfter = await sha256File(db);
  assert.match((await migrate(db)).stdout, /verified, nothing to do/);
  assert.equal(await sha256File(db), hashAfter);
});

test("Safe Spending renames retired wire keys and preserves every other row", async (t) => {
  const directory = await mkdtemp(join(tmpdir(), "waypoint-migration-safe-spending-rename-"));
  t.after(() => rm(directory, { recursive: true, force: true }));
  const { db, owner } = await fullBase(directory);
  const guest = await secondUser(db);
  await sqlite(db, "INSERT INTO users(id, issuer, subject) VALUES ('user:c', 'https://fixture.invalid', 'both');");
  await sqlite(db, "INSERT INTO users(id, issuer, subject) VALUES ('user:d', 'https://fixture.invalid', 'all-null');");
  await sqlite(db, "INSERT INTO users(id, issuer, subject) VALUES ('user:e', 'https://fixture.invalid', 'null-payday-authored-payoff');");
  await run(join(tools, "setupdb"), ["--db", db, "--issuer", "https://fixture.invalid", "--subject", "unsaved"]);
  await dropFinancialProfileMarker(db);
  await sqlite(db, `INSERT INTO safe_spending_settings(user_id, id, settings_json) VALUES
    ('${owner}',1,'{"cycleStartDay":1,"paydayDay":28,"savingsTarget":5,"accountIds":["card"],"spendingAccountIds":["cash"],"incomeScheduleIds":["salary"],"transactionIds":["rent"],"note":"keep me"}'),
    ('${guest}',1,'{"cycleStartDay":20,"cardPayoffDay":30,"savingsTarget":0,"cardAccountIds":null,"cashAccountIds":null,"incomeScheduleIds":[],"billScheduleIds":null}'),
    ('user:c',1,'{"reserve":5}'),
    ('user:d',1,'{"cycleStartDay":null,"paydayDay":null,"savingsTarget":null}'),
    ('user:e',1,'{"cycleStartDay":20,"paydayDay":null,"savingsTarget":0,"cardPayoffDay":15}');`);

  await migrate(db);
  assert.equal(await rows(db, "SELECT COUNT(*) FROM safe_spending_settings;"), "5");
  // Every retired key moves its saved value to the Go name; no other key changes.
  assert.deepEqual(JSON.parse(await rows(db, `SELECT settings_json FROM safe_spending_settings WHERE user_id = '${owner}';`)),
    { cardPayoffDay: 28, cardAccountIds: ["card"], cashAccountIds: ["cash"], incomeScheduleIds: ["salary"], billScheduleIds: ["rent"], note: "keep me" });
  // A document already on the new keys keeps every other key byte-identical
  // with only savingsTarget removed; an unconfigured user gains no document.
  assert.equal(await rows(db, `SELECT settings_json FROM safe_spending_settings WHERE user_id = '${guest}';`),
    '{"cardPayoffDay":30,"cardAccountIds":null,"cashAccountIds":null,"incomeScheduleIds":[],"billScheduleIds":null}');
  assert.deepEqual(JSON.parse(await rows(db, `SELECT settings_json FROM safe_spending_settings WHERE user_id = 'user:c';`)),
    { cardPayoffDay: 30 });
  // Explicit JSON null days read as absent: the payoff day normalizes to 30
  // and nothing else changes.
  assert.deepEqual(JSON.parse(await rows(db, `SELECT settings_json FROM safe_spending_settings WHERE user_id = 'user:d';`)),
    { cardPayoffDay: 30 });
  // A null paydayDay is dropped while an authored cardPayoffDay is kept.
  assert.deepEqual(JSON.parse(await rows(db, `SELECT settings_json FROM safe_spending_settings WHERE user_id = 'user:e';`)),
    { cardPayoffDay: 15 });
  // Every user's goal (reserve carry included) lands in their profile.
  assert.equal((await profileOf(db, owner)).monthlySavingsGoal, 5);
  assert.equal((await profileOf(db, guest)).monthlySavingsGoal, 0);
  assert.equal((await profileOf(db, "user:c")).monthlySavingsGoal, 5);
  assert.equal((await profileOf(db, "user:d")).monthlySavingsGoal, 0);
  assert.equal((await profileOf(db, "user:e")).monthlySavingsGoal, 0);
  assert.equal(await rows(db, "SELECT COUNT(*) FROM safe_spending_settings WHERE json_type(settings_json, '$.savingsTarget') IS NOT NULL;"), "0");
  assert.equal(await rows(db, "SELECT COUNT(*) FROM safe_spending_settings WHERE settings_json LIKE '%paydayDay%' OR settings_json LIKE '%\"accountIds\"%' OR settings_json LIKE '%spendingAccountIds%' OR settings_json LIKE '%transactionIds%' OR settings_json LIKE '%cycleStartDay%';"), "0");
  assert.equal(await rows(db, "PRAGMA integrity_check;"), "ok");
  assert.equal(await rows(db, "SELECT COUNT(*) FROM pragma_foreign_key_check;"), "0");
  assert.equal((await backups(directory)).length, 1);

  const hashAfter = await sha256File(db);
  assert.match((await migrate(db)).stdout, /verified, nothing to do/);
  assert.equal(await sha256File(db), hashAfter);
});

test("Safe Spending strips the retired cycle start day", async (t) => {
  const directory = await mkdtemp(join(tmpdir(), "waypoint-migration-safe-spending-cycle-start-"));
  t.after(() => rm(directory, { recursive: true, force: true }));
  const { db, owner } = await fullBase(directory);
  await dropFinancialProfileMarker(db);
  const guest = await secondUser(db);
  await sqlite(db, `INSERT INTO safe_spending_settings(user_id, id, settings_json) VALUES
    ('${owner}',1,'{"cycleStartDay":20,"cardPayoffDay":30,"savingsTarget":5,"note":"keep me"}'),
    ('${guest}',1,'{"cycleStartDay":null,"cardPayoffDay":30,"savingsTarget":0}');`);

  await migrate(db);
  assert.equal(await rows(db, "SELECT COUNT(*) FROM safe_spending_settings;"), "2");
  // The retired reset day is dropped outright while every other key survives.
  assert.deepEqual(JSON.parse(await rows(db, `SELECT settings_json FROM safe_spending_settings WHERE user_id = '${owner}';`)),
    { cardPayoffDay: 30, note: "keep me" });
  assert.deepEqual(JSON.parse(await rows(db, `SELECT settings_json FROM safe_spending_settings WHERE user_id = '${guest}';`)),
    { cardPayoffDay: 30 });
  assert.equal((await profileOf(db, owner)).monthlySavingsGoal, 5);
  assert.equal((await profileOf(db, guest)).monthlySavingsGoal, 0);
  assert.equal(await rows(db, "SELECT COUNT(*) FROM safe_spending_settings WHERE settings_json LIKE '%cycleStartDay%';"), "0");
  assert.equal(await rows(db, "PRAGMA integrity_check;"), "ok");
  assert.equal(await rows(db, "SELECT COUNT(*) FROM pragma_foreign_key_check;"), "0");
  assert.equal((await backups(directory)).length, 1);

  const hashAfter = await sha256File(db);
  assert.match((await migrate(db)).stdout, /verified, nothing to do/);
  assert.equal(await sha256File(db), hashAfter);
});

test("Safe Spending rejects invalid authored settings before backup", async (t) => {
  for (const raw of [
    '{"reserve":100',
    '{reserve:100}',
    'null',
    '{"cycleStartDay":20,"paydayDay":30,"savingsTarget":1e400}',
    '{"reserve":-1}',
    '{"reserve":1e400}',
    '{"reserve":"100"}',
  ]) {
    const directory = await mkdtemp(join(tmpdir(), "waypoint-migration-safe-spending-invalid-"));
    t.after(() => rm(directory, { recursive: true, force: true }));
    const { db, owner } = await fullBase(directory);
    await sqlite(db, `INSERT INTO safe_spending_settings(user_id, id, settings_json) VALUES ('${owner}',1,'${raw}');`);
    const hashBefore = await sha256File(db);
    const error = await migrateFails(db);
    assert.match(error.stderr, /Invalid Safe Spending settings/, raw);
    assert.equal(await sha256File(db), hashBefore, raw);
    assert.deepEqual(await backups(directory), [], raw);
  }
});

test("financial profiles carry legacy savings goals and strip savingsTarget", async (t) => {
  const directory = await mkdtemp(join(tmpdir(), "waypoint-migration-financial-profile-"));
  t.after(() => rm(directory, { recursive: true, force: true }));
  const { db, owner } = await fullBase(directory);
  const guest = await secondUser(db);
  await sqlite(db, "INSERT INTO users(id, issuer, subject) VALUES ('user:c', 'https://fixture.invalid', 'reserve-only');");
  await sqlite(db, "INSERT INTO users(id, issuer, subject) VALUES ('user:d', 'https://fixture.invalid', 'null-goal-reserve');");
  await sqlite(db, "INSERT INTO users(id, issuer, subject) VALUES ('user:e', 'https://fixture.invalid', 'goal-and-reserve');");
  await run(join(tools, "setupdb"), ["--db", db, "--issuer", "https://fixture.invalid", "--subject", "unsaved"]);
  await dropFinancialProfiles(db);
  await dropFinancialProfileMarker(db);
  await sqlite(db, `INSERT INTO safe_spending_settings(user_id, id, settings_json) VALUES
    ('${owner}',1,'{"cardPayoffDay":30,"savingsTarget":725.5,"note":"keep me"}'),
    ('${guest}',1,'{"cardPayoffDay":30,"savingsTarget":0}'),
    ('user:c',1,'{"cardPayoffDay":30,"reserve":321}'),
    ('user:d',1,'{"cardPayoffDay":30,"savingsTarget":null,"reserve":42}'),
    ('user:e',1,'{"cardPayoffDay":30,"savingsTarget":500,"reserve":999}');`);

  const result = await migrate(db);
  assert.doesNotMatch(result.stdout, /verified, nothing to do/);
  // 0, 500, and 725.5 carry unchanged; a reserve-only document contributes
  // its reserve; a null goal falls back to the reserve; a nonzero authored
  // goal beats the reserve.
  const goals = Object.fromEntries(
    await Promise.all(
      [owner, guest, "user:c", "user:d", "user:e"].map(async (user) => [(user), (await profileOf(db, user)).monthlySavingsGoal]),
    ),
  );
  assert.deepEqual(goals, { [owner]: 725.5, [guest]: 0, "user:c": 321, "user:d": 42, "user:e": 500 });
  // The unsaved user has no settings document and gains a zero-goal profile.
  const unsaved = await rows(db, "SELECT id FROM users WHERE subject = 'unsaved';");
  const unsavedProfile = await profileOf(db, unsaved);
  assert.equal(unsavedProfile.monthlySavingsGoal, 0);
  assert.equal(unsavedProfile.city, null);
  assert.equal(unsavedProfile.statedAnnualIncome, null);
  assert.match(unsavedProfile.onboardedAt, /^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}Z$/);
  // Every created profile is onboarded by this run with the same shape.
  for (const user of [owner, guest, "user:c", "user:d", "user:e"]) {
    const profile = await profileOf(db, user);
    assert.deepEqual(Object.keys(profile).sort(), ["city", "monthlySavingsGoal", "onboardedAt", "statedAnnualIncome"]);
    assert.match(profile.onboardedAt, /^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}Z$/);
  }
  assert.equal(await rows(db, "SELECT COUNT(*) FROM financial_profiles;"), await rows(db, "SELECT COUNT(*) FROM users;"));
  assert.equal(await financialProfileMarkerCount(db), "1");
  // Settings keep every other key and lose savingsTarget and reserve.
  assert.deepEqual(JSON.parse(await rows(db, `SELECT settings_json FROM safe_spending_settings WHERE user_id = '${owner}';`)),
    { cardPayoffDay: 30, note: "keep me" });
  assert.equal(await rows(db, "SELECT COUNT(*) FROM safe_spending_settings WHERE json_type(settings_json, '$.savingsTarget') IS NOT NULL OR json_type(settings_json, '$.reserve') IS NOT NULL;"), "0");
  assert.equal(await rows(db, "PRAGMA integrity_check;"), "ok");
  assert.equal(await rows(db, "SELECT COUNT(*) FROM pragma_foreign_key_check;"), "0");
  assert.equal((await backups(directory)).length, 1);

  // Rerun is idempotent: the no-op path leaves every profile untouched.
  const profilesAfter = await rows(db, "SELECT user_id, id, profile_json FROM financial_profiles ORDER BY user_id;");
  const hashAfter = await sha256File(db);
  assert.match((await migrate(db)).stdout, /verified, nothing to do/);
  assert.equal(await sha256File(db), hashAfter);
  assert.equal(await rows(db, "SELECT user_id, id, profile_json FROM financial_profiles ORDER BY user_id;"), profilesAfter);
});

test("an already-current financial profile target takes the no-op path byte-identical", async (t) => {
  const directory = await mkdtemp(join(tmpdir(), "waypoint-migration-financial-profile-current-"));
  t.after(() => rm(directory, { recursive: true, force: true }));
  const { db, owner } = await fullBase(directory);
  await dropFinancialProfiles(db);
  await createFinancialProfiles(db);
  await addFinancialProfileMarker(db);
  const guest = await secondUser(db);
  const city = { geonameId: 2643743, name: "London", region: "England", countryCode: "GB", country: "United Kingdom" };
  await sqlite(db, `INSERT INTO financial_profiles(user_id, id, profile_json) VALUES
    ('${owner}',1,'${JSON.stringify({ city, monthlySavingsGoal: 777, statedAnnualIncome: 120000, onboardedAt: "2025-01-01T00:00:00Z" })}'),
    ('${guest}',1,'${JSON.stringify({ city: null, monthlySavingsGoal: 0, statedAnnualIncome: null, onboardedAt: null })}');
    INSERT INTO safe_spending_settings(user_id, id, settings_json) VALUES
    ('${owner}',1,'{"cardPayoffDay":30,"cardAccountIds":null,"note":"keep me"}'),
    ('${guest}',1,'{"cardPayoffDay":15}');`);
  const hashBefore = await sha256File(db);

  const result = await migrate(db);
  assert.match(result.stdout, /verified, nothing to do/);
  assert.equal(await sha256File(db), hashBefore);
  assert.deepEqual(await backups(directory), []);
  assert.deepEqual(await profileOf(db, owner), { city, monthlySavingsGoal: 777, statedAnnualIncome: 120000, onboardedAt: "2025-01-01T00:00:00Z" });
});

test("marker present with a user who has no profile row yet takes the no-op path and creates none", async (t) => {
  const directory = await mkdtemp(join(tmpdir(), "waypoint-migration-financial-profile-pending-"));
  t.after(() => rm(directory, { recursive: true, force: true }));
  const { db, owner } = await fullBase(directory);
  await dropFinancialProfiles(db);
  await createFinancialProfiles(db);
  await addFinancialProfileMarker(db);
  // The guest signed up after the conversion and has not onboarded yet:
  // no profile row is the current shape, not missing work.
  const guest = await secondUser(db);
  await sqlite(db, `INSERT INTO financial_profiles(user_id, id, profile_json) VALUES
    ('${owner}',1,'{"city":null,"monthlySavingsGoal":100,"statedAnnualIncome":null,"onboardedAt":"2026-01-01T00:00:00Z"}');
    INSERT INTO safe_spending_settings(user_id, id, settings_json) VALUES
    ('${owner}',1,'{"cardPayoffDay":30}'),
    ('${guest}',1,'{"cardPayoffDay":15}');`);
  const hashBefore = await sha256File(db);

  const result = await migrate(db);
  assert.match(result.stdout, /verified, nothing to do/);
  assert.equal(await sha256File(db), hashBefore);
  assert.deepEqual(await backups(directory), []);
  assert.equal(await rows(db, `SELECT COUNT(*) FROM financial_profiles WHERE user_id = '${guest}';`), "0");
  assert.equal((await profileOf(db, owner)).monthlySavingsGoal, 100);
});

test("a pre-existing financial profile row is preserved, not overwritten", async (t) => {
  const directory = await mkdtemp(join(tmpdir(), "waypoint-migration-financial-profile-partial-"));
  t.after(() => rm(directory, { recursive: true, force: true }));
  const { db, owner } = await fullBase(directory);
  await dropFinancialProfiles(db);
  await createFinancialProfiles(db);
  await dropFinancialProfileMarker(db);
  const guest = await secondUser(db);
  const city = { geonameId: 2988507, name: "Paris", region: "Ile-de-France", countryCode: "FR", country: "France" };
  const existing = { city, monthlySavingsGoal: 777, statedAnnualIncome: 90000, onboardedAt: "2025-06-01T12:00:00Z" };
  await sqlite(db, `INSERT INTO financial_profiles(user_id, id, profile_json) VALUES
    ('${owner}',1,'${JSON.stringify(existing)}');
    INSERT INTO safe_spending_settings(user_id, id, settings_json) VALUES
    ('${owner}',1,'{"cardPayoffDay":30,"savingsTarget":500}'),
    ('${guest}',1,'{"cardPayoffDay":30,"savingsTarget":250}');`);
  const existingText = await rows(db, `SELECT profile_json FROM financial_profiles WHERE user_id = '${owner}';`);

  await migrate(db);
  // The stale savingsTarget does not overwrite the existing profile, and the
  // user without one gains a freshly onboarded profile from theirs.
  assert.equal(await rows(db, `SELECT profile_json FROM financial_profiles WHERE user_id = '${owner}';`), existingText);
  assert.deepEqual(await profileOf(db, owner), existing);
  const guestProfile = await profileOf(db, guest);
  assert.equal(guestProfile.monthlySavingsGoal, 250);
  assert.match(guestProfile.onboardedAt, /^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}Z$/);
  assert.equal(await rows(db, "SELECT COUNT(*) FROM safe_spending_settings WHERE json_type(settings_json, '$.savingsTarget') IS NOT NULL;"), "0");
  assert.equal(await financialProfileMarkerCount(db), "1");
  const hashAfter = await sha256File(db);
  assert.match((await migrate(db)).stdout, /verified, nothing to do/);
  assert.equal(await sha256File(db), hashAfter);
});

test("financial profile money cap carries a goal of 1e15", async (t) => {
  const directory = await mkdtemp(join(tmpdir(), "waypoint-migration-financial-profile-cap-max-"));
  t.after(() => rm(directory, { recursive: true, force: true }));
  const { db, owner } = await fullBase(directory);
  await sqlite(db, `DELETE FROM financial_profiles;
    DELETE FROM schema_migrations WHERE name = 'financial-profile-v1';
    INSERT INTO safe_spending_settings(user_id, id, settings_json) VALUES ('${owner}',1,'{"cardPayoffDay":30,"savingsTarget":1000000000000000}')
    ON CONFLICT(user_id,id) DO UPDATE SET settings_json=excluded.settings_json;`);

  await migrate(db);
  assert.equal((await profileOf(db, owner)).monthlySavingsGoal, 1e15);
  assert.equal(await rows(db, "SELECT COUNT(*) FROM safe_spending_settings WHERE json_type(settings_json, '$.savingsTarget') IS NOT NULL;"), "0");
  const hashAfter = await sha256File(db);
  assert.match((await migrate(db)).stdout, /verified, nothing to do/);
  assert.equal(await sha256File(db), hashAfter);
});

test("financial profile money cap rejects a carried goal above 1e15 with the backup retained", async (t) => {
  const directory = await mkdtemp(join(tmpdir(), "waypoint-migration-financial-profile-cap-over-"));
  t.after(() => rm(directory, { recursive: true, force: true }));
  const { db, owner } = await fullBase(directory);
  await sqlite(db, `DELETE FROM financial_profiles;
    DELETE FROM schema_migrations WHERE name = 'financial-profile-v1';
    INSERT INTO safe_spending_settings(user_id, id, settings_json) VALUES ('${owner}',1,'{"cardPayoffDay":30,"savingsTarget":1000000000000001}')
    ON CONFLICT(user_id,id) DO UPDATE SET settings_json=excluded.settings_json;`);
  const hashBefore = await sha256File(db);
  const expected = (await sqlite(db, ".dump")).stdout;

  const error = await migrateFails(db);
  const output = error.stderr ?? error.stdout ?? "";
  assert.match(output, /financial profile/i);
  assert.match(output, /1 user\(s\).*above 1e15/i); // names the count affected
  assert.ok(output.includes("1e15"), output);
  assert.equal(await sha256File(db), hashBefore);
  assert.equal((await sqlite(db, ".dump")).stdout, expected);
  assert.equal((await backups(directory)).length, 1);
});

test("financial profile money cap rejects a stored profile amount above 1e15 with the original unchanged", async (t) => {
  const directory = await mkdtemp(join(tmpdir(), "waypoint-migration-financial-profile-cap-stored-"));
  t.after(() => rm(directory, { recursive: true, force: true }));
  const { db, owner } = await fullBase(directory);
  // Marker present, table exact, every key present; only the amount exceeds
  // the backend's money bound.
  const overCap = { city: null, monthlySavingsGoal: 1.1e15, statedAnnualIncome: null, onboardedAt: "2026-01-01T00:00:00Z" };
  await sqlite(db, `DELETE FROM financial_profiles;
    INSERT INTO financial_profiles(user_id, id, profile_json) VALUES ('${owner}',1,'${JSON.stringify(overCap)}');`);
  const hashBefore = await sha256File(db);
  const expected = (await sqlite(db, ".dump")).stdout;

  const error = await migrateFails(db);
  assert.match(error.stderr ?? error.stdout ?? "", /financial profile verification failed/);
  assert.equal(await sha256File(db), hashBefore);
  assert.equal((await sqlite(db, ".dump")).stdout, expected);
  assert.equal((await backups(directory)).length, 1);
});

test("a malformed financial_profiles table fails closed with the backup retained", async (t) => {
  for (const [name, ddl] of [
    ["extra-column", `CREATE TABLE financial_profiles (
      user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
      id INTEGER NOT NULL CHECK (id = 1),
      profile_json TEXT NOT NULL,
      nickname TEXT NOT NULL DEFAULT '',
      PRIMARY KEY (user_id, id))`],
    ["missing-check", `CREATE TABLE financial_profiles (
      user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
      id INTEGER NOT NULL,
      profile_json TEXT NOT NULL,
      PRIMARY KEY (user_id, id))`],
  ]) {
    const directory = await mkdtemp(join(tmpdir(), `waypoint-migration-financial-profile-malformed-${name}-`));
    t.after(() => rm(directory, { recursive: true, force: true }));
    const { db, owner } = await fullBase(directory);
    await dropFinancialProfiles(db);
    await dropFinancialProfileMarker(db);
    await sqlite(db, ddl);
    await sqlite(db, `INSERT INTO safe_spending_settings(user_id, id, settings_json) VALUES ('${owner}',1,'{"cardPayoffDay":30,"savingsTarget":500}');`);
    const hashBefore = await sha256File(db);
    const expected = (await sqlite(db, ".dump")).stdout;

    const error = await migrateFails(db);
    assert.match(error.stderr ?? error.stdout ?? "", /financial_profiles/, name);
    assert.equal(await sha256File(db), hashBefore, name);
    assert.equal((await sqlite(db, ".dump")).stdout, expected, name);
    assert.equal((await backups(directory)).length, 1, name);
  }
});

test("a stored city missing country but carrying a fifth key fails closed with the backup retained", async (t) => {
  const directory = await mkdtemp(join(tmpdir(), "waypoint-migration-financial-profile-city-"));
  t.after(() => rm(directory, { recursive: true, force: true }));
  const { db, owner } = await fullBase(directory);
  // Marker present, table exact, but the city object swaps country for an
  // unknown fifth key. An absent subkey reads json_type NULL, which a plain
  // != comparison would let escape three-valued logic.
  const badCity = { geonameId: 2643743, name: "London", region: "England", countryCode: "GB", nickname: "LDN" };
  await sqlite(db, `INSERT INTO financial_profiles(user_id, id, profile_json) VALUES
    ('${owner}',1,'${JSON.stringify({ city: badCity, monthlySavingsGoal: 100, statedAnnualIncome: null, onboardedAt: "2026-01-01T00:00:00Z" })}');
    INSERT INTO safe_spending_settings(user_id, id, settings_json) VALUES ('${owner}',1,'{"cardPayoffDay":30}');`);
  const hashBefore = await sha256File(db);
  const expected = (await sqlite(db, ".dump")).stdout;

  const error = await migrateFails(db);
  assert.match(error.stderr ?? error.stdout ?? "", /financial profile verification failed/);
  assert.equal(await sha256File(db), hashBefore);
  assert.equal((await sqlite(db, ".dump")).stdout, expected);
  assert.equal((await backups(directory)).length, 1);
});

test("inconsistent financial profile marker shapes fail closed with the original unchanged", async (t) => {
  for (const [name, pattern, setup] of [
    [
      "marker-table-absent",
      /financial-profile-v1 marker present/,
      async (db) => {
        await dropFinancialProfiles(db);
      },
    ],
    [
      "marker-table-malformed",
      /financial_profiles schema/,
      async (db) => {
        await dropFinancialProfiles(db);
        await sqlite(db, `CREATE TABLE financial_profiles (
          user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
          id INTEGER NOT NULL CHECK (id = 1),
          profile_json TEXT NOT NULL,
          nickname TEXT NOT NULL DEFAULT '',
          PRIMARY KEY (user_id, id))`);
      },
    ],
    [
      "marker-stored-savings-target",
      /financial-profile-v1 marker present/,
      async (db, owner) => {
        await sqlite(db, `INSERT INTO safe_spending_settings(user_id, id, settings_json) VALUES ('${owner}',1,'{"cardPayoffDay":30,"savingsTarget":500}');`);
      },
    ],
    [
      "marker-stored-reserve",
      /financial-profile-v1 marker present/,
      async (db, owner) => {
        await sqlite(db, `INSERT INTO safe_spending_settings(user_id, id, settings_json) VALUES ('${owner}',1,'{"cardPayoffDay":30,"reserve":100}');`);
      },
    ],
    [
      "no-marker-malformed-document",
      /invalid financial profile document/,
      async (db, owner) => {
        await dropFinancialProfileMarker(db);
        await sqlite(db, `INSERT INTO financial_profiles(user_id, id, profile_json) VALUES
          ('${owner}',1,'{"city":null,"monthlySavingsGoal":10}');
          INSERT INTO safe_spending_settings(user_id, id, settings_json) VALUES ('${owner}',1,'{"cardPayoffDay":30,"savingsTarget":250}');`);
      },
    ],
  ]) {
    const directory = await mkdtemp(join(tmpdir(), `waypoint-migration-financial-profile-inconsistent-${name}-`));
    t.after(() => rm(directory, { recursive: true, force: true }));
    const { db, owner } = await fullBase(directory);
    await setup(db, owner);
    const hashBefore = await sha256File(db);
    const expected = (await sqlite(db, ".dump")).stdout;

    const error = await migrateFails(db);
    assert.match(error.stderr ?? error.stdout ?? "", pattern, name);
    assert.equal(await sha256File(db), hashBefore, name);
    assert.equal((await sqlite(db, ".dump")).stdout, expected, name);
    assert.equal((await backups(directory)).length, 1, name);
  }
});

test("a database with no users gains an empty financial profile table and no rows", async (t) => {
  const directory = await mkdtemp(join(tmpdir(), "waypoint-migration-financial-profile-empty-"));
  t.after(() => rm(directory, { recursive: true, force: true }));
  const db = join(directory, "application.db");
  await run(join(tools, "setupdb"), ["--db", db]);
  await dropFinancialProfiles(db);
  await dropFinancialProfileMarker(db);
  assert.equal(await rows(db, "SELECT COUNT(*) FROM users;"), "0");

  const result = await migrate(db);
  assert.doesNotMatch(result.stdout, /verified, nothing to do/);
  assert.equal(await rows(db, "SELECT COUNT(*) FROM financial_profiles;"), "0");
  assert.equal(await financialProfileMarkerCount(db), "1");
  const hashAfter = await sha256File(db);
  assert.match((await migrate(db)).stdout, /verified, nothing to do/);
  assert.equal(await sha256File(db), hashAfter);
});

test("unknown frequencies and undated weekly schedules fail closed with the original unchanged", async (t) => {
  for (const [name, frequency, startDate, pattern] of [
    ["unknown-frequency", "fortnightly", "2026-01-01", /Unknown schedule frequency/],
    ["undated-weekly", "weekly", "not-a-date", /invent weekdays/],
  ]) {
    const directory = await mkdtemp(join(tmpdir(), `waypoint-migration-recurrence-${name}-`));
    t.after(() => rm(directory, { recursive: true, force: true }));
    const { db, owner } = await fullBase(directory);
    await sqlite(db, `ALTER TABLE recurrence_rules DROP COLUMN recurrence_unit;
      ALTER TABLE recurrence_rules DROP COLUMN recurrence_interval;
      ALTER TABLE recurrence_rules DROP COLUMN recurrence_weekdays;
      ALTER TABLE recurrence_rules DROP COLUMN recurrence_month_mode;
      ALTER TABLE recurrence_rules ADD COLUMN frequency TEXT NOT NULL DEFAULT 'monthly';`);
    await sqlite(db, `INSERT INTO recurrence_rules(user_id, id, position, name, source_account_id, destinations, amount_resolution_json, frequency, start_date, end_date, annual_cap, priority, enabled) VALUES
      ('${owner}','r-bad','0','Bad',NULL,'null','{}','${frequency}','${startDate}',NULL,NULL,0,1);`);
    const expected = (await sqlite(db, ".dump")).stdout;

    const error = await migrateFails(db);
    assert.match(error.stderr ?? error.stdout ?? "", pattern);
    assert.equal((await sqlite(db, ".dump")).stdout, expected);
    assert.deepEqual(await backups(directory), []);
  }
});

test("retired provisional-posting satellite returns rows to pending and drops", async (t) => {
  const directory = await mkdtemp(join(tmpdir(), "waypoint-migration-provisional-"));
  t.after(() => rm(directory, { recursive: true, force: true }));
  const { db, owner } = await fullBase(directory);
  await sqlite(db, `CREATE TABLE transaction_provisional_postings(
      user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
      transaction_id TEXT NOT NULL,
      PRIMARY KEY (user_id, transaction_id),
      FOREIGN KEY (user_id, transaction_id) REFERENCES transactions(user_id, id) ON DELETE CASCADE
    );
    INSERT INTO accounts(user_id,id,position,name,kind,enabled) VALUES ('${owner}','checking',0,'Checking','cash',1);
    INSERT INTO recurrence_rules(user_id,id,position,name,source_account_id,destinations,amount_resolution_json,recurrence_unit,recurrence_interval,recurrence_weekdays,recurrence_month_mode,start_date,end_date,annual_cap,priority,enabled)
      VALUES ('${owner}','rent',0,'Rent','checking','null','{}','month',1,'[]','byDate','2026-04-01',NULL,NULL,0,1);
    INSERT INTO transactions(user_id,id,name,source_account_id,destination_account_ids,amount_resolution_json,posted_time,transaction_time,source,pending,void) VALUES
      ('${owner}','claimed-provisional','Claimed provisional','checking','null','{"resolver":"expression","config":{"expression":"1000"}}',1775044800,1775044800,'banksync',0,0);
    INSERT INTO transaction_sim(user_id,transaction_id,position,enabled,execution_order) VALUES
      ('${owner}','claimed-provisional',0,1,1);
    INSERT INTO transaction_claims(user_id,transaction_id,fulfills_rule_id,fulfills_occurrence_date) VALUES
      ('${owner}','claimed-provisional','rent','2026-04-01');
    INSERT INTO transaction_provisional_postings(user_id,transaction_id) VALUES ('${owner}','claimed-provisional');`);
  const transactionsBefore = await rows(db, "SELECT COUNT(*) FROM transactions;");
  const claimsBefore = await rows(db, "SELECT COUNT(*) FROM transaction_claims;");

  const result = await migrate(db);
  assert.doesNotMatch(result.stdout, /verified, nothing to do/);
  assert.equal(await rows(db, "SELECT COUNT(*) FROM sqlite_schema WHERE type='table' AND name='transaction_provisional_postings';"), "0");
  assert.equal(await rows(db, "SELECT pending,posted_time FROM transactions WHERE id='claimed-provisional';"), "1|0");
  assert.equal(await rows(db, "SELECT COUNT(*) FROM transactions;"), transactionsBefore);
  assert.equal(await rows(db, "SELECT COUNT(*) FROM transaction_claims;"), claimsBefore);
  assert.equal(await rows(db, "SELECT fulfills_rule_id FROM transaction_claims WHERE transaction_id='claimed-provisional';"), "rent");
  assert.equal(await rows(db, "PRAGMA integrity_check;"), "ok");
  assert.equal(await rows(db, "SELECT COUNT(*) FROM pragma_foreign_key_check;"), "0");

  const repeat = await migrate(db);
  assert.match(repeat.stdout, /verified, nothing to do/);
});

test("pre-satellite legacy provisional rows re-pend from source facts without a marker", async (t) => {
  const directory = await mkdtemp(join(tmpdir(), "waypoint-migration-provisional-facts-"));
  t.after(() => rm(directory, { recursive: true, force: true }));
  const { db, owner } = await fullBase(directory);
  assert.equal(await rows(db, "SELECT COUNT(*) FROM sqlite_schema WHERE type='table' AND name='transaction_provisional_postings';"), "0");
  await sqlite(db, `INSERT INTO accounts(user_id,id,position,name,kind,enabled) VALUES ('${owner}','checking',0,'Checking','cash',1);
    INSERT INTO recurrence_rules(user_id,id,position,name,source_account_id,destinations,amount_resolution_json,recurrence_unit,recurrence_interval,recurrence_weekdays,recurrence_month_mode,start_date,end_date,annual_cap,priority,enabled)
      VALUES ('${owner}','rent',0,'Rent','checking','null','{}','month',1,'[]','byDate','2026-04-01',NULL,NULL,0,1);
    INSERT INTO transactions(user_id,id,name,source_account_id,destination_account_ids,amount_resolution_json,posted_time,transaction_time,source,pending,void) VALUES
      ('${owner}','claimed-facts','Claimed facts','checking','null','{"resolver":"expression","config":{"expression":"1000"}}',1775044800,1775044800,'banksync',0,0),
      ('${owner}','claimed-settled','Claimed settled','checking','null','{"resolver":"expression","config":{"expression":"1000"}}',1775044800,1775044800,'banksync',0,0);
    INSERT INTO transaction_sim(user_id,transaction_id,position,enabled,execution_order) VALUES
      ('${owner}','claimed-facts',0,1,1),('${owner}','claimed-settled',1,1,2);
    INSERT INTO transaction_claims(user_id,transaction_id,fulfills_rule_id,fulfills_occurrence_date) VALUES
      ('${owner}','claimed-facts','rent','2026-04-01'),
      ('${owner}','claimed-settled','rent','2026-04-01');
    INSERT INTO transaction_source_facts(user_id,transaction_id,facts_json) VALUES
      ('${owner}','claimed-facts','{"pending":true,"postedTime":0}'),
      ('${owner}','claimed-settled','{"pending":false,"postedTime":1775044800}');`);

  const result = await migrate(db);
  assert.doesNotMatch(result.stdout, /verified, nothing to do/);
  assert.equal(await rows(db, "SELECT pending,posted_time FROM transactions WHERE id='claimed-facts';"), "1|0");
  assert.equal(await rows(db, "SELECT pending,posted_time FROM transactions WHERE id='claimed-settled';"), "0|1775044800");
  assert.equal(await rows(db, "SELECT COUNT(*) FROM transaction_claims;"), "2");
  assert.equal(await rows(db, "SELECT COUNT(*) FROM sqlite_schema WHERE type='table' AND name='transaction_provisional_postings';"), "0");
  assert.equal(await rows(db, "PRAGMA integrity_check;"), "ok");
  assert.equal(await rows(db, "SELECT COUNT(*) FROM pragma_foreign_key_check;"), "0");

  const repeat = await migrate(db);
  assert.match(repeat.stdout, /verified, nothing to do/);
});

async function seedClaimedZeroPostedTime(db, owner) {
  await sqlite(db, `INSERT INTO accounts(user_id,id,position,name,kind,enabled) VALUES
    ('${owner}','checking',0,'Checking','cash',1);
    INSERT INTO account_displays(user_id,account_id,display_json) VALUES
    ('${owner}','checking','{"name":"Checking","components":[{"accountId":"checking","role":"primary"}],"interestScheduleId":"","paymentScheduleId":""}');
    INSERT INTO recurrence_rules(user_id,id,position,name,source_account_id,destinations,amount_resolution_json,recurrence_unit,recurrence_interval,recurrence_weekdays,recurrence_month_mode,start_date,end_date,annual_cap,priority,enabled)
      VALUES ('${owner}','rent',0,'Rent','checking','null','{}','month',1,'[]','byDate','2026-04-01',NULL,NULL,0,1);
    INSERT INTO transactions(user_id,id,name,source_account_id,destination_account_ids,amount_resolution_json,posted_time,transaction_time,source,pending,void) VALUES
      ('${owner}','claimed-zero','Claimed settled','checking','null','{}',0,1773140400,'banksync',0,0),
      ('${owner}','pending-zero','Pending hold','checking','null','{}',0,1773140400,'simplefin',1,0),
      ('${owner}','owner-zero','Owner actual','checking','null','{}',0,1773140400,'user',0,0);
    INSERT INTO transaction_sim(user_id,transaction_id,position,enabled,execution_order) VALUES
      ('${owner}','claimed-zero',0,0,1),
      ('${owner}','pending-zero',1,0,2),
      ('${owner}','owner-zero',2,1,3);
    INSERT INTO transaction_claims(user_id,transaction_id,fulfills_rule_id,fulfills_occurrence_date) VALUES
      ('${owner}','claimed-zero','rent','2026-04-01');`);
}

test("current target repairs a claimed posted time on the candidate and then repeats read-only", async (t) => {
  const directory = await mkdtemp(join(tmpdir(), "waypoint-migration-posted-time-"));
  t.after(() => rm(directory, { recursive: true, force: true }));
  const { db, owner } = await fullBase(directory);
  await seedClaimedZeroPostedTime(db, owner);
  const originalHash = await sha256File(db);

  const result = await migrate(db);

  assert.match(result.stdout, /repair claimed posted time complete \(1 rows repaired\)/);
  assert.doesNotMatch(result.stdout, /verified, nothing to do/);
  assert.notEqual(await sha256File(db), originalHash);
  assert.equal(await rows(db, "SELECT id,posted_time,transaction_time FROM transactions ORDER BY id;"),
    "claimed-zero|1773140400|1773140400\nowner-zero|0|1773140400\npending-zero|0|1773140400");
  assert.equal(await rows(db, "SELECT transaction_id,enabled FROM transaction_sim ORDER BY transaction_id;"),
    "claimed-zero|0\nowner-zero|1\npending-zero|0");
  assert.equal(await rows(db, "PRAGMA integrity_check;"), "ok");
  assert.equal(await rows(db, "SELECT COUNT(*) FROM pragma_foreign_key_check;"), "0");
  const names = await backups(directory);
  assert.equal(names.length, 1);
  assert.equal(await rows(join(directory, names[0], "before.db"), "SELECT posted_time FROM transactions WHERE id='claimed-zero';"), "0");

  const completedHash = await sha256File(db);
  const repeat = await migrate(db);
  assert.match(repeat.stdout, /verified, nothing to do/);
  assert.equal(await sha256File(db), completedHash);
  assert.deepEqual(await backups(directory), names);
});

test("legacy checkpoint conversion repairs a zeroed bank posted time before timestamp normalization", async (t) => {
  const directory = await mkdtemp(join(tmpdir(), "waypoint-migration-posted-time-convert-"));
  t.after(() => rm(directory, { recursive: true, force: true }));
  const { db, owner } = await fullBase(directory);
  await toLegacyCheckpoints(db);
  await seedBankRows(db, owner, await secondUser(db));
  await sqlite(db, `UPDATE transactions SET posted_time = 0 WHERE user_id = '${owner}' AND id = 'settled-a';`);

  const result = await migrate(db);

  assert.match(result.stdout, /repair claimed posted time complete \(1 rows repaired\)/);
  assert.equal(await rows(db, `SELECT posted_time,transaction_time FROM transactions WHERE user_id = '${owner}' AND id = 'settled-a';`), "1773129600|1773129600");
  assert.equal(await rows(db, `SELECT s.enabled FROM transactions p JOIN transaction_sim s ON s.user_id=p.user_id AND s.transaction_id=p.id WHERE p.user_id = '${owner}' AND p.id = 'settled-a';`), "1");
  assert.equal(await rows(db, "PRAGMA integrity_check;"), "ok");
  assert.equal(await rows(db, "SELECT COUNT(*) FROM pragma_foreign_key_check;"), "0");
  const names = await backups(directory);
  assert.equal(names.length, 1);
  assert.equal(await rows(join(directory, names[0], "before.db"), "SELECT posted_time FROM transactions WHERE id='settled-a';"), "0");
});

test("failed claimed posted-time repair leaves the original byte-identical and retains the candidate backup", async (t) => {
  const directory = await mkdtemp(join(tmpdir(), "waypoint-migration-posted-time-failure-"));
  t.after(() => rm(directory, { recursive: true, force: true }));
  const { db, owner } = await fullBase(directory);
  await seedClaimedZeroPostedTime(db, owner);
  const stub = join(directory, "stub");
  const args = join(stub, "args");
  await mkdir(stub);
  await writeFile(join(stub, "repair-claimed-posted-time"), `#!/bin/sh\nprintf '%s\\n' "$@" > '${args}'\nexit 23\n`, { mode: 0o700 });
  const before = await sha256File(db);

  const error = await migrateFails(db, { PATH: `${stub}${delimiter}${tools}${delimiter}${process.env.PATH}` });

  assert.match(error.stderr, /Candidate claimed posted time repair failed/);
  assert.equal(await sha256File(db), before);
  assert.equal(await rows(db, "SELECT posted_time FROM transactions WHERE id='claimed-zero';"), "0");
  assert.match(await readFile(args, "utf8"), /\.analysis-backup\.[^\n]+\/candidate\.db/);
  const names = await backups(directory);
  assert.equal(names.length, 1);
  assert.equal(await rows(join(directory, names[0], "before.db"), "SELECT posted_time FROM transactions WHERE id='claimed-zero';"), "0");
});

test("retired provisional-posting satellite with missing key fails closed", async (t) => {
  const directory = await mkdtemp(join(tmpdir(), "waypoint-migration-provisional-shape-"));
  t.after(() => rm(directory, { recursive: true, force: true }));
  const { db } = await fullBase(directory);
  await sqlite(db, `CREATE TABLE transaction_provisional_postings(
      user_id TEXT NOT NULL,
      missing_key TEXT NOT NULL
    );`);
  const dumpBefore = (await sqlite(db, ".dump")).stdout;
  const error = await migrateFails(db);
  assert.match(error.stderr ?? error.stdout ?? "", /provisional posting/i);
  assert.equal((await sqlite(db, ".dump")).stdout, dumpBefore);
  assert.equal((await backups(directory)).length, 1);
});

test("complete target repeats read-only and preserves owner disables byte-identical", async (t) => {
  const directory = await mkdtemp(join(tmpdir(), "waypoint-migration-repeat-"));
  t.after(() => rm(directory, { recursive: true, force: true }));
  const { db, owner } = await fullBase(directory);
  const guest = await secondUser(db);
  await toLegacyCheckpoints(db);
  await seedBankRows(db, owner, guest);
  await migrate(db);
  await sqlite(db, `UPDATE transaction_sim SET enabled = 0 WHERE user_id = '${owner}' AND transaction_id = 'settled-a';`);
  await seedAnalysisChain(db, owner);
  const hashBefore = await sha256File(db);
  const analysisBefore = await analysisSnapshot(db);
  const backupsBefore = await backups(directory);

  const result = await migrate(db);
  assert.match(result.stdout, /verified, nothing to do/);
  assert.equal(await sha256File(db), hashBefore);
  assert.deepEqual(await backups(directory), backupsBefore);
  assert.equal(await analysisSnapshot(db), analysisBefore);
  assert.equal(await rows(db, `SELECT enabled FROM transaction_sim WHERE user_id = '${owner}' AND transaction_id = 'settled-a';`), "0");
});

test("a database without retired friendships stays current and keeps its data", async (t) => {
  const directory = await mkdtemp(join(tmpdir(), "waypoint-migration-friends-"));
  t.after(() => rm(directory, { recursive: true, force: true }));
  const { db } = await fullBase(directory);
  assert.equal(await rows(db, "SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name='friendships';"), "0");
  const accountsBefore = await rows(db, "SELECT user_id,id,position,name,kind,enabled FROM accounts;");
  const usersBefore = await rows(db, "SELECT id, issuer, subject FROM users ORDER BY id;");

  const result = await migrate(db);
  assert.match(result.stdout, /verified, nothing to do/);

  assert.equal(await rows(db, "SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name='friendships';"), "0");
  assert.equal(await rows(db, "SELECT user_id,id,position,name,kind,enabled FROM accounts;"), accountsBefore);
  assert.equal(await rows(db, "SELECT id, issuer, subject FROM users ORDER BY id;"), usersBefore);
  assert.deepEqual(await backups(directory), []);
});

test("existing friendships survive migration byte-identical", async (t) => {
  const directory = await mkdtemp(join(tmpdir(), "waypoint-migration-friendrows-"));
  t.after(() => rm(directory, { recursive: true, force: true }));
  const { db, owner } = await fullBase(directory);
  const guest = await secondUser(db);
  await sqlite(db, `CREATE TABLE friendships(user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE, friend_user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE, display_name TEXT NOT NULL DEFAULT '', created_at INTEGER NOT NULL, PRIMARY KEY(user_id, friend_user_id));
    INSERT INTO friendships(user_id, friend_user_id, display_name, created_at) VALUES
    ('${owner}', '${guest}', 'Guest', 100),
    ('${guest}', '${owner}', 'Owner', 101);`);
  const friendsBefore = await rows(db, "SELECT user_id, friend_user_id, display_name, created_at FROM friendships ORDER BY 1, 2;");

  const result = await migrate(db);
  assert.match(result.stdout, /verified, nothing to do/);
  assert.equal(await rows(db, "SELECT user_id, friend_user_id, display_name, created_at FROM friendships ORDER BY 1, 2;"), friendsBefore);
  assert.deepEqual(await backups(directory), []);
});

test("pre-display database gains backfilled passthrough displays with data preserved", async (t) => {
  const directory = await mkdtemp(join(tmpdir(), "waypoint-migration-displays-"));
  t.after(() => rm(directory, { recursive: true, force: true }));
  const { db, owner } = await fullBase(directory);
  await sqlite(db, `INSERT INTO accounts(user_id,id,position,name,kind,enabled) VALUES ('${owner}','checking',0,'Checking','cash',1);`);
  // Model a deployed database from before account displays existed.
  await sqlite(db, `DROP TABLE account_displays;`);
  const accountsBefore = await rows(db, "SELECT user_id,id,position,name,kind,enabled FROM accounts;");
  const usersBefore = await rows(db, "SELECT id, issuer, subject FROM users ORDER BY id;");

  const result = await migrate(db);
  assert.doesNotMatch(result.stdout, /verified, nothing to do/);

  assert.equal(await rows(db, "SELECT user_id, account_id, display_json FROM account_displays LIMIT 0;"), "");
  assert.equal(
    await rows(db, "SELECT account_id, display_json FROM account_displays;"),
    `checking|{"name":"Checking","components":[{"accountId":"checking","role":"primary"}],"interestScheduleId":"","paymentScheduleId":""}`,
  );
  assert.equal(await rows(db, "SELECT user_id,id,position,name,kind,enabled FROM accounts;"), accountsBefore);
  assert.equal(await rows(db, "SELECT id, issuer, subject FROM users ORDER BY id;"), usersBefore);
  assert.equal(await rows(db, "PRAGMA integrity_check;"), "ok");
  assert.equal(await rows(db, "SELECT COUNT(*) FROM pragma_foreign_key_check;"), "0");
  assert.equal((await backups(directory)).length, 1);

  // The provisioned target now repeats read-only.
  const hashAfter = await sha256File(db);
  const repeat = await migrate(db);
  assert.match(repeat.stdout, /verified, nothing to do/);
  assert.equal(await sha256File(db), hashAfter);
});

test("existing account displays survive migration byte-identical", async (t) => {
  const directory = await mkdtemp(join(tmpdir(), "waypoint-migration-displayrows-"));
  t.after(() => rm(directory, { recursive: true, force: true }));
  const { db, owner } = await fullBase(directory);
  await sqlite(db, `INSERT INTO accounts(user_id,id,position,name,kind,enabled) VALUES ('${owner}','principal',0,'Principal','debt',1), ('${owner}','interest',1,'Interest','debt',1);`);
  await sqlite(db, `INSERT INTO account_displays(user_id, account_id, display_json) VALUES
    ('${owner}', 'principal', '{"name":"Loan","components":[{"accountId":"principal","role":"principal"},{"accountId":"interest","role":"interest"}],"interestScheduleId":"charge","paymentScheduleId":"pay"}');`);
  const displaysBefore = await rows(db, "SELECT user_id, account_id, display_json FROM account_displays ORDER BY 1, 2;");

  const result = await migrate(db);
  assert.match(result.stdout, /verified, nothing to do/);
  assert.equal(await rows(db, "SELECT user_id, account_id, display_json FROM account_displays ORDER BY 1, 2;"), displaysBefore);
  assert.deepEqual(await backups(directory), []);
});

test("partial account displays schema fails closed with the original unchanged", async (t) => {
  const directory = await mkdtemp(join(tmpdir(), "waypoint-migration-displayshape-"));
  t.after(() => rm(directory, { recursive: true, force: true }));
  const { db } = await fullBase(directory);
  await sqlite(db, `DROP TABLE account_displays;
    CREATE TABLE account_displays(user_id TEXT NOT NULL, account_id TEXT NOT NULL);`);
  const expected = (await sqlite(db, ".dump")).stdout;

  await migrateFails(db);
  assert.equal((await sqlite(db, ".dump")).stdout, expected);
  assert.deepEqual(await backups(directory), []);
});

test("pre-sidecar database gains empty suppression and available-balance tables with data preserved", async (t) => {
  const directory = await mkdtemp(join(tmpdir(), "waypoint-migration-sidecars-"));
  t.after(() => rm(directory, { recursive: true, force: true }));
  const { db, owner } = await fullBase(directory);
  await sqlite(db, `INSERT INTO accounts(user_id,id,position,name,kind,enabled) VALUES ('${owner}','checking',0,'Checking','cash',1);`);
  // Model a deployed database from before the required sidecars existed.
  await sqlite(db, `DROP TABLE checkpoint_available_balances;
    DROP TABLE suppressed_sync_keys;`);
  const accountsBefore = await rows(db, "SELECT user_id,id,position,name,kind,enabled FROM accounts;");
  const usersBefore = await rows(db, "SELECT id, issuer, subject FROM users ORDER BY id;");

  const result = await migrate(db);
  assert.doesNotMatch(result.stdout, /verified, nothing to do/);

  assert.equal(await rows(db, "SELECT user_id, provider, bridge_account_id, bank_transaction_id, suppressed_at FROM suppressed_sync_keys LIMIT 0;"), "");
  assert.equal(await rows(db, "SELECT user_id, model_account_id, observed_at, available_balance FROM checkpoint_available_balances LIMIT 0;"), "");
  assert.equal(await rows(db, "SELECT COUNT(*) FROM suppressed_sync_keys;"), "0");
  assert.equal(await rows(db, "SELECT COUNT(*) FROM checkpoint_available_balances;"), "0");
  assert.equal(await rows(db, "SELECT user_id,id,position,name,kind,enabled FROM accounts;"), accountsBefore);
  assert.equal(await rows(db, "SELECT id, issuer, subject FROM users ORDER BY id;"), usersBefore);
  assert.equal(await rows(db, "PRAGMA integrity_check;"), "ok");
  assert.equal(await rows(db, "SELECT COUNT(*) FROM pragma_foreign_key_check;"), "0");
  assert.equal((await backups(directory)).length, 1);

  // The provisioned target now repeats read-only.
  const hashAfter = await sha256File(db);
  const repeat = await migrate(db);
  assert.match(repeat.stdout, /verified, nothing to do/);
  assert.equal(await sha256File(db), hashAfter);
});

test("existing sidecar rows survive migration byte-identical", async (t) => {
  const directory = await mkdtemp(join(tmpdir(), "waypoint-migration-sidecar-rows-"));
  t.after(() => rm(directory, { recursive: true, force: true }));
  const { db, owner } = await fullBase(directory);
  await sqlite(db, `INSERT INTO accounts(user_id,id,position,name,kind,enabled) VALUES ('${owner}','checking',0,'Checking','cash',1);`);
  await sqlite(db, `INSERT INTO account_displays(user_id,account_id,display_json) VALUES ('${owner}','checking','{"name":"Checking","components":[{"accountId":"checking","role":"primary"}],"interestScheduleId":"","paymentScheduleId":""}');`);
  await sqlite(db, `INSERT INTO checkpoints(user_id, id, position, model_account_id, balance, source, observed_at) VALUES ('${owner}', 1, 0, 'checking', 100, 'banksync', 1773187199);`);
  await sqlite(db, `INSERT INTO checkpoint_available_balances(user_id, model_account_id, observed_at, available_balance) VALUES ('${owner}', 'checking', 1773187199, 90);`);
  await sqlite(db, `INSERT INTO suppressed_sync_keys(user_id, provider, bridge_account_id, bank_transaction_id, suppressed_at) VALUES ('${owner}', 'banksync', 'bridge-checking', 'tx-1', 123);`);
  const suppressedBefore = await rows(db, "SELECT user_id, provider, bridge_account_id, bank_transaction_id, suppressed_at FROM suppressed_sync_keys ORDER BY 1, 2, 3, 4;");
  const availableBefore = await rows(db, "SELECT user_id, model_account_id, observed_at, available_balance FROM checkpoint_available_balances ORDER BY 1, 2, 3;");

  const result = await migrate(db);
  assert.match(result.stdout, /verified, nothing to do/);
  assert.equal(await rows(db, "SELECT user_id, provider, bridge_account_id, bank_transaction_id, suppressed_at FROM suppressed_sync_keys ORDER BY 1, 2, 3, 4;"), suppressedBefore);
  assert.equal(await rows(db, "SELECT user_id, model_account_id, observed_at, available_balance FROM checkpoint_available_balances ORDER BY 1, 2, 3;"), availableBefore);
  assert.deepEqual(await backups(directory), []);
});

test("partial sidecar schemas fail closed with the original unchanged", async (t) => {
  const directory = await mkdtemp(join(tmpdir(), "waypoint-migration-sidecar-shape-"));
  t.after(() => rm(directory, { recursive: true, force: true }));
  const { db } = await fullBase(directory);
  await sqlite(db, `DROP TABLE checkpoint_available_balances;
    CREATE TABLE checkpoint_available_balances(user_id TEXT, model_account_id TEXT, observed_at INTEGER, available_balance REAL, PRIMARY KEY(user_id, model_account_id, observed_at));`);
  const expected = (await sqlite(db, ".dump")).stdout;

  const error = await migrateFails(db);
  assert.match(error.stderr ?? error.stdout ?? "", /Incomplete available-balance schema/);
  assert.equal((await sqlite(db, ".dump")).stdout, expected);
  assert.deepEqual(await backups(directory), []);
});

test("pre-derived-statement database gains empty allocation tables with data preserved", async (t) => {
  const directory = await mkdtemp(join(tmpdir(), "waypoint-migration-card-statements-"));
  t.after(() => rm(directory, { recursive: true, force: true }));
  const { db, owner } = await fullBase(directory);
  await sqlite(db, `INSERT INTO accounts(user_id,id,position,name,kind,enabled) VALUES ('${owner}','checking',0,'Checking','cash',1);`);
  // Model a deployed database from before derived card statements existed.
  await sqlite(db, `DROP TABLE statement_allocations;
    DROP TABLE statement_allocation_events;
    DELETE FROM schema_migrations WHERE name = 'derived-card-statements-v1';`);
  const accountsBefore = await rows(db, "SELECT user_id,id,position,name,kind,enabled FROM accounts;");
  const usersBefore = await rows(db, "SELECT id, issuer, subject FROM users ORDER BY id;");

  const result = await migrate(db);
  assert.doesNotMatch(result.stdout, /verified, nothing to do/);

  assert.equal(await rows(db, "SELECT COUNT(*) FROM sqlite_schema WHERE type='table' AND name='card_statements';"), "0");
  assert.equal(await rows(db, "SELECT user_id, id, position, statement_id, transaction_id, amount, state, evidence, actor, created_at, updated_at FROM statement_allocations LIMIT 0;"), "");
  assert.equal(await rows(db, "SELECT user_id, id, allocation_id, action, actor, created_at FROM statement_allocation_events LIMIT 0;"), "");
  assert.equal(await rows(db, "SELECT COUNT(*) FROM statement_allocations;"), "0");
  assert.equal(await rows(db, "SELECT COUNT(*) FROM statement_allocation_events;"), "0");
  assert.equal(await rows(db, "SELECT COUNT(*) FROM schema_migrations WHERE name='derived-card-statements-v1';"), "1");
  assert.equal(await rows(db, "SELECT user_id,id,position,name,kind,enabled FROM accounts;"), accountsBefore);
  assert.equal(await rows(db, "SELECT id, issuer, subject FROM users ORDER BY id;"), usersBefore);
  assert.equal(await rows(db, "PRAGMA integrity_check;"), "ok");
  assert.equal(await rows(db, "SELECT COUNT(*) FROM pragma_foreign_key_check;"), "0");
  assert.equal((await backups(directory)).length, 1);

  // The provisioned target now repeats read-only.
  const hashAfter = await sha256File(db);
  const repeat = await migrate(db);
  assert.match(repeat.stdout, /verified, nothing to do/);
  assert.equal(await sha256File(db), hashAfter);
});

test("legacy recorded statements are rekeyed to derived identities and dropped", async (t) => {
  const directory = await mkdtemp(join(tmpdir(), "waypoint-migration-card-statement-rows-"));
  t.after(() => rm(directory, { recursive: true, force: true }));
  const { db, owner } = await fullBase(directory);
  await sqlite(db, `INSERT INTO accounts(user_id,id,position,name,kind,enabled) VALUES ('${owner}','checking',0,'Checking','cash',1);`);
  await sqlite(db, `INSERT INTO transactions(user_id,id,name,source_account_id,destination_account_ids,amount_resolution_json,posted_time,transaction_time,source,pending,void) VALUES ('${owner}','payment','Card payoff','checking','null','{}',1773140400,1773129600,'user',0,0);`);
  // Rebuild the legacy three-table shape with allocation rows pointing at a
  // recorded statement id, including the now-retired statement FK.
  await sqlite(db, `PRAGMA foreign_keys=OFF;
    CREATE TABLE card_statements (
      user_id TEXT NOT NULL, id TEXT NOT NULL, position INTEGER NOT NULL,
      account_id TEXT NOT NULL, closing_date TEXT NOT NULL, due_date TEXT NOT NULL,
      balance REAL NOT NULL, currency TEXT NOT NULL DEFAULT 'USD',
      source TEXT NOT NULL DEFAULT 'user', note TEXT NOT NULL DEFAULT '',
      created_at INTEGER NOT NULL, PRIMARY KEY(user_id,id));
    INSERT INTO card_statements(user_id,id,position,account_id,closing_date,due_date,balance,currency,source,note,created_at) VALUES ('${owner}','stmt-1',0,'checking','2026-03-10','2026-03-25',100,'USD','user','',1773187199);
    CREATE TABLE statement_allocations_legacy (
      user_id TEXT NOT NULL, id TEXT NOT NULL, position INTEGER NOT NULL,
      statement_id TEXT NOT NULL, transaction_id TEXT NOT NULL, amount REAL NOT NULL,
      state TEXT NOT NULL, evidence TEXT NOT NULL DEFAULT '', actor TEXT NOT NULL DEFAULT '',
      created_at INTEGER NOT NULL, updated_at INTEGER NOT NULL, PRIMARY KEY(user_id,id),
      UNIQUE(user_id,transaction_id),
      FOREIGN KEY(user_id,statement_id) REFERENCES card_statements(user_id,id));
    INSERT INTO statement_allocations_legacy SELECT user_id,id,position,statement_id,transaction_id,amount,state,evidence,actor,created_at,updated_at FROM statement_allocations;
    DROP TABLE statement_allocations;
    ALTER TABLE statement_allocations_legacy RENAME TO statement_allocations;
    INSERT INTO statement_allocations(user_id,id,position,statement_id,transaction_id,amount,state,evidence,actor,created_at,updated_at) VALUES ('${owner}','alloc-1',0,'stmt-1','payment',60.20,'confirmed','test','owner',1773187199,1773187199);
    INSERT INTO statement_allocation_events(user_id,id,allocation_id,action,actor,created_at) VALUES ('${owner}',1,'alloc-1','created','owner',1773187199);
    DELETE FROM schema_migrations WHERE name = 'derived-card-statements-v1';
    INSERT INTO schema_migrations(name) VALUES ('recorded-card-statements-v1');`);

  const result = await migrate(db);
  assert.doesNotMatch(result.stdout, /verified, nothing to do/);
  assert.equal(await rows(db, "SELECT COUNT(*) FROM sqlite_schema WHERE type='table' AND name='card_statements';"), "0");
  assert.equal(await rows(db, "SELECT statement_id FROM statement_allocations;"), "2026-03-10~checking");
  assert.equal(await rows(db, "SELECT COUNT(*) FROM statement_allocations WHERE statement_id='stmt-1';"), "0");
  assert.equal(await rows(db, "SELECT action FROM statement_allocation_events;"), "created");
  assert.equal(await rows(db, "SELECT COUNT(*) FROM pragma_foreign_key_list('statement_allocations') WHERE \"table\"='card_statements';"), "0");
  assert.equal(await rows(db, "SELECT COUNT(*) FROM schema_migrations WHERE name='recorded-card-statements-v1';"), "0");
  assert.equal(await rows(db, "SELECT COUNT(*) FROM schema_migrations WHERE name='derived-card-statements-v1';"), "1");
  assert.equal(await rows(db, "PRAGMA integrity_check;"), "ok");
  assert.equal(await rows(db, "SELECT COUNT(*) FROM pragma_foreign_key_check;"), "0");

  const hashAfter = await sha256File(db);
  const repeat = await migrate(db);
  assert.match(repeat.stdout, /verified, nothing to do/);
  assert.equal(await sha256File(db), hashAfter);
});

test("legacy allocations without a recorded statement row fail closed", async (t) => {
  const directory = await mkdtemp(join(tmpdir(), "waypoint-migration-card-statement-unmapped-"));
  t.after(() => rm(directory, { recursive: true, force: true }));
  const { db, owner } = await fullBase(directory);
  await sqlite(db, `INSERT INTO accounts(user_id,id,position,name,kind,enabled) VALUES ('${owner}','checking',0,'Checking','cash',1);`);
  await sqlite(db, `INSERT INTO transactions(user_id,id,name,source_account_id,destination_account_ids,amount_resolution_json,posted_time,transaction_time,source,pending,void) VALUES ('${owner}','payment','Card payoff','checking','null','{}',1773140400,1773129600,'user',0,0);`);
  // Rebuild the legacy three-table shape, then point one allocation at a
  // statement row that does not exist, so the rekey cannot map it.
  await sqlite(db, `PRAGMA foreign_keys=OFF;
    CREATE TABLE card_statements (
      user_id TEXT NOT NULL, id TEXT NOT NULL, position INTEGER NOT NULL,
      account_id TEXT NOT NULL, closing_date TEXT NOT NULL, due_date TEXT NOT NULL,
      balance REAL NOT NULL, currency TEXT NOT NULL DEFAULT 'USD',
      source TEXT NOT NULL DEFAULT 'user', note TEXT NOT NULL DEFAULT '',
      created_at INTEGER NOT NULL, PRIMARY KEY(user_id,id));
    INSERT INTO card_statements(user_id,id,position,account_id,closing_date,due_date,balance,currency,source,note,created_at) VALUES ('${owner}','stmt-1',0,'checking','2026-03-10','2026-03-25',100,'USD','user','',1773187199);
    CREATE TABLE statement_allocations_legacy (
      user_id TEXT NOT NULL, id TEXT NOT NULL, position INTEGER NOT NULL,
      statement_id TEXT NOT NULL, transaction_id TEXT NOT NULL, amount REAL NOT NULL,
      state TEXT NOT NULL, evidence TEXT NOT NULL DEFAULT '', actor TEXT NOT NULL DEFAULT '',
      created_at INTEGER NOT NULL, updated_at INTEGER NOT NULL, PRIMARY KEY(user_id,id),
      UNIQUE(user_id,transaction_id));
    INSERT INTO statement_allocations_legacy SELECT user_id,id,position,statement_id,transaction_id,amount,state,evidence,actor,created_at,updated_at FROM statement_allocations;
    DROP TABLE statement_allocations;
    ALTER TABLE statement_allocations_legacy RENAME TO statement_allocations;
    INSERT INTO statement_allocations(user_id,id,position,statement_id,transaction_id,amount,state,evidence,actor,created_at,updated_at) VALUES ('${owner}','alloc-1',0,'stmt-missing','payment',60.20,'confirmed','test','owner',1773187199,1773187199);
    DELETE FROM schema_migrations WHERE name = 'derived-card-statements-v1';
    INSERT INTO schema_migrations(name) VALUES ('recorded-card-statements-v1');`);
  const expected = (await sqlite(db, ".dump")).stdout;

  const error = await migrateFails(db);
  assert.match(error.stderr ?? error.stdout ?? "", /without a recorded statement row/);
  assert.equal((await sqlite(db, ".dump")).stdout, expected);
});

test("explicitly selected legacy cards are promoted without name-based guesses", async (t) => {
  const directory = await mkdtemp(join(tmpdir(), "waypoint-migration-card-kind-"));
  t.after(() => rm(directory, { recursive: true, force: true }));
  const { db, owner } = await fullBase(directory);
  await sqlite(db, `INSERT INTO accounts(user_id,id,position,name,kind,enabled) VALUES
    ('${owner}','legacy_card',0,'Legacy','debt',1),
    ('${owner}','named_card',1,'Named card','debt',1),
    ('${owner}','loan',2,'Loan','debt',1);`);
  await sqlite(db, `INSERT INTO safe_spending_settings(user_id,id,settings_json) VALUES ('${owner}',1,'{"accountIds":["legacy_card"]}')
    ON CONFLICT(user_id,id) DO UPDATE SET settings_json=excluded.settings_json;`);
  await sqlite(db, `DROP TABLE statement_allocations;
    DROP TABLE statement_allocation_events;
    DELETE FROM schema_migrations WHERE name = 'derived-card-statements-v1';`);

  const result = await migrate(db);
  assert.match(result.stdout, /promoted 1 explicitly selected legacy card/);
  assert.equal(await rows(db, "SELECT kind FROM accounts WHERE id='legacy_card';"), "credit_card");
  assert.equal(await rows(db, "SELECT kind FROM accounts WHERE id='named_card';"), "debt");
  assert.equal(await rows(db, "SELECT kind FROM accounts WHERE id='loan';"), "debt");
  assert.equal(await rows(db, "SELECT json_extract(settings_json,'$.cardAccountIds') FROM safe_spending_settings;"), '["legacy_card"]');

  const hashAfter = await sha256File(db);
  const repeat = await migrate(db);
  assert.match(repeat.stdout, /verified, nothing to do/);
  assert.equal(await sha256File(db), hashAfter);
});

test("current-schema database with explicit debt selection still promotes cards", async (t) => {
  const directory = await mkdtemp(join(tmpdir(), "waypoint-migration-card-kind-current-"));
  t.after(() => rm(directory, { recursive: true, force: true }));
  const { db, owner } = await fullBase(directory);
  await sqlite(db, `INSERT INTO accounts(user_id,id,position,name,kind,enabled) VALUES
    ('${owner}','legacy_card',0,'Legacy','debt',1);`);
  await sqlite(db, `INSERT INTO safe_spending_settings(user_id,id,settings_json) VALUES ('${owner}',1,'{"accountIds":["legacy_card"]}')
    ON CONFLICT(user_id,id) DO UPDATE SET settings_json=excluded.settings_json;`);

  const result = await migrate(db);
  assert.doesNotMatch(result.stdout, /verified, nothing to do/);
  assert.match(result.stdout, /promoted 1 explicitly selected legacy card/);
  assert.equal(await rows(db, "SELECT kind FROM accounts WHERE id='legacy_card';"), "credit_card");

  const hashAfterCurrent = await sha256File(db);
  const repeatCurrent = await migrate(db);
  assert.match(repeatCurrent.stdout, /verified, nothing to do/);
  assert.equal(await sha256File(db), hashAfterCurrent);
});

test("partial card statement schema fails closed with the original unchanged", async (t) => {
  const directory = await mkdtemp(join(tmpdir(), "waypoint-migration-card-statement-shape-"));
  t.after(() => rm(directory, { recursive: true, force: true }));
  const { db } = await fullBase(directory);
  await sqlite(db, `DROP TABLE statement_allocation_events;`);
  const expected = (await sqlite(db, ".dump")).stdout;

  const error = await migrateFails(db);
  assert.match(error.stderr ?? error.stdout ?? "", /Partial derived statement schema/);
  assert.equal((await sqlite(db, ".dump")).stdout, expected);
  assert.deepEqual(await backups(directory), []);
});

test("card statement marker mismatch fails closed with the original unchanged", async (t) => {
  const directory = await mkdtemp(join(tmpdir(), "waypoint-migration-card-statement-marker-"));
  t.after(() => rm(directory, { recursive: true, force: true }));
  const { db } = await fullBase(directory);
  await sqlite(db, `DELETE FROM schema_migrations WHERE name = 'derived-card-statements-v1';`);
  const expected = (await sqlite(db, ".dump")).stdout;

  const error = await migrateFails(db);
  assert.match(error.stderr ?? error.stdout ?? "", /Partial derived statement schema/);
  assert.equal((await sqlite(db, ".dump")).stdout, expected);
  assert.deepEqual(await backups(directory), []);
});

test("account displays with columns but without constraints fail closed", async (t) => {
  const directory = await mkdtemp(join(tmpdir(), "waypoint-migration-displayconstraints-"));
  t.after(() => rm(directory, { recursive: true, force: true }));
  const { db } = await fullBase(directory);
  await sqlite(db, `DROP TABLE account_displays;
    CREATE TABLE account_displays(user_id TEXT NOT NULL, account_id TEXT NOT NULL, display_json TEXT NOT NULL);`);
  const expected = (await sqlite(db, ".dump")).stdout;

  const error = await migrateFails(db);
  assert.match(error.stderr ?? error.stdout ?? "", /Incomplete account displays schema/);
  assert.equal((await sqlite(db, ".dump")).stdout, expected);
  assert.deepEqual(await backups(directory), []);
});

test("account displays with wrong delete action fail closed", async (t) => {
  const directory = await mkdtemp(join(tmpdir(), "waypoint-migration-displaycascade-"));
  t.after(() => rm(directory, { recursive: true, force: true }));
  const { db } = await fullBase(directory);
  await sqlite(db, `DROP TABLE account_displays;
    CREATE TABLE account_displays (
      user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
      account_id TEXT NOT NULL,
      display_json TEXT NOT NULL,
      PRIMARY KEY(user_id, account_id),
      FOREIGN KEY(user_id, account_id) REFERENCES accounts(user_id, id)
    );`);
  const expected = (await sqlite(db, ".dump")).stdout;

  const error = await migrateFails(db);
  assert.match(error.stderr ?? error.stdout ?? "", /Incomplete account displays schema/);
  assert.equal((await sqlite(db, ".dump")).stdout, expected);
  assert.deepEqual(await backups(directory), []);
});

test("pre-sharing database gains empty sharing tracks, validates, and serves sharing flows", async (t) => {
  const directory = await mkdtemp(join(tmpdir(), "waypoint-migration-sharing-"));
  t.after(() => rm(directory, { recursive: true, force: true }));
  const { db, owner } = await fullBase(directory);
  const guest = await secondUser(db);
  await sqlite(db, `INSERT INTO accounts(user_id,id,position,name,kind,enabled) VALUES ('${owner}','checking',0,'Checking','cash',1);`);
  await sqlite(db, `CREATE TABLE friendships(user_id TEXT NOT NULL, friend_user_id TEXT NOT NULL, display_name TEXT NOT NULL DEFAULT '', created_at INTEGER NOT NULL, PRIMARY KEY(user_id, friend_user_id));
    INSERT INTO friendships(user_id, friend_user_id, display_name, created_at) VALUES
    ('${owner}', '${guest}', 'Guest', 100);`);
  // Model a deployed database from before the current sharing tracks existed.
  // Retired split tables are not provisioned on a current target.
  const sharingTables = ["sharing_grants", "sharing_copies", "inbox_share_state", "sharing_policies",
    "sharing_visibility", "sharing_audit", "sharing_requests"];
  await sqlite(db, sharingTables.map((table) => `DROP TABLE ${table};`).join("\n"));
  const usersBefore = await rows(db, "SELECT id, issuer, subject FROM users ORDER BY id;");
  const friendsBefore = await rows(db, "SELECT user_id, friend_user_id, display_name, created_at FROM friendships ORDER BY 1, 2;");
  const accountsBefore = await rows(db, "SELECT user_id,id,position,name,kind,enabled FROM accounts;");

  const result = await migrate(db);
  assert.doesNotMatch(result.stdout, /verified, nothing to do/);

  for (const table of sharingTables) {
    assert.equal(await rows(db, `SELECT COUNT(*) FROM ${table};`), "0");
  }
  assert.equal(await rows(db, "SELECT id, issuer, subject FROM users ORDER BY id;"), usersBefore);
  assert.equal(await rows(db, "SELECT user_id, friend_user_id, display_name, created_at FROM friendships ORDER BY 1, 2;"), friendsBefore);
  assert.equal(await rows(db, "SELECT user_id,id,position,name,kind,enabled FROM accounts;"), accountsBefore);
  assert.equal(await rows(db, "PRAGMA integrity_check;"), "ok");
  assert.equal(await rows(db, "SELECT COUNT(*) FROM pragma_foreign_key_check;"), "0");

  // Schema setup validates the migrated database without changing it.
  const setupHashBefore = await sha256File(db);
  await run(join(tools, "setupdb"), ["--db", db]);
  assert.equal(await sha256File(db), setupHashBefore);

  // Every sharing track serves its flow against the migrated schema.
  await run("go", ["test", "./internal/store/adapters/sqlite/", "-run", "TestSharingMigratedDatabaseFlows", "-count=1"], {
    cwd: new URL("../backend/", import.meta.url).pathname,
    env: { ...process.env, CGO_ENABLED: "0", WAYPOINT_MIGRATED_DB: db },
  });

  const names = await backups(directory);
  assert.equal(names.length, 1);

  // The provisioned target now repeats read-only with sharing rows intact.
  const hashAfter = await sha256File(db);
  const repeat = await migrate(db);
  assert.match(repeat.stdout, /verified, nothing to do/);
  assert.equal(await sha256File(db), hashAfter);
  assert.deepEqual(await backups(directory), names);
});

test("final checkpoints gain the additive flat projection schema", async (t) => {
  const directory = await mkdtemp(join(tmpdir(), "waypoint-migration-projection-"));
  t.after(() => rm(directory, { recursive: true, force: true }));
  const { db, owner } = await fullBase(directory);
  await sqlite(db, `INSERT INTO accounts(user_id,id,position,name,kind,enabled) VALUES ('${owner}','checking',0,'Checking','cash',1);`);
  await sqlite(db, `INSERT INTO checkpoints(user_id,id,position,model_account_id,balance,source,observed_at) VALUES ('${owner}',1,0,'checking',100,'user',${DAY_CLOSE_0310});`);
  await sqlite(db, `INSERT INTO transactions(user_id,id,name,source_account_id,destination_account_ids,amount_resolution_json,posted_time,transaction_time,source,pending,void) VALUES ('${owner}','settled-a','Grocer','checking','null','{}',1773140400,1773129600,'banksync',0,0);`);
  await sqlite(db, `INSERT INTO transaction_sim(user_id,transaction_id,position,enabled,execution_order) VALUES ('${owner}','settled-a',0,1,0);`);
  await sqlite(db, `INSERT INTO entity_ids(user_id,id,kind) VALUES ('${owner}','settled-a','transaction');`);
  await removeProjection(db);
  const accountsBefore = await rows(db, "SELECT user_id,id,position,name,kind,enabled FROM accounts;");
  const transactionsBefore = await rows(db, "SELECT user_id,id,name,source_account_id,amount_resolution_json,posted_time,transaction_time,source,pending,void FROM transactions;");

  const result = await migrate(db);
  assert.doesNotMatch(result.stdout, /verified, nothing to do/);

  assert.equal(await rows(db, "SELECT COUNT(*) FROM sqlite_schema WHERE type='table' AND name IN ('provider_connections','projection_states','projection_results','projection_events','monte_carlo_statistics','evaluation_outputs');"), "6");
  assert.equal(await rows(db, "SELECT COUNT(*) FROM sqlite_schema WHERE type='table' AND name IN ('projection_slices','projection_rows');"), "0");
  assert.equal(await rows(db, "SELECT COUNT(*) FROM pragma_table_info('checkpoints') WHERE name='provider';"), "1");
  assert.equal(await rows(db, "SELECT COUNT(*) FROM pragma_table_info('transactions') WHERE name IN ('projection_slice_id','event_json','applied_amount','outcome');"), "0");
  assert.equal(await rows(db, "SELECT COUNT(*) FROM pragma_table_info('projection_states') WHERE name='dirty';"), "1");
  assert.equal(await rows(db, "SELECT COUNT(*) FROM pragma_table_info('monte_carlo_statistics') WHERE name='projection_state_id';"), "1");
  assert.equal(await rows(db, "SELECT COUNT(*) FROM projection_states;"), "0");
  assert.equal(await rows(db, "SELECT dflt_value FROM pragma_table_info('projection_states') WHERE name='trial_count';"), "400");
  assert.equal(await rows(db, "SELECT user_id,id,position,name,kind,enabled FROM accounts;"), accountsBefore);
  assert.equal(await rows(db, "SELECT user_id,id,name,source_account_id,amount_resolution_json,posted_time,transaction_time,source,pending,void FROM transactions;"), transactionsBefore);
  assert.equal(await rows(db, "PRAGMA integrity_check;"), "ok");
  assert.equal(await rows(db, "SELECT COUNT(*) FROM pragma_foreign_key_check;"), "0");

  const hashAfter = await sha256File(db);
  const backupsBefore = await backups(directory);
  const repeat = await migrate(db);
  assert.match(repeat.stdout, /verified, nothing to do/);
  assert.equal(await sha256File(db), hashAfter);
  assert.deepEqual(await backups(directory), backupsBefore);
});

test("historical forward no-op checkpoints are pruned with owner rows preserved", async (t) => {
  const directory = await mkdtemp(join(tmpdir(), "waypoint-migration-noop-"));
  t.after(() => rm(directory, { recursive: true, force: true }));
  const { db, owner } = await fullBase(directory);
  await sqlite(db, `INSERT INTO accounts(user_id,id,position,name,kind,enabled) VALUES ('${owner}','checking',0,'Checking','cash',1);`);
  await sqlite(db, `INSERT INTO checkpoints(user_id,id,position,model_account_id,balance,source,provider,observed_at) VALUES
    ('${owner}',1,0,'checking',100,'banksync','simplefin',${DAY_CLOSE_0310}),
    ('${owner}',2,1,'checking',100,'banksync','simplefin',${DAY_CLOSE_0311}),
    ('${owner}',3,2,'checking',150,'user','',${DAY_CLOSE_0311 + 86400});`);
  assert.equal(await rows(db, "SELECT COUNT(*) FROM checkpoints;"), "3");

  const result = await migrate(db);
  assert.match(result.stdout, /noop checkpoint prune complete/);
  assert.equal(await rows(db, "SELECT COUNT(*) FROM checkpoints;"), "2");
  assert.equal(
    await rows(db, "SELECT account_id, display_json FROM account_displays;"),
    `checking|{"name":"Checking","components":[{"accountId":"checking","role":"primary"}],"interestScheduleId":"","paymentScheduleId":""}`,
  );
  assert.equal(await rows(db, `SELECT COUNT(*) FROM checkpoints WHERE source = 'user';`), "1");
  assert.equal(await rows(db, `SELECT balance FROM checkpoints WHERE observed_at = ${DAY_CLOSE_0310};`), "100.0");
  assert.equal(await rows(db, `SELECT balance FROM checkpoints WHERE observed_at = ${DAY_CLOSE_0311 + 86400};`), "150.0");
  assert.equal(await rows(db, `SELECT COUNT(*) FROM checkpoints WHERE observed_at = ${DAY_CLOSE_0311};`), "0");
  assert.equal(await rows(db, "PRAGMA integrity_check;"), "ok");
  assert.equal(await rows(db, "SELECT COUNT(*) FROM pragma_foreign_key_check;"), "0");

  const hashAfter = await sha256File(db);
  const backupsBefore = await backups(directory);
  const repeat = await migrate(db);
  assert.match(repeat.stdout, /verified, nothing to do/);
  assert.equal(await sha256File(db), hashAfter);
  assert.deepEqual(await backups(directory), backupsBefore);
});

test("pre-display-basis database provisions the column before the no-op prune", async (t) => {
  const directory = await mkdtemp(join(tmpdir(), "waypoint-migration-basis-"));
  t.after(() => rm(directory, { recursive: true, force: true }));
  const { db, owner } = await fullBase(directory);
  await sqlite(db, `INSERT INTO accounts(user_id,id,position,name,kind,enabled) VALUES ('${owner}','checking',0,'Checking','cash',1);`);
  await sqlite(db, `INSERT INTO account_displays(user_id, account_id, display_json) VALUES ('${owner}','checking','{"name":"Checking","components":[{"accountId":"checking","role":"primary"}],"interestScheduleId":"","paymentScheduleId":""}');`);
  // Model the deployed database from before accounts carried display_basis.
  // The target image's prune tool loads the current store, which selects it,
  // so the read-only path may not run against this source.
  await sqlite(db, `ALTER TABLE accounts DROP COLUMN display_basis;`);
  await sqlite(db, `INSERT INTO checkpoints(user_id,id,position,model_account_id,balance,source,provider,observed_at) VALUES
    ('${owner}',1,0,'checking',100,'banksync','simplefin',${DAY_CLOSE_0310}),
    ('${owner}',2,1,'checking',100,'banksync','simplefin',${DAY_CLOSE_0311});`);
  const accountsBefore = await rows(db, "SELECT user_id,id,position,name,kind,enabled FROM accounts;");

  const result = await migrate(db);
  assert.doesNotMatch(result.stdout, /verified, nothing to do/);
  assert.doesNotMatch(result.stderr, /candidate no-op dry run failed/);
  assert.match(result.stdout, /noop checkpoint prune complete/);

  assert.equal(await rows(db, "SELECT COUNT(*) FROM pragma_table_info('accounts') WHERE name='display_basis';"), "1");
  assert.equal(await rows(db, "SELECT DISTINCT display_basis FROM accounts;"), "available");
  assert.equal(await rows(db, "SELECT user_id,id,position,name,kind,enabled FROM accounts;"), accountsBefore);
  assert.equal(await rows(db, `SELECT COUNT(*) FROM checkpoints WHERE observed_at = ${DAY_CLOSE_0311};`), "0");
  assert.equal(await rows(db, `SELECT balance FROM checkpoints WHERE observed_at = ${DAY_CLOSE_0310};`), "100.0");
  assert.equal(await rows(db, "PRAGMA integrity_check;"), "ok");
  assert.equal(await rows(db, "SELECT COUNT(*) FROM pragma_foreign_key_check;"), "0");
  assert.equal((await backups(directory)).length, 1);

  const hashAfter = await sha256File(db);
  const repeat = await migrate(db);
  assert.match(repeat.stdout, /verified, nothing to do/);
  assert.equal(await sha256File(db), hashAfter);
});

test("failed no-op dry run falls through to the full path with a backup", async (t) => {
  const directory = await mkdtemp(join(tmpdir(), "waypoint-migration-dryfail-"));
  t.after(() => rm(directory, { recursive: true, force: true }));
  const { db, owner } = await fullBase(directory);
  await sqlite(db, `INSERT INTO accounts(user_id,id,position,name,kind,enabled) VALUES ('${owner}','checking',0,'Checking','cash',1);`);
  await sqlite(db, `INSERT INTO account_displays(user_id, account_id, display_json) VALUES ('${owner}','checking','{"name":"Checking","components":[{"accountId":"checking","role":"primary"}],"interestScheduleId":"","paymentScheduleId":""}');`);
  await sqlite(db, `INSERT INTO checkpoints(user_id,id,position,model_account_id,balance,source,provider,observed_at) VALUES
    ('${owner}',1,0,'checking',100,'banksync','simplefin',${DAY_CLOSE_0310}),
    ('${owner}',2,1,'checking',100,'banksync','simplefin',${DAY_CLOSE_0311});`);
  const stub = join(directory, "stub");
  await mkdir(stub);
  // Model a target-image requirement the gate cannot know about: the tool
  // rejects the private early-exit copy but accepts the provisioned candidate.
  await writeFile(
    join(stub, "prune-noop-checkpoints"),
    `#!/bin/sh\nprev=""; db=""\nfor arg in "$@"; do [ "$prev" = "--db" ] && db="$arg"; prev="$arg"; done\n[ -n "$db" ] || exit 2\ncase "$db" in\n  *.noop-dry.*) echo "stub: current database schema required: incomplete table accounts" >&2; exit 1 ;;\nesac\nexec "${join(tools, "prune-noop-checkpoints")}" "$@"\n`,
    { mode: 0o755 },
  );

  const result = await migrate(db, { PATH: `${stub}${delimiter}${tools}${delimiter}${process.env.PATH}` });
  assert.match(result.stderr, /candidate no-op dry run failed, using the full path: stub: current database schema required: incomplete table accounts/);
  assert.match(result.stdout, /noop checkpoint prune complete/);
  assert.equal(await rows(db, `SELECT COUNT(*) FROM checkpoints WHERE observed_at = ${DAY_CLOSE_0311};`), "0");
  assert.equal(await rows(db, "PRAGMA integrity_check;"), "ok");
  assert.equal(await rows(db, "SELECT COUNT(*) FROM pragma_foreign_key_check;"), "0");
  assert.equal((await backups(directory)).length, 1);

  const repeat = await migrate(db);
  assert.match(repeat.stdout, /verified, nothing to do/);
});

test("partial projection schema fails closed with the original unchanged", async (t) => {  const directory = await mkdtemp(join(tmpdir(), "waypoint-migration-projection-partial-"));
  t.after(() => rm(directory, { recursive: true, force: true }));
  const { db, owner } = await fullBase(directory);
  await sqlite(db, `INSERT INTO accounts(user_id,id,position,name,kind,enabled) VALUES ('${owner}','checking',0,'Checking','cash',1);`);
  await sqlite(db, `INSERT INTO checkpoints(user_id,id,position,model_account_id,balance,source,observed_at) VALUES ('${owner}',1,0,'checking',100,'user',${DAY_CLOSE_0310});`);
  await removeProjection(db);
  await sqlite(db, `CREATE TABLE provider_connections (
    user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    id TEXT NOT NULL,
    provider_key TEXT NOT NULL,
    status TEXT NOT NULL DEFAULT '',
    sync_cursor TEXT NOT NULL DEFAULT '',
    last_synced_at TEXT NOT NULL DEFAULT '',
    PRIMARY KEY(user_id, id)
  );`);
  const hashBefore = await sha256File(db);

  const error = await migrateFails(db);
  assert.match(error.stderr, /Partial unified projection schema/);
  assert.equal(await sha256File(db), hashBefore);
  assert.deepEqual(await backups(directory), []);
});

test("legacy slice projection cache is flattened with canonical rows preserved", async (t) => {
  const directory = await mkdtemp(join(tmpdir(), "waypoint-migration-projection-flat-"));
  t.after(() => rm(directory, { recursive: true, force: true }));
  const { db, owner } = await fullBase(directory);
  await sqlite(db, `INSERT INTO accounts(user_id,id,position,name,kind,enabled) VALUES ('${owner}','checking',0,'Checking','cash',1);`);
  await sqlite(db, `INSERT INTO checkpoints(user_id,id,position,model_account_id,balance,source,provider,observed_at) VALUES ('${owner}',1,0,'checking',100,'user','',${DAY_CLOSE_0310});`);
  await sqlite(db, `INSERT INTO transactions(user_id,id,name,source_account_id,destination_account_ids,amount_resolution_json,posted_time,transaction_time,source,pending,void) VALUES
    ('${owner}','owner-tx','Owner','checking','null','{}',1773140400,1773129600,'user',0,0),
    ('${owner}','bank-tx','Bank','checking','null','{}',1773140400,1773129600,'banksync',0,0);`);
  await toLegacyProjection(db);
  await sqlite(db, `INSERT INTO projection_states(user_id,id,scope_id,revision,published_revision,dirty_from,projection_start,horizon_end,calendar_timezone,engine_version,trial_count,stochastic_seed,det_evaluations_json,stoch_evaluations_json)
    VALUES ('${owner}','state-1','all',3,2,${DAY_CLOSE_0310},'2026-03-01','2026-06-30','UTC','v1',400,NULL,'','det-payload');
    INSERT INTO projection_slices(user_id,id,projection_state_id,from_at,to_at,built_revision,status) VALUES ('${owner}','slice-1','state-1',1,2,3,'ready');
    INSERT INTO projection_rows(user_id,projection_slice_id,date,payload) VALUES ('${owner}','slice-1','2026-03-10','{"derived":true}');
    INSERT INTO monte_carlo_statistics(user_id,id,projection_slice_id,account_id,as_of_at,p10,p25,p50,p75,p90) VALUES ('${owner}','stats-1','slice-1','checking','2026-03-10',1,2,3,4,5);
    INSERT INTO evaluation_outputs(user_id,projection_state_id,kind,instance_id,position,name,status,diagnostics_json,built_revision,deterministic_json,probabilistic_json)
      VALUES ('${owner}','state-1','evaluation','e-1',0,'Eval','ok','[]',3,'{}','{}');
    INSERT INTO transactions(user_id,id,name,source_account_id,destination_account_ids,amount_resolution_json,posted_time,transaction_time,source,pending,void,projection_slice_id,event_json,applied_amount,outcome)
      VALUES ('${owner}','generated-event','','checking','null','{}',1773140400,1773140400,'projected',0,0,'slice-1','{"kind":"income"}',100,'income');`);
  const canonicalColumns = "user_id,id,name,source_account_id,destination_account_ids,amount_resolution_json,posted_time,transaction_time,source,pending,void";
  const canonical = (dbPath) => rows(dbPath, `SELECT ${canonicalColumns} FROM transactions ORDER BY user_id,id;`);
  const canonicalBefore = await rows(db, `SELECT ${canonicalColumns} FROM transactions WHERE projection_slice_id IS NULL ORDER BY user_id,id;`);

  const result = await migrate(db);
  assert.doesNotMatch(result.stdout, /verified, nothing to do/);
  assert.match(result.stdout, /projection cache flatten complete/);

  assert.equal(await rows(db, "SELECT COUNT(*) FROM sqlite_schema WHERE type='table' AND name IN ('projection_slices','projection_rows');"), "0");
  assert.equal(await rows(db, "SELECT COUNT(*) FROM pragma_table_info('transactions') WHERE name IN ('projection_slice_id','event_json','applied_amount','outcome');"), "0");
  assert.equal(await rows(db, "SELECT user_id,id,revision,dirty,det_evaluations_json,stoch_evaluations_json FROM projection_states;"), `${owner}|state-1|3|1||`);
  assert.equal(await rows(db, "SELECT COUNT(*) FROM projection_results;"), "0");
  assert.equal(await rows(db, "SELECT COUNT(*) FROM projection_events;"), "0");
  assert.equal(await rows(db, "SELECT COUNT(*) FROM monte_carlo_statistics;"), "0");
  assert.equal(await rows(db, "SELECT COUNT(*) FROM evaluation_outputs;"), "0");
  assert.equal(await canonical(db), canonicalBefore);
  assert.equal(await rows(db, "PRAGMA integrity_check;"), "ok");
  assert.equal(await rows(db, "SELECT COUNT(*) FROM pragma_foreign_key_check;"), "0");
  const names = await backups(directory);
  assert.equal(names.length, 1);
  const backup = join(directory, names[0], "before.db");
  assert.equal(await rows(backup, "SELECT COUNT(*) FROM sqlite_schema WHERE type='table' AND name='projection_slices';"), "1");
  assert.equal(await rows(backup, "SELECT user_id,id,name,source_account_id,destination_account_ids,amount_resolution_json,posted_time,transaction_time,source,pending,void FROM transactions WHERE projection_slice_id IS NULL ORDER BY user_id,id;"), canonicalBefore);

  const hashAfter = await sha256File(db);
  const repeat = await migrate(db);
  assert.match(repeat.stdout, /verified, nothing to do/);
  assert.equal(await sha256File(db), hashAfter);
  assert.deepEqual(await backups(directory), names);
});

test("partial legacy projection shapes fail closed with the original byte-identical", async (t) => {
  const cases = [
    ["missing-generated-column", `ALTER TABLE transactions DROP COLUMN outcome;`],
    ["mixed-shape", `CREATE TABLE projection_results(user_id TEXT NOT NULL, projection_state_id TEXT NOT NULL, revision INTEGER NOT NULL, payload TEXT NOT NULL, PRIMARY KEY(user_id, projection_state_id, revision));`],
    ["wrong-monte-carlo-key", `DROP TABLE monte_carlo_statistics;
      CREATE TABLE monte_carlo_statistics(user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE, id TEXT NOT NULL, account_id TEXT NOT NULL, as_of_at TEXT NOT NULL, p10 REAL NOT NULL DEFAULT 0, PRIMARY KEY(user_id, id));`],
  ];
  for (const [name, sabotage] of cases) {
    const directory = await mkdtemp(join(tmpdir(), `waypoint-migration-projection-partial-${name}-`));
    t.after(() => rm(directory, { recursive: true, force: true }));
    const { db } = await fullBase(directory);
    await toLegacyProjection(db);
    await sqlite(db, sabotage);
    const before = await sha256File(db);

    const error = await migrateFails(db);
    assert.match(error.stderr, /Partial unified projection schema/, name);
    assert.equal(await sha256File(db), before, name);
    assert.deepEqual(await backups(directory), [], name);
  }
});

test("failed projection flatten keeps the original byte-identical with the backup retained", async (t) => {
  const directory = await mkdtemp(join(tmpdir(), "waypoint-migration-projection-failure-"));
  t.after(() => rm(directory, { recursive: true, force: true }));
  const { db } = await fullBase(directory);
  await toLegacyProjection(db);
  const stub = join(directory, "stub");
  await mkdir(stub);
  await writeFile(join(stub, "projection-cache-flat"), "#!/bin/sh\nexit 23\n", { mode: 0o700 });
  const before = await sha256File(db);

  const error = await migrateFails(db, { PATH: `${stub}${delimiter}${tools}${delimiter}${process.env.PATH}` });

  assert.match(error.stderr, /Candidate projection cache flatten failed/);
  assert.equal(await sha256File(db), before);
  const names = await backups(directory);
  assert.equal(names.length, 1);
  assert.equal(await rows(join(directory, names[0], "before.db"), "SELECT COUNT(*) FROM sqlite_schema WHERE type='table' AND name='projection_slices';"), "1");
});

test("partial sharing schema fails closed with the original unchanged", async (t) => {
  for (const [name, sabotage] of [
    ["missing-current-table", `DROP TABLE sharing_visibility;`],
    ["orphan-retired-table", `CREATE TABLE splits(split_id TEXT NOT NULL, version INTEGER NOT NULL, PRIMARY KEY(split_id, version));`],
  ]) {
    const directory = await mkdtemp(join(tmpdir(), `waypoint-migration-sharingshape-${name}-`));
    t.after(() => rm(directory, { recursive: true, force: true }));
    const { db } = await fullBase(directory);
    await sqlite(db, sabotage);
    const expected = (await sqlite(db, ".dump")).stdout;

    const error = await migrateFails(db);
    assert.match(error.stderr, /Partial sharing schema/, name);
    assert.equal((await sqlite(db, ".dump")).stdout, expected, name);
    assert.deepEqual(await backups(directory), [], name);
  }
});

test("incomplete sharing columns fail closed with the original unchanged", async (t) => {
  const directory = await mkdtemp(join(tmpdir(), "waypoint-migration-sharingcolumns-"));
  t.after(() => rm(directory, { recursive: true, force: true }));
  const { db } = await fullBase(directory);
  await sqlite(db, `DROP TABLE sharing_grants;
    CREATE TABLE sharing_grants(owner_user_id TEXT NOT NULL, transaction_id TEXT NOT NULL);`);
  const expected = (await sqlite(db, ".dump")).stdout;

  const error = await migrateFails(db);
  assert.match(error.stderr, /Incomplete sharing schema/);
  assert.equal((await sqlite(db, ".dump")).stdout, expected);
  assert.deepEqual(await backups(directory), []);
});

test("a legacy friendships shape is retired history and stays untouched", async (t) => {
  const directory = await mkdtemp(join(tmpdir(), "waypoint-migration-friendshape-"));
  t.after(() => rm(directory, { recursive: true, force: true }));
  const { db, owner } = await fullBase(directory);
  const guest = await secondUser(db);
  await sqlite(db, `CREATE TABLE friendships(user_id TEXT NOT NULL, friend_user_id TEXT NOT NULL);
    INSERT INTO friendships VALUES ('${owner}','${guest}');`);
  const expected = (await sqlite(db, ".dump")).stdout;

  const result = await migrate(db);
  assert.match(result.stdout, /verified, nothing to do/);
  assert.equal((await sqlite(db, ".dump")).stdout, expected);
  assert.deepEqual(await backups(directory), []);
});

test("complete target verification leaves committed WAL data untouched", async (t) => {
  const directory = await mkdtemp(join(tmpdir(), "waypoint-migration-wal-"));
  t.after(() => rm(directory, { recursive: true, force: true }));
  const { db } = await fullBase(directory);
  // A disposable killed writer leaves a valid committed WAL without a live
  // connection. A read-write inspection could checkpoint it on close.
  await assert.rejects(run(process.execPath, ["--input-type=module", "-e", `
    import { DatabaseSync } from 'node:sqlite';
    const db = new DatabaseSync(process.argv[1]);
    db.exec("PRAGMA journal_mode=WAL; PRAGMA wal_autocheckpoint=0; INSERT INTO accounts(user_id,id,position,name,kind,enabled) SELECT id,'wal-asset',0,'Retained WAL asset','cash',1 FROM users; INSERT INTO account_displays(user_id,account_id,display_json) SELECT id,'wal-asset',json_object('name', 'Retained WAL asset', 'components', json_array(json_object('accountId', 'wal-asset', 'role', 'primary')), 'interestScheduleId', '', 'paymentScheduleId', '') FROM users;");
    process.kill(process.pid, 'SIGKILL');
  `, db]), (error) => error.signal === "SIGKILL");
  const before = await sha256File(db);
  const walBefore = await sha256File(db + "-wal");
  await migrate(db);
  assert.equal(await sha256File(db), before);
  assert.equal(await sha256File(db + "-wal"), walBefore);
  assert.deepEqual(await backups(directory), []);
});

test("legacy conversion publishes committed WAL data and retains its verified backup", async (t) => {
  const directory = await mkdtemp(join(tmpdir(), "waypoint-migration-convert-wal-"));
  t.after(() => rm(directory, { recursive: true, force: true }));
  const { db, owner } = await fullBase(directory);
  const guest = await secondUser(db);
  await toLegacyCheckpoints(db);
  await seedBankRows(db, owner, guest);
  const attachmentsBefore = await privateAttachments(db);
  await assert.rejects(run(process.execPath, ["--input-type=module", "-e", `
    import { DatabaseSync } from 'node:sqlite';
    const db = new DatabaseSync(process.argv[1]);
    db.exec("PRAGMA journal_mode=WAL; PRAGMA wal_autocheckpoint=0; UPDATE checkpoints SET balance=125 WHERE id=1 AND source='user';");
    process.kill(process.pid, 'SIGKILL');
  `, db]), (error) => error.signal === "SIGKILL");
  assert.ok((await stat(db + "-wal")).size > 0);
  await migrate(db);
  assert.equal(await rows(db, `SELECT balance,observed_at FROM checkpoints WHERE user_id='${owner}' AND id=1;`), `125.0|${DAY_CLOSE_0310}`);
  assert.equal(await rows(db, `SELECT s.enabled,p.transaction_time FROM transactions p JOIN transaction_sim s ON s.user_id=p.user_id AND s.transaction_id=p.id WHERE p.user_id='${owner}' AND p.id='settled-a';`), "1|1773140400");
  assert.equal(await rows(db, "PRAGMA integrity_check;"), "ok");
  assert.equal(await rows(db, "SELECT count(*) FROM pragma_foreign_key_check;"), "0");
  assert.equal(await privateAttachments(db), attachmentsBefore);
  const names = await backups(directory);
  assert.equal(names.length, 1);
  const backup = join(directory, names[0], "before.db");
  assert.equal(await rows(backup, `SELECT balance,date FROM checkpoints WHERE user_id='${owner}' AND id=1;`), "125.0|2026-03-10");
  assert.equal(await rows(backup, "PRAGMA integrity_check;"), "ok");
  assert.equal(await privateAttachments(backup), attachmentsBefore);
});

test("candidate verification rejects lost bank identities and a changed checkpoint schema", async (t) => {
  for (const [name, sabotage, pattern] of [
    ["bank-identity", "UPDATE transactions SET id='replacement' WHERE id='unlinked-bank';", /Candidate setup changed schema or rows/],
    ["checkpoint-schema", "ALTER TABLE checkpoints RENAME COLUMN observed_at TO wrong_instant;", /Candidate setup changed schema or rows/],
  ]) {
    const directory = await mkdtemp(join(tmpdir(), `waypoint-migration-candidate-${name}-`));
    t.after(() => rm(directory, { recursive: true, force: true }));
    const { db, owner } = await fullBase(directory);
    const guest = await secondUser(db);
    await toLegacyCheckpoints(db);
    await seedBankRows(db, owner, guest);
    await sqlite(db, `INSERT INTO transactions(user_id,id,name,source_account_id,destination_account_ids,amount_resolution_json,posted_time,transaction_time,source,pending,void) VALUES ('${owner}','unlinked-bank','Bank record without a sync key','checking','null','{}',1773140400,1773129600,'banksync',0,0);
    INSERT INTO transaction_sim(user_id,transaction_id,position,enabled,execution_order) VALUES ('${owner}','unlinked-bank',9,0,0);`);
    const stub = join(directory, "setupdb");
    await writeFile(stub, `#!/bin/sh\n"${join(tools, "setupdb")}" "$@" || exit $?\nsqlite3 "$2" "${sabotage}"\n`, { mode: 0o700 });
    const before = await sha256File(db);
    await assert.rejects(migrate(db, { PATH: directory + delimiter + tools + delimiter + process.env.PATH }), pattern);
    assert.equal(await sha256File(db), before);
    assert.equal((await backups(directory)).length, 1);
  }
});

test("invalid dates, posted instants, and shapes fail closed with the original unchanged", async (t) => {
  const templateDir = await mkdtemp(join(tmpdir(), "waypoint-migration-template-"));
  t.after(() => rm(templateDir, { recursive: true, force: true }));
  const { db: template, owner } = await fullBase(templateDir);
  const guest = await secondUser(template);
  await toLegacyCheckpoints(template);
  await seedBankRows(template, owner, guest);

  const cases = [
    ["bad-date", `UPDATE checkpoints SET date = 'not-a-date' WHERE id = 1 AND user_id = '${owner}';`, /invent timestamps/],
    ["normalized-date", `UPDATE checkpoints SET date = '2026-02-30' WHERE id = 1 AND user_id = '${owner}';`, /invent timestamps/],
    ["unrepairable-zero-posted", `UPDATE transactions SET posted_time = 0, transaction_time = 0 WHERE id = 'settled-a';`, /posted instant/],
    ["text-posted", `UPDATE transactions SET posted_time = 'not-a-time' WHERE id = 'settled-a';`, /posted instant/],
    ["mixed-shape", `ALTER TABLE checkpoints ADD COLUMN observed_at INTEGER NOT NULL DEFAULT 0;`, /unexpected shape/],
    ["partial-analysis", `CREATE TABLE analysis_inputs(user_id TEXT PRIMARY KEY, revision INTEGER);`, /Partial Analysis/],
    ["missing-marker", `DELETE FROM schema_migrations WHERE name = 'shared-accounts-v1';`, /Unsupported application schema/],
    ["missing-base", `DROP TABLE accounts;`, /integrity check failed/],
  ];
  for (const [name, sabotage, pattern] of cases) {
    const directory = await mkdtemp(join(tmpdir(), `waypoint-migration-reject-${name}-`));
    t.after(() => rm(directory, { recursive: true, force: true }));
    const db = join(directory, "application.db");
    await run("cp", [template, db]);
    await sqlite(db, sabotage);
    const hashBefore = await sha256File(db);
    const error = await migrateFails(db);
    assert.match(error.stderr, pattern);
    assert.equal(await sha256File(db), hashBefore);
    assert.deepEqual(await backups(directory), []);
  }

  const nullDir = await mkdtemp(join(tmpdir(), "waypoint-migration-reject-null-"));
  t.after(() => rm(nullDir, { recursive: true, force: true }));
  const nullDb = join(nullDir, "application.db");
  await run("cp", [template, nullDb]);
  await sqlite(nullDb, `CREATE TABLE c2(user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE, id INTEGER NOT NULL, position INTEGER NOT NULL, date TEXT, model_account_id TEXT NOT NULL, balance REAL NOT NULL, source TEXT NOT NULL DEFAULT 'user', PRIMARY KEY(user_id, id), UNIQUE(user_id, model_account_id, date));
    INSERT INTO c2 SELECT * FROM checkpoints; DROP TABLE checkpoints; ALTER TABLE c2 RENAME TO checkpoints;`);
  await sqlite(nullDb, `INSERT INTO checkpoints(user_id, id, position, date, model_account_id, balance, source) VALUES ('${owner}', 9, 9, NULL, 'checking', 1, 'user');`);
  const nullHash = await sha256File(nullDb);
  const nullError = await migrateFails(nullDb);
  assert.match(nullError.stderr, /invent timestamps/);
  assert.equal(await sha256File(nullDb), nullHash);
  assert.deepEqual(await backups(nullDir), []);
});

test("absent, foreign, dirty, and unscoped sources fail without creating anything", async (t) => {
  const directory = await mkdtemp(join(tmpdir(), "waypoint-migration-absent-"));
  t.after(() => rm(directory, { recursive: true, force: true }));
  await assert.rejects(migrate(join(directory, "missing.db")), /existing application database/);
  await run("sh", ["-c", `printf 'not a database' > '${join(directory, "garbage.db")}'`]);
  await assert.rejects(migrate(join(directory, "garbage.db")), /Cannot inspect database/);
  assert.deepEqual(await backups(directory), []);

  const quoted = await mkdtemp(join(tmpdir(), "waypoint-migration-quote-"));
  t.after(() => rm(quoted, { recursive: true, force: true }));
  const { db } = await fullBase(quoted);
  const single = join(quoted, "quo'te.db");
  await run("cp", [db, single]);
  await assert.rejects(migrate(single), /single quotes/);
  assert.deepEqual(await backups(quoted), []);

  const journalDir = await mkdtemp(join(tmpdir(), "waypoint-migration-journal-"));
  t.after(() => rm(journalDir, { recursive: true, force: true }));
  const { db: journalDb } = await fullBase(journalDir);
  await run("sh", ["-c", `touch '${journalDb}-journal'`]);
  t.after(() => rm(`${journalDb}-journal`, { force: true }));
  const journalHash = await sha256File(journalDb);
  await assert.rejects(migrate(journalDb), /not quiescent/);
  assert.equal(await sha256File(journalDb), journalHash);
  assert.deepEqual(await backups(journalDir), []);

  const scopeDir = await mkdtemp(join(tmpdir(), "waypoint-migration-scope-"));
  t.after(() => rm(scopeDir, { recursive: true, force: true }));
  const scopeDb = join(scopeDir, "application.db");
  await sqlite(scopeDb, "CREATE TABLE checkpoints(id INTEGER PRIMARY KEY, position INTEGER NOT NULL, date TEXT NOT NULL, model_account_id TEXT NOT NULL, balance REAL NOT NULL, source TEXT NOT NULL DEFAULT 'user');");
  await assert.rejects(migrate(scopeDb), /user scoping|Incomplete application schema/);
  assert.deepEqual(await backups(scopeDir), []);
});

test("mid-transaction failure leaves the original content-identical with the backup retained", async (t) => {
  const directory = await mkdtemp(join(tmpdir(), "waypoint-migration-atomic-"));
  t.after(() => rm(directory, { recursive: true, force: true }));
  const { db, owner } = await fullBase(directory);
  await toLegacyCheckpoints(db);
  await seedBankRows(db, owner, await secondUser(db));
  await sqlite(db, `INSERT INTO checkpoints(user_id, id, position, date, model_account_id, balance, source) VALUES ('${owner}', 7, 7, '2026-03-10', 'ghost', 100, 'user');`);
  const dumpBefore = (await sqlite(db, ".dump")).stdout;
  const error = await migrateFails(db);
  assert.match(error.stderr, /without committing|Original unchanged/);
  assert.equal((await sqlite(db, ".dump")).stdout, dumpBefore);
  assert.equal((await sqlite(db, "SELECT COUNT(*) FROM checkpoints;")).stdout.trim(), "4");
  const names = await backups(directory);
  assert.equal(names.length, 1);
  assert.equal((await sqlite(join(directory, names[0], "before.db"), "SELECT COUNT(*) FROM checkpoints;")).stdout.trim(), "4");
});

test("backups stay private and exclusive across attempts", async (t) => {
  const directory = await mkdtemp(join(tmpdir(), "waypoint-migration-backup-"));
  t.after(() => rm(directory, { recursive: true, force: true }));
  const { db, owner } = await fullBase(directory);
  await toLegacyCheckpoints(db);
  await seedBankRows(db, owner, await secondUser(db));
  await migrate(db);
  let names = await backups(directory);
  assert.equal(names.length, 1);
  assert.equal((await stat(join(directory, names[0]))).mode & 0o077, 0);
  assert.equal((await stat(join(directory, names[0], "before.db"))).mode & 0o077, 0);
  assert.match(await readFile(join(directory, names[0], "sha256sum.txt"), "utf8"), /^[0-9a-f]{64} /);
  await migrate(db);
  names = await backups(directory);
  assert.equal(names.length, 1);
});

test("downgrade recovery restores the verified backup with users and rows intact", async (t) => {
  const directory = await mkdtemp(join(tmpdir(), "waypoint-migration-downgrade-"));
  t.after(() => rm(directory, { recursive: true, force: true }));
  const { db, owner } = await fullBase(directory);
  const guest = await secondUser(db);
  await toLegacyCheckpoints(db);
  await seedBankRows(db, owner, guest);
  const dumpBefore = (await sqlite(db, ".dump")).stdout;
  const usersBefore = await rows(db, "SELECT id, issuer, subject FROM users ORDER BY id;");
  const checkpointsBefore = await rows(db, "SELECT user_id, id, position, date, model_account_id, balance, source FROM checkpoints ORDER BY user_id, id;");

  await migrate(db);
  assert.equal(await rows(db, "SELECT COUNT(*) FROM checkpoints WHERE typeof(observed_at) != 'integer' OR observed_at <= 0;"), "0");

  // Operator downgrade: verify the retained backup, then publish it back over
  // the migrated database with the SQLite backup API. No reverse migration runs.
  const names = await backups(directory);
  assert.equal(names.length, 1);
  const backup = join(directory, names[0], "before.db");
  assert.equal(await rows(backup, "PRAGMA integrity_check;"), "ok");
  assert.equal(await rows(backup, "SELECT COUNT(*) FROM pragma_foreign_key_check;"), "0");
  await sqlite(backup, `.backup main '${db}'`);

  assert.equal((await sqlite(db, ".dump")).stdout, dumpBefore);
  assert.equal(await rows(db, "SELECT id, issuer, subject FROM users ORDER BY id;"), usersBefore);
  assert.equal(await rows(db, "SELECT user_id, id, position, date, model_account_id, balance, source FROM checkpoints ORDER BY user_id, id;"), checkpointsBefore);
  assert.equal(await rows(db, "PRAGMA integrity_check;"), "ok");
  assert.equal(await rows(db, "SELECT COUNT(*) FROM pragma_foreign_key_check;"), "0");

  // The restored source migrates cleanly again, so recovery leaves a retryable state.
  await migrate(db);
  assert.equal(await rows(db, "SELECT observed_at FROM checkpoints WHERE user_id = 'user:b';"), `${DAY_CLOSE_0310}`);
});

test("pre-strict-schema database gains the exact category, Gmail, and email-receipt objects", async (t) => {
  const directory = await mkdtemp(join(tmpdir(), "waypoint-migration-current-objects-"));
  t.after(() => rm(directory, { recursive: true, force: true }));
  const { db, owner } = await fullBase(directory);
  const referenceDir = await mkdtemp(join(tmpdir(), "waypoint-migration-current-reference-"));
  t.after(() => rm(referenceDir, { recursive: true, force: true }));
  const { db: reference } = await fullBase(referenceDir);
  const expectedObjects = await currentObjectSnapshot(reference);

  await sqlite(db, `INSERT INTO accounts(user_id,id,position,name,kind,enabled) VALUES ('${owner}','checking',0,'Checking','cash',1);`);
  await stripCurrentObjects(db);
  assert.equal(await currentObjectSnapshot(db), "");
  const accountsBefore = await rows(db, "SELECT user_id,id,position,name,kind,enabled FROM accounts;");
  const usersBefore = await rows(db, "SELECT id, issuer, subject FROM users ORDER BY id;");

  const result = await migrate(db);
  assert.doesNotMatch(result.stdout, /verified, nothing to do/);
  assert.match(result.stdout, /Provisioned category, Gmail credential, and email receipt schema/);

  assert.equal(await currentObjectSnapshot(db), expectedObjects);
  assert.equal(await rows(db, "SELECT COUNT(*) FROM transaction_categories;"), "0");
  assert.equal(await rows(db, "SELECT COUNT(*) FROM category_scan_progress;"), "0");
  assert.equal(await rows(db, "SELECT COUNT(*) FROM category_evaluations;"), "0");
  assert.equal(await rows(db, "SELECT COUNT(*) FROM category_feedback;"), "0");
  assert.equal(await rows(db, "SELECT COUNT(*) FROM gmail_credentials;"), "0");
  assert.equal(await rows(db, "SELECT COUNT(*) FROM email_receipts;"), "0");
  assert.equal(await rows(db, "SELECT user_id,id,position,name,kind,enabled FROM accounts;"), accountsBefore);
  assert.equal(await rows(db, "SELECT id, issuer, subject FROM users ORDER BY id;"), usersBefore);
  assert.equal(await rows(db, "PRAGMA integrity_check;"), "ok");
  assert.equal(await rows(db, "SELECT COUNT(*) FROM pragma_foreign_key_check;"), "0");
  assert.equal((await backups(directory)).length, 1);

  const hashAfter = await sha256File(db);
  const repeat = await migrate(db);
  assert.match(repeat.stdout, /verified, nothing to do/);
  assert.equal(await sha256File(db), hashAfter);
});

test("a source without Analysis or current objects provisions both groups in one candidate", async (t) => {
  const directory = await mkdtemp(join(tmpdir(), "waypoint-migration-full-legacy-"));
  t.after(() => rm(directory, { recursive: true, force: true }));
  const { db } = await fullBase(directory);
  await toLegacyCheckpoints(db);
  await stripCurrentObjects(db);
  const objectsBefore = await rows(db, "SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name IN ('transaction_source_facts','analysis_fact_dirty','analysis_payment_streams');");
  assert.equal(objectsBefore, "0");

  const result = await migrate(db);
  assert.match(result.stdout, /Provisioned category, Gmail credential, and email receipt schema/);
  assert.equal(await rows(db, "SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name IN ('transaction_source_facts','analysis_fact_dirty','analysis_payment_streams');"), "3");
  assert.equal(await rows(db, "SELECT COUNT(*) FROM sqlite_master WHERE type='trigger' AND name LIKE 'category_evaluations%';"), "4");
  assert.equal(await rows(db, "SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name IN ('transaction_categories','category_scan_progress','category_evaluations','category_feedback','gmail_credentials','email_receipts');"), "6");
  assert.equal(await rows(db, "PRAGMA integrity_check;"), "ok");
  assert.equal(await rows(db, "SELECT COUNT(*) FROM pragma_foreign_key_check;"), "0");
  const hashAfter = await sha256File(db);
  const repeat = await migrate(db);
  assert.match(repeat.stdout, /verified, nothing to do/);
  assert.equal(await sha256File(db), hashAfter);
});

test("self-healed category, Gmail, and email rows survive the offline upgrade", async (t) => {
  const directory = await mkdtemp(join(tmpdir(), "waypoint-migration-healed-rows-"));
  t.after(() => rm(directory, { recursive: true, force: true }));
  const { db, owner } = await fullBase(directory);
  await sqlite(db, `INSERT INTO accounts(user_id,id,position,name,kind,enabled) VALUES ('${owner}','checking',0,'Checking','cash',1);
    INSERT INTO transactions(user_id,id,name,source_account_id,destination_account_ids,amount_resolution_json,posted_time,transaction_time,source,pending,void)
      VALUES ('${owner}','tx-1','Coffee','checking','null','{}',1773140400,1773140400,'user',0,0);`);
  await sqlite(db, `INSERT INTO transaction_categories(user_id,transaction_id,category,source,producer,updated_at)
      VALUES ('${owner}','tx-1','food','user','owner',100);
    INSERT INTO category_feedback(user_id,seq,transaction_id,action,category,name,direction,facts_json,created_at)
      VALUES ('${owner}',1,'tx-1','assign','food','Coffee','debit','{"amount":3}',100);
    INSERT INTO gmail_credentials(user_id,id,refresh_token,access_token,access_expiry,email_address,scopes,connected_at,pending_state,pending_at,lookback_days,last_history_id,last_scan_at)
      VALUES ('${owner}',1,'refresh','access',200,'owner@example.test','scope','connected','',0,90,'history','scanned');
    INSERT INTO email_receipts(user_id,id,gmail_message_id,thread_id,from_address,subject,message_date,verdict,merchant,receipt_date,amount_text,amount_cents,currency,reference,confidence,diagnostics_json,producer,producer_version,status,correction_json,scanned_at)
      VALUES ('${owner}','receipt-1','message-1','thread-1','shop@example.test','Receipt','2026-03-10','receipt','Shop','2026-03-10','3.00',300,'USD','ref',0.9,'[]','gmail','v1','ready','','2026-03-11');`);
  // A partially self-healed source keeps its rows and loses only the objects
  // the offline body now provisions.
  await sqlite(db, `DROP TABLE category_scan_progress;
    DROP TABLE category_evaluations;
    DROP INDEX IF EXISTS transactions_category_scan;
    DROP INDEX IF EXISTS category_evaluations_retry;
    DROP INDEX IF EXISTS category_feedback_user_txn;
    DROP TRIGGER category_evaluations_facts_insert;
    DROP TRIGGER category_evaluations_facts_update;
    DROP TRIGGER category_evaluations_facts_delete;
    DROP TRIGGER category_evaluations_transaction_update;`);
  const retained = await rows(db, `SELECT user_id, transaction_id, category, source, producer, updated_at FROM transaction_categories ORDER BY 1, 2;
    SELECT user_id, seq, transaction_id, action, category, name, direction, facts_json, created_at FROM category_feedback ORDER BY 1, 2;
    SELECT user_id, id, refresh_token, access_token, access_expiry, email_address, scopes, connected_at, pending_state, pending_at, lookback_days, last_history_id, last_scan_at FROM gmail_credentials ORDER BY 1, 2;
    SELECT user_id, id, gmail_message_id, thread_id, from_address, subject, message_date, verdict, merchant, receipt_date, amount_text, amount_cents, currency, reference, confidence, diagnostics_json, producer, producer_version, status, correction_json, scanned_at FROM email_receipts ORDER BY 1, 2;`);

  const result = await migrate(db);
  assert.doesNotMatch(result.stdout, /verified, nothing to do/);
  assert.equal(await currentObjectRows(db), retained);
  assert.equal(await rows(db, "SELECT COUNT(*) FROM category_scan_progress;"), "0");
  assert.equal(await rows(db, "SELECT COUNT(*) FROM category_evaluations;"), "0");
  assert.equal(await rows(db, "SELECT COUNT(*) FROM sqlite_master WHERE type = 'trigger' AND name LIKE 'category_evaluations%';"), "4");
  assert.equal(await rows(db, "PRAGMA integrity_check;"), "ok");
  assert.equal(await rows(db, "SELECT COUNT(*) FROM pragma_foreign_key_check;"), "0");
  const names = await backups(directory);
  assert.equal(names.length, 1);
  const backup = join(directory, names[0], "before.db");
  assert.equal(await rows(backup, "SELECT COUNT(*) FROM sqlite_master WHERE type = 'trigger' AND name LIKE 'category_evaluations%';"), "0");

  const hashAfter = await sha256File(db);
  const repeat = await migrate(db);
  assert.match(repeat.stdout, /verified, nothing to do/);
  assert.equal(await sha256File(db), hashAfter);
});

test("partial category, Gmail, and email-receipt shapes fail before backup with the original byte-identical", async (t) => {
  const cases = [
    ["category-missing-column", `DROP TABLE transaction_categories;
      CREATE TABLE transaction_categories(user_id TEXT NOT NULL, transaction_id TEXT NOT NULL, category TEXT NOT NULL, source TEXT NOT NULL, updated_at INTEGER NOT NULL, PRIMARY KEY(user_id, transaction_id));`, /Incompatible transaction_categories schema/],
    ["category-extra-column", `ALTER TABLE transaction_categories ADD COLUMN unexpected TEXT;`, /Incompatible transaction_categories schema/],
    ["gmail-missing-column", `ALTER TABLE gmail_credentials DROP COLUMN lookback_days;`, /Incompatible gmail_credentials schema/],
    ["email-missing-unique", `DROP TABLE email_receipts;
      CREATE TABLE email_receipts(user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE, id TEXT NOT NULL, gmail_message_id TEXT NOT NULL, verdict TEXT NOT NULL, status TEXT NOT NULL, PRIMARY KEY(user_id, id));`, /Incompatible email_receipts schema/],
  ];
  for (const [name, sabotage, pattern] of cases) {
    const directory = await mkdtemp(join(tmpdir(), `waypoint-migration-strict-${name}-`));
    t.after(() => rm(directory, { recursive: true, force: true }));
    const { db } = await fullBase(directory);
    await sqlite(db, sabotage);
    const before = await sha256File(db);
    const error = await migrateFails(db);
    assert.match(error.stderr, pattern, name);
    assert.equal(await sha256File(db), before, name);
    assert.deepEqual(await backups(directory), [], name);
  }
});

test("failed candidate setup after current-schema provisioning keeps the original byte-identical", async (t) => {
  const directory = await mkdtemp(join(tmpdir(), "waypoint-migration-current-failure-"));
  t.after(() => rm(directory, { recursive: true, force: true }));
  const { db } = await fullBase(directory);
  await stripCurrentObjects(db);
  const stub = join(directory, "stub");
  await mkdir(stub);
  await writeFile(join(stub, "setupdb"), "#!/bin/sh\nexit 19\n", { mode: 0o700 });
  const before = await sha256File(db);

  const error = await migrateFails(db, { PATH: `${stub}${delimiter}${tools}${delimiter}${process.env.PATH}` });

  assert.match(error.stderr, /Candidate setup failed/);
  assert.equal(await sha256File(db), before);
  const names = await backups(directory);
  assert.equal(names.length, 1);
  assert.equal(await rows(join(directory, names[0], "before.db"), "SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name='gmail_credentials';"), "0");
});

test("retired friendships and split history are preserved untouched on an existing volume", async (t) => {
  const directory = await mkdtemp(join(tmpdir(), "waypoint-migration-retired-history-"));
  t.after(() => rm(directory, { recursive: true, force: true }));
  const { db, owner } = await fullBase(directory);
  const guest = await secondUser(db);
  await sqlite(db, `CREATE TABLE friendships(user_id TEXT NOT NULL, friend_user_id TEXT NOT NULL, display_name TEXT NOT NULL DEFAULT '', created_at INTEGER NOT NULL, PRIMARY KEY(user_id, friend_user_id));
    INSERT INTO friendships VALUES ('${owner}','${guest}','Guest',100);
    CREATE TABLE splits(split_id TEXT NOT NULL, version INTEGER NOT NULL, source_owner_id TEXT NOT NULL, initiator_id TEXT NOT NULL, currency TEXT NOT NULL, total_minor INTEGER NOT NULL, status TEXT NOT NULL, created_at INTEGER NOT NULL, updated_at INTEGER NOT NULL, PRIMARY KEY(split_id, version));
    INSERT INTO splits VALUES ('split-1',1,'${owner}','${guest}','USD',100,'accepted',100,200);
    CREATE TABLE split_allocations(split_id TEXT NOT NULL, version INTEGER NOT NULL, position INTEGER NOT NULL, participant_id TEXT NOT NULL, amount_minor INTEGER NOT NULL, PRIMARY KEY(split_id, version, participant_id));
    INSERT INTO split_allocations VALUES ('split-1',1,0,'${guest}',100);
    CREATE TABLE split_settlements(settlement_id TEXT PRIMARY KEY, split_id TEXT NOT NULL, participant_id TEXT NOT NULL, amount_minor INTEGER NOT NULL, actor_id TEXT NOT NULL, request_id TEXT NOT NULL, created_at INTEGER NOT NULL);
    INSERT INTO split_settlements VALUES ('settle-1','split-1','${guest}',100,'${owner}','req-1',300);
    CREATE TABLE split_settlement_requests(actor_id TEXT NOT NULL, request_id TEXT NOT NULL, settlement_id TEXT NOT NULL, input_hash TEXT NOT NULL, created_at INTEGER NOT NULL, PRIMARY KEY(actor_id, request_id));
    INSERT INTO split_settlement_requests VALUES ('${owner}','req-1','settle-1','hash',400);`);
  const retiredBefore = await rows(db, `SELECT * FROM friendships ORDER BY 1, 2;
    SELECT * FROM splits ORDER BY 1, 2;
    SELECT * FROM split_allocations ORDER BY 1, 2, 3;
    SELECT * FROM split_settlements ORDER BY 1;
    SELECT * FROM split_settlement_requests ORDER BY 1, 2;`);

  const result = await migrate(db);
  assert.match(result.stdout, /verified, nothing to do/);
  assert.equal(await rows(db, `SELECT * FROM friendships ORDER BY 1, 2;
    SELECT * FROM splits ORDER BY 1, 2;
    SELECT * FROM split_allocations ORDER BY 1, 2, 3;
    SELECT * FROM split_settlements ORDER BY 1;
    SELECT * FROM split_settlement_requests ORDER BY 1, 2;`), retiredBefore);
  assert.deepEqual(await backups(directory), []);
});

test("shared hook stays shell plus setupdb/sqlite3 and outside server startup", async () => {
  await run("bash", ["-n", migrateScript]);
  await run("/bin/sh", ["-n", migrateScript]);
  const body = await readFile(migrateScript, "utf8");
  assert.match(body, /^#!/);
  for (const runtime of ["python", "node ", "ruby", "perl"]) {
    assert.doesNotMatch(body, new RegExp(runtime));
  }
  assert.doesNotMatch(body, /rm .*pending|rm "\$pending"/);
  const startup = await readFile(new URL("./api-boot.sh", import.meta.url), "utf8");
  assert.doesNotMatch(startup, /migrate\.sh/);
});

test("Northflank deploys pinned images and gates API startup on the shared script", async () => {
  const workflow = await readJSON("./northflank/release.json");
  assert.deepEqual(workflow.arguments, { RELEASE_SHA: "", API_IMAGE: "", IDENTITY_IMAGE: "", IDENTITY_SERVICE_ID: "", IDENTITY_DATABASE_ADDON_ID: "" });
  assert.equal(workflow.options.concurrencyPolicy, "queue");
  assert.equal(workflow.options.autorun, false);
  assert.equal(workflow.spec.spec.type, "sequential");
  assert.equal(workflow.triggers[0].kind, "webhook");
  assert.equal(workflow.triggers[0].spec.token, "INJECT_PRIVATE_WEBHOOK_TOKEN");
  const steps = workflow.spec.spec.steps;
  assert.deepEqual(steps.map((step) => step.ref), [
    "await-api-writers", "stop-api-writers", "stage-images-and-backup",
    "deploy-identity-image", "await-api-container", "verify-maintenance",
    "prepare-migration", "migrate",
    "wait-migration-1", "wait-migration-2", "wait-migration-3",
    "wait-migration-4", "wait-migration-5", "wait-migration-6",
    "wait-migration-7", "wait-migration-8", "wait-migration-9",
    "wait-migration-10", "await-migration",
    "clear-maintenance", "start-api",
  ]);
  // Project workflows reject team templates at runtime. Project workflow
  // templates remain allowed, so only the team kind is forbidden.
  assert.ok(steps.every((step) => step.kind !== "RunTemplate" || step.spec.templateType !== "template"));
  const [awaitWriters, stopApi, stageParallel, deployIdentity, awaitContainer, verifyMaintenance, prepareMigration, migrate, ...rest] = steps;
  const waits = rest.slice(0, 10);
  const [awaitMigration, clearMaintenance, startApi] = rest.slice(10);
  // Northflank template nodes carry no retry settings, so the wait chain is
  // plain sequential steps and no step may declare settings.
  assert.ok(steps.every((step) => step.settings === undefined));
  // The identity backup and API image deploy touch different resources
  // (identity addon vs API service), so they run in parallel. The identity
  // image still deploys after the backup completes, preserving restore.
  assert.equal(stageParallel.kind, "Workflow");
  assert.equal(stageParallel.spec.type, "parallel");
  assert.deepEqual(stageParallel.spec.steps.map((step) => step.ref), [
    "identity-backup", "deploy-maintenance-image",
  ]);
  const [backup, deployApi] = stageParallel.spec.steps;
  assert.equal(backup.kind, "AddonBackup");
  assert.equal(backup.condition, "success");
  assert.equal(backup.spec.backupType, "dump");
  assert.equal(awaitWriters.kind, "Condition");
  assert.equal(awaitWriters.condition, undefined);
  assert.equal(awaitWriters.spec.kind, "Service");
  assert.equal(awaitWriters.spec.spec.type, "running");
  assert.equal(awaitWriters.spec.spec.data.serviceId, "nwe-api");
  assert.equal(awaitWriters.spec.spec.data.timeoutDuration, 600);
  for (const [step, command] of [
    [stopApi, "/bin/sh -c 'touch /data/waypoint-maintenance'"],
    [clearMaintenance, "/bin/sh -c 'MARKER=/data/waypoint-maintenance; if [ -n \"$MAINTENANCE_MARKER\" ]; then MARKER=$MAINTENANCE_MARKER; fi; rm -f \"$MARKER\"; if [ -e \"$MARKER\" ]; then echo \"maintenance marker still present\" >&2; exit 1; fi'"],
  ]) {
    assert.equal(step.kind, "Action");
    assert.equal(step.spec.kind, "Service");
    assert.equal(step.spec.spec.type, "execute");
    assert.equal(step.spec.spec.condition, "running");
    assert.equal(step.spec.spec.data.serviceId, "nwe-api");
    assert.equal(step.spec.spec.data.command, command);
    assert.equal(step.spec.spec.data.options.dispatchOnly, false);
    assert.equal(step.spec.spec.data.user, "10001");
    assert.equal(step.spec.spec.data.group, "10001");
  }
  // The API maintenance image and identity backup run in parallel, then the
  // identity image lands before verification so the API container is
  // already settled when the migration attaches to it. Backup stays before
  // identity deploy to preserve restore.
  assert.ok(
    steps.findIndex((step) => step.ref === "stage-images-and-backup") <
      steps.findIndex((step) => step.ref === "deploy-identity-image"),
  );
  assert.ok(
    steps.findIndex((step) => step.ref === "deploy-identity-image") <
      steps.findIndex((step) => step.ref === "verify-maintenance"),
  );
  assert.ok(
    steps.findIndex((step) => step.ref === "verify-maintenance") <
      steps.findIndex((step) => step.ref === "prepare-migration"),
  );
  assert.ok(
    steps.findIndex((step) => step.ref === "prepare-migration") <
      steps.findIndex((step) => step.ref === "migrate"),
  );
  assert.ok(
    steps.findIndex((step) => step.ref === "migrate") <
      steps.findIndex((step) => step.ref === "wait-migration-1"),
  );
  for (let attempt = 1; attempt <= 10; attempt++) {
    assert.ok(
      steps.findIndex((step) => step.ref === (attempt === 1 ? "migrate" : `wait-migration-${attempt - 1}`)) <
        steps.findIndex((step) => step.ref === `wait-migration-${attempt}`),
    );
  }
  assert.ok(
    steps.findIndex((step) => step.ref === "wait-migration-10") <
      steps.findIndex((step) => step.ref === "await-migration"),
  );
  assert.ok(
    steps.findIndex((step) => step.ref === "await-migration") <
      steps.findIndex((step) => step.ref === "clear-maintenance"),
  );
  assert.ok(
    steps.findIndex((step) => step.ref === "clear-maintenance") <
      steps.findIndex((step) => step.ref === "start-api"),
  );
  assert.equal(awaitContainer.kind, "Condition");
  assert.equal(awaitContainer.condition, undefined);
  assert.equal(awaitContainer.spec.kind, "Service");
  assert.equal(awaitContainer.spec.spec.type, "running");
  assert.equal(awaitContainer.spec.spec.data.serviceId, "nwe-api");
  assert.equal(awaitContainer.spec.spec.data.timeoutDuration, 600);
  // A target that is not in maintenance answers ok, so the release must
  // fail before the migration instead of migrating under live writers.
  const verify = verifyMaintenance.spec;
  assert.equal(verifyMaintenance.kind, "Action");
  assert.equal(verifyMaintenance.condition, undefined);
  assert.equal(verify.kind, "Service");
  assert.equal(verify.spec.type, "execute");
  assert.equal(verify.spec.condition, "running");
  assert.equal(verify.spec.data.serviceId, "nwe-api");
  assert.equal(verify.spec.data.options.dispatchOnly, false);
  assert.equal(verify.spec.data.user, "10001");
  assert.equal(verify.spec.data.group, "10001");
  assert.match(verify.spec.data.command, /busybox wget/);
  assert.match(verify.spec.data.command, /127\.0\.0\.1:\$PORT\/readyz/);
  assert.match(verify.spec.data.command, /\[ "\$body" = maintenance \]/);
  assert.match(verify.spec.data.command, /exit 1/);
  for (const [step, image, target] of [
    [deployIdentity, "IDENTITY_IMAGE", "${args.IDENTITY_SERVICE_ID}"],
    [deployApi, "API_IMAGE", "nwe-api"],
  ]) {
    assert.equal(step.kind, "Release");
    assert.equal(step.condition, "running");
    assert.equal(step.timeoutDuration, 600);
    assert.equal(step.spec.type, "registry");
    assert.equal(step.spec.origin.imagePath, `\${args.${image}}`);
    assert.equal(step.spec.origin.credentials, undefined);
    assert.equal(step.spec.target.id, target);
    assert.equal(step.spec.target.type, "service");
  }
  // prepare-migration runs synchronously before the dispatch, so any status
  // the wait chain later sees was written by this run: it refuses while a
  // live migration (zombies do not count) is still running and otherwise
  // clears the previous status, then verifies the reset happened.
  assert.equal(prepareMigration.kind, "Action");
  const prepared = prepareMigration.spec.spec;
  assert.equal(prepared.type, "execute");
  assert.equal(prepared.condition, "running");
  assert.equal(prepared.data.serviceId, "nwe-api");
  assert.equal(prepared.data.options.dispatchOnly, false);
  assert.equal(prepared.data.user, "10001");
  assert.equal(prepared.data.group, "10001");
  assert.match(prepared.data.command, /STATUS=\/data\/waypoint-migration\.status/);
  assert.match(prepared.data.command, /if \[ -n "\$MIGRATE_STATUS" \]/);
  assert.match(prepared.data.command, /sed -n "s\/\.\*\)/);
  assert.match(prepared.data.command, /\/proc\/\$1\/stat/);
  assert.match(prepared.data.command, /already running/);
  assert.match(prepared.data.command, /rm -f/);
  assert.match(prepared.data.command, /migration status reset failed/);
  const migration = migrate.spec.spec.data;
  assert.equal(migrate.spec.spec.type, "execute");
  assert.equal(migrate.spec.spec.condition, "running");
  assert.equal(migration.serviceId, "nwe-api");
  // The migration runs detached so the 15-second execute wall cannot fail a
  // real conversion; the dispatch returns as soon as the background body is
  // launched. The inner wrapper is the only status writer, so a fast body can
  // never be clobbered back to running.
  assert.equal(migration.options.dispatchOnly, true);
  assert.equal(migration.user, "10001");
  assert.equal(migration.group, "10001");
  assert.match(migration.command, /test -f.*NET_WORTH_ESTIMATOR_DB/);
  assert.match(migration.command, /STATUS=\/data\/waypoint-migration\.status/);
  assert.match(migration.command, /if \[ -n "\$MIGRATE_STATUS" \]/);
  assert.match(migration.command, /LOG=\/data\/waypoint-migration\.log/);
  assert.match(migration.command, /if \[ -n "\$MIGRATE_LOG" \]/);
  assert.match(migration.command, /SCRIPT=\/app\/migrate\.sh/);
  assert.match(migration.command, /if \[ -n "\$MIGRATE_SCRIPT" \]/);
  assert.match(migration.command, /\/proc\/\$1\/stat/);
  assert.match(migration.command, /setsid/);
  assert.match(migration.command, /chmod 0600/);
  assert.match(migration.command, /cannot write migration log/);
  assert.match(migration.command, /cannot secure migration log/);
  // A launch failure cannot be detected here (an async list always exits 0),
  // so it surfaces as a missing or failed status that the wait chain and the
  // final verdict reject. The dispatch therefore always exits 0 after forking.
  assert.match(migration.command, /& fi; exit 0'$/);
  assert.match(migration.command, /tmp\.wrapper\.\$\$/);
  assert.doesNotMatch(migration.command, /echo "running \$PID/);
  // Ten short waits plus the final verdict hold the release for about
  // 11 x 12 seconds without any Northflank retry feature. Each wait exits
  // zero as soon as ok is seen or when its window ends with running/missing,
  // and exits nonzero at once on failed. The final await only accepts ok.
  assert.equal(waits.length, 10);
  for (const [index, wait] of waits.entries()) {
    assert.equal(wait.kind, "Action");
    assert.equal(wait.ref, `wait-migration-${index + 1}`);
    const waited = wait.spec.spec;
    assert.equal(waited.type, "execute");
    assert.equal(waited.condition, "running");
    assert.equal(waited.data.serviceId, "nwe-api");
    assert.equal(waited.data.options.dispatchOnly, false);
    assert.equal(waited.data.user, "10001");
    assert.equal(waited.data.group, "10001");
    assert.match(waited.data.command, /STATUS=\/data\/waypoint-migration\.status/);
    assert.match(waited.data.command, /if \[ -n "\$MIGRATE_STATUS" \]/);
    assert.match(waited.data.command, /LOG=\/data\/waypoint-migration\.log/);
    assert.match(waited.data.command, /if \[ -n "\$MIGRATE_LOG" \]/);
    assert.match(waited.data.command, /tail -n 50/);
    assert.match(waited.data.command, /done; exit 0'$/);
    const pollBound = Number(waited.data.command.match(/"\$i" -lt (\d+)/)?.[1] ?? NaN);
    assert.ok(Number.isInteger(pollBound) && pollBound >= 1 && pollBound < 15);
  }
  assert.ok(waits.every((wait) => wait.spec.spec.data.command === waits[0].spec.spec.data.command));
  assert.equal(awaitMigration.kind, "Action");
  assert.equal(awaitMigration.ref, "await-migration");
  const awaited = awaitMigration.spec.spec;
  assert.equal(awaited.type, "execute");
  assert.equal(awaited.condition, "running");
  assert.equal(awaited.data.serviceId, "nwe-api");
  assert.equal(awaited.data.options.dispatchOnly, false);
  assert.equal(awaited.data.user, "10001");
  assert.equal(awaited.data.group, "10001");
  assert.match(awaited.data.command, /STATUS=\/data\/waypoint-migration\.status/);
  assert.match(awaited.data.command, /if \[ -n "\$MIGRATE_STATUS" \]/);
  assert.match(awaited.data.command, /LOG=\/data\/waypoint-migration\.log/);
  assert.match(awaited.data.command, /if \[ -n "\$MIGRATE_LOG" \]/);
  assert.match(awaited.data.command, /tail -n 50/);
  const pollBound = Number(awaited.data.command.match(/"\$i" -lt (\d+)/)?.[1] ?? NaN);
  assert.ok(Number.isInteger(pollBound) && pollBound >= 1 && pollBound < 15);
  assert.equal(startApi.kind, "Action");
  assert.equal(startApi.spec.kind, "Service");
  assert.equal(startApi.spec.spec.type, "restart");
  assert.equal(startApi.spec.spec.condition, "running");
  assert.equal(startApi.spec.spec.data.serviceId, "nwe-api");
  assert.equal(startApi.spec.spec.data.timeoutDuration, 600);
});

test("Northflank execute commands avoid template references", async () => {
  const workflow = await readJSON("./northflank/release.json");
  const collect = (node, out = []) => {
    if (Array.isArray(node)) {
      for (const item of node) collect(item, out);
    } else if (node && typeof node === "object") {
      out.push(node);
      for (const value of Object.values(node)) collect(value, out);
    }
    return out;
  };
  const nodes = collect(workflow);
  // Northflank parses any ${...} in an execute command as a template
  // reference and marks the node invalid when it cannot resolve (e.g. shell
  // expansions like ${CODE:-unknown}). Execute commands must therefore
  // spell defaults and parsing with no ${ at all.
  for (const node of nodes) {
    if (node?.kind === "Action" && node?.spec?.spec?.type === "execute") {
      assert.equal(
        typeof node.spec.spec.data.command,
        "string",
        `${node.ref} execute node must carry a command`,
      );
      assert.doesNotMatch(
        node.spec.spec.data.command,
        /\$\{/,
        `${node.ref} execute command must not contain \${: Northflank template-reference parsing rejects unresolvable shell expansions`,
      );
    }
  }
  // The only ${...} shapes allowed anywhere in the release are the declared
  // workflow argument references.
  const text = JSON.stringify(workflow);
  for (const match of text.match(/\$\{[^}]*\}/g) ?? []) {
    assert.match(match, /^\$\{args\.[A-Z_]+\}$/, `unexpected template reference ${match}`);
  }
});

test("Northflank release waits for a green main Tests run and rejects unsafe calls", async () => {
  const workflow = await readFile(new URL("../.github/workflows/northflank-release.yml", import.meta.url), "utf8");
  // Release-gating literals are owned by scripts/ci-code-gate.test.mjs.
  assert.match(workflow, /actions: read/);
  assert.doesNotMatch(workflow, /AUTH_CUTOVER_READY/);
  assert.match(workflow, /IDENTITY_SERVICE_ID/);
  assert.match(workflow, /IDENTITY_DATABASE_ADDON_ID/);
  assert.match(workflow, /Prepared identity service and database IDs are required/);
  assert.match(workflow, /node scripts\/verify-release-sha\.mjs/);
  // Only the release jobs check out here; the shared guard owns its own
  // checkout in .github/workflows/code-guard.yml.
  assert.equal((workflow.match(/persist-credentials: false/g) ?? []).length, 2);
  assert.match(workflow, /ghcr\.io\/token/);
  assert.match(workflow, /manifests\/\$\{tag\}/);
  assert.match(workflow, /IMAGE_POLL_INTERVAL_MS/);
  assert.match(workflow, /IMAGE_POLL_TIMEOUT_MS/);
  assert.match(workflow, /not anonymously readable/);
  assert.match(workflow, /AbortSignal\.timeout\(60000\)/);
  assert.match(workflow, /may still have accepted the release/);
  assert.match(workflow, /secrets\.NORTHFLANK_API_TOKEN/);
  assert.match(workflow, /node scripts\/verify-northflank-release\.mjs/);
  assert.match(workflow, /url\.searchParams\.set\("name", `main-\$\{sha\.slice\(0, 12\)\}`\)/);
  const verifyScript = await readFile(new URL("../scripts/verify-northflank-release.mjs", import.meta.url), "utf8");
  assert.match(verifyScript, /Project > Workflows > Runs > Read/);

  const blocks = [...workflow.matchAll(/node --input-type=module <<'JS'\n([\s\S]*?)\n\s*JS/g)]
    .map((match) => match[1].split("\n").map((line) => line.replace(/^ {10}/, "")).join("\n"));
  const gateScript = await readFile(new URL("../scripts/verify-release-sha.mjs", import.meta.url), "utf8");
  assert.match(gateScript, /tests\.yml/);
  const gateSource = gateScript.replace(/^#![^\n]*\n/, "");
  const waitSource = blocks.find((block) => block.includes("ghcr.io/token"));
  const releaseSource = blocks.find((block) => block.includes("RELEASE_WEBHOOK"));
  const executeGate = new (Object.getPrototypeOf(async function () {}).constructor)("process", "fetch", "console", gateSource);
  const executeWait = new (Object.getPrototypeOf(async function () {}).constructor)("process", "fetch", "console", waitSource);
  const executeReleaseSource = new (Object.getPrototypeOf(async function () {}).constructor)("process", "fetch", "console", releaseSource);
  const executeRelease = (process, fetch, console) => executeReleaseSource({ ...process, env: { IDENTITY_SERVICE_ID: "prepared-identity", IDENTITY_DATABASE_ADDON_ID: "prepared-identity-db", ...process.env } }, fetch, console);
  const sha = "a".repeat(40);
  const webhook = "https://webhooks.northflank.com/workflows/private-fixture";
  const fakeProcess = (env) => ({ env, exit: (code) => { throw new Error(`exit:${code}`); } });

  const baseEnv = {
    EVENT_NAME: "workflow_run",
    RELEASE_SHA: sha,
    TESTS_CONCLUSION: "success",
    TESTS_EVENT: "push",
    TESTS_BRANCH: "main",
  };
  await executeGate({ env: { ...baseEnv } }, () => assert.fail("Gate used the network"), { log() {} });
  for (const red of [{ TESTS_CONCLUSION: "failure" }, { TESTS_EVENT: "pull_request" }, { TESTS_BRANCH: "feature" }]) {
    await assert.rejects(
      executeGate({ env: { ...baseEnv, ...red } }, () => assert.fail("Released off the gate"), { log() {} }),
      /not a green push to main/,
    );
  }

  const dispatchEnv = {
    EVENT_NAME: "workflow_dispatch",
    RELEASE_SHA: sha,
    DISPATCH_REF: "refs/heads/main",
    GH_TOKEN: "fixture-token",
    GITHUB_REPOSITORY: "owner/repo",
    GITHUB_API_URL: "https://api.github.test",
  };
  let apiQuery;
  const gateDispatchFetch = (workflowRuns) => async (url) => {
    apiQuery = new URL(url);
    return { ok: true, json: async () => ({ workflow_runs: workflowRuns }) };
  };
  const successfulRun = (event, overrides = {}) => ({
    head_sha: sha, conclusion: "success", event, head_branch: "main", ...overrides,
  });
  await executeGate({ env: { ...dispatchEnv } }, gateDispatchFetch([successfulRun("push")]), { log() {} });
  assert.equal(apiQuery.searchParams.get("head_sha"), sha);
  await executeGate({ env: { ...dispatchEnv } }, gateDispatchFetch([successfulRun("workflow_dispatch")]), { log() {} });
  assert.equal(apiQuery.searchParams.get("head_sha"), sha);
  for (const run of [
    successfulRun("push", { conclusion: "failure" }),
    successfulRun("workflow_dispatch", { conclusion: "failure" }),
    successfulRun("pull_request"),
    successfulRun("push", { head_branch: "feature" }),
    successfulRun("workflow_dispatch", { head_branch: "feature" }),
    successfulRun("push", { head_sha: "b".repeat(40) }),
    successfulRun("workflow_dispatch", { head_sha: "b".repeat(40) }),
  ]) {
    await assert.rejects(
      executeGate({ env: { ...dispatchEnv } }, gateDispatchFetch([run]), { log() {} }),
      /No successful main Tests run/,
    );
  }
  await assert.rejects(
    executeGate({ env: { ...dispatchEnv } }, gateDispatchFetch([]), { log() {} }),
    /No successful main Tests run/,
  );
  await assert.rejects(
    executeGate({ env: { ...dispatchEnv, DISPATCH_REF: "refs/heads/feature" } }, () => assert.fail("Released from a branch"), { log() {} }),
    /only releases main/,
  );
  await assert.rejects(
    executeGate({ env: { ...baseEnv, RELEASE_SHA: "latest" } }, () => assert.fail("Bad sha"), { log() {} }),
    /full release SHA/,
  );

  const waitEnv = {
    RELEASE_SHA: sha,
    GITHUB_REPOSITORY: "owner/repo",
    IMAGE_POLL_INTERVAL_MS: "1",
    IMAGE_POLL_TIMEOUT_MS: "1000",
  };
  const readyFetch = async (url) => String(url).includes("ghcr.io/token")
    ? { ok: true, json: async () => ({ token: "fixture" }) }
    : { ok: true, status: 200 };
  await assert.rejects(executeWait(fakeProcess({ ...waitEnv }), readyFetch, { log() {} }), /exit:0/);
  const deniedFetch = async (url) => String(url).includes("ghcr.io/token")
    ? { ok: true, json: async () => ({ token: "fixture" }) }
    : { ok: false, status: 401 };
  await assert.rejects(executeWait(fakeProcess({ ...waitEnv }), deniedFetch, { log() {} }), /not anonymously readable/);
  let manifestCalls = 0;
  const delayedFetch = async (url) => {
    if (String(url).includes("ghcr.io/token")) return { ok: true, json: async () => ({ token: "fixture" }) };
    manifestCalls += 1;
    return manifestCalls <= 2 ? { ok: false, status: 404 } : { ok: true, status: 200 };
  };
  await assert.rejects(executeWait(fakeProcess({ ...waitEnv }), delayedFetch, { log() {} }), /exit:0/);
  const missingFetch = async (url) => String(url).includes("ghcr.io/token")
    ? { ok: true, json: async () => ({ token: "fixture" }) }
    : { ok: false, status: 404 };
  await assert.rejects(
    executeWait(fakeProcess({ ...waitEnv, IMAGE_POLL_TIMEOUT_MS: "0" }), missingFetch, { log() {} }),
    /were not published before the deadline/,
  );

  let request;
  const fetch = async (url, options) => { request = { url, options }; return { ok: true }; };
  await executeRelease({ env: { RELEASE_SHA: sha, GITHUB_REPOSITORY: "Owner/Repo", RELEASE_WEBHOOK: webhook } }, fetch, { log() {} });
  assert.equal(request.url.searchParams.get("RELEASE_SHA"), sha);
  assert.equal(request.url.searchParams.get("API_IMAGE"), `ghcr.io/owner/repo-backend-northflank:sha-${sha}`);
  assert.equal(request.url.searchParams.get("IDENTITY_IMAGE"), `ghcr.io/owner/repo-auth:sha-${sha}`);
  assert.equal(request.url.searchParams.get("IDENTITY_SERVICE_ID"), "prepared-identity");
  assert.equal(request.options.redirect, "error");

  for (const badWebhook of ["", "https://attacker.invalid/workflows/private", "https://webhooks.northflank.com/workflows/private?override=1"]) {
    await assert.rejects(executeRelease({ env: { RELEASE_SHA: sha, GITHUB_REPOSITORY: "Owner/Repo", RELEASE_WEBHOOK: badWebhook } }, () => assert.fail("Unsafe request"), { log() {} }));
  }
  await assert.rejects(executeRelease({ env: { RELEASE_SHA: sha, GITHUB_REPOSITORY: "Owner/Repo", RELEASE_WEBHOOK: webhook } }, async () => ({ ok: false, status: 409 }), { log() {} }), /HTTP 409/);
  await assert.rejects(executeRelease({ env: { RELEASE_SHA: "latest", GITHUB_REPOSITORY: "Owner/Repo", RELEASE_WEBHOOK: webhook } }, fetch, { log() {} }), /full release SHA/);
});

test("API image migrates the full base with checkpoints and Analysis as its user", {
  skip: !process.env.DEPLOYMENT_TEST_IMAGE,
}, async () => {
  const image = process.env.DEPLOYMENT_TEST_IMAGE;
  const { stdout } = await run("docker", ["run", "--rm", "--network", "none", image, "/bin/sh", "-c", `
set -eu
test "$(id -u)" = 10001
test -x /app/migrate.sh
test -x /app/upgrade-statement-closing-day
test -x /app/upgrade-statement-closing-day-nullable
if /app/migrate.sh 2>/dev/null; then exit 1; fi
test ! -e "$NET_WORTH_ESTIMATOR_DB"
export NET_WORTH_ESTIMATOR_DB='/tmp/analysis fixture.db'
/app/setupdb --db "$NET_WORTH_ESTIMATOR_DB" --issuer https://fixture.invalid --subject owner >/dev/null
owner="$(sqlite3 "$NET_WORTH_ESTIMATOR_DB" 'SELECT id FROM users;')"
sqlite3 "$NET_WORTH_ESTIMATOR_DB" "INSERT INTO accounts(user_id, id, position, name, kind, enabled) VALUES ('$owner', 'checking', 0, 'Checking', 'cash', 1);"
sqlite3 "$NET_WORTH_ESTIMATOR_DB" "DROP TRIGGER analysis_transaction_lifecycle;
  DROP TRIGGER IF EXISTS analysis_transaction_sim_lifecycle;
  DROP TRIGGER IF EXISTS analysis_facts_insert;
  DROP TRIGGER IF EXISTS analysis_facts_update;
  DROP TRIGGER IF EXISTS analysis_facts_delete;
  DROP TABLE analysis_transfer_link_members; DROP TABLE analysis_transfer_links;
  DROP TABLE analysis_feedback; DROP TABLE analysis_findings; DROP TABLE analysis_runs;
  DROP TABLE transaction_source_facts; DROP TABLE analysis_inputs; DROP TABLE analysis_promotions;
  DROP INDEX IF EXISTS transactions_projection_slice;
  DROP INDEX IF EXISTS projection_slices_state;
  DROP INDEX IF EXISTS monte_carlo_statistics_slice;
  DROP TABLE evaluation_outputs;
  DROP TABLE monte_carlo_statistics;
  DROP TABLE projection_results;
  DROP TABLE projection_events;
  DROP TABLE projection_states;
  DROP TABLE provider_connections;
  DELETE FROM schema_migrations WHERE name IN ('transaction-analysis-v1','analysis-feedback-v1','analysis-transfer-links-v1');
  DROP TABLE checkpoints;
  CREATE TABLE checkpoints(user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE, id INTEGER NOT NULL, position INTEGER NOT NULL, date TEXT NOT NULL, model_account_id TEXT NOT NULL, balance REAL NOT NULL, source TEXT NOT NULL DEFAULT 'user', PRIMARY KEY(user_id, id), UNIQUE(user_id, model_account_id, date));
  INSERT INTO checkpoints(user_id, id, position, date, model_account_id, balance, source) VALUES ('$owner', 1, 0, '2026-03-10', 'checking', 100, 'user');
  INSERT INTO transactions(user_id, id, name, source_account_id, destination_account_ids, amount_resolution_json, posted_time, transaction_time, source, pending, void) VALUES ('$owner', 'settled-a', 'Groceries', 'checking', 'null', '{}', 1773140400, 1773129600, 'banksync', 0, 0), ('$owner', 'manual-a', 'Owner', 'checking', 'null', '{}', 1773140400, 1773129600, 'user', 0, 0);
  INSERT INTO transaction_sim(user_id, transaction_id, position, enabled, execution_order) VALUES ('$owner', 'settled-a', 0, 0, 1), ('$owner', 'manual-a', 1, 0, 2);
  INSERT INTO transaction_sync_keys(user_id, provider, bridge_account_id, bank_transaction_id, transaction_id) VALUES ('$owner', 'simplefin', 'bridge-checking', 'tx1', 'settled-a');"
export SIMPLEFIN_V2_MAPPING=/tmp/simplefin-map.json
printf '{"version":1,"users":{"%s":{"connections":[{"connId":"CON-TEST"}],"accounts":{}}}}' "$owner" > "$SIMPLEFIN_V2_MAPPING"
chmod 600 "$SIMPLEFIN_V2_MAPPING"
/app/migrate.sh >/dev/null
test "$(sqlite3 -readonly "$NET_WORTH_ESTIMATOR_DB" 'SELECT observed_at FROM checkpoints;')" = 1773187199
test "$(sqlite3 -readonly "$NET_WORTH_ESTIMATOR_DB" "SELECT s.enabled, p.transaction_time FROM transactions p JOIN transaction_sim s ON s.user_id=p.user_id AND s.transaction_id=p.id WHERE p.id = 'settled-a';")" = "1|1773140400"
test "$(sqlite3 -readonly "$NET_WORTH_ESTIMATOR_DB" "SELECT s.enabled, p.transaction_time FROM transactions p JOIN transaction_sim s ON s.user_id=p.user_id AND s.transaction_id=p.id WHERE p.id = 'manual-a';")" = "0|1773129600"
test "$(sqlite3 -readonly "$NET_WORTH_ESTIMATOR_DB" 'PRAGMA integrity_check;')" = ok
test -z "$(sqlite3 -readonly "$NET_WORTH_ESTIMATOR_DB" 'PRAGMA foreign_key_check;')"
test "$(sqlite3 -readonly "$NET_WORTH_ESTIMATOR_DB" 'SELECT COUNT(*) FROM analysis_feedback;')" = 0
for backup in /tmp/*.analysis-backup.*/before.db; do
  test "$(stat -c %a "$backup")" = 600
  test "$(sqlite3 -readonly "$backup" 'SELECT date FROM checkpoints;')" = 2026-03-10
done
/app/migrate.sh >/dev/null
sqlite3 "$NET_WORTH_ESTIMATOR_DB" "INSERT INTO transaction_source_facts(user_id,transaction_id,facts_json) VALUES ('$owner','settled-a','{}');"
/app/migrate.sh >/dev/null
test "$(sqlite3 -readonly "$NET_WORTH_ESTIMATOR_DB" 'SELECT facts_json FROM transaction_source_facts;')" = '{}'
test "$(sqlite3 -readonly "$NET_WORTH_ESTIMATOR_DB" "SELECT COUNT(*) FROM sqlite_master WHERE type = 'trigger' AND name IN ('analysis_facts_insert','analysis_facts_update','analysis_facts_delete','analysis_transaction_lifecycle') AND sql LIKE '%analysis_fact_dirty%';")" = 4
test "$(sqlite3 -readonly "$NET_WORTH_ESTIMATOR_DB" "SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name IN ('analysis_fact_dirty','analysis_payment_streams');")" = 2
sha256sum /app/migrate.sh
`]);
  const expected = createHash("sha256").update(await readFile(migrateScript)).digest("hex");
  assert.equal(stdout.trim().split(/\s+/)[0], expected);
});

test("planned_purchases gains set_aside_per_paycheck and keeps rows", async (t) => {
  const directory = await mkdtemp(join(tmpdir(), "waypoint-migration-set-aside-"));
  t.after(() => rm(directory, { recursive: true, force: true }));
  const { db, owner } = await fullBase(directory);
  assert.equal(await rows(db, "SELECT COUNT(*) FROM pragma_table_info('planned_purchases') WHERE name='set_aside_per_paycheck';"), "1");
  await sqlite(db, "ALTER TABLE planned_purchases DROP COLUMN set_aside_per_paycheck;");
  assert.equal(await rows(db, "SELECT COUNT(*) FROM pragma_table_info('planned_purchases') WHERE name='set_aside_per_paycheck';"), "0");
  await sqlite(db, `INSERT INTO accounts(user_id,id,position,name,kind,enabled) VALUES ('${owner}','cash',0,'Cash','cash',1);`);
  await sqlite(db, `INSERT INTO planned_purchases(user_id,id,position,name,funding_account_id,cost,earliest_date,priority,enabled) VALUES
    ('${owner}','01900000-0000-7000-8000-0000000000a1',0,'Laptop','cash',2400.5,'2026-11-26',0,1);`);
  const baseBefore = await rows(db, "SELECT user_id,id,position,name,funding_account_id,cost,earliest_date,priority,enabled FROM planned_purchases ORDER BY id;");

  const result = await migrate(db);
  assert.doesNotMatch(result.stdout, /verified, nothing to do/);
  assert.equal(await rows(db, "PRAGMA integrity_check;"), "ok");
  assert.equal(await rows(db, "SELECT COUNT(*) FROM pragma_foreign_key_check;"), "0");
  assert.equal(await rows(db, "SELECT COUNT(*) FROM pragma_table_info('planned_purchases') WHERE name='set_aside_per_paycheck';"), "1");
  assert.equal(await rows(db, "SELECT user_id,id,position,name,funding_account_id,cost,earliest_date,priority,enabled,set_aside_per_paycheck FROM planned_purchases ORDER BY id;"),
    `${owner}|01900000-0000-7000-8000-0000000000a1|0|Laptop|cash|2400.5|2026-11-26|0|1|`);
  assert.equal(await rows(db, "SELECT user_id,id,position,name,funding_account_id,cost,earliest_date,priority,enabled FROM planned_purchases ORDER BY id;"), baseBefore);
  assert.equal((await backups(directory)).length, 1);

  const hashAfter = await sha256File(db);
  const repeat = await migrate(db);
  assert.match(repeat.stdout, /verified, nothing to do/);
  assert.equal(await sha256File(db), hashAfter);
});

test("accounts gain statement_closing_day_source with owner backfill; rerun is a no-op", async (t) => {
  const directory = await mkdtemp(join(tmpdir(), "waypoint-migration-closing-source-"));
  t.after(() => rm(directory, { recursive: true, force: true }));
  const { db, owner } = await fullBase(directory);
  assert.equal(await rows(db, "SELECT COUNT(*) FROM pragma_table_info('accounts') WHERE name='statement_closing_day_source';"), "1");
  await sqlite(db, "ALTER TABLE accounts DROP COLUMN statement_closing_day_source;");
  assert.equal(await rows(db, "SELECT COUNT(*) FROM pragma_table_info('accounts') WHERE name='statement_closing_day_source';"), "0");
  await sqlite(db, `INSERT INTO accounts(user_id,id,position,name,kind,statement_closing_day,enabled) VALUES
    ('${owner}','card-day',0,'Card','credit_card',15,1),
    ('${owner}','card-unknown',1,'Card Unknown','credit_card',NULL,1),
    ('${owner}','cash',2,'Cash','cash',NULL,1);`);

  const result = await migrate(db);
  assert.doesNotMatch(result.stdout, /verified, nothing to do/);
  assert.equal(await rows(db, "PRAGMA integrity_check;"), "ok");
  assert.equal(await rows(db, "SELECT COUNT(*) FROM pragma_foreign_key_check;"), "0");
  assert.equal(await rows(db, "SELECT COUNT(*) FROM pragma_table_info('accounts') WHERE name='statement_closing_day_source';"), "1");
  assert.equal(await rows(db, "SELECT id,statement_closing_day,statement_closing_day_source FROM accounts ORDER BY id;"),
    "card-day|15|owner\ncard-unknown||\ncash||");
  assert.equal((await backups(directory)).length, 1);

  const hashAfter = await sha256File(db);
  const repeat = await migrate(db);
  assert.match(repeat.stdout, /verified, nothing to do/);
  assert.equal(await sha256File(db), hashAfter);
});

test("closing-day provenance rejects a sourced non-card before any backup", async (t) => {
  const directory = await mkdtemp(join(tmpdir(), "waypoint-migration-closing-source-bad-"));
  t.after(() => rm(directory, { recursive: true, force: true }));
  const { db, owner } = await fullBase(directory);
  await sqlite(db, `INSERT INTO accounts(user_id,id,position,name,kind,statement_closing_day_source,enabled) VALUES
    ('${owner}','cash',0,'Cash','cash','owner',1);`);
  const error = await migrateFails(db);
  assert.match(String(error), /provenance/);
  assert.equal((await backups(directory)).length, 0);
});

test("stored plannedPurchases evaluation rows are deleted (pinned cascade); rerun is a no-op", async (t) => {
  const directory = await mkdtemp(join(tmpdir(), "waypoint-migration-retire-planned-"));
  t.after(() => rm(directory, { recursive: true, force: true }));
  const { db, owner } = await fullBase(directory);
  await sqlite(db, `INSERT INTO evaluations(user_id,type,instance_id,position,name,enabled,config_json) VALUES
    ('${owner}','plannedPurchases','purchases',0,'Purchases',1,'{}'),
    ('${owner}','netWorthThreshold','t',0,'T',1,'{}');`);
  await sqlite(db, `INSERT INTO pinned_evaluations(user_id,instance_id,position) VALUES ('${owner}','purchases',0);`);
  const otherBefore = await rows(db, "SELECT user_id,type,instance_id,position,name,enabled,config_json FROM evaluations WHERE type!='plannedPurchases' ORDER BY instance_id;");

  const result = await migrate(db);
  assert.doesNotMatch(result.stdout, /verified, nothing to do/);
  assert.equal(await rows(db, "SELECT COUNT(*) FROM evaluations WHERE type='plannedPurchases';"), "0");
  assert.equal(await rows(db, "SELECT COUNT(*) FROM pinned_evaluations;"), "0");
  assert.equal(await rows(db, "SELECT user_id,type,instance_id,position,name,enabled,config_json FROM evaluations WHERE type!='plannedPurchases' ORDER BY instance_id;"), otherBefore);
  assert.equal(await rows(db, "PRAGMA integrity_check;"), "ok");
  assert.equal(await rows(db, "SELECT COUNT(*) FROM pragma_foreign_key_check;"), "0");

  const hashAfter = await sha256File(db);
  const repeat = await migrate(db);
  assert.match(repeat.stdout, /verified, nothing to do/);
  assert.equal(await sha256File(db), hashAfter);
});

test("stored whatIf evaluation rows and their outputs are deleted by instance (pinned cascade); orphan outputs stay; rerun is a no-op", async (t) => {
  const directory = await mkdtemp(join(tmpdir(), "waypoint-migration-retire-whatif-"));
  t.after(() => rm(directory, { recursive: true, force: true }));
  const { db, owner } = await fullBase(directory);
  await sqlite(db, `INSERT INTO evaluations(user_id,type,instance_id,position,name,enabled,config_json) VALUES
    ('${owner}','whatIf','scenario',0,'Scenario',1,'{}'),
    ('${owner}','netWorthThreshold','t',0,'T',1,'{}');`);
  await sqlite(db, `INSERT INTO pinned_evaluations(user_id,instance_id,position) VALUES
    ('${owner}','scenario',0),
    ('${owner}','t',1);`);
  // evaluation_outputs.kind is the output kind (deterministic/stochastic),
  // never the evaluation type, so the what-if instance's rows carry both.
  await sqlite(db, `INSERT INTO evaluation_outputs(user_id,projection_state_id,kind,instance_id,position,name,status,diagnostics_json,built_revision,deterministic_json,probabilistic_json) VALUES
    ('${owner}','state-1','deterministic','scenario',0,'Scenario','satisfied','[]',7,'{"deterministic":1}','{"probabilistic":2}'),
    ('${owner}','state-1','stochastic','scenario',0,'Scenario','satisfied','[]',7,'{"deterministic":1}','{"probabilistic":2}'),
    ('${owner}','state-1','deterministic','t',0,'T','satisfied','[]',7,'{"deterministic":3}','{"probabilistic":4}'),
    ('${owner}','state-1','stochastic','t',0,'T','satisfied','[]',7,'{"deterministic":3}','{"probabilistic":4}'),
    ('${owner}','state-1','deterministic','orphan',1,'Orphan','satisfied','[]',7,'{"deterministic":5}','{"probabilistic":6}');`);
  const outputColumns = "user_id,projection_state_id,kind,instance_id,position,name,status,diagnostics_json,built_revision,deterministic_json,probabilistic_json";
  const otherBefore = await rows(db, "SELECT user_id,type,instance_id,position,name,enabled,config_json FROM evaluations WHERE type!='whatIf' ORDER BY instance_id;");
  const otherOutputsBefore = await rows(db, `SELECT ${outputColumns} FROM evaluation_outputs WHERE instance_id!='scenario' ORDER BY kind,instance_id;`);
  const otherPinsBefore = await rows(db, "SELECT user_id,instance_id,position FROM pinned_evaluations WHERE instance_id!='scenario' ORDER BY instance_id;");
  assert.equal(await rows(db, "SELECT COUNT(*) FROM evaluation_outputs WHERE instance_id='scenario' AND kind='deterministic';"), "1");
  assert.equal(await rows(db, "SELECT COUNT(*) FROM evaluation_outputs WHERE instance_id='scenario' AND kind='stochastic';"), "1");

  const result = await migrate(db);
  assert.doesNotMatch(result.stdout, /verified, nothing to do/);
  assert.equal(await rows(db, "SELECT COUNT(*) FROM evaluations WHERE type='whatIf';"), "0");
  assert.equal(await rows(db, "SELECT COUNT(*) FROM evaluation_outputs WHERE instance_id='scenario';"), "0");
  assert.equal(await rows(db, "SELECT COUNT(*) FROM pinned_evaluations WHERE instance_id='scenario';"), "0");
  assert.equal(await rows(db, "SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name='_retired_whatif_instances';"), "0");
  assert.equal(await rows(db, "SELECT user_id,type,instance_id,position,name,enabled,config_json FROM evaluations WHERE type!='whatIf' ORDER BY instance_id;"), otherBefore);
  assert.equal(await rows(db, `SELECT ${outputColumns} FROM evaluation_outputs WHERE instance_id!='scenario' ORDER BY kind,instance_id;`), otherOutputsBefore);
  assert.equal(await rows(db, "SELECT user_id,instance_id,position FROM pinned_evaluations WHERE instance_id!='scenario' ORDER BY instance_id;"), otherPinsBefore);
  assert.equal(await rows(db, "PRAGMA integrity_check;"), "ok");
  assert.equal(await rows(db, "SELECT COUNT(*) FROM pragma_foreign_key_check;"), "0");

  const hashAfter = await sha256File(db);
  const repeat = await migrate(db);
  assert.match(repeat.stdout, /verified, nothing to do/);
  assert.equal(await sha256File(db), hashAfter);
});

// Remove the stored model revision objects, modelling a source from before
// the counter existed. Trigger names come from the live schema so the list
// cannot drift from the Go definitions.
async function stripModelRevision(db) {
  const names = (await rows(db, "SELECT name FROM sqlite_master WHERE type='trigger' AND name LIKE 'model_revision_%' ORDER BY name;"))
    .split("\n").filter(Boolean);
  const drops = names.map((name) => `DROP TRIGGER IF EXISTS "${name}";`).join("\n");
  await sqlite(db, `${drops}\nDROP TABLE IF EXISTS model_revisions;`);
}

// Fold the WAL into the main file the way a stopped API leaves it, so the
// migration's read-only backup deterministically reads the stripped and
// seeded source instead of depending on sidecar visibility timing.
const quiesceWal = (db) => sqlite(db, "PRAGMA wal_checkpoint(TRUNCATE);");

const modelRevisionTriggers = (db) => rows(db, `SELECT name, tbl_name FROM sqlite_master
  WHERE type='trigger' AND name LIKE 'model_revision_%' ORDER BY name;
  SELECT COUNT(*) FROM sqlite_master WHERE type='trigger' AND name LIKE 'model_revision_%'
    AND sql NOT LIKE '%model_revisions%';`);

test("pre-revision database gains the model revision table, triggers, and seeded rows; rerun is a no-op", async (t) => {
  const directory = await mkdtemp(join(tmpdir(), "waypoint-migration-model-revision-"));
  t.after(() => rm(directory, { recursive: true, force: true }));
  const { db, owner } = await fullBase(directory);
  await stripModelRevision(db);
  assert.equal(await rows(db, "SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name='model_revisions';"), "0");
  // A second present user and a third user whose model is absent but whose
  // metadata row exists: only present users are seeded.
  const present = await secondUser(db);
  await sqlite(db, `INSERT INTO model_metadata(user_id, id, source_path, document_present) VALUES ('${present}', 1, '', 1);`);
  const absent = "user:c";
  await sqlite(db, `INSERT INTO users(id, issuer, subject) VALUES ('${absent}', 'https://fixture.invalid', 'absent');
    INSERT INTO model_metadata(user_id, id, source_path, document_present) VALUES ('${absent}', 1, '', 0);
    INSERT INTO accounts(user_id,id,position,name,kind,enabled) VALUES ('${owner}','cash',0,'Cash','cash',1);`);
  const accountsBefore = await rows(db, "SELECT user_id,id,name FROM accounts ORDER BY user_id,id;");
  await quiesceWal(db);

  const result = await migrate(db);
  assert.doesNotMatch(result.stdout, /verified, nothing to do/);
  assert.equal(await rows(db, "PRAGMA integrity_check;"), "ok");
  assert.equal(await rows(db, "SELECT COUNT(*) FROM pragma_foreign_key_check;"), "0");
  assert.equal(await rows(db, "SELECT group_concat(name, ',') FROM (SELECT name FROM pragma_table_info('model_revisions') ORDER BY cid);"), "user_id,revision");
  const triggers = (await modelRevisionTriggers(db)).split("\n");
  assert.equal(triggers[triggers.length - 1], "0", "every revision trigger body maintains model_revisions");
  assert.equal(triggers.length - 1, 36, "one bump trigger per model table per write kind");
  assert.equal(await rows(db, "SELECT user_id,revision FROM model_revisions ORDER BY user_id;"),
    `${present}|1\n${owner}|1`);
  assert.equal(await rows(db, "SELECT user_id,id,name FROM accounts ORDER BY user_id,id;"), accountsBefore);
  assert.equal((await backups(directory)).length, 1);

  const hashAfter = await sha256File(db);
  const repeat = await migrate(db);
  assert.match(repeat.stdout, /verified, nothing to do/);
  assert.equal(await sha256File(db), hashAfter);

  // The provisioned triggers are live: a fresh model write bumps only the
  // seeded owner's counter.
  await sqlite(db, `INSERT INTO accounts(user_id,id,position,name,kind,enabled) VALUES ('${owner}','savings',1,'Savings','cash',1);`);
  assert.equal(await rows(db, "SELECT user_id,revision FROM model_revisions ORDER BY user_id;"),
    `${present}|1\n${owner}|2`);
});

test("a partial model revision trigger set is refreshed and existing counters survive", async (t) => {
  const directory = await mkdtemp(join(tmpdir(), "waypoint-migration-model-revision-partial-"));
  t.after(() => rm(directory, { recursive: true, force: true }));
  const { db } = await fullBase(directory);
  const counterBefore = await rows(db, "SELECT user_id,revision FROM model_revisions ORDER BY user_id;");
  assert.match(counterBefore, /^[^|\n]+\|1$/);
  await sqlite(db, "DROP TRIGGER model_revision_accounts_insert; DROP TRIGGER model_revision_transactions_delete;");
  assert.equal((await rows(db, "SELECT COUNT(*) FROM sqlite_master WHERE type='trigger' AND name LIKE 'model_revision_%';")), "34");
  await quiesceWal(db);

  const result = await migrate(db);
  assert.doesNotMatch(result.stdout, /verified, nothing to do/);
  assert.equal(await rows(db, "SELECT COUNT(*) FROM sqlite_master WHERE type='trigger' AND name LIKE 'model_revision_%';"), "36");
  assert.equal(await rows(db, "SELECT user_id,revision FROM model_revisions ORDER BY user_id;"), counterBefore);
  assert.equal(await rows(db, "PRAGMA integrity_check;"), "ok");

  const hashAfter = await sha256File(db);
  const repeat = await migrate(db);
  assert.match(repeat.stdout, /verified, nothing to do/);
  assert.equal(await sha256File(db), hashAfter);
});

test("a current-shaped database missing a seeded revision row takes the full path and reseeds", async (t) => {
  const directory = await mkdtemp(join(tmpdir(), "waypoint-migration-model-revision-unseeded-"));
  t.after(() => rm(directory, { recursive: true, force: true }));
  const { db, owner } = await fullBase(directory);
  await sqlite(db, `INSERT INTO accounts(user_id,id,position,name,kind,enabled) VALUES ('${owner}','cash',0,'Cash','cash',1);
    DELETE FROM model_revisions WHERE user_id = '${owner}';`);
  await quiesceWal(db);
  assert.equal(await rows(db, `SELECT COUNT(*) FROM model_revisions WHERE user_id = '${owner}';`), "0");

  const result = await migrate(db);
  assert.doesNotMatch(result.stdout, /verified, nothing to do/);
  assert.equal((await backups(directory)).length, 1);
  assert.match(await rows(db, `SELECT revision FROM model_revisions WHERE user_id = '${owner}';`), /^[1-9][0-9]*$/);

  const hashAfter = await sha256File(db);
  const repeat = await migrate(db);
  assert.match(repeat.stdout, /verified, nothing to do/);
  assert.equal(await sha256File(db), hashAfter);
});

test("a stale model revision trigger body is recreated byte-identical to the canonical definition", async (t) => {
  const directory = await mkdtemp(join(tmpdir(), "waypoint-migration-model-revision-stale-"));
  t.after(() => rm(directory, { recursive: true, force: true }));
  const { db, owner } = await fullBase(directory);
  // Same name and table, still mentions model_revisions, but bumps by 2
  // and lacks the users guard: substring checks would pass it, exact
  // comparison must not.
  await sqlite(db, `DROP TRIGGER model_revision_accounts_insert;
    CREATE TRIGGER model_revision_accounts_insert AFTER INSERT ON accounts BEGIN
      INSERT INTO model_revisions(user_id, revision) VALUES (NEW.user_id, 1)
      ON CONFLICT(user_id) DO UPDATE SET revision = revision + 2;
    END;
    INSERT INTO accounts(user_id,id,position,name,kind,enabled) VALUES ('${owner}','cash',0,'Cash','cash',1);`);
  await quiesceWal(db);
  const counterBefore = Number(await rows(db, `SELECT revision FROM model_revisions WHERE user_id = '${owner}';`));

  const result = await migrate(db);
  assert.doesNotMatch(result.stdout, /verified, nothing to do/);
  const canonical = "CREATE TRIGGER model_revision_accounts_insert AFTER INSERT ON accounts BEGIN\n" +
    "\t\t\tINSERT INTO model_revisions(user_id, revision) SELECT NEW.user_id, 1 WHERE EXISTS (SELECT 1 FROM users WHERE id = NEW.user_id)\n" +
    "\t\t\tON CONFLICT(user_id) DO UPDATE SET revision = revision + 1;\n\t\tEND";
  assert.equal(await rows(db, "SELECT sql FROM sqlite_master WHERE type='trigger' AND name='model_revision_accounts_insert';"), canonical);
  assert.equal((await rows(db, "SELECT COUNT(*) FROM sqlite_master WHERE type='trigger' AND name LIKE 'model_revision_%' AND sql NOT LIKE '%revision + 1%';")), "0");

  // The recreated trigger bumps by exactly one per account insert.
  const counterAfterMigrate = Number(await rows(db, `SELECT revision FROM model_revisions WHERE user_id = '${owner}';`));
  await sqlite(db, `INSERT INTO accounts(user_id,id,position,name,kind,enabled) VALUES ('${owner}','savings',1,'Savings','cash',1);`);
  assert.equal(Number(await rows(db, `SELECT revision FROM model_revisions WHERE user_id = '${owner}';`)), counterAfterMigrate + 1);
  assert.ok(counterAfterMigrate >= counterBefore);
});

test("an incompatible model revision table fails closed before any backup", async (t) => {
  const directory = await mkdtemp(join(tmpdir(), "waypoint-migration-model-revision-bad-"));
  t.after(() => rm(directory, { recursive: true, force: true }));
  const { db } = await fullBase(directory);
  await stripModelRevision(db);
  await sqlite(db, "CREATE TABLE model_revisions (user_id TEXT PRIMARY KEY, wrong INTEGER NOT NULL);");
  await quiesceWal(db);
  const error = await migrateFails(db);
  assert.match(String(error), /model revision/);
  assert.equal((await backups(directory)).length, 0);
  assert.equal(await rows(db, "SELECT group_concat(name, ',') FROM (SELECT name FROM pragma_table_info('model_revisions') ORDER BY cid);"), "user_id,wrong");
});
