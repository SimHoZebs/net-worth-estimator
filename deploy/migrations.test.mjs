import assert from "node:assert/strict";
import { execFile } from "node:child_process";
import { readFile } from "node:fs/promises";
import { promisify } from "node:util";
import test from "node:test";

const run = promisify(execFile);
const migrateScript = new URL("./migrate.sh", import.meta.url).pathname;
const readJSON = async (path) => JSON.parse(await readFile(new URL(path, import.meta.url), "utf8"));

test("shared hook stays shell plus setupdb/sqlite3 and outside server startup", async () => {
  await run("bash", ["-n", migrateScript]);
  await run("/bin/sh", ["-n", migrateScript]);
  const body = await readFile(migrateScript, "utf8");
  // POSIX shell frame: setupdb validates the candidate, sqlite3 does the
  // backup-API work, and the pending conversion is an optional sibling.
  assert.match(body, /^#!\/bin\/sh\n/);
  assert.match(body, /setupdb --db/);
  assert.match(body, /pending-migration\.sh/);
  assert.doesNotMatch(body, /\/app\/server/);
  const boot = await readFile(new URL("./api-boot.sh", import.meta.url), "utf8");
  assert.doesNotMatch(boot, /migrate\.sh/, "server boot must never invoke the migration frame");
});

test("Northflank deploys pinned images and gates API startup on the shared script", async () => {
  const workflow = await readJSON("./northflank/release.json");
  const steps = workflow.spec.spec.steps;
  // Project workflows reject team templates at runtime. Project workflow
  // templates remain allowed, so only the team kind is forbidden.
  assert.ok(steps.every((step) => step.kind !== "RunTemplate" || step.spec.templateType !== "template"));
  const refs = steps.map((step) => step.ref);
  const prepareMigration = refs.indexOf("prepare-migration");
  const migrateStep = refs.indexOf("migrate");
  const awaitMigration = refs.indexOf("await-migration");
  const clearMaintenance = refs.indexOf("clear-maintenance");
  assert.ok(
    prepareMigration >= 0 &&
      prepareMigration < migrateStep &&
      migrateStep < awaitMigration &&
      awaitMigration < clearMaintenance,
  );
});

test("Northflank execute commands avoid template references", async () => {
  const workflow = await readJSON("./northflank/release.json");
  const collect = (node, out = []) => {
    if (Array.isArray(node)) {
      for (const item of node) collect(item, out);
    } else if (node && typeof node === "object") {
      out.push(node);
      for (const value of Object.values(node)) collect(value, out);
    }
    return out;
  };
  const nodes = collect(workflow);
  // Northflank parses any ${...} in an execute command as a template
  // reference and marks the node invalid when it cannot resolve (e.g. shell
  // expansions like ${CODE:-unknown}). Execute commands must therefore
  // spell defaults and parsing with no ${ at all.
  for (const node of nodes) {
    if (node?.kind === "Action" && node?.spec?.spec?.type === "execute") {
      assert.equal(
        typeof node.spec.spec.data.command,
        "string",
        `${node.ref} execute node must carry a command`,
      );
      assert.doesNotMatch(
        node.spec.spec.data.command,
        /\$\{/,
        `${node.ref} execute command must not contain \${: Northflank template-reference parsing rejects unresolvable shell expansions`,
      );
    }
  }
  // The only ${...} shapes allowed anywhere in the release are the declared
  // workflow argument references.
  const text = JSON.stringify(workflow);
  for (const match of text.match(/\$\{[^}]*\}/g) ?? []) {
    assert.match(match, /^\$\{args\.[A-Z_]+\}$/, `unexpected template reference ${match}`);
  }
});

test("Northflank release waits for a green main Tests run and rejects unsafe calls", async () => {
  const workflow = await readFile(new URL("../.github/workflows/northflank-release.yml", import.meta.url), "utf8");
  const blocks = [...workflow.matchAll(/node --input-type=module <<'JS'\n([\s\S]*?)\n\s*JS/g)]
    .map((match) => match[1].split("\n").map((line) => line.replace(/^ {10}/, "")).join("\n"));
  const waitSource = blocks.find((block) => block.includes("ghcr.io/token"));
  const releaseSource = blocks.find((block) => block.includes("RELEASE_WEBHOOK"));
  const executeWait = new (Object.getPrototypeOf(async function () {}).constructor)("process", "fetch", "console", waitSource);
  const executeReleaseSource = new (Object.getPrototypeOf(async function () {}).constructor)("process", "fetch", "console", releaseSource);
  const executeRelease = (process, fetch, console) => executeReleaseSource({ ...process, env: { IDENTITY_SERVICE_ID: "prepared-identity", IDENTITY_DATABASE_ADDON_ID: "prepared-identity-db", ...process.env } }, fetch, console);
  const sha = "a".repeat(40);
  const webhook = "https://webhooks.northflank.com/workflows/private-fixture";
  const fakeProcess = (env) => ({ env, exit: (code) => { throw new Error(`exit:${code}`); } });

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
