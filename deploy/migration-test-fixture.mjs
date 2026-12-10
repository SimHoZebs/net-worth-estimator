// Shared fixture for migration tests. Each test process builds the Go
// tools once into an owned temporary directory under the on-disk dev temp
// root (never /tmp) and deletes it when the process ends — on normal exit
// and on SIGINT/SIGTERM/SIGHUP alike — so nothing persists between runs. A
// directory stranded by a hard kill is swept by the next run once its
// owning pid is dead. Tests within one process share the build; separate
// processes never share, so no lock or cache key is needed.
import { execFile } from "node:child_process";
import { createHash } from "node:crypto";
import { readFile, readdir, stat, writeFile } from "node:fs/promises";
import { delimiter, join } from "node:path";
import { promisify } from "node:util";
import { createOwnedTempDir, ensureDevTmp } from "../scripts/lib/dev-tmp.mjs";

export const run = promisify(execFile);
export const root = new URL("../", import.meta.url).pathname;
export const migrateScript = new URL("./migrate.sh", import.meta.url).pathname;

// Point this process (and the Go builds it spawns) at the on-disk dev temp
// root before anything reads os.tmpdir().
const { tmpdir } = ensureDevTmp();

const { dir: toolsDir } = createOwnedTempDir(tmpdir);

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

async function ensureTools() {
  for (const [name, pkg] of TOOLS) {
    await run("go", ["build", "-o", join(toolsDir, name), pkg], {
      cwd: join(root, "backend"),
      env: { ...process.env, CGO_ENABLED: "0" },
    });
  }
  return toolsDir;
}

export const tools = await ensureTools();

// Run one built tool directly.
export const runTool = async (tool, args) => run(join(tools, tool), args);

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
