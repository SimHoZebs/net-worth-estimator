import assert from "node:assert/strict";
import { spawnSync } from "node:child_process";
import { mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { test } from "node:test";
import { fileURLToPath } from "node:url";

const root = fileURLToPath(new URL("..", import.meta.url));
const head = spawnSync("git", ["rev-parse", "HEAD"], { cwd: root, encoding: "utf8" }).stdout.trim();

function watch(t, script, { runId = "42", watchExit = 0, check = "", failFirstList = false } = {}) {
  const dir = mkdtempSync(join(tmpdir(), "waypoint-watch-"));
  t.after(() => rmSync(dir, { recursive: true, force: true }));
  writeFileSync(
    join(dir, "gh"),
    `#!/bin/sh\nif [ "$2" = list ] && ${failFirstList} && [ ! -e "${dir}/failed" ]; then touch "${dir}/failed"; exit 1; fi\ncase "$2" in list) echo "${runId}";; watch) echo "watched $3"; exit ${watchExit};; esac\n`,
    { mode: 0o755 },
  );
  const incident = join(dir, "incident.mjs");
  writeFileSync(incident, check);
  return spawnSync(join(root, "scripts", script), [], {
    cwd: root,
    encoding: "utf8",
    timeout: 30_000,
    env: {
      ...process.env,
      PATH: `${dir}:${process.env.PATH}`,
      WATCH_LOOKUP_SECONDS: "0",
      WATCH_CHECK_SECONDS: "0",
      WATCH_CHECKS: "3",
      WATCH_INCIDENT_CHECK: incident,
    },
  });
}

const healthy = (sha, extra = "") =>
  `console.log("DEPLOYMENT HEALTHY at ${sha}${extra}"); process.exitCode = 1;`;

test("watch-tests passes on the run's result", (t) => {
  const green = watch(t, "watch-tests");
  assert.equal(green.status, 0, green.stderr);
  assert.match(green.stdout, /watched 42/);
  assert.equal(watch(t, "watch-tests", { watchExit: 1 }).status, 1);
});

test("watch-tests fails when the commit has no run", (t) => {
  const result = watch(t, "watch-tests", { runId: "" });
  assert.equal(result.status, 1);
  assert.match(result.stderr, /No Tests run/);
});

test("a failed run lookup is retried", (t) => {
  const tests = watch(t, "watch-tests", { failFirstList: true });
  assert.equal(tests.status, 0, tests.stderr);
  assert.match(tests.stdout, /watched 42/);
  const release = watch(t, "watch-release", { failFirstList: true, check: healthy(head) });
  assert.equal(release.status, 0, release.stderr);
  // One unified release workflow replaced the old Northflank and Vercel pair.
  assert.equal(release.stdout.match(/watched 42/g)?.length, 1);
});

test("watch-release settles only when production is healthy at the commit", (t) => {
  const settled = watch(t, "watch-release", { check: healthy(head) });
  assert.equal(settled.status, 0, settled.stdout + settled.stderr);
  assert.equal(watch(t, "watch-release", { check: healthy("0".repeat(40)) }).status, 1);
  assert.equal(watch(t, "watch-release", { check: healthy(head, "\\n\\nNotes:\\n- open") }).status, 1);
});

test("watch-release watches only the unified release workflow", () => {
  const script = readFileSync(new URL("./watch-release", import.meta.url), "utf8");
  assert.match(script, /^workflow="release\.yml"$/m);
  assert.doesNotMatch(script, /northflank-release\.yml|vercel-release\.yml/);
});

test("watch-release reports after two consecutive incidents", (t) => {
  const result = watch(t, "watch-release", { check: 'console.log("DEPLOYMENT INCIDENT");' });
  assert.equal(result.status, 1);
  assert.match(result.stdout, /DEPLOYMENT INCIDENT/);
  assert.doesNotMatch(result.stderr, /did not settle/);
});
