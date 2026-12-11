// Shared fixture for migration tests. Each test process builds the Go
// tools once into an owned temporary directory under the on-disk dev temp
// root (never /tmp) and deletes it when the process ends — on normal exit
// and on SIGINT/SIGTERM/SIGHUP alike — so nothing persists between runs. A
// directory stranded by a hard kill is swept by the next run once its
// owning pid is dead. Tests within one process share the build; separate
// processes never share, so no lock or cache key is required.
import { execFile } from "node:child_process";
import { createHash } from "node:crypto";
import { readFile, readdir } from "node:fs/promises";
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

// A busy timeout lets concurrent readers (tests query the database in
// parallel right after migrating) wait out WAL recovery instead of failing
// with "database is locked".
export const sqlite = (db, sql) => run("sqlite3", ["-cmd", ".timeout 5000", db, sql]);
export const rows = async (db, sql) => (await sqlite(db, sql)).stdout.trim();
export const sha256File = async (path) =>
  createHash("sha256").update(await readFile(path)).digest("hex");
export const backups = async (directory) =>
  (await readdir(directory)).filter((name) => name.includes(".analysis-backup."));

export const migrate = async (db, extraEnv = {}) => {
  return run("/bin/sh", [migrateScript], {
    env: {
      ...process.env,
      PATH: `${tools}${delimiter}${process.env.PATH}`,
      ...extraEnv,
      NET_WORTH_ESTIMATOR_DB: db,
    },
  });
};
