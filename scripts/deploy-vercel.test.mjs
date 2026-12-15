import assert from "node:assert/strict";
import test from "node:test";
import { deployVercel } from "./deploy-vercel.mjs";

const sha = "a".repeat(40);
const baseEnv = {
  RELEASE_SHA: sha,
  VERCEL_TOKEN: "fixture-token",
  VERCEL_ORG_ID: "team-1",
  VERCEL_PROJECT_ID: "project-1",
};

const ok = (payload) => ({ ok: true, status: 200, json: async () => payload });
const fail = (status, payload) => ({ ok: false, status, json: async () => payload });

// Records every call, then answers the project read, the deployment
// creation, and each poll from the supplied readyState script.
function fakeFetch({ repoId = "repo-9", polls = ["READY"], create = null, projectStatus = null } = {}) {
  const calls = [];
  let pollIndex = 0;
  const fetchImpl = async (url, options = {}) => {
    calls.push({ url: String(url), options });
    const href = String(url);
    if (href.includes("/v9/projects/")) {
      if (projectStatus) return fail(projectStatus, {});
      return ok({ name: "waypoint", link: repoId ? { repoId } : undefined });
    }
    if (options.method === "POST") {
      return create ?? ok({ id: "dpl-1", url: "https://waypoint.example.test" });
    }
    const state = polls[Math.min(pollIndex++, polls.length - 1)];
    return ok({ readyState: state, url: "https://waypoint.example.test", error: { message: "build exploded" } });
  };
  return { calls, fetchImpl };
}

const instant = { sleep: async () => {}, now: () => 1000, log: () => {} };

test("creates a forced production deployment and polls it to READY", async () => {
  const logs = [];
  const { calls, fetchImpl } = fakeFetch({ polls: ["BUILDING", "READY"] });
  const result = await deployVercel({
    env: baseEnv,
    fetchImpl,
    sleep: async () => {},
    now: () => 1000,
    log: (message) => logs.push(message),
  });
  assert.deepEqual(result, { id: "dpl-1", url: "https://waypoint.example.test", sha });
  assert.deepEqual(logs, [
    `Created dpl-1 for ${sha} at https://waypoint.example.test.`,
    "Deployment dpl-1 is ready at https://waypoint.example.test.",
  ]);
  assert.equal(calls.length, 4);
  assert.equal(calls[0].url, "https://api.vercel.com/v9/projects/project-1?teamId=team-1");
  assert.equal(calls[0].options.headers.Authorization, "Bearer fixture-token");
  assert.equal(calls[1].url, "https://api.vercel.com/v13/deployments?teamId=team-1&forceNew=1");
  assert.equal(calls[1].options.method, "POST");
  assert.equal(calls[1].options.headers["Content-Type"], "application/json");
  assert.deepEqual(JSON.parse(calls[1].options.body), {
    name: "waypoint",
    project: "project-1",
    target: "production",
    gitSource: { type: "github", repoId: "repo-9", ref: "main", sha },
  });
  assert.equal(calls[2].url, "https://api.vercel.com/v13/deployments/dpl-1?teamId=team-1");
  assert.equal(calls[3].url, calls[2].url);
});

test("rejects when the deployment poll ends in ERROR", async () => {
  const { fetchImpl } = fakeFetch({ polls: ["BUILDING", "ERROR"] });
  await assert.rejects(
    deployVercel({ env: baseEnv, fetchImpl, ...instant }),
    /Deployment dpl-1 ended in ERROR: build exploded/,
  );
});

test("rejects when the deployment poll ends in CANCELED", async () => {
  const { fetchImpl } = fakeFetch({ polls: ["CANCELED"] });
  await assert.rejects(
    deployVercel({ env: baseEnv, fetchImpl, ...instant }),
    /Deployment dpl-1 ended in CANCELED: build exploded/,
  );
});

test("fails before creating anything when the project has no repository link", async () => {
  const { calls, fetchImpl } = fakeFetch({ repoId: null });
  await assert.rejects(
    deployVercel({ env: baseEnv, fetchImpl, ...instant }),
    /no GitHub repository link/,
  );
  assert.equal(calls.length, 1);
  assert.equal(calls[0].options.method, undefined);
});

test("times out when the deployment never leaves BUILDING", async () => {
  const { fetchImpl } = fakeFetch({ polls: ["BUILDING"] });
  let current = 1000;
  await assert.rejects(
    deployVercel({
      env: baseEnv,
      fetchImpl,
      sleep: async () => { current += 10; },
      now: () => current,
      pollIntervalMs: 10,
      timeoutMs: 25,
      log: () => {},
    }),
    /did not finish within 25 milliseconds/,
  );
});

test("rejects a rejected creation and an unreadable project with their HTTP status", async () => {
  const rejected = fakeFetch({ create: fail(400, { error: { message: "bad gitSource" } }) });
  await assert.rejects(
    deployVercel({ env: baseEnv, fetchImpl: rejected.fetchImpl, ...instant }),
    /Vercel rejected the deployment \(HTTP 400\): bad gitSource/,
  );
  const unreadable = fakeFetch({ projectStatus: 403 });
  await assert.rejects(
    deployVercel({ env: baseEnv, fetchImpl: unreadable.fetchImpl, ...instant }),
    /Cannot read the Vercel project \(HTTP 403\)/,
  );
});

test("requires a full SHA and complete Vercel settings before any request", async () => {
  const { calls, fetchImpl } = fakeFetch();
  await assert.rejects(
    deployVercel({ env: { ...baseEnv, RELEASE_SHA: "abc" }, fetchImpl, ...instant }),
    /full release SHA is required/,
  );
  await assert.rejects(
    deployVercel({ env: { ...baseEnv, VERCEL_TOKEN: "" }, fetchImpl, ...instant }),
    /deployment settings are incomplete/,
  );
  assert.equal(calls.length, 0);
});
