import assert from "node:assert/strict";
import { spawnSync } from "node:child_process";
import { mkdtempSync, readdirSync, readFileSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { gzipSync } from "node:zlib";
import { fileURLToPath } from "node:url";
import test from "node:test";

// Gzip budget for the frontend entry and vendor chunks. Runs one production
// build to an isolated temporary output directory, then asserts each
// budgeted chunk against an explicit ceiling. The isolated directory keeps
// this build from racing the parallel frontend build on frontend/dist.
//
// Baselines measured 2026-12-02 with node zlib over frontend/dist (kibibytes
// of gzip): react 63.36, index 40.87, charts 50.69, router 25.89,
// query 9.92, zod 23.19. Each budget is the baseline plus a
// ~10% margin, rounded up. Splitting the router runtime and the chart
// library out of the entry (vite.config.ts manualChunks) cut the entry from
// 42.88 to 40.87, the total JS gzip from 584.6 to 577.3, and the chunk
// count from 115 to 101 by deduplicating the router runtime that every
// route chunk carried. The animation library stays in its single route
// chunk: one usage is not a split win. Enabling the React Compiler
// (reactCompilerPreset, default threshold) raised the entry to 48.80 on
// 2026-12-10, so the index budget is 48.80 plus the same ~10% margin,
// rounded up; revisit it after the manual-memo removal phase.
const BUDGETS_KIB = {
  react: 70,
  index: 54,
  charts: 56,
  router: 29,
  query: 11,
  zod: 26,
};

test("frontend entry and vendor chunks stay within their gzip budgets", () => {
  const root = fileURLToPath(new URL("..", import.meta.url));
  const directory = mkdtempSync(join(tmpdir(), "waypoint-bundle-budget-"));
  try {
    const outDir = join(directory, "dist");
    const build = spawnSync(
      "bun",
      [
        "--filter",
        "./frontend",
        "build",
        "--",
        "--outDir",
        outDir,
        "--emptyOutDir",
        // Vite refuses a second build of the same project while the gate's
        // own frontend build runs. This build writes its bundle output only to
        // its private outDir, so the duplicate-process lock protects nothing here.
        "--bypass-lock",
      ],
      {
        cwd: root,
        encoding: "utf8",
        timeout: 300000,
      },
    );
    if (build.status !== 0) {
      const output = `${build.stderr || ""}\n${build.stdout || ""}`;
      // A missing install surfaces as a raw Vite loader error (the build
      // config and its plugins cannot load). Name the fix instead of
      // making the reader decode ERR_MODULE_NOT_FOUND.
      if (
        /ERR_MODULE_NOT_FOUND|Cannot find (?:package|module)|Failed to load config/i.test(
          output,
        )
      ) {
        assert.fail(
          `frontend build config cannot load (dependencies are probably missing). Run \`bun install --frozen-lockfile\` first, then rerun this test.\n${output}`,
        );
      }
      assert.equal(build.status, 0, output);
    }

    const assets = join(outDir, "assets");
    const files = readdirSync(assets).filter((file) => file.endsWith(".js"));
    assert.ok(files.length > 0, "bundle output assets holds no JS chunks");
    const failures = [];
    for (const [name, budget] of Object.entries(BUDGETS_KIB)) {
      const matches = files.filter((file) => file.startsWith(`${name}-`));
      assert.equal(
        matches.length,
        1,
        `expected exactly one ${name} chunk, found ${matches.length}: ${matches.join(", ")}`,
      );
      const kibibytes =
        gzipSync(readFileSync(join(assets, matches[0]))).length / 1024;
      if (kibibytes > budget)
        failures.push(
          `${matches[0]} gzip is ${kibibytes.toFixed(2)} KiB, over the ${budget} KiB budget`,
        );
    }
    assert.deepEqual(failures, []);
  } finally {
    rmSync(directory, { recursive: true, force: true });
  }
});
