// Shared fixture for migration tests. The eight Go tools are built into one
// content-addressed cache guarded by an atomic lock, so the test runner's
// per-file process isolation does not rebuild them for every test file. The
// cache lives on disk under the XDG cache home, never in /tmp: each key is
// a full tool build, and unused keys are pruned by pruneCacheEntries.
import { execFile } from "node:child_process";
import { createHash } from "node:crypto";
import { mkdir, mkdtemp, readFile, readdir, rename, rm, stat, writeFile } from "node:fs/promises";
import { delimiter, dirname, join } from "node:path";
import { promisify } from "node:util";
import {
  ensureDevTmp,
  migrationToolsRoot,
  pruneCacheEntries,
  touchLastUsed,
} from "../scripts/lib/dev-tmp.mjs";

export const run = promisify(execFile);
export const root = new URL("../", import.meta.url).pathname;
export const migrateScript = new URL("./migrate.sh", import.meta.url).pathname;

// Point this process (and the Go builds it spawns) at the on-disk dev temp
// root before anything reads os.tmpdir().
ensureDevTmp();

const TOOLS = [
  ["setupdb", "./cmd/setupdb"],
  ["upgrade-transaction-sim-split", "./scripts/one-time/transaction-sim-split"],
  ["upgrade-planned-purchases", "./scripts/one-time/planned-purchases"],
  ["simplefin-v2-keys", "./scripts/one-time/simplefin-v2-keys"],
  ["prune-noop-checkpoints", "./scripts/one-time/noop-checkpoints"],
  ["upgrade-statement-closing-day", "./scripts/one-time/statement-closing-day"],
  ["upgrade-statement-closing-day-nullable", "./scripts/one-time/statement-closing-day-nullable"],
  ["retire-provisional-postings", "./scripts/one-time/retire-provisional-postings"],
  ["repair-claimed-posted-time", "./scripts/one-time/repair-claimed-posted-time"],
  ["projection-cache-flat", "./scripts/one-time/projection-cache-flat"],
];

// setupdb embeds the shared backend schema, so the cache key covers every Go
// source under backend, not just the eight tool packages.
async function hashSources(directory, hash) {
  const entries = await readdir(directory, { withFileTypes: true });
  entries.sort((a, b) => a.name.localeCompare(b.name));
  for (const entry of entries) {
    const path = join(directory, entry.name);
    hash.update(entry.name);
    if (entry.isDirectory()) await hashSources(path, hash);
    else if (entry.isFile() && (entry.name.endsWith(".go") || entry.name === "go.mod" || entry.name === "go.sum")) {
      hash.update(await readFile(path));
    }
  }
}

async function cacheKey() {
  const hash = createHash("sha256").update(JSON.stringify(TOOLS.map(([name]) => name)));
  await hashSources(join(root, "backend"), hash);
  return hash.digest("hex").slice(0, 20);
}

async function acquireLock(lock) {
  const deadline = Date.now() + 10 * 60 * 1000;
  while (Date.now() < deadline) {
    try {
      await mkdir(lock);
      return true;
    } catch (error) {
      if (error.code === "ENOENT") {
        // The pruner removed this cache entry while we waited on its lock;
        // recreate it and take the lock in the fresh directory.
        await mkdir(dirname(lock), { recursive: true }).catch(() => {});
        await new Promise((resolve) => setTimeout(resolve, 100));
        continue;
      }
      if (error.code !== "EEXIST") throw error;
    }
    const info = await stat(lock).catch(() => null);
    if (!info) {
      // The builder released the lock; try to acquire it again.
      continue;
    }
    if (Date.now() - info.mtimeMs > 15 * 60 * 1000) {
      // A killed builder left a stale lock; take it over.
      await rm(lock, { recursive: true, force: true });
      continue;
    }
    await new Promise((resolve) => setTimeout(resolve, 100));
  }
  throw new Error(`Timed out waiting for migration tool build at ${lock}`);
}

let toolCacheDir = null;

async function touchToolCache() {
  if (!toolCacheDir) return;
  // The prune lock claim bumps the entry directory mtime, so usage lives
  // in the marker file the claim never touches.
  await touchLastUsed(toolCacheDir).catch(() => {});
}

// Cache hygiene must never fail a test run: unused keys older than the
// prune window (or beyond the newest few) go away, current and recently
// used keys and keys under a live build lock stay.
async function pruneStaleToolCaches(key) {
  await pruneCacheEntries(migrationToolsRoot(), { currentKey: key }).catch(() => {});
}

async function builtTools(bin) {
  return stat(join(bin, "setupdb")).then(() => true, () => false);
}

async function ensureTools() {
  const key = await cacheKey();
  const cache = join(migrationToolsRoot(), key);
  const bin = join(cache, "bin");
  toolCacheDir = cache;
  await mkdir(cache, { recursive: true });
  // Touch before the built-tools check so any suite that merely considers
  // this key counts as a recent user for a parallel pruner.
  await touchToolCache();
  if (await builtTools(bin)) {
    await pruneStaleToolCaches(key);
    return bin;
  }

  const lock = join(cache, "lock");
  if (!(await acquireLock(lock))) return bin;
  // Another suite may have finished the build just before this lock was taken.
  if (await builtTools(bin)) {
    await rm(lock, { recursive: true, force: true });
    await touchToolCache();
    await pruneStaleToolCaches(key);
    return bin;
  }
  let staging = null;
  try {
    staging = await mkdtemp(join(cache, "build-"));
    for (const [name, pkg] of TOOLS) {
      await run("go", ["build", "-o", join(staging, name), pkg], {
        cwd: join(root, "backend"),
        env: { ...process.env, CGO_ENABLED: "0" },
      });
    }
    await rename(staging, bin);
    staging = null;
  } catch (error) {
    if (staging) await rm(staging, { recursive: true, force: true }).catch(() => {});
    await rm(lock, { recursive: true, force: true });
    throw error;
  }
  await rm(lock, { recursive: true, force: true });
  await touchToolCache();
  await pruneStaleToolCaches(key);
  return bin;
}

export const tools = await ensureTools();

// Run one cached tool directly, keeping the cache entry fresh for a
// parallel suite's pruner (migrate() touches on its own path).
export const runTool = async (tool, args) => {
  await touchToolCache();
  return run(join(tools, tool), args);
};

// The financial_profiles DDL the migration body provisions and the backend
// schema must agree on verbatim: same columns, primary key, foreign key,
// and CHECK. Fixtures create the already-current shape from this constant.
export const FINANCIAL_PROFILES_DDL = `CREATE TABLE IF NOT EXISTS financial_profiles (
    user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    id INTEGER NOT NULL CHECK (id = 1),
    profile_json TEXT NOT NULL,
    PRIMARY KEY (user_id, id)
)`;

export const profileOf = async (db, userId) =>
  JSON.parse(
    await rows(db, `SELECT profile_json FROM financial_profiles WHERE user_id = '${userId}' AND id = 1;`),
  );

// A busy timeout lets concurrent readers (tests query profiles in parallel
// right after migrating) wait out WAL recovery instead of failing with
// "database is locked".
export const sqlite = (db, sql) => run("sqlite3", ["-cmd", ".timeout 5000", db, sql]);
export const rows = async (db, sql) => (await sqlite(db, sql)).stdout.trim();
export const sha256File = async (path) =>
  createHash("sha256").update(await readFile(path)).digest("hex");
export const backups = async (directory) =>
  (await readdir(directory)).filter((name) => name.includes(".analysis-backup."));

export const migrate = async (db, extraEnv = {}) => {
  // A running suite keeps its tool cache fresh by touching it on each use,
  // so a parallel suite's prune cannot remove binaries mid-run.
  await touchToolCache();
  let mapping = "";
  try {
    await stat(db);
    const users = (await run("sqlite3", ["-readonly", db, "SELECT id FROM users ORDER BY id;"])).stdout.trim().split("\n").filter(Boolean);
    if (users.length > 0) {
      mapping = join(db + ".simplefin-map.json");
      const usersMap = Object.fromEntries(users.map((id) => [id, { connections: [{ connId: "CON-TEST", name: "Test Bank" }], accounts: {} }]));
      await writeFile(mapping, JSON.stringify({ version: 1, users: usersMap }), { mode: 0o600 });
    }
  } catch {
    mapping = "";
  }
  return run("/bin/sh", [migrateScript], {
    env: {
      ...process.env,
      PATH: `${tools}${delimiter}${process.env.PATH}`,
      SIMPLEFIN_V2_MAPPING: mapping,
      ...extraEnv,
      NET_WORTH_ESTIMATOR_DB: db,
    },
  });
};
