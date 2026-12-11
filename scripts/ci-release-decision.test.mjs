import assert from "node:assert/strict";
import test from "node:test";
import {
  assessReleaseDecision,
  decideReleaseType,
  findLastProductionDigests,
  resolveImageDigest,
  selectLastSuccessfulRun,
} from "./ci-release-decision.mjs";

const digest = (char) => `sha256:${char.repeat(64)}`;
const API = digest("a");
const API_NEW = digest("b");
const IDENTITY = digest("c");
const IDENTITY_NEW = digest("d");
const SHA = "1".repeat(40);
const LAST_SHA = "2".repeat(40);

test("decision: equal digests are frontend-only", () => {
  const result = decideReleaseType({
    deployWebhookConfigured: true,
    currentApiDigest: API,
    currentIdentityDigest: IDENTITY,
    lastApiDigest: API,
    lastIdentityDigest: IDENTITY,
  });
  assert.equal(result.type, "frontend-only");
});

test("decision: an API-only digest change with no pending migration is api", () => {
  const result = decideReleaseType({
    deployWebhookConfigured: true,
    currentApiDigest: API_NEW,
    currentIdentityDigest: IDENTITY,
    lastApiDigest: API,
    lastIdentityDigest: IDENTITY,
  });
  assert.equal(result.type, "api");
});

test("decision: an identity digest change is full", () => {
  const result = decideReleaseType({
    deployWebhookConfigured: true,
    currentApiDigest: API,
    currentIdentityDigest: IDENTITY_NEW,
    lastApiDigest: API,
    lastIdentityDigest: IDENTITY,
  });
  assert.equal(result.type, "full");
  assert.match(result.reason, /identity/);
});

test("decision: a pending migration forces full even for an API-only change", () => {
  const result = decideReleaseType({
    pendingMigration: true,
    deployWebhookConfigured: true,
    currentApiDigest: API_NEW,
    currentIdentityDigest: IDENTITY,
    lastApiDigest: API,
    lastIdentityDigest: IDENTITY,
  });
  assert.equal(result.type, "full");
  assert.match(result.reason, /pending-migration/);
});

test("decision: an unknown last release forces full", () => {
  for (const missing of [
    { lastApiDigest: null, lastIdentityDigest: IDENTITY },
    { lastApiDigest: API, lastIdentityDigest: null },
    { lastApiDigest: null, lastIdentityDigest: null },
    { lastApiDigest: "not-a-digest", lastIdentityDigest: IDENTITY },
  ]) {
    const result = decideReleaseType({
      deployWebhookConfigured: true,
      currentApiDigest: API,
      currentIdentityDigest: IDENTITY,
      ...missing,
    });
    assert.equal(result.type, "full");
  }
});

test("decision: force-full wins over every other signal", () => {
  const result = decideReleaseType({
    forceFull: true,
    deployWebhookConfigured: true,
    currentApiDigest: API,
    currentIdentityDigest: IDENTITY,
    lastApiDigest: API,
    lastIdentityDigest: IDENTITY,
  });
  assert.equal(result.type, "full");
  assert.match(result.reason, /force-full/);
});

test("decision: an API-only change without the deploy webhook falls back to full", () => {
  const result = decideReleaseType({
    deployWebhookConfigured: false,
    currentApiDigest: API_NEW,
    currentIdentityDigest: IDENTITY,
    lastApiDigest: API,
    lastIdentityDigest: IDENTITY,
  });
  assert.equal(result.type, "full");
  assert.match(result.reason, /waypoint-deploy webhook is not configured/);
});

test("decision: undetermined current digests never skip Northflank", () => {
  const result = decideReleaseType({
    deployWebhookConfigured: true,
    currentApiDigest: null,
    currentIdentityDigest: IDENTITY,
    lastApiDigest: API,
    lastIdentityDigest: IDENTITY,
  });
  assert.equal(result.type, "full");
});

const run = (overrides = {}) => ({
  id: "run-1",
  name: `main-${LAST_SHA.slice(0, 12)}`,
  status: "success",
  concluded: true,
  createdAt: "2026-12-11T22:23:25.131Z",
  ...overrides,
});

test("last successful run is the newest successful main run across both workflows", () => {
  const selected = selectLastSuccessfulRun([
    { workflowId: "waypoint-release", run: run({ id: "old", createdAt: "2026-12-10T00:00:00.000Z" }) },
    { workflowId: "waypoint-deploy", run: run({ id: "new", createdAt: "2026-12-11T00:00:00.000Z" }) },
    { workflowId: "waypoint-release", run: run({ id: "other", name: "main-zzzz", createdAt: "2026-12-12T02:00:00.000Z" }) },
  ]);
  assert.equal(selected.run.id, "new");
  assert.equal(selected.workflowId, "waypoint-deploy");
  assert.equal(selectLastSuccessfulRun([]), null);
  assert.equal(selectLastSuccessfulRun([{ workflowId: "waypoint-release", run: run({ status: "failure" }) }]), null);
});

test("a newer failed, aborted, or still-open run makes the last release unknown", async () => {
  const newerOutcomes = [
    run({ id: "failed", status: "failure", createdAt: "2026-12-12T00:00:00.000Z" }),
    run({ id: "aborted", status: "aborted", createdAt: "2026-12-12T00:00:00.000Z" }),
    run({ id: "open", concluded: false, status: "running", createdAt: "2026-12-12T00:00:00.000Z" }),
    run({ id: "queued", concluded: false, status: "waiting", createdAt: "2026-12-12T00:00:00.000Z" }),
  ];
  for (const newer of newerOutcomes) {
    const { fetchImpl } = fakeFetch({
      lists: {
        "waypoint-release": listOk([run()]),
        "waypoint-deploy": listOk([newer]),
      },
      manifests: {},
    });
    const result = await findLastProductionDigests({
      token: "t",
      repository: "owner/repo",
      fetchImpl,
      resolveShortSha: () => LAST_SHA,
    });
    assert.equal(result.status, "unknown", `${newer.id} (${newer.status}) must make the last release unknown`);
    assert.match(result.reason, /newer/);
  }
});

test("an older failed run superseded by a later success does not block the last release", async () => {
  const { fetchImpl } = fakeFetch({
    lists: {
      "waypoint-release": listOk([
        run({ id: "failed-old", status: "failure", createdAt: "2026-12-10T00:00:00.000Z" }),
        run({ id: "success-new", createdAt: "2026-12-11T00:00:00.000Z" }),
      ]),
      "waypoint-deploy": listOk([]),
    },
    manifests: {
      [`sha-${LAST_SHA}`]: { ok: true, headers: { get: () => API } },
    },
  });
  const result = await findLastProductionDigests({
    token: "t",
    repository: "owner/repo",
    fetchImpl,
    resolveShortSha: () => LAST_SHA,
  });
  assert.equal(result.status, "known");
  assert.equal(result.run.id, "success-new");
});

function fakeFetch({ lists, manifests }) {
  const calls = [];
  return {
    calls,
    fetchImpl: async (url, options = {}) => {
      calls.push({ url: String(url), options });
      const href = String(url);
      if (href.includes("/token?")) return { ok: true, json: async () => ({ token: "registry-token" }) };
      if (href.includes("api.northflank.com")) {
        const workflowId = href.includes("waypoint-deploy") ? "waypoint-deploy" : "waypoint-release";
        const reply = lists[workflowId];
        if (reply instanceof Error) throw reply;
        return reply;
      }
      const match = href.match(/\/manifests\/([^/]+)$/);
      const reply = manifests?.[match?.[1]];
      if (reply instanceof Error) throw reply;
      return reply ?? { ok: false, status: 404 };
    },
  };
}

const listOk = (runs) => ({ ok: true, json: async () => ({ data: { runs } }) });

test("last production digests resolve through the newest successful run's tags", async () => {
  const { fetchImpl, calls } = fakeFetch({
    lists: {
      "waypoint-release": listOk([run()]),
      "waypoint-deploy": listOk([]),
    },
    manifests: {
      [`sha-${LAST_SHA}`]: {
        ok: true,
        headers: { get: (name) => (name === "docker-content-digest" ? API : null) },
      },
    },
  });
  // Both tags resolve to API here; the assertion is on wiring, per-tag
  // digests are covered by the resolver test below.
  const result = await findLastProductionDigests({
    token: "read-only-token",
    repository: "Owner/Repo",
    fetchImpl,
    resolveShortSha: (short) => {
      assert.equal(short, LAST_SHA.slice(0, 12));
      return LAST_SHA;
    },
  });
  assert.equal(result.status, "known");
  assert.equal(result.sha, LAST_SHA);
  assert.equal(result.workflowId, "waypoint-release");
  assert.ok(calls.some((call) => call.url.includes("/workflows/waypoint-release/runs?per_page=100&page=1")));
  assert.ok(calls.some((call) => call.url.includes("/workflows/waypoint-deploy/runs?per_page=100&page=1")));
  assert.ok(calls.every((call) => !/ghcr\.io\/v2\/owner\/repo/.test(call.url) || call.options.headers.Authorization === "Bearer registry-token"));
});

test("last production digests are unknown on any doubt, never an exception", async () => {
  const scenarios = [
    { lists: { "waypoint-release": { ok: false, status: 500 }, "waypoint-deploy": listOk([run()]) }, token: "t" },
    { lists: { "waypoint-release": listOk([]), "waypoint-deploy": { ok: false, status: 404 } }, token: "t" },
    { lists: { "waypoint-release": listOk([run()]), "waypoint-deploy": listOk([]) }, token: "" },
    { lists: { "waypoint-release": listOk([run()]), "waypoint-deploy": listOk([]) }, token: "t", short: () => { throw new Error("unknown object"); } },
  ];
  for (const scenario of scenarios) {
    const { fetchImpl } = fakeFetch({ lists: scenario.lists, manifests: {} });
    const result = await findLastProductionDigests({
      token: scenario.token,
      repository: "owner/repo",
      fetchImpl,
      resolveShortSha: scenario.short ?? (() => LAST_SHA),
    });
    assert.equal(result.status, "unknown", JSON.stringify(scenario));
    assert.ok(result.reason.length > 0);
  }
});

test("a missing digest for the last run's tags is unknown", async () => {
  const { fetchImpl } = fakeFetch({
    lists: { "waypoint-release": listOk([run()]), "waypoint-deploy": listOk([]) },
    manifests: {},
  });
  const result = await findLastProductionDigests({
    token: "t",
    repository: "owner/repo",
    fetchImpl,
    resolveShortSha: () => LAST_SHA,
  });
  assert.equal(result.status, "unknown");
});

test("image digest resolution uses the header and falls back to hashing the manifest", async () => {
  const headerFetch = async (url) => String(url).includes("/token?")
    ? { ok: true, json: async () => ({ token: "tok" }) }
    : { ok: true, headers: { get: () => API_NEW } };
  assert.equal(await resolveImageDigest("owner/repo-backend-northflank", `sha-${SHA}`, { fetchImpl: headerFetch }), API_NEW);

  const body = new TextEncoder().encode('{"schemaVersion":2}');
  const bodyFetch = async (url) => String(url).includes("/token?")
    ? { ok: true, json: async () => ({ token: "tok" }) }
    : { ok: true, headers: { get: () => null }, arrayBuffer: async () => body.buffer };
  const { createHash } = await import("node:crypto");
  assert.equal(
    await resolveImageDigest("owner/repo-auth", `sha-${SHA}`, { fetchImpl: bodyFetch }),
    `sha256:${createHash("sha256").update(body).digest("hex")}`,
  );

  await assert.rejects(
    resolveImageDigest("owner/repo-auth", `sha-${SHA}`, {
      fetchImpl: async () => ({ ok: false, status: 404, json: async () => ({}) }),
    }),
    /pull token/,
  );
});

test("assess combines current tags, last release, pending file, and force flag", async () => {
  const digests = new Map([
    [`owner/repo-backend-northflank|sha-${SHA}`, API],
    [`owner/repo-auth|sha-${SHA}`, IDENTITY],
    [`owner/repo-backend-northflank|sha-${LAST_SHA}`, API],
    [`owner/repo-auth|sha-${LAST_SHA}`, IDENTITY],
  ]);
  const resolveDigest = async (name, tag) => {
    const value = digests.get(`${name}|${tag}`);
    if (!value) throw new Error("missing tag");
    return value;
  };
  const { fetchImpl } = fakeFetch({
    lists: { "waypoint-release": listOk([run()]), "waypoint-deploy": listOk([]) },
    manifests: {},
  });
  const env = {
    RELEASE_SHA: SHA,
    GITHUB_REPOSITORY: "Owner/Repo",
    NORTHFLANK_API_TOKEN: "read-only-token",
    NORTHFLANK_DEPLOY_WEBHOOK: "https://webhooks.northflank.com/workflows/private-fixture",
  };
  const frontendOnly = await assessReleaseDecision({ env, fetchImpl, resolveDigest, resolveShortSha: () => LAST_SHA, pendingMigration: false });
  assert.equal(frontendOnly.type, "frontend-only");
  assert.equal(frontendOnly.lastSha, LAST_SHA);

  const forced = await assessReleaseDecision({
    env: { ...env, FORCE_FULL: "true" },
    fetchImpl,
    resolveDigest,
    resolveShortSha: () => LAST_SHA,
    pendingMigration: false,
  });
  assert.equal(forced.type, "full");

  const pending = await assessReleaseDecision({
    env,
    fetchImpl,
    resolveDigest,
    resolveShortSha: () => LAST_SHA,
    pendingMigration: true,
  });
  assert.equal(pending.type, "full");
  assert.match(pending.reason, /pending-migration/);

  const noToken = await assessReleaseDecision({
    env: { ...env, NORTHFLANK_API_TOKEN: "" },
    fetchImpl,
    resolveDigest,
    resolveShortSha: () => LAST_SHA,
    pendingMigration: false,
  });
  assert.equal(noToken.type, "full");
  assert.equal(noToken.lastStatus, "unknown");

  await assert.rejects(
    assessReleaseDecision({ env: { ...env, RELEASE_SHA: "abc" }, fetchImpl, resolveDigest }),
    /full lowercase release SHA/,
  );
});

test("identity digest comes only from the last full release, never a manual short deploy", async () => {
  const FULL_SHA = "3".repeat(40);
  const digests = new Map([
    // Current commit carries the manually deployed commit's API and identity tags.
    [`owner/repo-backend-northflank|sha-${SHA}`, API_NEW],
    [`owner/repo-auth|sha-${SHA}`, IDENTITY_NEW],
    // The manual short deploy deployed only this API digest; its identity tag never shipped.
    [`owner/repo-backend-northflank|sha-${LAST_SHA}`, API_NEW],
    [`owner/repo-auth|sha-${LAST_SHA}`, IDENTITY_NEW],
    // The last full release shipped the older identity digest.
    [`owner/repo-backend-northflank|sha-${FULL_SHA}`, API],
    [`owner/repo-auth|sha-${FULL_SHA}`, IDENTITY],
  ]);
  const resolveDigest = async (name, tag) => {
    const value = digests.get(`${name}|${tag}`);
    if (!value) throw new Error(`missing tag ${name} ${tag}`);
    return value;
  };
  const byShort = new Map([
    [LAST_SHA.slice(0, 12), LAST_SHA],
    [FULL_SHA.slice(0, 12), FULL_SHA],
  ]);
  const resolveShortSha = (short) => byShort.get(short) ?? (() => { throw new Error("unknown"); })();
  const { fetchImpl } = fakeFetch({
    lists: {
      "waypoint-release": listOk([run({
        id: "full-old",
        name: `main-${FULL_SHA.slice(0, 12)}`,
        createdAt: "2026-12-10T00:00:00.000Z",
      })]),
      "waypoint-deploy": listOk([run({
        id: "deploy-manual",
        name: `main-${LAST_SHA.slice(0, 12)}`,
        createdAt: "2026-12-11T00:00:00.000Z",
      })]),
    },
    manifests: {},
  });
  const env = {
    RELEASE_SHA: SHA,
    GITHUB_REPOSITORY: "Owner/Repo",
    NORTHFLANK_API_TOKEN: "read-only-token",
    NORTHFLANK_DEPLOY_WEBHOOK: "https://webhooks.northflank.com/workflows/private-fixture",
  };
  const result = await assessReleaseDecision({ env, fetchImpl, resolveDigest, resolveShortSha, pendingMigration: false });
  // API matches the manual deploy, but identity is still the full release's
  // older digest, so the identity change must go full instead of skipping.
  assert.equal(result.type, "full");
  assert.match(result.reason, /identity/);
  assert.equal(result.lastApiDigest, API_NEW);
  assert.equal(result.lastIdentityDigest, IDENTITY);
  assert.equal(result.lastIdentitySha, FULL_SHA);
  assert.equal(result.lastSha, LAST_SHA);

  // With no successful full release on record, identity is undetermined.
  const noFullFetch = fakeFetch({
    lists: {
      "waypoint-release": listOk([]),
      "waypoint-deploy": listOk([run({ id: "deploy-manual", name: `main-${LAST_SHA.slice(0, 12)}` })]),
    },
    manifests: {},
  });
  const noFull = await assessReleaseDecision({
    env,
    fetchImpl: noFullFetch.fetchImpl,
    resolveDigest,
    resolveShortSha,
    pendingMigration: false,
  });
  assert.equal(noFull.type, "full");
  assert.equal(noFull.lastIdentityDigest, null);
});

test("an unsettled run after the identity-selected full release makes identity unknown", async () => {
  const FULL_SHA = "3".repeat(40);
  const FAILED_SHA = "4".repeat(40);
  const digests = new Map([
    [`owner/repo-backend-northflank|sha-${SHA}`, API_NEW],
    [`owner/repo-auth|sha-${SHA}`, IDENTITY],
    [`owner/repo-backend-northflank|sha-${LAST_SHA}`, API_NEW],
    [`owner/repo-auth|sha-${LAST_SHA}`, IDENTITY],
    [`owner/repo-backend-northflank|sha-${FULL_SHA}`, API],
    [`owner/repo-auth|sha-${FULL_SHA}`, IDENTITY],
  ]);
  const resolveDigest = async (name, tag) => {
    const value = digests.get(`${name}|${tag}`);
    if (!value) throw new Error(`missing tag ${name} ${tag}`);
    return value;
  };
  const byShort = new Map([
    [LAST_SHA.slice(0, 12), LAST_SHA],
    [FULL_SHA.slice(0, 12), FULL_SHA],
  ]);
  const resolveShortSha = (short) => byShort.get(short) ?? (() => { throw new Error("unknown"); })();
  const { fetchImpl } = fakeFetch({
    lists: {
      // A full release failed after the last successful full release (it
      // may have replaced the identity image before failing), then a short
      // deploy succeeded. The API digest is known from the deploy, but
      // identity is not: only the newer full attempt could have changed it.
      "waypoint-release": listOk([
        run({ id: "full-failed", name: `main-${FAILED_SHA.slice(0, 12)}`, status: "failure", createdAt: "2026-12-11T00:00:00.000Z" }),
        run({ id: "full-old", name: `main-${FULL_SHA.slice(0, 12)}`, createdAt: "2026-12-10T00:00:00.000Z" }),
      ]),
      "waypoint-deploy": listOk([
        run({ id: "deploy-new", name: `main-${LAST_SHA.slice(0, 12)}`, createdAt: "2026-12-12T00:00:00.000Z" }),
      ]),
    },
    manifests: {},
  });
  const env = {
    RELEASE_SHA: SHA,
    GITHUB_REPOSITORY: "Owner/Repo",
    NORTHFLANK_API_TOKEN: "read-only-token",
    NORTHFLANK_DEPLOY_WEBHOOK: "https://webhooks.northflank.com/workflows/private-fixture",
  };
  const result = await assessReleaseDecision({ env, fetchImpl, resolveDigest, resolveShortSha, pendingMigration: false });
  assert.equal(result.type, "full");
  assert.equal(result.lastApiDigest, API_NEW);
  assert.equal(result.lastIdentityDigest, null);
});
