import assert from "node:assert/strict";
import { spawn, spawnSync } from "node:child_process";
import { mkdtempSync, rmSync, writeFileSync } from "node:fs";
import { createServer } from "node:http";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { fileURLToPath } from "node:url";
import test from "node:test";

// Contract test for scripts/smoke-backend.sh: run the canned smoke against a
// fake backend instead of a live server. Mirrors smoke-compose.test.mjs.

// smoke-backend.sh shells out to jq, which may be absent on a dev machine.
// Prefer the real binary; otherwise fall back to a shim that supports exactly
// the `-r` string-interpolation filters the script uses.
function jqPath(t) {
  const found = spawnSync("sh", ["-c", "command -v jq"], { encoding: "utf8" });
  if (found.status === 0) return null;
  const dir = mkdtempSync(join(tmpdir(), "waypoint-smoke-jq-"));
  t.after(() => rmSync(dir, { recursive: true, force: true }));
  writeFileSync(
    join(dir, "jq.mjs"),
    `let input = "";
for await (const chunk of process.stdin) input += chunk;
const data = JSON.parse(input || "null");
const program = process.argv[2] ?? "";
const get = (value, path) => path.split(".").filter(Boolean).reduce((acc, key) => acc?.[key], value);
const out = program.replace(/\(([^)]+)\)/g, (_, expr) => {
  const [path, pipe] = expr.split("|").map((part) => part.trim());
  let value = path === "." ? data : get(data, path);
  if (pipe === "length") value = value?.length ?? 0;
  return typeof value === "string" ? value : JSON.stringify(value);
});
process.stdout.write(out.replace(/^"|"$/g, "") + "\\n");
`,
  );
  writeFileSync(
    join(dir, "jq"),
    `#!/bin/sh\n# Minimal jq stand-in: only jq -r '<string with \\(...)>' over a file.\nexec node "${join(dir, "jq.mjs")}" "$2" < "$3"\n`,
    { mode: 0o755 },
  );
  return dir;
}

async function smoke(t, { modelStatus = 200, syncStatus = 503 } = {}) {
  const server = createServer(async (request, response) => {
    const send = (status, value) => {
      response.writeHead(status, { "Content-Type": "application/json" });
      response.end(typeof value === "string" ? value : JSON.stringify(value));
    };
    if (request.url === "/healthz") return send(200, "ok");
    if (request.url === "/v1/financial-model") {
      if (modelStatus !== 200) return send(modelStatus, "model unavailable");
      return send(200, {
        model: { accounts: [], transactions: [], checkpoints: [] },
        issues: [],
      });
    }
    if (request.url === "/v1/sync/simplefin" && request.method === "POST") {
      if (syncStatus !== 200)
        return send(syncStatus, {
          status: syncStatus,
          detail: "simplefin sync is not configured",
        });
      return send(200, {});
    }
    if (request.url === "/v1/sync/simplefin/credential")
      return send(200, { configured: syncStatus === 200 });
    send(404, "unexpected route");
  });
  await new Promise((resolve) => server.listen(0, "127.0.0.1", resolve));
  t.after(() => server.close());
  const origin = `http://127.0.0.1:${server.address().port}`;
  const dir = mkdtempSync(join(tmpdir(), "waypoint-smoke-backend-"));
  t.after(() => rmSync(dir, { recursive: true, force: true }));
  const cookieJar = join(dir, "cookies.txt");
  writeFileSync(cookieJar, "");
  const shim = jqPath(t);
  const child = spawn(
    "bash",
    [fileURLToPath(new URL("./smoke-backend.sh", import.meta.url))],
    {
      env: {
        ...process.env,
        ...(shim ? { PATH: `${shim}:${process.env.PATH}` } : {}),
        BASE_URL: origin,
        COOKIE_FILE: cookieJar,
        RESOURCE_ID: `users/${"a".repeat(64)}`,
        PUBLIC_ORIGIN: origin,
      },
    },
  );
  let stdout = "";
  let stderr = "";
  child.stdout.on("data", (chunk) => {
    stdout += chunk;
  });
  child.stderr.on("data", (chunk) => {
    stderr += chunk;
  });
  const status = await new Promise((resolve, reject) => {
    child.once("error", reject);
    child.once("close", resolve);
  });
  return { status, stdout, stderr };
}

test("backend smoke passes unconfigured sync and says the 503 is expected", async (t) => {
  const result = await smoke(t);
  assert.equal(result.status, 0, result.stderr);
  assert.match(result.stdout, /ok GET \/healthz -> HTTP 200/);
  assert.match(result.stdout, /ok GET \/v1\/financial-model -> HTTP 200/);
  assert.match(
    result.stdout,
    /ok POST \/v1\/sync\/simplefin -> HTTP 503 \(expected: sync unconfigured/,
  );
  assert.match(result.stdout, /ok GET \/v1\/sync\/simplefin\/credential -> HTTP 200/);
});

test("backend smoke passes a configured sync trigger", async (t) => {
  const result = await smoke(t, { syncStatus: 200 });
  assert.equal(result.status, 0, result.stderr);
  assert.match(result.stdout, /ok POST \/v1\/sync\/simplefin -> HTTP 200/);
});

test("backend smoke fails when the model endpoint is not 200", async (t) => {
  const result = await smoke(t, { modelStatus: 500 });
  assert.equal(result.status, 1);
  assert.match(result.stderr, /FAIL GET \/v1\/financial-model -> HTTP 500/);
});
