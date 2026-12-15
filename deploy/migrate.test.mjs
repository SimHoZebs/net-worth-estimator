import assert from "node:assert/strict";
import { existsSync } from "node:fs";
import { mkdir, mkdtemp, readFile, readdir, rm, stat, writeFile } from "node:fs/promises";
import { copyFile } from "node:fs/promises";
import { chmod } from "node:fs/promises";
import { tmpdir } from "node:os";
import { delimiter, join } from "node:path";
import { DatabaseSync } from "node:sqlite";
import test, { after } from "node:test";
import { backups, migrateScript, rows, run, runTool, sha256File, sqlite, tools } from "./migration-test-fixture.mjs";

if (process.env.REQUIRE_DEPLOYMENT_TEST_IMAGE === "1") assert.ok(process.env.DEPLOYMENT_TEST_IMAGE, "REQUIRE_DEPLOYMENT_TEST_IMAGE=1 but DEPLOYMENT_TEST_IMAGE is not set; build the deployment image and supply it");

const owned = new Set();
after(async () => { for (const directory of owned) await rm(directory, { recursive: true, force: true }); });

const quiesce = (db) => sqlite(db, "PRAGMA wal_checkpoint(TRUNCATE);");
const dump = async (db) => (await sqlite(db, ".dump")).stdout;

// A synthetic pending migration with the frame contract: check-applied
// exits 0 only when its marker row is present, changed-tables declares
// every table it touches, convert applies the change, and verify proves
// the postcondition against the candidate and the retained backup.
const DEFAULT_CONVERT = `sqlite3 "$db" "INSERT OR IGNORE INTO schema_migrations(name) VALUES ('synthetic-pending-v1'); UPDATE accounts SET name = name || ' (migrated)';"`;
const DEFAULT_VERIFY = `test "$(sqlite3 -readonly "$db" "SELECT COUNT(*) FROM schema_migrations WHERE name = 'synthetic-pending-v1';")" = 1 \\
  && test "$(sqlite3 -readonly "$db" "SELECT COUNT(*) FROM accounts WHERE name LIKE '% (migrated)';")" = "$(sqlite3 -readonly "$db" "SELECT COUNT(*) FROM accounts;")"`;
const DEFAULT_CHECK = `test "$(sqlite3 -readonly "$db" "SELECT COUNT(*) FROM schema_migrations WHERE name = 'synthetic-pending-v1';")" = 1`;

function pendingScript({ changed = "schema_migrations accounts model_revisions", convert = DEFAULT_CONVERT, verify = DEFAULT_VERIFY, check = DEFAULT_CHECK } = {}) {
  return `#!/bin/sh
cmd=$1
case "$cmd" in
  check-applied)
    db=$2
    ${check}
    ;;
  changed-tables)
    printf '%s\\n' '${changed}'
    ;;
  convert)
    db=$2
    ${convert}
    ;;
  verify)
    db=$2
    before=$3
    ${verify}
    ;;
  *)
    echo "unknown pending command: $cmd" >&2
    exit 2
    ;;
esac
`;
}

async function writePending(frameDir, body) {
  const path = join(frameDir, "pending-migration.sh");
  await writeFile(path, body, { mode: 0o755 });
  await chmod(path, 0o755);
}

// Stage a copy of the frame (and optionally a pending script) in its own
// directory, so the pending file sits beside migrate.sh exactly as in the
// image without touching the repository copy.
async function harness(pending = null) {
  const directory = await mkdtemp(join(tmpdir(), "nwe-migrate-frame-"));
  owned.add(directory);
  await copyFile(migrateScript, join(directory, "migrate.sh"));
  await chmod(join(directory, "migrate.sh"), 0o755);
  if (pending !== null) await writePending(directory, pending);
  return directory;
}

const runFrame = (frameDir, db, extraEnv = {}) => run("/bin/sh", [join(frameDir, "migrate.sh")], {
  env: {
    ...process.env,
    PATH: `${tools}${delimiter}${process.env.PATH}`,
    ...extraEnv,
    NET_WORTH_ESTIMATOR_DB: db,
  },
});

const frameFails = async (frameDir, db, extraEnv) => {
  const error = await runFrame(frameDir, db, extraEnv).then(() => null, (failure) => failure);
  assert.ok(error, `migration unexpectedly succeeded for ${db}`);
  return error;
};

async function seedDb(directory) {
  const db = join(directory, "application.db");
  await runTool("setupdb", ["--db", db, "--issuer", "https://fixture.invalid", "--subject", "owner"]);
  const owner = await rows(db, "SELECT id FROM users;");
  await sqlite(db, `INSERT INTO accounts(user_id,id,position,name,kind,enabled) VALUES ('${owner}','checking',0,'Checking','cash',1);`);
  await quiesce(db);
  return { db, owner };
}

test("no pending migration beside migrate.sh is a no-op with no backup and no writes", async () => {
  const frameDir = await harness(null);
  const directory = await mkdtemp(join(tmpdir(), "nwe-migrate-none-"));
  owned.add(directory);
  const { db } = await seedDb(directory);
  const before = await dump(db);
  const hash = await sha256File(db);
  const result = await runFrame(frameDir, db);
  assert.match(result.stdout, /no pending migration, nothing to do/);
  assert.deepEqual(await backups(directory), []);
  assert.equal(await dump(db), before);
  assert.equal(await sha256File(db), hash);
});

test("missing database fails with and without a pending migration, and missing env fails closed", async () => {
  const directory = await mkdtemp(join(tmpdir(), "nwe-migrate-missing-"));
  owned.add(directory);
  const missing = join(directory, "missing.db");
  for (const pending of [null, pendingScript()]) {
    const frameDir = await harness(pending);
    const error = await frameFails(frameDir, missing);
    assert.match(String(error.stderr), /existing application database/);
    assert.deepEqual(await backups(directory), []);
  }
  const frameDir = await harness(pendingScript());
  const noEnv = await run("/bin/sh", [join(frameDir, "migrate.sh")], {
    env: { ...process.env, PATH: `${tools}${delimiter}${process.env.PATH}`, NET_WORTH_ESTIMATOR_DB: "" },
  }).then(() => null, (failure) => failure);
  assert.ok(noEnv, "missing NET_WORTH_ESTIMATOR_DB must fail");
  assert.match(String(noEnv.stderr), /NET_WORTH_ESTIMATOR_DB is required/);
});

test("pending migration applies on a verified candidate, keeps a private backup, and publishes", async () => {
  const frameDir = await harness(pendingScript());
  const directory = await mkdtemp(join(tmpdir(), "nwe-migrate-success-"));
  owned.add(directory);
  const { db, owner } = await seedDb(directory);
  const usersBefore = await rows(db, "SELECT id, issuer, subject FROM users;");

  const result = await runFrame(frameDir, db);
  assert.match(result.stdout, /Backup ready at/);
  assert.match(result.stdout, /Applied pending migration/);
  assert.equal(await rows(db, "SELECT name FROM accounts;"), "Checking (migrated)");
  assert.equal(await rows(db, "SELECT COUNT(*) FROM schema_migrations WHERE name = 'synthetic-pending-v1';"), "1");
  assert.equal(await rows(db, "SELECT id, issuer, subject FROM users;"), usersBefore);
  assert.equal(owner.length > 0, true);
  assert.equal(await rows(db, "PRAGMA integrity_check;"), "ok");
  assert.equal(await rows(db, "PRAGMA foreign_key_check;"), "");

  const names = await backups(directory);
  assert.equal(names.length, 1);
  const backupDir = join(directory, names[0]);
  assert.equal((await stat(backupDir)).mode & 0o077, 0, "backup directory must be private");
  const beforeDb = join(backupDir, "before.db");
  assert.equal((await stat(beforeDb)).mode & 0o077, 0, "backup database must be private");
  assert.equal(await rows(beforeDb, "PRAGMA integrity_check;"), "ok");
  assert.equal(await rows(beforeDb, "SELECT name FROM accounts;"), "Checking");
  assert.equal(await rows(beforeDb, "SELECT COUNT(*) FROM schema_migrations WHERE name = 'synthetic-pending-v1';"), "0");
  const recorded = (await readFile(join(backupDir, "sha256sum.txt"), "utf8")).trim();
  assert.match(recorded, new RegExp(`^${await sha256File(beforeDb)} `), "recorded hash must match the backup");
  // The candidate is deleted after successful publication; the backup,
  // its hash, and the logs are retained.
  await assert.rejects(stat(join(backupDir, "candidate.db")), /ENOENT/);
  assert.ok((await readdir(backupDir)).includes("pending-conversion.log"), "conversion log must be retained");
});

test("rerun after successful publication is an already-applied no-op with no new backup", async () => {
  const frameDir = await harness(pendingScript());
  const directory = await mkdtemp(join(tmpdir(), "nwe-migrate-rerun-"));
  owned.add(directory);
  const { db } = await seedDb(directory);
  await runFrame(frameDir, db);
  const published = await dump(db);
  const names = await backups(directory);
  const result = await runFrame(frameDir, db);
  assert.match(result.stdout, /already applied, nothing to do/);
  assert.deepEqual(await backups(directory), names);
  assert.equal(await dump(db), published);
});

test("conversion failure leaves the original unchanged and a plain retry with a fixed pending script succeeds", async () => {
  const broken = pendingScript({
    convert: `${DEFAULT_CONVERT}\necho synthetic conversion exploded >&2\nexit 3`,
  });
  const frameDir = await harness(broken);
  const directory = await mkdtemp(join(tmpdir(), "nwe-migrate-convert-fail-"));
  owned.add(directory);
  const { db } = await seedDb(directory);
  const before = await dump(db);
  const error = await frameFails(frameDir, db);
  assert.match(String(error.stderr), /Pending migration conversion failed/);
  assert.match(String(error.stderr), /Original unchanged/);
  assert.equal(await dump(db), before);
  const firstNames = await backups(directory);
  assert.equal(firstNames.length, 1);
  // The candidate is kept on failure for operator inspection.
  assert.ok((await readdir(join(directory, firstNames[0]))).includes("candidate.db"));

  await writePending(frameDir, pendingScript());
  await runFrame(frameDir, db);
  assert.equal(await rows(db, "SELECT name FROM accounts;"), "Checking (migrated)");
  const names = await backups(directory);
  assert.equal(names.length, 2, "each attempt must keep its own exclusive backup");
  assert.notEqual(names[0], names[1]);
});

test("setupdb failure on the candidate leaves the original unchanged and permits retry", async () => {
  const frameDir = await harness(pendingScript());
  const directory = await mkdtemp(join(tmpdir(), "nwe-migrate-setup-fail-"));
  owned.add(directory);
  const stubDir = await mkdtemp(join(tmpdir(), "nwe-migrate-stub-"));
  owned.add(stubDir);
  await writeFile(join(stubDir, "setupdb"), "#!/bin/sh\nexit 23\n", { mode: 0o700 });
  const { db } = await seedDb(directory);
  const before = await dump(db);
  const error = await frameFails(frameDir, db, { PATH: `${stubDir}${delimiter}${tools}${delimiter}${process.env.PATH}` });
  assert.match(String(error.stderr), /Candidate setup failed/);
  assert.equal(await dump(db), before);
  assert.equal((await backups(directory)).length, 1);
  await runFrame(frameDir, db);
  assert.equal(await rows(db, "SELECT name FROM accounts;"), "Checking (migrated)");
});

test("postcondition failure leaves the original unchanged with the backup retained", async () => {
  const frameDir = await harness(pendingScript({
    verify: `echo synthetic postcondition failed >&2\nexit 1`,
  }));
  const directory = await mkdtemp(join(tmpdir(), "nwe-migrate-verify-fail-"));
  owned.add(directory);
  const { db } = await seedDb(directory);
  const before = await dump(db);
  const error = await frameFails(frameDir, db);
  assert.match(String(error.stderr), /postcondition/);
  assert.equal(await dump(db), before);
  assert.equal(await rows(db, "SELECT COUNT(*) FROM schema_migrations WHERE name = 'synthetic-pending-v1';"), "0");
  assert.equal((await backups(directory)).length, 1);
});

test("pending commands run without NET_WORTH_ESTIMATOR_DB so a convert cannot reach the live database by accident", async () => {
  const frameDir = await harness(pendingScript({
    convert: `${DEFAULT_CONVERT}\nsqlite3 "$NET_WORTH_ESTIMATOR_DB" "UPDATE accounts SET name = 'live tamper' WHERE id = 'checking';"`,
  }));
  const directory = await mkdtemp(join(tmpdir(), "nwe-migrate-env-"));
  owned.add(directory);
  const { db } = await seedDb(directory);
  const before = await dump(db);
  const error = await frameFails(frameDir, db);
  assert.match(String(error.stderr), /Pending migration conversion failed/);
  assert.equal(await dump(db), before);
});

test("a live write after the backup aborts publication and the new write survives", async () => {
  const directory = await mkdtemp(join(tmpdir(), "nwe-migrate-live-write-"));
  owned.add(directory);
  const { db } = await seedDb(directory);
  // The synthetic convert simulates a stray live writer by writing to the
  // hard-coded live path, not to its candidate argument.
  const frameDir = await harness(pendingScript({
    convert: `${DEFAULT_CONVERT}\nsqlite3 '${db}' "INSERT OR IGNORE INTO schema_migrations(name) VALUES ('live-writer-row');"`,
  }));
  const error = await frameFails(frameDir, db);
  assert.match(String(error.stderr), /pre-publication check/);
  assert.equal(await rows(db, "SELECT COUNT(*) FROM schema_migrations WHERE name = 'live-writer-row';"), "1", "the live write must survive the aborted publication");
  assert.equal(await rows(db, "SELECT name FROM accounts WHERE id = 'checking';"), "Checking", "the candidate must not have been published over the live write");
  const names = await backups(directory);
  assert.equal(names.length, 1);
  assert.ok((await readdir(join(directory, names[0]))).includes("candidate.db"), "candidate is kept on failure");
});

test("a postcondition that alters the retained backup fails the sha256 recheck before publication", async () => {
  const frameDir = await harness(pendingScript({
    verify: `sqlite3 "$before" "UPDATE accounts SET name = 'backup tamper';"\n${DEFAULT_VERIFY}`,
  }));
  const directory = await mkdtemp(join(tmpdir(), "nwe-migrate-backup-tamper-"));
  owned.add(directory);
  const { db } = await seedDb(directory);
  const beforeDump = await dump(db);
  const error = await frameFails(frameDir, db);
  assert.match(String(error.stderr), /sha256 mismatch/);
  assert.equal(await dump(db), beforeDump);
  const names = await backups(directory);
  assert.equal(names.length, 1);
  assert.equal(await rows(join(directory, names[0], "before.db"), "SELECT name FROM accounts WHERE id = 'checking';"), "backup tamper", "the tamper really happened; the hash recheck caught it");
});

test("a verify that mutates its database is rejected as not read-only and never publishes", async () => {
  const frameDir = await harness(pendingScript({
    verify: `sqlite3 "$db" "UPDATE accounts SET name = name || '!';"\ntest "$(sqlite3 -readonly "$db" "SELECT COUNT(*) FROM schema_migrations WHERE name = 'synthetic-pending-v1';")" = 1`,
  }));
  const directory = await mkdtemp(join(tmpdir(), "nwe-migrate-verify-mutates-"));
  owned.add(directory);
  const { db } = await seedDb(directory);
  const beforeDump = await dump(db);
  const error = await frameFails(frameDir, db);
  assert.match(String(error.stderr), /verify must be read-only|modified the candidate/);
  assert.equal(await dump(db), beforeDump);
  assert.equal(await rows(db, "SELECT COUNT(*) FROM schema_migrations WHERE name = 'synthetic-pending-v1';"), "0");
  const names = await backups(directory);
  assert.equal(names.length, 1);
  assert.equal(await rows(join(directory, names[0], "candidate.db"), "SELECT name FROM accounts WHERE id = 'checking';"), "Checking (migrated)!", "the mutation happened once, on the candidate only");
});

test("undeclared row change fails closed", async () => {
  const frameDir = await harness(pendingScript({ changed: "schema_migrations" }));
  const directory = await mkdtemp(join(tmpdir(), "nwe-migrate-undeclared-"));
  owned.add(directory);
  const { db } = await seedDb(directory);
  const before = await dump(db);
  const error = await frameFails(frameDir, db);
  assert.match(String(error.stderr), /Candidate changed table accounts without declaring it/);
  assert.equal(await dump(db), before);
});

test("undeclared dropped table fails closed", async () => {
  const frameDir = await harness(pendingScript({
    convert: `${DEFAULT_CONVERT}\nsqlite3 "$db" "DROP TABLE synthetic_scratch;"`,
  }));
  const directory = await mkdtemp(join(tmpdir(), "nwe-migrate-drop-"));
  owned.add(directory);
  const { db } = await seedDb(directory);
  await sqlite(db, "CREATE TABLE synthetic_scratch(x INTEGER); INSERT INTO synthetic_scratch VALUES (7);");
  await quiesce(db);
  const before = await dump(db);
  const error = await frameFails(frameDir, db);
  assert.match(String(error.stderr), /Candidate dropped table synthetic_scratch without declaring it/);
  assert.equal(await dump(db), before);
});

test("declared dropped table publishes when the postcondition proves the drop", async () => {
  const frameDir = await harness(pendingScript({
    changed: "schema_migrations accounts model_revisions synthetic_scratch",
    convert: `${DEFAULT_CONVERT}\nsqlite3 "$db" "DROP TABLE synthetic_scratch;"`,
    verify: `${DEFAULT_VERIFY} \\
  && test "$(sqlite3 -readonly "$db" "SELECT COUNT(*) FROM sqlite_schema WHERE type = 'table' AND name = 'synthetic_scratch';")" = 0`,
  }));
  const directory = await mkdtemp(join(tmpdir(), "nwe-migrate-declared-drop-"));
  owned.add(directory);
  const { db } = await seedDb(directory);
  await sqlite(db, "CREATE TABLE synthetic_scratch(x INTEGER); INSERT INTO synthetic_scratch VALUES (7);");
  await quiesce(db);
  await runFrame(frameDir, db);
  assert.equal(await rows(db, "SELECT COUNT(*) FROM sqlite_schema WHERE type = 'table' AND name = 'synthetic_scratch';"), "0");
  assert.equal(await rows(db, "SELECT name FROM accounts;"), "Checking (migrated)");
});

test("undeclared new table fails closed", async () => {
  const frameDir = await harness(pendingScript({
    convert: `${DEFAULT_CONVERT}\nsqlite3 "$db" "CREATE TABLE synthetic_new(x INTEGER);"`,
  }));
  const directory = await mkdtemp(join(tmpdir(), "nwe-migrate-new-table-"));
  owned.add(directory);
  const { db } = await seedDb(directory);
  const before = await dump(db);
  const error = await frameFails(frameDir, db);
  assert.match(String(error.stderr), /Candidate added table synthetic_new without declaring it/);
  assert.equal(await dump(db), before);
});

test("hot rollback journal refuses before any backup", async () => {
  const frameDir = await harness(pendingScript());
  const directory = await mkdtemp(join(tmpdir(), "nwe-migrate-journal-"));
  owned.add(directory);
  const { db } = await seedDb(directory);
  const before = await dump(db);
  await writeFile(db + "-journal", "");
  const error = await frameFails(frameDir, db);
  assert.match(String(error.stderr), /not quiescent/);
  assert.deepEqual(await backups(directory), []);
  await rm(db + "-journal");
  assert.equal(await dump(db), before);
});

test("single quote in the database path is rejected before any backup", async () => {
  const frameDir = await harness(pendingScript());
  const directory = await mkdtemp(join(tmpdir(), "nwe-migrate-quote-"));
  owned.add(directory);
  const quoted = join(directory, "it's");
  await mkdir(quoted);
  const { db } = await seedDb(quoted);
  const error = await frameFails(frameDir, db);
  assert.match(String(error.stderr), /without single quotes/);
  assert.deepEqual(await backups(quoted), []);
});

test("ambiguous check-applied exit code fails closed before any backup", async () => {
  const frameDir = await harness(pendingScript({ check: "exit 2" }));
  const directory = await mkdtemp(join(tmpdir(), "nwe-migrate-check-"));
  owned.add(directory);
  const { db } = await seedDb(directory);
  const before = await dump(db);
  const error = await frameFails(frameDir, db);
  assert.match(String(error.stderr), /check-applied/);
  assert.deepEqual(await backups(directory), []);
  assert.equal(await dump(db), before);
});

test("invalid declared table name fails closed before any backup", async () => {
  const frameDir = await harness(pendingScript({ changed: "schema_migrations bad;name" }));
  const directory = await mkdtemp(join(tmpdir(), "nwe-migrate-baddecl-"));
  owned.add(directory);
  const { db } = await seedDb(directory);
  const error = await frameFails(frameDir, db);
  assert.match(String(error.stderr), /changed-tables/);
  assert.deepEqual(await backups(directory), []);
});

test("committed WAL data not yet checkpointed survives publication and lands in the backup", async () => {
  const frameDir = await harness(pendingScript());
  const directory = await mkdtemp(join(tmpdir(), "nwe-migrate-wal-"));
  owned.add(directory);
  const { db, owner } = await seedDb(directory);
  // A disposable killed writer leaves a valid committed WAL without a live
  // connection, so the data exists only in the -wal sidecar.
  const dbSync = new DatabaseSync(db);
  dbSync.exec("PRAGMA journal_mode=WAL; PRAGMA wal_autocheckpoint=0;");
  dbSync.close();
  await assert.rejects(run(process.execPath, ["--input-type=module", "-e", `
    import { DatabaseSync } from 'node:sqlite';
    const db = new DatabaseSync(process.argv[1]);
    db.exec("PRAGMA journal_mode=WAL; PRAGMA wal_autocheckpoint=0; INSERT INTO accounts(user_id,id,position,name,kind,enabled) VALUES ('${owner}','wal-asset',1,'Retained WAL asset','cash',1); INSERT INTO account_displays(user_id,account_id,display_json) VALUES ('${owner}','wal-asset',json_object('name','Retained WAL asset','components',json_array(json_object('accountId','wal-asset','role','primary')),'interestScheduleId','','paymentScheduleId',''));");
    process.kill(process.pid, 'SIGKILL');
  `, db]), (error) => error.signal === "SIGKILL");
  assert.ok((await stat(db + "-wal")).size > 0, "committed WAL must be uncheckpointed");

  await runFrame(frameDir, db);
  assert.equal(await rows(db, "SELECT name FROM accounts WHERE id = 'wal-asset';"), "Retained WAL asset (migrated)");
  assert.equal(await rows(db, "PRAGMA integrity_check;"), "ok");
  const names = await backups(directory);
  assert.equal(names.length, 1);
  const beforeDb = join(directory, names[0], "before.db");
  assert.equal(await rows(beforeDb, "SELECT name FROM accounts WHERE id = 'wal-asset';"), "Retained WAL asset");
});

test("operator restore from the retained backup returns the pre-migration database and permits a clean rerun", async () => {
  const frameDir = await harness(pendingScript());
  const directory = await mkdtemp(join(tmpdir(), "nwe-migrate-restore-"));
  owned.add(directory);
  const { db } = await seedDb(directory);
  const before = await dump(db);
  await runFrame(frameDir, db);
  assert.equal(await rows(db, "SELECT name FROM accounts;"), "Checking (migrated)");

  const names = await backups(directory);
  assert.equal(names.length, 1);
  const beforeDb = join(directory, names[0], "before.db");
  assert.equal(await rows(beforeDb, "PRAGMA integrity_check;"), "ok");
  assert.equal(await rows(beforeDb, "PRAGMA foreign_key_check;"), "");
  // Operator recovery with every writer stopped: verify the backup, then
  // publish it back over the live database with the backup API. No reverse
  // migration runs.
  await sqlite(beforeDb, `.backup main '${db}'`);
  assert.equal(await dump(db), before);
  assert.equal(await rows(db, "SELECT COUNT(*) FROM schema_migrations WHERE name = 'synthetic-pending-v1';"), "0");

  await runFrame(frameDir, db);
  assert.equal(await rows(db, "SELECT name FROM accounts;"), "Checking (migrated)");
});

// The real account-classification-v1 pending script from this repository,
// exercised through a copy of the real frame exactly as the image stages
// them. The seed database is downgraded to the pre-migration shape (no
// kind_source column, no classifications table, no marker) so the
// conversion's own work is what the assertions measure.
const realPendingBody = () => readFile(new URL("./pending-migration.sh", import.meta.url), "utf8");

// Downgrade sharing_audit to the pre-card-total CHECK (without the two
// card-total kinds), planting one audit row with the AUTOINCREMENT
// sequence advanced well past its id. The conversion must preserve the
// row byte-for-byte, keep the sequence at 41, and admit the new kinds.
async function downgradeAuditCheck(db, owner) {
  await sqlite(db, `
    CREATE TABLE sharing_audit_seed (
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
    INSERT INTO sharing_audit_seed(owner_user_id, actor_user_id, kind, transaction_id, audience_type, audience_id, group_id, detail_json, created_at)
      VALUES ('${owner}', '${owner}', 'grant', 'txn-keep', 'group', 'g1', 'g1', '{"note":"keep-me"}', 1700000000);
    UPDATE sqlite_sequence SET seq = 41 WHERE name = 'sharing_audit_seed';
    DROP TABLE sharing_audit;
    ALTER TABLE sharing_audit_seed RENAME TO sharing_audit;
    CREATE INDEX sharing_audit_owner ON sharing_audit(owner_user_id, created_at);`);
}

const auditRows = (db) => rows(db, "SELECT id, owner_user_id, actor_user_id, kind, transaction_id, audience_type, audience_id, group_id, detail_json, created_at FROM sharing_audit ORDER BY id;");
const deadColumnCount = (db) => rows(db, "SELECT (SELECT COUNT(*) FROM pragma_table_info('sync_credentials') WHERE name = 'cards_json') + (SELECT COUNT(*) FROM pragma_table_info('provider_connections') WHERE name = 'sync_cursor') + (SELECT COUNT(*) FROM pragma_table_info('provider_connections') WHERE name = 'last_synced_at');");
const auditSeq = (db) => rows(db, "SELECT seq FROM sqlite_sequence WHERE name = 'sharing_audit';");

async function assertAuditRebuilt(db, owner, beforeRows) {
  assert.equal(await auditRows(db), beforeRows, "audit rows must survive the rebuild row-for-row");
  assert.equal(await auditSeq(db), "41", "audit AUTOINCREMENT sequence must be preserved, not reset to max(id)");
  assert.equal(
    await rows(db, "SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = 'sharing_audit' AND sql LIKE '%card-total-share-set%';"),
    "1",
    "audit CHECK must admit the card-total kinds after conversion",
  );
  assert.ok(owner);
}

async function assertAuditInsertWorks(db, owner) {
  await sqlite(db, `INSERT INTO sharing_audit(owner_user_id, actor_user_id, kind, detail_json, created_at) VALUES ('${owner}', '${owner}', 'card-total-share-set', '{}', 1700000002);`);
  assert.equal(await rows(db, "SELECT MAX(id) FROM sharing_audit;"), "42", "sequence must continue past the preserved value");
  await sqlite(db, `INSERT INTO sharing_audit(owner_user_id, actor_user_id, kind, detail_json, created_at) VALUES ('${owner}', '${owner}', 'card-total-share-revoked', '{}', 1700000003);`);
}

async function seedPreClassificationDb(directory) {
  const { db, owner } = await seedDb(directory);
  await sqlite(db, "DROP TABLE card_total_shares; DROP TABLE account_classifications; ALTER TABLE accounts DROP COLUMN kind_source; DELETE FROM schema_migrations WHERE name IN ('account-classification-v1', 'card-total-shares-v1'); ALTER TABLE sync_credentials ADD COLUMN cards_json TEXT NOT NULL DEFAULT '[]'; ALTER TABLE provider_connections ADD COLUMN sync_cursor TEXT NOT NULL DEFAULT ''; ALTER TABLE provider_connections ADD COLUMN last_synced_at TEXT NOT NULL DEFAULT ''; DELETE FROM schema_migrations WHERE name = 'sync-dead-columns-v1';");
  await downgradeAuditCheck(db, owner);
  await sqlite(db, `INSERT INTO accounts(user_id,id,position,name,kind,enabled) VALUES ('${owner}','savings',1,'Savings','cash',1);`);
  await quiesce(db);
  return { db, owner };
}

test("real account-classification pending migration applies additively and preserves accounts row-for-row", async () => {
  const frameDir = await harness(await realPendingBody());
  const directory = await mkdtemp(join(tmpdir(), "nwe-migrate-real-classification-"));
  owned.add(directory);
  const { db, owner } = await seedPreClassificationDb(directory);
  const accountsBefore = await rows(db, "SELECT id, name, kind, enabled FROM accounts ORDER BY id;");
  const auditBefore = await auditRows(db);
  assert.equal(await auditSeq(db), "41");
  assert.equal(await rows(db, "SELECT COUNT(*) FROM pragma_table_info('accounts') WHERE name = 'kind_source';"), "0");

  const result = await runFrame(frameDir, db);
  assert.match(result.stdout, /Applied pending migration/);
  assert.equal(await rows(db, "SELECT id, name, kind, enabled FROM accounts ORDER BY id;"), accountsBefore);
  assert.equal(await rows(db, "SELECT COUNT(*) FROM pragma_table_info('accounts') WHERE name = 'kind_source';"), "1");
  assert.equal(await rows(db, "SELECT COUNT(*) FROM accounts WHERE kind_source IS NOT NULL;"), "0");
  assert.equal(await rows(db, "SELECT COUNT(*) FROM sqlite_schema WHERE type = 'table' AND name = 'account_classifications';"), "1");
  assert.equal(await rows(db, "SELECT COUNT(*) FROM account_classifications;"), "0");
  assert.equal(await rows(db, "SELECT COUNT(*) FROM schema_migrations WHERE name = 'account-classification-v1';"), "1");
  assert.equal(await rows(db, "SELECT COUNT(*) FROM sqlite_schema WHERE type = 'table' AND name = 'card_total_shares';"), "1");
  assert.equal(await rows(db, "SELECT COUNT(*) FROM card_total_shares;"), "0");
  assert.equal(await rows(db, "SELECT COUNT(*) FROM schema_migrations WHERE name = 'card-total-shares-v1';"), "1");
  assert.equal(await deadColumnCount(db), "0", "dead sync columns must be dropped");
  assert.equal(await rows(db, "SELECT COUNT(*) FROM schema_migrations WHERE name = 'sync-dead-columns-v1';"), "1");
  await assertAuditRebuilt(db, owner, auditBefore);
  assert.equal(await rows(db, "PRAGMA integrity_check;"), "ok");
  assert.equal(await rows(db, "PRAGMA foreign_key_check;"), "");

  const published = await dump(db);
  const names = await backups(directory);
  const rerun = await runFrame(frameDir, db);
  assert.match(rerun.stdout, /already applied, nothing to do/);
  assert.deepEqual(await backups(directory), names);
  assert.equal(await dump(db), published);
  await assertAuditInsertWorks(db, owner);
});

test("real account-classification pending migration refuses a partial shape without applying", async () => {
  const frameDir = await harness(await realPendingBody());
  const directory = await mkdtemp(join(tmpdir(), "nwe-migrate-real-classification-partial-"));
  owned.add(directory);
  const { db } = await seedPreClassificationDb(directory);
  // Partial shape: the column landed but the table and marker did not.
  await sqlite(db, "ALTER TABLE accounts ADD COLUMN kind_source TEXT;");
  await quiesce(db);
  const before = await dump(db);
  const error = await frameFails(frameDir, db);
  assert.match(String(error.stderr), /Pending migration conversion failed/);
  assert.match(String(error.stderr), /refusing partial account-classification-v1 shape/);
  assert.equal(await dump(db), before);
  assert.equal(await rows(db, "SELECT COUNT(*) FROM sqlite_schema WHERE type = 'table' AND name = 'account_classifications';"), "0");
  assert.equal(await rows(db, "SELECT COUNT(*) FROM schema_migrations WHERE name = 'account-classification-v1';"), "0");
});

test("real pending migration adds only card_total_shares on a v1-applied database and preserves v1 data", async () => {
  const frameDir = await harness(await realPendingBody());
  const directory = await mkdtemp(join(tmpdir(), "nwe-migrate-real-card-total-"));
  owned.add(directory);
  // A fresh current-schema database already carries account-classification-v1;
  // downgrade only card-total-shares-v1, and plant v1 data (provenance and a
  // classification row) the cumulative script must leave intact.
  const { db, owner } = await seedDb(directory);
  await sqlite(db, "DROP TABLE card_total_shares; DELETE FROM schema_migrations WHERE name = 'card-total-shares-v1';");
  await downgradeAuditCheck(db, owner);
  await sqlite(db, `UPDATE accounts SET kind_source = 'owner' WHERE id = 'checking';
    INSERT INTO account_classifications(user_id,id,model_account_id,bridge_account_id,decided_at,rule_version,to_kind,signals_json,outcome,sync_batch_id)
    VALUES ('${owner}','class-keep','checking','bridge-1',1700000000,'account-kind-v1','credit_card','[]','active','batch-1');`);
  await quiesce(db);
  const accountsBefore = await rows(db, "SELECT id, name, kind, enabled, kind_source FROM accounts ORDER BY id;");
  const auditBefore = await auditRows(db);
  assert.equal(await auditSeq(db), "41");

  const result = await runFrame(frameDir, db);
  assert.match(result.stdout, /Applied pending migration/);
  assert.equal(await rows(db, "SELECT id, name, kind, enabled, kind_source FROM accounts ORDER BY id;"), accountsBefore);
  assert.equal(await rows(db, "SELECT COUNT(*) FROM accounts WHERE kind_source IS NOT NULL;"), "1");
  assert.equal(await rows(db, "SELECT COUNT(*) FROM account_classifications WHERE id = 'class-keep' AND user_id = '" + owner + "';"), "1");
  assert.equal(await rows(db, "SELECT COUNT(*) FROM sqlite_schema WHERE type = 'table' AND name = 'card_total_shares';"), "1");
  assert.equal(await rows(db, "SELECT COUNT(*) FROM card_total_shares;"), "0");
  assert.equal(await rows(db, "SELECT COUNT(*) FROM schema_migrations WHERE name = 'account-classification-v1';"), "1");
  assert.equal(await rows(db, "SELECT COUNT(*) FROM schema_migrations WHERE name = 'card-total-shares-v1';"), "1");
  assert.equal(await deadColumnCount(db), "0", "already-applied dead-column shape stays dropped");
  assert.equal(await rows(db, "SELECT COUNT(*) FROM schema_migrations WHERE name = 'sync-dead-columns-v1';"), "1");
  await assertAuditRebuilt(db, owner, auditBefore);
  assert.equal(await rows(db, "PRAGMA integrity_check;"), "ok");
  assert.equal(await rows(db, "PRAGMA foreign_key_check;"), "");

  const published = await dump(db);
  const names = await backups(directory);
  const rerun = await runFrame(frameDir, db);
  assert.match(rerun.stdout, /already applied, nothing to do/);
  assert.deepEqual(await backups(directory), names);
  assert.equal(await dump(db), published);
  await assertAuditInsertWorks(db, owner);
});

test("real pending migration repairs only the audit CHECK on a v1+v2-applied database with the old CHECK", async () => {
  const frameDir = await harness(await realPendingBody());
  const directory = await mkdtemp(join(tmpdir(), "nwe-migrate-real-audit-repair-"));
  owned.add(directory);
  // The state the first card-total script left behind: v1 and v2 fully
  // applied (markers and tables present, share row planted) but
  // sharing_audit still carries the old CHECK.
  const { db, owner } = await seedDb(directory);
  const groupId = "01900000-0000-7000-8000-0000000000d9";
  await sqlite(db, `INSERT INTO user_groups(id, name, created_by_user_id, created_at) VALUES ('${groupId}', 'Club', '${owner}', 1);
    INSERT INTO card_total_shares(id, user_id, group_id, account_id, created_at, revoked_at) VALUES ('share-keep', '${owner}', '${groupId}', 'visa', 1, NULL);`);
  await downgradeAuditCheck(db, owner);
  await quiesce(db);
  const auditBefore = await auditRows(db);
  assert.equal(await auditSeq(db), "41");
  const sharesBefore = await rows(db, "SELECT id, user_id, group_id, account_id, created_at, revoked_at FROM card_total_shares ORDER BY id;");
  const markersBefore = await rows(db, "SELECT COUNT(*) FROM schema_migrations;");

  const result = await runFrame(frameDir, db);
  assert.match(result.stdout, /Applied pending migration/);
  await assertAuditRebuilt(db, owner, auditBefore);
  assert.equal(await rows(db, "SELECT id, user_id, group_id, account_id, created_at, revoked_at FROM card_total_shares ORDER BY id;"), sharesBefore);
  assert.equal(await rows(db, "SELECT COUNT(*) FROM schema_migrations;"), markersBefore, "the repair adds no marker");
  assert.equal(await rows(db, "SELECT COUNT(*) FROM schema_migrations WHERE name = 'account-classification-v1';"), "1");
  assert.equal(await rows(db, "SELECT COUNT(*) FROM schema_migrations WHERE name = 'card-total-shares-v1';"), "1");
  assert.equal(await rows(db, "PRAGMA integrity_check;"), "ok");
  assert.equal(await rows(db, "PRAGMA foreign_key_check;"), "");

  const published = await dump(db);
  const names = await backups(directory);
  const rerun = await runFrame(frameDir, db);
  assert.match(rerun.stdout, /already applied, nothing to do/);
  assert.deepEqual(await backups(directory), names);
  assert.equal(await dump(db), published);
  await assertAuditInsertWorks(db, owner);
});

test("real pending migration refuses a partial card-total-shares shape without applying", async () => {
  const frameDir = await harness(await realPendingBody());
  const directory = await mkdtemp(join(tmpdir(), "nwe-migrate-real-card-total-partial-"));
  owned.add(directory);
  const { db } = await seedPreClassificationDb(directory);
  await sqlite(db, "CREATE TABLE card_total_shares (id TEXT PRIMARY KEY);");
  await quiesce(db);
  const before = await dump(db);
  const error = await frameFails(frameDir, db);
  assert.match(String(error.stderr), /Pending migration conversion failed/);
  assert.match(String(error.stderr), /refusing partial card-total-shares-v1 shape/);
  assert.equal(await dump(db), before);
  assert.equal(await rows(db, "SELECT COUNT(*) FROM schema_migrations WHERE name = 'card-total-shares-v1';"), "0");
  assert.equal(await rows(db, "SELECT COUNT(*) FROM schema_migrations WHERE name = 'account-classification-v1';"), "0");
});

test("real pending migration drops dead sync columns and preserves remaining sync rows", async () => {
  const frameDir = await harness(await realPendingBody());
  const directory = await mkdtemp(join(tmpdir(), "nwe-migrate-real-dead-columns-"));
  owned.add(directory);
  // Production shape: v1+v2 applied, dead columns still present, no v3
  // marker. Plant credential and connection rows whose remaining columns
  // the conversion must preserve row-for-row.
  const { db, owner } = await seedDb(directory);
  await sqlite(db, `
    ALTER TABLE sync_credentials ADD COLUMN cards_json TEXT NOT NULL DEFAULT '[]';
    ALTER TABLE provider_connections ADD COLUMN sync_cursor TEXT NOT NULL DEFAULT '';
    ALTER TABLE provider_connections ADD COLUMN last_synced_at TEXT NOT NULL DEFAULT '';
    DELETE FROM schema_migrations WHERE name = 'sync-dead-columns-v1';
    DELETE FROM sync_credentials WHERE user_id = '${owner}';
    INSERT INTO sync_credentials(user_id, id, access_url, bridge_host, updated_at, cards_json)
      VALUES ('${owner}', 1, 'https://user:pass@bridge.example/simplefin', 'bridge.example', '2026-01-01T00:00:00Z', '["prime_card"]');
    INSERT INTO provider_connections(user_id, id, provider_key, status, sync_cursor, last_synced_at)
      VALUES ('${owner}', 'simplefin', 'simplefin', '{"code":"gen.api"}', '', '');`);
  await quiesce(db);
  const credsBefore = await rows(db, "SELECT user_id, id, access_url, bridge_host, updated_at FROM sync_credentials ORDER BY user_id, id;");
  const connBefore = await rows(db, "SELECT user_id, id, provider_key, status FROM provider_connections ORDER BY user_id, id;");
  assert.equal(await deadColumnCount(db), "3");

  const result = await runFrame(frameDir, db);
  assert.match(result.stdout, /Applied pending migration/);
  assert.equal(await deadColumnCount(db), "0", "dead sync columns must be dropped");
  assert.equal(await rows(db, "SELECT COUNT(*) FROM schema_migrations WHERE name = 'sync-dead-columns-v1';"), "1");
  assert.equal(await rows(db, "SELECT user_id, id, access_url, bridge_host, updated_at FROM sync_credentials ORDER BY user_id, id;"), credsBefore);
  assert.equal(await rows(db, "SELECT user_id, id, provider_key, status FROM provider_connections ORDER BY user_id, id;"), connBefore);
  assert.equal(await rows(db, "PRAGMA integrity_check;"), "ok");
  assert.equal(await rows(db, "PRAGMA foreign_key_check;"), "");

  const published = await dump(db);
  const names = await backups(directory);
  const rerun = await runFrame(frameDir, db);
  assert.match(rerun.stdout, /already applied, nothing to do/);
  assert.deepEqual(await backups(directory), names);
  assert.equal(await dump(db), published);
});

test("real pending migration refuses a partial sync-dead-columns shape without applying", async () => {
  const frameDir = await harness(await realPendingBody());
  const directory = await mkdtemp(join(tmpdir(), "nwe-migrate-real-dead-columns-partial-"));
  owned.add(directory);
  const { db } = await seedDb(directory);
  // Partial shape: one dead column landed back without the others, and
  // no marker — the conversion must refuse before any write.
  await sqlite(db, "ALTER TABLE sync_credentials ADD COLUMN cards_json TEXT NOT NULL DEFAULT '[]'; DELETE FROM schema_migrations WHERE name = 'sync-dead-columns-v1';");
  await quiesce(db);
  const before = await dump(db);
  const error = await frameFails(frameDir, db);
  assert.match(String(error.stderr), /Pending migration conversion failed/);
  assert.match(String(error.stderr), /refusing partial sync-dead-columns-v1 shape/);
  assert.equal(await dump(db), before);
  assert.equal(await rows(db, "SELECT COUNT(*) FROM schema_migrations WHERE name = 'sync-dead-columns-v1';"), "0");
});

test("API image with no pending migration writes nothing and fails on a missing database", {
  skip: process.env.DEPLOYMENT_TEST_IMAGE ? false : "DEPLOYMENT_TEST_IMAGE is not set; skipping image test (set REQUIRE_DEPLOYMENT_TEST_IMAGE=1 to make a missing image fail)",
}, async () => {
  const image = process.env.DEPLOYMENT_TEST_IMAGE;
  // The pending script ships beside the frame exactly while this tree
  // carries one; a fresh current-schema database then reports the pending
  // migration already applied instead of the no-pending no-op.
  const pendingInTree = existsSync(new URL("./pending-migration.sh", import.meta.url));
  await run("docker", ["run", "--rm", "--network", "none", image, "/bin/sh", "-c", `
set -eu
test "$(id -u)" = 10001
test -x /app/migrate.sh
${pendingInTree ? "test -x /app/pending-migration.sh" : "test ! -e /app/pending-migration.sh"}
export NET_WORTH_ESTIMATOR_DB=/tmp/frame-check.db
if /app/migrate.sh 2>/dev/null; then echo "missing database must fail" >&2; exit 1; fi
/app/setupdb --db "$NET_WORTH_ESTIMATOR_DB" --issuer https://fixture.invalid --subject owner >/dev/null
owner="$(sqlite3 "$NET_WORTH_ESTIMATOR_DB" 'SELECT id FROM users;')"
sqlite3 "$NET_WORTH_ESTIMATOR_DB" "INSERT INTO accounts(user_id,id,position,name,kind,enabled) VALUES ('$owner','checking',0,'Checking','cash',1);"
sqlite3 "$NET_WORTH_ESTIMATOR_DB" "PRAGMA wal_checkpoint(TRUNCATE);"
sha_before="$(sha256sum "$NET_WORTH_ESTIMATOR_DB" | cut -d' ' -f1)"
out="$(/app/migrate.sh)"
printf '%s\\n' "$out" | grep -q "${pendingInTree ? "already applied, nothing to do" : "no pending migration, nothing to do"}"
test "$(sha256sum "$NET_WORTH_ESTIMATOR_DB" | cut -d' ' -f1)" = "$sha_before"
test -z "$(find /tmp -maxdepth 1 -name '*.analysis-backup.*')"
test "$(sqlite3 -readonly "$NET_WORTH_ESTIMATOR_DB" 'PRAGMA integrity_check;')" = ok
`]);
});
