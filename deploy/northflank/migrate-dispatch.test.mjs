import assert from "node:assert/strict";
import { execFile, spawn } from "node:child_process";
import { once } from "node:events";
import { mkdtempSync, mkdirSync, readFileSync, statSync, writeFileSync, chmodSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { promisify } from "node:util";
import test from "node:test";

const exec = promisify(execFile);
const release = JSON.parse(readFileSync(new URL("./release.json", import.meta.url), "utf8"));
const steps = release.spec.spec.steps;
const commandOf = (ref) => steps.find((step) => step.ref === ref).spec.spec.data.command;
const migrateCommand = commandOf("migrate");
const awaitCommand = commandOf("await-migration");
const prepareCommand = commandOf("prepare-migration");
const waitCommand = commandOf("wait-migration-1");
const clearCommand = commandOf("clear-maintenance");

test("all ten wait commands are identical and await differs only in its terminal branch", () => {
  const waitRefs = steps
    .map((step) => step.ref)
    .filter((ref) => /^wait-migration-\d+$/.test(ref))
    .sort();
  assert.deepEqual(waitRefs, Array.from({ length: 10 }, (_, index) => `wait-migration-${index + 1}`).sort());
  for (const ref of waitRefs) {
    const step = steps.find((candidate) => candidate.ref === ref);
    assert.ok(step, `missing ${ref}`);
    assert.equal(
      step.spec.spec.data.command,
      waitCommand,
      `${ref} wait command diverged from wait-migration-1`,
    );
  }
  const sharedPrefix = waitCommand.slice(0, -"exit 0'".length);
  assert.ok(sharedPrefix.endsWith("done; "), "wait steps must share the poll loop before the terminal branch");
  assert.ok(
    awaitCommand.startsWith(sharedPrefix),
    "await-migration must share the wait poll loop up to its terminal branch",
  );
  assert.equal(waitCommand.slice(sharedPrefix.length), "exit 0'");
  assert.match(
    awaitCommand.slice(sharedPrefix.length),
    /^echo "migration did not finish within the wait budget" >&2; if \[ -f "\$STATUS" \]; then cat "\$STATUS" >&2; fi; exit 1'$/,
  );
});

const setup = (fakeBody) => {
  const directory = mkdtempSync(join(tmpdir(), "waypoint-migrate-dispatch-"));
  const script = join(directory, "migrate.sh");
  writeFileSync(script, `#!/bin/sh\n${fakeBody}\n`);
  chmodSync(script, 0o755);
  const database = join(directory, "waypoint.db");
  writeFileSync(database, "fixture");
  return {
    directory,
    env: {
      ...process.env,
      MIGRATE_STATUS: join(directory, "waypoint-migration.status"),
      MIGRATE_LOG: join(directory, "waypoint-migration.log"),
      MIGRATE_SCRIPT: script,
      NET_WORTH_ESTIMATOR_DB: database,
      MAINTENANCE_MARKER: join(directory, "waypoint-maintenance"),
    },
  };
};

const run = (command, env) =>
  exec("/bin/sh", ["-c", command], { env, timeout: 30000 }).then(
    ({ stdout, stderr }) => ({ code: 0, stdout, stderr }),
    (error) => ({ code: error.code ?? 1, stdout: error.stdout ?? "", stderr: error.stderr ?? "" }),
  );

const status = (env) => readFileSync(env.MIGRATE_STATUS, "utf8").trim().split(/\s+/);

const waitForStatus = async (env, timeoutMs = 10000) => {
  const deadline = Date.now() + timeoutMs;
  for (;;) {
    try {
      return status(env);
    } catch {
      if (Date.now() > deadline) throw new Error("status file never appeared");
      await new Promise((resolve) => setTimeout(resolve, 50));
    }
  }
};

// The wrapper writes "running" before executing the body, then rewrites the
// status to "ok" or "failed" once the body exits. Polling must skip the
// intermediate "running" state and wait for a terminal one.
const waitForTerminalStatus = async (env, timeoutMs = 10000) => {
  const deadline = Date.now() + timeoutMs;
  for (;;) {
    try {
      const current = status(env);
      if (current[0] === "ok" || current[0] === "failed") return current;
    } catch {
      // The status file has not appeared yet; keep polling until it does.
    }
    if (Date.now() > deadline) {
      throw new Error("status file never reached a terminal state");
    }
    await new Promise((resolve) => setTimeout(resolve, 50));
  }
};

const makeZombie = () => new Promise((resolve, reject) => {
  const holder = spawn("sh", ["-c", "sh -c 'sleep 1; exit 7' & echo $!; exec sleep 30"], { stdio: ["ignore", "pipe", "ignore"] });
  let out = "";
  const timer = setTimeout(() => {
    holder.kill("SIGKILL");
    reject(new Error("zombie pid never arrived"));
  }, 5000);
  holder.stdout.on("data", (chunk) => {
    out += chunk;
    const match = out.match(/\d+/);
    if (match) {
      clearTimeout(timer);
      resolve({ holder, pid: Number(match[0]) });
    }
  });
  holder.on("error", (error) => {
    clearTimeout(timer);
    reject(error);
  });
});

const procState = (pid) => {
  const raw = readFileSync(`/proc/${pid}/stat`, "utf8");
  return raw.slice(raw.lastIndexOf(")") + 2).split(" ")[0];
};

test("a succeeding body detaches on dispatch and reports ok on await", async () => {
  const { env } = setup("sleep 1\necho body-out\necho body-err >&2\nexit 0");
  const dispatched = await run(migrateCommand, env);
  assert.equal(dispatched.code, 0);
  assert.equal(dispatched.stderr, "");
  const awaited = await run(awaitCommand, env);
  assert.equal(awaited.code, 0);
  assert.deepEqual(status(env).slice(0, 1), ["ok"]);
  assert.match(readFileSync(env.MIGRATE_LOG, "utf8"), /body-out\nbody-err/);
  assert.equal(statSync(env.MIGRATE_LOG).mode & 0o777, 0o600);
});

test("dispatch returns immediately while a slow body keeps running", async () => {
  const { env } = setup("sleep 3\necho done > \"$DONE_FILE\"\nexit 0");
  env.DONE_FILE = join(env.MIGRATE_STATUS + ".done");
  const dispatched = await run(migrateCommand, env);
  assert.equal(dispatched.code, 0);
  assert.throws(() => readFileSync(env.DONE_FILE, "utf8"), /ENOENT/);
  const [state, pid] = await waitForStatus(env);
  assert.equal(state, "running");
  assert.ok(Number.isInteger(Number(pid)) && Number(pid) > 0);
  assert.doesNotThrow(() => process.kill(Number(pid), 0));
  const refused = await run(migrateCommand, env);
  assert.notEqual(refused.code, 0);
  assert.match(refused.stderr, /already running/);
  const awaited = await run(awaitCommand, env);
  assert.equal(awaited.code, 0);
  assert.deepEqual(status(env).slice(0, 1), ["ok"]);
  assert.equal(readFileSync(env.DONE_FILE, "utf8").trim(), "done");
});

test("a failing body reports its exit and the log tail on await", async () => {
  const { env } = setup("echo first-failure-line\necho marker-failure-line >&2\nexit 3");
  assert.equal((await run(migrateCommand, env)).code, 0);
  const awaited = await run(awaitCommand, env);
  assert.notEqual(awaited.code, 0);
  assert.match(awaited.stderr, /migration failed with exit 3/);
  assert.match(awaited.stderr, /marker-failure-line/);
  const [state, code] = status(env);
  assert.deepEqual([state, code], ["failed", "3"]);
});

test("a stale running status does not block a new dispatch", async () => {
  const { env } = setup("exit 0");
  writeFileSync(env.MIGRATE_STATUS, "running 4294967295 1700000000\n");
  assert.equal((await run(migrateCommand, env)).code, 0);
  assert.equal((await run(awaitCommand, env)).code, 0);
  assert.deepEqual(status(env).slice(0, 1), ["ok"]);
});

test("a missing database fails the dispatch and the await", async () => {
  const { env } = setup("exit 0");
  delete env.NET_WORTH_ESTIMATOR_DB;
  const dispatched = await run(migrateCommand, env);
  assert.notEqual(dispatched.code, 0);
  assert.match(dispatched.stderr, /missing database/);
  const [state, code] = status(env);
  assert.deepEqual([state, code], ["failed", "1"]);
  assert.notEqual((await run(awaitCommand, env)).code, 0);
});

test("a stale ok status cannot pass the await before this run dispatches", async () => {
  const { env } = setup("sleep 1\necho body-ok\nexit 0");
  writeFileSync(env.MIGRATE_STATUS, "ok 1700000000\n");
  assert.equal((await run(prepareCommand, env)).code, 0);
  assert.throws(() => readFileSync(env.MIGRATE_STATUS, "utf8"), /ENOENT/);
  const early = await run(awaitCommand, env);
  assert.notEqual(early.code, 0);
  assert.equal((await run(migrateCommand, env)).code, 0);
  assert.equal((await run(awaitCommand, env)).code, 0);
  assert.deepEqual(status(env).slice(0, 1), ["ok"]);
});

test("prepare refuses while a migration is live and clears a dead one", async () => {
  const { env } = setup("exit 0");
  const sleeper = spawn("sleep", ["30"]);
  try {
    writeFileSync(env.MIGRATE_STATUS, `running ${sleeper.pid} 1700000000\n`);
    const refused = await run(prepareCommand, env);
    assert.notEqual(refused.code, 0);
    assert.match(refused.stderr, /already running/);
    assert.match(readFileSync(env.MIGRATE_STATUS, "utf8"), /^running /);
  } finally {
    sleeper.kill("SIGKILL");
    await once(sleeper, "exit").catch(() => {});
  }
  writeFileSync(env.MIGRATE_STATUS, "running 4294967295 1700000000\n");
  writeFileSync(`${env.MIGRATE_STATUS}.tmp.1`, "stale\n");
  assert.equal((await run(prepareCommand, env)).code, 0);
  assert.throws(() => readFileSync(env.MIGRATE_STATUS, "utf8"), /ENOENT/);
  assert.throws(() => readFileSync(`${env.MIGRATE_STATUS}.tmp.1`, "utf8"), /ENOENT/);
});

test("a zombie migration pid does not block prepare or dispatch", async (t) => {
  const { env } = setup("exit 0");
  const { holder, pid } = await makeZombie();
  t.after(() => holder.kill("SIGKILL"));
  // The child exits only after the holder has exec'd into sleep, which never
  // reaps, so the pid stays a zombie instead of racing the shell's own reap.
  const deadline = Date.now() + 5000;
  while (procState(pid) !== "Z") {
    if (Date.now() > deadline) throw new Error("child never became a zombie");
    await new Promise((resolve) => setTimeout(resolve, 50));
  }
  writeFileSync(env.MIGRATE_STATUS, `running ${pid} 1700000000\n`);
  assert.equal((await run(prepareCommand, env)).code, 0);
  assert.throws(() => readFileSync(env.MIGRATE_STATUS, "utf8"), /ENOENT/);
  writeFileSync(env.MIGRATE_STATUS, `running ${pid} 1700000000\n`);
  assert.equal((await run(migrateCommand, env)).code, 0);
  assert.equal((await run(awaitCommand, env)).code, 0);
  assert.deepEqual(status(env).slice(0, 1), ["ok"]);
});

test("a fast body always settles to ok, never back to running", async () => {
  const { env } = setup("exit 0");
  for (let attempt = 0; attempt < 10; attempt++) {
    assert.equal((await run(prepareCommand, env)).code, 0);
    assert.equal((await run(migrateCommand, env)).code, 0);
    const deadline = Date.now() + 5000;
    let seen = null;
    while (Date.now() < deadline) {
      try {
        seen = status(env)[0];
      } catch {
        await new Promise((resolve) => setTimeout(resolve, 20));
        continue;
      }
      if (seen === "ok" || seen === "failed") break;
      await new Promise((resolve) => setTimeout(resolve, 20));
    }
    assert.equal(seen, "ok");
  }
});

test("a wait step exits at once on ok", async () => {
  const { env } = setup("exit 0");
  writeFileSync(env.MIGRATE_STATUS, "ok 1700000000\n");
  const waited = await run(waitCommand, env);
  assert.equal(waited.code, 0);
  assert.equal(waited.stderr, "");
});

test("a wait step outlasts a running migration and exits zero at the window end", async () => {
  const { env } = setup("exit 0");
  const sleeper = spawn("sleep", ["60"]);
  try {
    writeFileSync(env.MIGRATE_STATUS, `running ${sleeper.pid} 1700000000\n`);
    const waited = await run(waitCommand, env);
    assert.equal(waited.code, 0);
    assert.equal(waited.stderr, "");
  } finally {
    sleeper.kill("SIGKILL");
  }
});

test("a wait step fails at once on failed", async () => {
  const { env } = setup("exit 0");
  writeFileSync(env.MIGRATE_STATUS, "failed 3 1700000000\n");
  writeFileSync(env.MIGRATE_LOG, "line-one\nmarker-line\n");
  const waited = await run(waitCommand, env);
  assert.notEqual(waited.code, 0);
  assert.match(waited.stderr, /migration failed with exit 3/);
  assert.match(waited.stderr, /marker-line/);
});

test("prepare fails when the status cannot be reset", async () => {
  const { env } = setup("exit 0");
  mkdirSync(env.MIGRATE_STATUS);
  const reset = await run(prepareCommand, env);
  assert.notEqual(reset.code, 0);
  assert.match(reset.stderr, /migration status reset failed/);
});

test("dispatch fails when the migration log cannot be created", async () => {
  const { env, directory } = setup("exit 0");
  env.MIGRATE_LOG = join(directory, "missing-dir", "waypoint-migration.log");
  const dispatched = await run(migrateCommand, env);
  assert.notEqual(dispatched.code, 0);
  assert.match(dispatched.stderr, /cannot write migration log/);
});

test("an unlaunchable body surfaces as a failed status the await rejects", async () => {
  const { env, directory } = setup("exit 0");
  chmodSync(join(directory, "migrate.sh"), 0o644);
  assert.equal((await run(migrateCommand, env)).code, 0);
  const [state, code] = await waitForTerminalStatus(env);
  assert.equal(state, "failed");
  assert.ok(Number(code) !== 0);
  const awaited = await run(awaitCommand, env);
  assert.notEqual(awaited.code, 0);
  assert.match(awaited.stderr, new RegExp(`migration failed with exit ${code}`));
});

test("clear-maintenance removes the marker and verifies it", async () => {
  const { env } = setup("exit 0");
  writeFileSync(env.MAINTENANCE_MARKER, "maintenance");
  assert.equal((await run(clearCommand, env)).code, 0);
  assert.throws(() => readFileSync(env.MAINTENANCE_MARKER, "utf8"), /ENOENT/);
});

test("clear-maintenance fails when the marker cannot be removed", async () => {
  const { env } = setup("exit 0");
  mkdirSync(env.MAINTENANCE_MARKER);
  const cleared = await run(clearCommand, env);
  assert.notEqual(cleared.code, 0);
  assert.match(cleared.stderr, /maintenance marker still present/);
});
