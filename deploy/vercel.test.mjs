import assert from "node:assert/strict";
import { spawnSync } from "node:child_process";
import { mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { fileURLToPath } from "node:url";
import test from "node:test";
import { vercelConfig } from "./vercel.mjs";

const settings = {
  BACKEND_URL: "https://api.example.test/",
  NET_WORTH_ESTIMATOR_PUBLIC_URL: "https://app.example.test/",
  NET_WORTH_ESTIMATOR_PROXY_SECRET: "0123456789abcdef0123456789abcdef",
};

test("Vercel upload keeps workspace manifests without identity implementation", () => {
  const directory = mkdtempSync(join(tmpdir(), "waypoint-vercel-ignore-"));
  try {
    const init = spawnSync("git", ["init", "--quiet", directory], { encoding: "utf8" });
    assert.equal(init.status, 0, init.stderr);
    writeFileSync(join(directory, ".gitignore"), readFileSync(new URL("../.vercelignore", import.meta.url)));
    const included = ["package.json", "bun.lock", ".bun-version", "frontend/package.json", "extension/package.json", "auth/better-auth/package.json", "deploy/vercel.mjs", "vercel.mjs"];
    const excluded = ["auth/better-auth/src/server.ts", "auth/better-auth/test-support.ts", "auth/better-auth/public/client.js", "auth/test-e2e.mjs", "backend/main.go", ".env.local"];
    const result = spawnSync("git", ["-C", directory, "check-ignore", "--no-index", "--stdin"], {
      input: [...included, ...excluded].join("\n") + "\n",
      encoding: "utf8",
    });
    assert.equal(result.status, 0, result.stderr);
    assert.deepEqual(result.stdout.trim().split("\n"), excluded);
  } finally {
    rmSync(directory, { recursive: true, force: true });
  }
});

test("Vercel proxies the API, callbacks, probes, and streams before static fallback", () => {
  const config = vercelConfig(settings);
  const [catalog, proxy, filesystem, fallback] = config.routes;
  const pattern = new RegExp(`^${proxy.src}$`);
  for (const path of ["/v1", "/v1/auth/login", "/v1/auth/callback", "/v1/auth/backchannel-logout", "/v1/projections/stochastic", "/healthz", "/readyz"]) {
    assert.equal(path.replace(pattern, proxy.dest), `https://api.example.test${path}`);
  }
  for (const path of ["/", "/assets/app.js", "/settings", "/v10", "/readyz/unexpected"])
    assert.equal(pattern.test(path), false);
  assert.deepEqual(filesystem, { handle: "filesystem" });
  assert.deepEqual(fallback, { src: "/(.*)", dest: "/index.html" });
  assert.equal(config.framework, null);
  assert.equal(config.outputDirectory, "frontend/dist");
  assert.equal(proxy.headers["Cache-Control"], "no-store");
  assert.deepEqual(proxy.has, [{ type: "host", value: { eq: "app.example.test" } }]);

  const catalogPattern = new RegExp(`^${catalog.src}$`);
  for (const path of ["/v1/assets/business-logos/chase", "/v1/assets/business-logos/chase/abc123"])
    assert.equal(path.replace(catalogPattern, catalog.dest), `https://api.example.test${path}`);
  assert.equal(catalogPattern.test("/v1/assets/receipts/secret"), false);
  assert.equal(catalog.headers, undefined);
  assert.deepEqual(catalog.has, [{ type: "host", value: { eq: "app.example.test" } }]);
});

test("the edge replaces client ingress headers without embedding the secret", () => {
  const config = vercelConfig(settings);
  const transforms = config.routes[1].transforms;
  assert.deepEqual(config.routes[0].transforms, transforms);
  assert.deepEqual(transforms, [
    {
      type: "request.headers", op: "set", target: { key: "Waypoint-Proxy-Secret" },
      args: "$NET_WORTH_ESTIMATOR_PROXY_SECRET", env: ["NET_WORTH_ESTIMATOR_PROXY_SECRET"],
    },
    {
      type: "request.headers", op: "set", target: { key: "Waypoint-Public-Origin" },
      args: "https://app.example.test",
    },
  ]);
  assert.equal(JSON.stringify(config).includes(settings.NET_WORTH_ESTIMATOR_PROXY_SECRET), false);
});

test("operator settings change hosts without source changes", () => {
  const config = vercelConfig({ ...settings, BACKEND_URL: "https://different-host.test" });
  assert.equal(config.routes[0].dest, "https://different-host.test/$1");
  assert.equal(config.routes[1].dest, "https://different-host.test/$1");
});

test("Vercel fails closed on incomplete or unsafe deployment settings", () => {
  for (const key of Object.keys(settings)) {
    const env = { ...settings };
    delete env[key];
    assert.throws(() => vercelConfig(env), new RegExp(key));
  }
  for (const value of ["http://api.test", "https://api.test/path", "https://user:pass@api.test", "https://api.test?x=1", "https://api.test#x"]) {
    assert.throws(() => vercelConfig({ ...settings, BACKEND_URL: value }), /BACKEND_URL/);
  }
  assert.throws(() => vercelConfig({ ...settings, BACKEND_URL: settings.NET_WORTH_ESTIMATOR_PUBLIC_URL }), /must differ/);
  assert.throws(() => vercelConfig({ ...settings, NET_WORTH_ESTIMATOR_PROXY_SECRET: "short" }), /PROXY_SECRET/);
});

test("Vercel pins the Bun minor channel from .bun-version and builds the frontend workspace", () => {
  const config = vercelConfig(settings);
  const pinned = readFileSync(new URL("../.bun-version", import.meta.url), "utf8").trim();
  const [major, minor] = pinned.split(".");
  assert.equal(config.bunVersion, `${major}.${minor}.x`);
  assert.equal(config.installCommand, "bun install --frozen-lockfile");
  assert.equal(
    config.buildCommand,
    "bun --filter ./frontend api:generate && bun --filter ./frontend typecheck && bun --filter ./frontend build",
  );
  assert.equal(config.devCommand, "bun --filter ./frontend dev");
});

test("Vercel production deploys wait for a green main Tests run", async () => {
  assert.deepEqual(vercelConfig(settings).git, { deploymentEnabled: { main: false } });
  const workflow = readFileSync(new URL("../.github/workflows/vercel-release.yml", import.meta.url), "utf8");
  assert.match(workflow, /workflows: \["Tests"\]/);
  assert.match(workflow, /types: \[completed\]/);
  assert.match(workflow, /branches: \[main\]/);
  assert.match(workflow, /actions: read/);
  assert.match(workflow, /github\.event\.workflow_run\.conclusion == 'success'/);
  assert.match(workflow, /github\.event\.workflow_run\.event == 'push'/);
  assert.match(workflow, /github\.event\.workflow_run\.head_branch == 'main'/);
  assert.match(workflow, /vars\.VERCEL_PROJECT_ID != ''/);
  assert.match(workflow, /VERCEL_TOKEN: \$\{\{ secrets\.VERCEL_TOKEN \}\}/);
  assert.match(workflow, /VERCEL_ORG_ID: \$\{\{ vars\.VERCEL_ORG_ID \}\}/);
  assert.match(workflow, /VERCEL_PROJECT_ID: \$\{\{ vars\.VERCEL_PROJECT_ID \}\}/);
  assert.match(workflow, /v13\/deployments\?teamId=\$\{teamId\}&forceNew=1/);
  assert.match(workflow, /gitSource: \{ type: "github", repoId, ref: "main", sha \}/);
  assert.match(workflow, /target: "production"/);
  assert.match(workflow, /readyState === "READY"/);
  assert.match(workflow, /readyState === "ERROR" \|\| deployment\.readyState === "CANCELED"/);
  assert.match(workflow, /did not finish within 40 minutes/);
  assert.match(workflow, /project\.link\?\.repoId/);
  assert.doesNotMatch(workflow, /vercel@\d|npx --yes vercel|git rev-parse HEAD/);

  assert.match(workflow, /node scripts\/verify-release-sha\.mjs/);
  assert.equal((workflow.match(/persist-credentials: false/g) ?? []).length, 1);
  for (const shared of [".github/workflows/code-guard.yml"]) {
    const sharedBody = readFileSync(new URL(`../${shared}`, import.meta.url), "utf8");
    assert.match(sharedBody, /persist-credentials: false/);
  }
  const gateScript = readFileSync(new URL("../scripts/verify-release-sha.mjs", import.meta.url), "utf8");
  assert.match(gateScript, /tests\.yml/);
  const source = gateScript.replace(/^#![^\n]*\n/, "");
  const execute = new (Object.getPrototypeOf(async function () {}).constructor)("process", "fetch", "console", source);
  const sha = "a".repeat(40);
  const baseEnv = {
    EVENT_NAME: "workflow_run",
    RELEASE_SHA: sha,
    TESTS_CONCLUSION: "success",
    TESTS_EVENT: "push",
    TESTS_BRANCH: "main",
  };
  await execute({ env: { ...baseEnv } }, () => assert.fail("Gate used the network"), { log() {} });
  for (const red of [{ TESTS_CONCLUSION: "failure" }, { TESTS_EVENT: "pull_request" }, { TESTS_BRANCH: "feature" }]) {
    await assert.rejects(
      execute({ env: { ...baseEnv, ...red } }, () => assert.fail("Released off the gate"), { log() {} }),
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
  const dispatchFetch = (workflowRuns) => async (url) => {
    apiQuery = new URL(url);
    return { ok: true, json: async () => ({ workflow_runs: workflowRuns }) };
  };
  const successfulRun = (event, overrides = {}) => ({
    head_sha: sha, conclusion: "success", event, head_branch: "main", ...overrides,
  });
  await execute({ env: { ...dispatchEnv } }, dispatchFetch([successfulRun("push")]), { log() {} });
  assert.equal(apiQuery.searchParams.get("head_sha"), sha);
  await execute({ env: { ...dispatchEnv } }, dispatchFetch([successfulRun("workflow_dispatch")]), { log() {} });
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
      execute({ env: { ...dispatchEnv } }, dispatchFetch([run]), { log() {} }),
      /No successful main Tests run/,
    );
  }
  await assert.rejects(
    execute({ env: { ...dispatchEnv } }, dispatchFetch([]), { log() {} }),
    /No successful main Tests run/,
  );
  await assert.rejects(
    execute({ env: { ...dispatchEnv, DISPATCH_REF: "refs/heads/feature" } }, () => assert.fail("Released from a branch"), { log() {} }),
    /only releases main/,
  );
});

test("the root config exports the evaluated deployment configuration", () => {
  const result = spawnSync(process.execPath, ["--input-type=module", "-e", 'const { config } = await import("./vercel.mjs"); console.log(JSON.stringify(config));'], {
    cwd: fileURLToPath(new URL("../", import.meta.url)),
    env: { ...process.env, ...settings },
    encoding: "utf8",
  });
  assert.equal(result.status, 0, result.stderr);
  assert.deepEqual(JSON.parse(result.stdout), vercelConfig(settings));
});
