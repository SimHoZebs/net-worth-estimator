import assert from "node:assert/strict";
import { spawnSync } from "node:child_process";
import { readdirSync, readFileSync } from "node:fs";
import { gzipSync } from "node:zlib";
import { fileURLToPath } from "node:url";
import test from "node:test";

// Gzip budget for the frontend entry and vendor chunks. Runs one production
// build, then asserts each budgeted chunk against an explicit ceiling.
//
// Baselines measured 2026-12-02 with node zlib over frontend/dist (kibibytes
// of gzip): react 63.36, index 40.87, charts 50.69, router 25.89,
// query 9.92, zod 23.19, errore 1.25. Each budget is the baseline plus a
// ~10% margin, rounded up. Splitting the router runtime and the chart
// library out of the entry (vite.config.ts manualChunks) cut the entry from
// 42.88 to 40.87, the total JS gzip from 584.6 to 577.3, and the chunk
// count from 115 to 101 by deduplicating the router runtime that every
// route chunk carried. The animation library stays in its single route
// chunk: one usage is not a split win.
const BUDGETS_KIB = {
  react: 70,
  index: 45,
  charts: 56,
  router: 29,
  query: 11,
  zod: 26,
  errore: 2,
};

test("frontend entry and vendor chunks stay within their gzip budgets", () => {
  const root = fileURLToPath(new URL("..", import.meta.url));
  const build = spawnSync("bun", ["--filter", "./frontend", "build"], {
    cwd: root,
    encoding: "utf8",
    timeout: 300000,
  });
  assert.equal(build.status, 0, build.stderr || build.stdout);

  const assets = new URL("../frontend/dist/assets/", import.meta.url);
  const files = readdirSync(assets).filter((file) => file.endsWith(".js"));
  assert.ok(files.length > 0, "frontend/dist/assets holds no JS chunks");
  const failures = [];
  for (const [name, budget] of Object.entries(BUDGETS_KIB)) {
    const matches = files.filter((file) => file.startsWith(`${name}-`));
    assert.equal(
      matches.length,
      1,
      `expected exactly one ${name} chunk, found ${matches.length}: ${matches.join(", ")}`,
    );
    const kibibytes =
      gzipSync(readFileSync(new URL(matches[0], assets))).length / 1024;
    if (kibibytes > budget)
      failures.push(
        `${matches[0]} gzip is ${kibibytes.toFixed(2)} KiB, over the ${budget} KiB budget`,
      );
  }
  assert.deepEqual(failures, []);
});
