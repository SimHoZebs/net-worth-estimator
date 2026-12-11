import assert from "node:assert/strict";
import { execFile } from "node:child_process";
import { readFile } from "node:fs/promises";
import { promisify } from "node:util";
import test from "node:test";
import { requestNorthflankRelease } from "../scripts/request-northflank-release.mjs";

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
  // The identity image deploys after the parallel stage and before the API
  // container wait: its rollout duration is the settle buffer that keeps
  // the migration from attaching to a container replaced moments earlier
  // ("No running container found", commits 53444beb and e252e7f4). The
  // identity backup in the parallel stage completes before that deploy.
  const stageIndex = refs.indexOf("stage-images-and-backup");
  const deployIdentity = refs.indexOf("deploy-identity-image");
  const awaitContainer = refs.indexOf("await-api-container");
  assert.ok(
    stageIndex >= 0 && deployIdentity > stageIndex && deployIdentity < awaitContainer,
    "identity image must deploy after the parallel stage and before await-api-container",
  );
  assert.ok(awaitContainer >= 0 && awaitContainer < prepareMigration, "await-api-container must precede the migration");
  const stage = steps.find((step) => step.ref === "stage-images-and-backup");
  assert.ok(stage, "parallel stage must exist");
  assert.deepEqual(
    stage.spec.steps.map((step) => step.ref),
    ["identity-backup", "deploy-maintenance-image"],
  );
});

test("Northflank short deploy refuses a stranded marker and replaces only the API image", async () => {
  const workflow = await readJSON("./northflank/deploy.json");
  assert.equal(workflow.name, "waypoint-deploy");
  assert.deepEqual(Object.keys(workflow.arguments).sort(), ["API_IMAGE", "RELEASE_SHA"]);
  assert.equal(workflow.options.autorun, false);
  assert.equal(workflow.options.concurrencyPolicy, "queue");
  assert.equal(workflow.triggers[0].spec.token, "INJECT_PRIVATE_WEBHOOK_TOKEN");
  const steps = workflow.spec.spec.steps;
  assert.deepEqual(
    steps.map((step) => step.ref),
    ["await-api-running", "refuse-maintenance-marker", "deploy-api-image", "await-api-container"],
  );
  const refuse = steps.find((step) => step.ref === "refuse-maintenance-marker");
  assert.match(refuse.spec.spec.data.command, /waypoint-maintenance/);
  assert.match(refuse.spec.spec.data.command, /exit 1/);
  const deploy = steps.find((step) => step.ref === "deploy-api-image");
  assert.equal(deploy.kind, "Release");
  assert.equal(deploy.spec.origin.imagePath, "${args.API_IMAGE}");
  assert.equal(deploy.spec.target.id, "nwe-api");
  // No migration, marker write, backup, or identity step may sneak in.
  const refs = steps.map((step) => step.ref);
  for (const forbidden of ["migrate", "await-migration", "identity-backup", "deploy-identity-image", "stop-api-writers"]) {
    assert.equal(refs.includes(forbidden), false, `${forbidden} does not belong in waypoint-deploy`);
  }
});

test("waypoint-deploy refuse command blocks only while the marker exists", async () => {
  const { spawnSync } = await import("node:child_process");
  const { mkdtempSync, rmSync, writeFileSync } = await import("node:fs");
  const { tmpdir } = await import("node:os");
  const { join } = await import("node:path");
  const workflow = await readJSON("./northflank/deploy.json");
  const command = workflow.spec.spec.steps.find((step) => step.ref === "refuse-maintenance-marker").spec.spec.data.command;
  const directory = mkdtempSync(join(tmpdir(), "waypoint-deploy-refuse-"));
  try {
    const marker = join(directory, "waypoint-maintenance");
    const local = command.replace("/data/waypoint-maintenance", marker);
    const absent = spawnSync("/bin/sh", ["-c", local], { encoding: "utf8" });
    assert.equal(absent.status, 0, absent.stderr);
    writeFileSync(marker, "maintenance");
    const present = spawnSync("/bin/sh", ["-c", local], { encoding: "utf8" });
    assert.notEqual(present.status, 0);
    assert.match(present.stderr, /refusing a short deploy/);
  } finally {
    rmSync(directory, { recursive: true, force: true });
  }
});

test("Northflank deploy execute commands avoid template references and run as user 10001", async () => {
  for (const path of ["./northflank/release.json", "./northflank/deploy.json"]) {
    const workflow = await readJSON(path);
    const collect = (node, out = []) => {
      if (Array.isArray(node)) {
        for (const item of node) collect(item, out);
      } else if (node && typeof node === "object") {
        out.push(node);
        for (const value of Object.values(node)) collect(value, out);
      }
      return out;
    };
    for (const node of collect(workflow)) {
      if (node?.kind === "Action" && node?.spec?.spec?.type === "execute") {
        assert.doesNotMatch(node.spec.spec.data.command, /\$\{/, `${path} ${node.ref} execute command must not contain \${`);
        assert.equal(node.spec.spec.data.user, "10001", `${path} ${node.ref} must execute as user 10001`);
        assert.equal(node.spec.spec.data.group, "10001", `${path} ${node.ref} must execute as group 10001`);
      }
    }
    const text = JSON.stringify(workflow);
    for (const match of text.match(/\$\{[^}]*\}/g) ?? []) {
      assert.match(match, /^\$\{args\.[A-Z_]+\}$/, `${path} unexpected template reference ${match}`);
    }
  }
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

test("Northflank requests reject unsafe calls and pin both types", async () => {
  const workflow = await readFile(new URL("../.github/workflows/release.yml", import.meta.url), "utf8");
  // No step may wait on another workflow: the publish job in this same
  // workflow runs before the request steps, and the Vercel job depends on
  // the Northflank job instead of polling for it. Both request steps call
  // the one script with a mode argument instead of carrying inline copies.
  assert.doesNotMatch(workflow, /ci-wait-for-northflank-release/);
  assert.doesNotMatch(workflow, /ghcr\.io\/token/);
  assert.match(workflow, /run: node scripts\/request-northflank-release\.mjs full/);
  assert.match(workflow, /run: node scripts\/request-northflank-release\.mjs api/);
  assert.doesNotMatch(workflow, /searchParams\.set\("RELEASE_SHA"/);

  const sha = "a".repeat(40);
  const webhook = "https://webhooks.northflank.com/workflows/private-fixture";
  const baseEnv = { RELEASE_SHA: sha, GITHUB_REPOSITORY: "Owner/Repo", RELEASE_WEBHOOK: webhook };
  const identityEnv = { ...baseEnv, IDENTITY_SERVICE_ID: "prepared-identity", IDENTITY_DATABASE_ADDON_ID: "prepared-identity-db" };

  let request;
  const fetch = async (url, options) => { request = { url, options }; return { ok: true }; };
  const fullResult = await requestNorthflankRelease({ mode: "full", env: identityEnv, fetchImpl: fetch });
  assert.equal(request.url.searchParams.get("RELEASE_SHA"), sha);
  assert.equal(request.url.searchParams.get("API_IMAGE"), `ghcr.io/owner/repo-backend-northflank:sha-${sha}`);
  assert.equal(request.url.searchParams.get("IDENTITY_IMAGE"), `ghcr.io/owner/repo-auth:sha-${sha}`);
  assert.equal(request.url.searchParams.get("IDENTITY_SERVICE_ID"), "prepared-identity");
  assert.equal(request.url.searchParams.get("IDENTITY_DATABASE_ADDON_ID"), "prepared-identity-db");
  assert.equal(request.url.searchParams.get("name"), `main-${sha.slice(0, 12)}`);
  assert.equal(request.options.redirect, "error");
  assert.match(fullResult.message, /waypoint-release/);

  const apiResult = await requestNorthflankRelease({ mode: "api", env: baseEnv, fetchImpl: fetch });
  assert.equal(request.url.searchParams.get("RELEASE_SHA"), sha);
  assert.equal(request.url.searchParams.get("API_IMAGE"), `ghcr.io/owner/repo-backend-northflank:sha-${sha}`);
  assert.equal(request.url.searchParams.get("IDENTITY_IMAGE"), null);
  assert.equal(request.url.searchParams.get("IDENTITY_SERVICE_ID"), null);
  assert.equal(request.url.searchParams.get("name"), `main-${sha.slice(0, 12)}`);
  assert.equal(request.options.redirect, "error");
  assert.match(apiResult.message, /waypoint-deploy/);

  for (const mode of ["full", "api"]) {
    for (const badWebhook of ["", "https://attacker.invalid/workflows/private", "https://webhooks.northflank.com/workflows/private?override=1"]) {
      await assert.rejects(
        requestNorthflankRelease({ mode, env: { ...identityEnv, RELEASE_WEBHOOK: badWebhook }, fetchImpl: () => assert.fail("Unsafe request") }),
        /webhook is not configured|Unexpected release webhook target/,
        `expected ${mode} request to reject ${badWebhook}`,
      );
    }
    await assert.rejects(
      requestNorthflankRelease({ mode, env: identityEnv, fetchImpl: async () => ({ ok: false, status: 409 }) }),
      /HTTP 409/,
    );
    await assert.rejects(
      requestNorthflankRelease({ mode, env: { ...identityEnv, RELEASE_SHA: "latest" }, fetchImpl: fetch }),
      /full release SHA/,
    );
  }
  await assert.rejects(
    requestNorthflankRelease({ mode: "full", env: baseEnv, fetchImpl: fetch }),
    /Prepared identity service and database IDs are required/,
  );
  await assert.rejects(
    requestNorthflankRelease({ mode: "bogus", env: identityEnv, fetchImpl: fetch }),
    /mode must be "full" or "api"/,
  );

  // The two request steps read different secrets and verify different
  // Northflank workflows, and both stay request-only on the GitHub side.
  assert.match(workflow, /RELEASE_WEBHOOK: \$\{\{ secrets\.NORTHFLANK_RELEASE_WEBHOOK \}\}/);
  assert.match(workflow, /RELEASE_WEBHOOK: \$\{\{ secrets\.NORTHFLANK_DEPLOY_WEBHOOK \}\}/);
  assert.match(workflow, /NORTHFLANK_WORKFLOW_ID: waypoint-release/);
  assert.match(workflow, /NORTHFLANK_WORKFLOW_ID: waypoint-deploy/);
  assert.match(workflow, /needs\.decide\.outputs\.release_type == 'full'/);
  assert.match(workflow, /needs\.decide\.outputs\.release_type == 'api'/);
});
