import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import test from "node:test";

test("Northflank release waits for a green main Tests run and rejects unsafe calls", async () => {
  const workflow = await readFile(new URL("../../.github/workflows/northflank-release.yml", import.meta.url), "utf8");
  assert.match(workflow, /workflows: \["Tests"\]/);
  assert.match(workflow, /types: \[completed\]/);
  assert.match(workflow, /branches: \[main\]/);
  assert.match(workflow, /actions: read/);
  assert.doesNotMatch(workflow, /AUTH_CUTOVER_READY/);
  assert.match(workflow, /IDENTITY_SERVICE_ID/);
  assert.match(workflow, /IDENTITY_DATABASE_ADDON_ID/);
  assert.match(workflow, /Prepared identity service and database IDs are required/);
  assert.match(workflow, /github\.event\.workflow_run\.conclusion == 'success'/);
  assert.match(workflow, /github\.event\.workflow_run\.event == 'push'/);
  assert.match(workflow, /github\.event\.workflow_run\.head_branch == 'main'/);
  assert.match(workflow, /node scripts\/verify-release-sha\.mjs/);
  // Only the release job checks out here; the shared guard owns its own
  // checkout in .github/workflows/code-guard.yml.
  assert.equal((workflow.match(/persist-credentials: false/g) ?? []).length, 2);
  const guard = await readFile(new URL("../../.github/workflows/code-guard.yml", import.meta.url), "utf8");
  assert.match(guard, /persist-credentials: false/);
  assert.match(workflow, /ghcr\.io\/token/);
  assert.match(workflow, /manifests\/\$\{tag\}/);
  assert.match(workflow, /IMAGE_POLL_INTERVAL_MS/);
  assert.match(workflow, /IMAGE_POLL_TIMEOUT_MS/);
  assert.match(workflow, /not anonymously readable/);
  assert.match(workflow, /AbortSignal\.timeout\(60000\)/);
  assert.match(workflow, /may still have accepted the release/);
  assert.match(workflow, /secrets\.NORTHFLANK_API_TOKEN/);
  assert.match(workflow, /node scripts\/verify-northflank-release\.mjs/);
  assert.match(workflow, /url\.searchParams\.set\("name", `main-\$\{sha\.slice\(0, 12\)\}`\)/);
  const verifyScript = await readFile(new URL("../../scripts/verify-northflank-release.mjs", import.meta.url), "utf8");
  assert.match(verifyScript, /Project > Workflows > Runs > Read/);

  const blocks = [...workflow.matchAll(/node --input-type=module <<'JS'\n([\s\S]*?)\n\s*JS/g)]
    .map((match) => match[1].split("\n").map((line) => line.replace(/^ {10}/, "")).join("\n"));
  const gateScript = await readFile(new URL("../../scripts/verify-release-sha.mjs", import.meta.url), "utf8");
  assert.match(gateScript, /tests\.yml/);
  const gateSource = gateScript.replace(/^#![^\n]*\n/, "");
  const waitSource = blocks.find((block) => block.includes("ghcr.io/token"));
  const releaseSource = blocks.find((block) => block.includes("RELEASE_WEBHOOK"));
  const executeGate = new (Object.getPrototypeOf(async function () {}).constructor)("process", "fetch", "console", gateSource);
  const executeWait = new (Object.getPrototypeOf(async function () {}).constructor)("process", "fetch", "console", waitSource);
  const executeReleaseSource = new (Object.getPrototypeOf(async function () {}).constructor)("process", "fetch", "console", releaseSource);
  const executeRelease = (process, fetch, console) => executeReleaseSource({ ...process, env: { IDENTITY_SERVICE_ID: "prepared-identity", IDENTITY_DATABASE_ADDON_ID: "prepared-identity-db", ...process.env } }, fetch, console);
  const sha = "a".repeat(40);
  const webhook = "https://webhooks.northflank.com/workflows/private-fixture";
  const fakeProcess = (env) => ({ env, exit: (code) => { throw new Error(`exit:${code}`); } });

  const baseEnv = {
    EVENT_NAME: "workflow_run",
    RELEASE_SHA: sha,
    TESTS_CONCLUSION: "success",
    TESTS_EVENT: "push",
    TESTS_BRANCH: "main",
  };
  await executeGate({ env: { ...baseEnv } }, () => assert.fail("Gate used the network"), { log() {} });
  for (const red of [{ TESTS_CONCLUSION: "failure" }, { TESTS_EVENT: "pull_request" }, { TESTS_BRANCH: "feature" }]) {
    await assert.rejects(
      executeGate({ env: { ...baseEnv, ...red } }, () => assert.fail("Released off the gate"), { log() {} }),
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
  const gateDispatchFetch = (workflowRuns) => async (url) => {
    apiQuery = new URL(url);
    return { ok: true, json: async () => ({ workflow_runs: workflowRuns }) };
  };
  const successfulRun = (event, overrides = {}) => ({
    head_sha: sha, conclusion: "success", event, head_branch: "main", ...overrides,
  });
  await executeGate({ env: { ...dispatchEnv } }, gateDispatchFetch([successfulRun("push")]), { log() {} });
  assert.equal(apiQuery.searchParams.get("head_sha"), sha);
  await executeGate({ env: { ...dispatchEnv } }, gateDispatchFetch([successfulRun("workflow_dispatch")]), { log() {} });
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
      executeGate({ env: { ...dispatchEnv } }, gateDispatchFetch([run]), { log() {} }),
      /No successful main Tests run/,
    );
  }
  await assert.rejects(
    executeGate({ env: { ...dispatchEnv } }, gateDispatchFetch([]), { log() {} }),
    /No successful main Tests run/,
  );
  await assert.rejects(
    executeGate({ env: { ...dispatchEnv, DISPATCH_REF: "refs/heads/feature" } }, () => assert.fail("Released from a branch"), { log() {} }),
    /only releases main/,
  );
  await assert.rejects(
    executeGate({ env: { ...baseEnv, RELEASE_SHA: "latest" } }, () => assert.fail("Bad sha"), { log() {} }),
    /full release SHA/,
  );

  const waitEnv = {
    RELEASE_SHA: sha,
    GITHUB_REPOSITORY: "owner/repo",
    IMAGE_POLL_INTERVAL_MS: "1",
    IMAGE_POLL_TIMEOUT_MS: "1000",
  };
  const readyFetch = async (url) => String(url).includes("ghcr.io/token")
    ? { ok: true, json: async () => ({ token: "fixture" }) }
    : { ok: true, status: 200 };
  await assert.rejects(executeWait(fakeProcess({ ...waitEnv }), readyFetch, { log() {} }), /exit:0/);
  const deniedFetch = async (url) => String(url).includes("ghcr.io/token")
    ? { ok: true, json: async () => ({ token: "fixture" }) }
    : { ok: false, status: 401 };
  await assert.rejects(executeWait(fakeProcess({ ...waitEnv }), deniedFetch, { log() {} }), /not anonymously readable/);
  let manifestCalls = 0;
  const delayedFetch = async (url) => {
    if (String(url).includes("ghcr.io/token")) return { ok: true, json: async () => ({ token: "fixture" }) };
    manifestCalls += 1;
    return manifestCalls <= 2 ? { ok: false, status: 404 } : { ok: true, status: 200 };
  };
  await assert.rejects(executeWait(fakeProcess({ ...waitEnv }), delayedFetch, { log() {} }), /exit:0/);
  const missingFetch = async (url) => String(url).includes("ghcr.io/token")
    ? { ok: true, json: async () => ({ token: "fixture" }) }
    : { ok: false, status: 404 };
  await assert.rejects(
    executeWait(fakeProcess({ ...waitEnv, IMAGE_POLL_TIMEOUT_MS: "0" }), missingFetch, { log() {} }),
    /were not published before the deadline/,
  );

  let request;
  const fetch = async (url, options) => { request = { url, options }; return { ok: true }; };
  await executeRelease({ env: { RELEASE_SHA: sha, GITHUB_REPOSITORY: "Owner/Repo", RELEASE_WEBHOOK: webhook } }, fetch, { log() {} });
  assert.equal(request.url.searchParams.get("RELEASE_SHA"), sha);
  assert.equal(request.url.searchParams.get("name"), `main-${sha.slice(0, 12)}`);
  assert.equal(request.url.searchParams.get("API_IMAGE"), `ghcr.io/owner/repo-backend-northflank:sha-${sha}`);
  assert.equal(request.url.searchParams.get("IDENTITY_IMAGE"), `ghcr.io/owner/repo-auth:sha-${sha}`);
  assert.equal(request.url.searchParams.get("IDENTITY_SERVICE_ID"), "prepared-identity");
  assert.equal(request.options.redirect, "error");

  for (const badWebhook of ["", "https://attacker.invalid/workflows/private", "https://webhooks.northflank.com/workflows/private?override=1"]) {
    await assert.rejects(executeRelease({ env: { RELEASE_SHA: sha, GITHUB_REPOSITORY: "Owner/Repo", RELEASE_WEBHOOK: badWebhook } }, () => assert.fail("Unsafe request"), { log() {} }));
  }
  await assert.rejects(executeRelease({ env: { RELEASE_SHA: sha, GITHUB_REPOSITORY: "Owner/Repo", RELEASE_WEBHOOK: webhook } }, async () => ({ ok: false, status: 409 }), { log() {} }), /HTTP 409/);
  await assert.rejects(executeRelease({ env: { RELEASE_SHA: "latest", GITHUB_REPOSITORY: "Owner/Repo", RELEASE_WEBHOOK: webhook } }, fetch, { log() {} }), /full release SHA/);
});
