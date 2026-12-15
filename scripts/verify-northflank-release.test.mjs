import assert from "node:assert/strict";
import test from "node:test";
import { verifyNorthflankRelease } from "./verify-northflank-release.mjs";

const sha = "a".repeat(40);
const dispatchedAt = "2026-11-29T12:00:00.000Z";
const baseEnv = {
  NORTHFLANK_API_TOKEN: "fixture-read-only-token",
  RELEASE_SHA: sha,
  DISPATCHED_AT: dispatchedAt,
  NORTHFLANK_VERIFY_TIMEOUT_MS: "1000",
  NORTHFLANK_VERIFY_POLL_MS: "1",
};
const exactRun = {
  id: "run-exact",
  name: `main-${sha.slice(0, 12)}`,
  status: "success",
  concluded: true,
  createdAt: "2026-11-29T12:00:01.000Z",
};
const prepare = { kind: "Action", ref: "prepare-migration", response: { status: "success", attempts: 1 } };
const dispatch = { kind: "Action", ref: "migrate", response: { status: "success", attempts: 1 } };
const waits = Array.from({ length: 10 }, (_, index) => ({ kind: "Action", ref: `wait-migration-${index + 1}`, response: { status: "success", attempts: 1 } }));
const migration = { kind: "Action", ref: "await-migration", response: { status: "success", attempts: 1 } };

function successfulFetch({ runs = [exactRun], detail = { data: { ...exactRun, spec: { kind: "Workflow", spec: { type: "sequential", steps: [prepare, dispatch, ...waits, migration] } } } }, readiness = "ok", calls = [] } = {}) {
  return async (url, options = {}) => {
    calls.push({ url: String(url), options });
    const href = String(url);
    if (href.includes("api.northflank.com")) {
      const payload = href.includes("/runs?per_page=100&page=1")
        ? { data: { runs } }
        : detail;
      return { ok: true, json: async () => payload };
    }
    return { ok: true, text: async () => readiness };
  };
}

test("verifies exact dispatched run, successful migrate, and public readiness exactly ok", async () => {
  const calls = [];
  const result = await verifyNorthflankRelease({
    env: baseEnv,
    fetchImpl: successfulFetch({ calls }),
    sleep: async () => {},
    now: () => 1000,
  });
  assert.equal(result.run.id, "run-exact");
  assert.match(result.message, /await-migration exit 0 \(migrate\.sh exited 0 and wrote ok\)/);
  assert.ok(calls.some((call) => call.url.includes("/v1/projects/net-worth/workflows/waypoint-release/runs?per_page=100&page=1")));
  assert.ok(calls.some((call) => call.url.includes("/runs/run-exact")));
  assert.ok(calls.every((call) => call.options.method === "GET"));
  const readiness = calls.find((call) => !call.url.includes("api.northflank.com"));
  assert.equal(readiness.options.headers, undefined);
  assert.equal(readiness.url, "https://http--nwe-api--bc5m9smksgps.code.run/readyz");
});

test("does not accept another name, an older run, or a non-concluded exact run", async () => {
  for (const runs of [
    [{ ...exactRun, name: `main-${"b".repeat(12)}` }],
    [{ ...exactRun, createdAt: "2026-11-29T11:59:59.999Z" }],
    [{ ...exactRun, concluded: false, status: "running" }],
    [],
  ]) {
    await assert.rejects(
      verifyNorthflankRelease({
        env: baseEnv,
        fetchImpl: successfulFetch({ runs }),
        sleep: async () => {},
        now: () => 1000,
      }),
      /No concluded exact Northflank run/,
    );
  }
});

test("rejects unsuccessful run, dispatch, and await-migration status", async () => {
  await assert.rejects(
    verifyNorthflankRelease({
      env: baseEnv,
      fetchImpl: successfulFetch({ runs: [{ ...exactRun, status: "failure" }] }),
      sleep: async () => {},
      now: () => 1000,
    }),
    /concluded with status failure/,
  );
  const failedDispatch = { data: { ...exactRun, spec: { kind: "Workflow", spec: { type: "sequential", steps: [prepare, dispatch, ...waits, { ...migration, response: { status: "failure" } }] } } } };
  await assert.rejects(
    verifyNorthflankRelease({
      env: baseEnv,
      fetchImpl: successfulFetch({ detail: failedDispatch }),
      sleep: async () => {},
      now: () => 1000,
    }),
    /await-migration step.*did not succeed/,
  );
  const missingAwait = { data: { ...exactRun, spec: { kind: "Workflow", spec: { type: "sequential", steps: [prepare, dispatch, ...waits] } } } };
  await assert.rejects(
    verifyNorthflankRelease({
      env: baseEnv,
      fetchImpl: successfulFetch({ detail: missingAwait }),
      sleep: async () => {},
      now: () => 1000,
    }),
    /has no await-migration step/,
  );
  const failedMigrate = { data: { ...exactRun, spec: { kind: "Workflow", spec: { type: "sequential", steps: [prepare, { ...dispatch, response: { status: "failure" } }, ...waits, migration] } } } };
  await assert.rejects(
    verifyNorthflankRelease({
      env: baseEnv,
      fetchImpl: successfulFetch({ detail: failedMigrate }),
      sleep: async () => {},
      now: () => 1000,
    }),
    /migrate dispatch.*did not succeed/,
  );
  const failedPrepare = { data: { ...exactRun, spec: { kind: "Workflow", spec: { type: "sequential", steps: [{ ...prepare, response: { status: "failure" } }, dispatch, ...waits, migration] } } } };
  await assert.rejects(
    verifyNorthflankRelease({
      env: baseEnv,
      fetchImpl: successfulFetch({ detail: failedPrepare }),
      sleep: async () => {},
      now: () => 1000,
    }),
    /prepare-migration step.*did not succeed/,
  );
  const missingPrepare = { data: { ...exactRun, spec: { kind: "Workflow", spec: { type: "sequential", steps: [dispatch, ...waits, migration] } } } };
  await assert.rejects(
    verifyNorthflankRelease({
      env: baseEnv,
      fetchImpl: successfulFetch({ detail: missingPrepare }),
      sleep: async () => {},
      now: () => 1000,
    }),
    /has no prepare-migration step/,
  );
  const failedWait = { data: { ...exactRun, spec: { kind: "Workflow", spec: { type: "sequential", steps: [prepare, dispatch, ...waits.slice(0, 4), { ...waits[4], response: { status: "failure" } }, ...waits.slice(5), migration] } } } };
  await assert.rejects(
    verifyNorthflankRelease({
      env: baseEnv,
      fetchImpl: successfulFetch({ detail: failedWait }),
      sleep: async () => {},
      now: () => 1000,
    }),
    /wait-migration-5 step.*did not succeed/,
  );
  const missingWait = { data: { ...exactRun, spec: { kind: "Workflow", spec: { type: "sequential", steps: [prepare, dispatch, ...waits.filter((step) => step.ref !== "wait-migration-7"), migration] } } } };
  await assert.rejects(
    verifyNorthflankRelease({
      env: baseEnv,
      fetchImpl: successfulFetch({ detail: missingWait }),
      sleep: async () => {},
      now: () => 1000,
    }),
    /has no wait-migration-7 step/,
  );
});

test("derives the wait-migration chain from the run detail, including an eleventh step", async () => {
  const elevenWaits = Array.from({ length: 11 }, (_, index) => ({ kind: "Action", ref: `wait-migration-${index + 1}`, response: { status: "success", attempts: 1 } }));
  const withEleven = (steps) => ({ data: { ...exactRun, spec: { kind: "Workflow", spec: { type: "sequential", steps: [prepare, dispatch, ...steps, migration] } } } });
  const ok = await verifyNorthflankRelease({
    env: baseEnv,
    fetchImpl: successfulFetch({ detail: withEleven(elevenWaits) }),
    sleep: async () => {},
    now: () => 1000,
  });
  assert.equal(ok.run.id, "run-exact");
  await assert.rejects(
    verifyNorthflankRelease({
      env: baseEnv,
      fetchImpl: successfulFetch({ detail: withEleven([...elevenWaits.slice(0, 10), { ...elevenWaits[10], response: { status: "failure" } }]) }),
      sleep: async () => {},
      now: () => 1000,
    }),
    /wait-migration-11 step.*did not succeed/,
  );
  await assert.rejects(
    verifyNorthflankRelease({
      env: baseEnv,
      fetchImpl: successfulFetch({ detail: withEleven(elevenWaits.filter((step) => step.ref !== "wait-migration-7")) }),
      sleep: async () => {},
      now: () => 1000,
    }),
    /has no wait-migration-7 step/,
  );
});

test("ignores wait-migration-0 and non-Action wait steps when deriving the chain", async () => {
  const withWaits = (steps) => ({ data: { ...exactRun, spec: { kind: "Workflow", spec: { type: "sequential", steps: [prepare, dispatch, ...steps, migration] } } } });
  const onlyStepZero = [{ kind: "Action", ref: "wait-migration-0", response: { status: "success", attempts: 1 } }];
  await assert.rejects(
    verifyNorthflankRelease({
      env: baseEnv,
      fetchImpl: successfulFetch({ detail: withWaits(onlyStepZero) }),
      sleep: async () => {},
      now: () => 1000,
    }),
    /has no wait-migration-1 step/,
  );
  const nonActionWaits = Array.from({ length: 10 }, (_, index) => ({ kind: "Release", ref: `wait-migration-${index + 1}`, response: { status: "success", attempts: 1 } }));
  await assert.rejects(
    verifyNorthflankRelease({
      env: baseEnv,
      fetchImpl: successfulFetch({ detail: withWaits(nonActionWaits) }),
      sleep: async () => {},
      now: () => 1000,
    }),
    /has no wait-migration-1 step/,
  );
  // A wait-migration-0 beside a full Action chain does not displace step 1.
  const ok = await verifyNorthflankRelease({
    env: baseEnv,
    fetchImpl: successfulFetch({ detail: withWaits([...onlyStepZero, ...waits]) }),
    sleep: async () => {},
    now: () => 1000,
  });
  assert.equal(ok.run.id, "run-exact");
});

test("rejects an explicit nonzero await-migration exit code", async () => {
  const detail = { data: { ...exactRun, spec: { kind: "Workflow", spec: { type: "sequential", steps: [prepare, dispatch, ...waits, { ...migration, response: { status: "success", data: { exitCode: 1 } } }] } } } };
  await assert.rejects(
    verifyNorthflankRelease({
      env: baseEnv,
      fetchImpl: successfulFetch({ detail }),
      sleep: async () => {},
      now: () => 1000,
    }),
    /await-migration step.*did not exit 0/,
  );
});

const refuseStep = { kind: "Action", ref: "refuse-maintenance-marker", response: { status: "success", attempts: 1 } };
const apiDeploy = { kind: "Release", ref: "deploy-api-image", response: { status: "success", attempts: 1 } };
const deployEnv = { ...baseEnv, NORTHFLANK_WORKFLOW_ID: "waypoint-deploy" };
const deployDetail = (steps) => ({ data: { ...exactRun, spec: { kind: "Workflow", spec: { type: "sequential", steps } } } });

test("verifies a waypoint-deploy run by its refuse and deploy steps plus readiness exactly ok", async () => {
  const calls = [];
  const result = await verifyNorthflankRelease({
    env: deployEnv,
    fetchImpl: successfulFetch({ detail: deployDetail([refuseStep, apiDeploy]), calls }),
    sleep: async () => {},
    now: () => 1000,
  });
  assert.match(result.message, /deploy-api-image succeeded/);
  assert.ok(calls.some((call) => call.url.includes("/workflows/waypoint-deploy/runs?per_page=100&page=1")));
});

test("rejects waypoint-deploy runs that bypass the marker refusal or never deploy", async () => {
  const cases = [
    { detail: deployDetail([{ ...refuseStep, response: { status: "failure" } }, apiDeploy]), error: /refuse-maintenance-marker step.*did not succeed/ },
    { detail: deployDetail([apiDeploy]), error: /has no refuse-maintenance-marker step/ },
    { detail: deployDetail([refuseStep]), error: /has no deploy-api-image step/ },
    { detail: deployDetail([refuseStep, { ...apiDeploy, response: { status: "failure" } }]), error: /deploy-api-image step.*did not succeed/ },
  ];
  for (const { detail, error } of cases) {
    await assert.rejects(
      verifyNorthflankRelease({
        env: deployEnv,
        fetchImpl: successfulFetch({ detail }),
        sleep: async () => {},
        now: () => 1000,
      }),
      error,
    );
  }
  await assert.rejects(
    verifyNorthflankRelease({
      env: { ...deployEnv, NORTHFLANK_VERIFY_TIMEOUT_MS: "1" },
      fetchImpl: successfulFetch({ detail: deployDetail([refuseStep, apiDeploy]), readiness: "maintenance" }),
      sleep: async () => {},
      now: () => 1000,
    }),
    /exactly ok/,
  );
});

test("readiness must be exactly ok", async () => {
  for (const readiness of ["ok\n", " ok", "ok ", "maintenance", "", "ok\nok"]) {
    await assert.rejects(
      verifyNorthflankRelease({
        env: { ...baseEnv, NORTHFLANK_VERIFY_TIMEOUT_MS: "1" },
        fetchImpl: successfulFetch({ readiness }),
        sleep: async () => {},
        now: () => 1000,
      }),
      /exactly ok/,
    );
  }
});

test("read-only token and full SHA are required", async () => {
  await assert.rejects(
    verifyNorthflankRelease({ env: { ...baseEnv, NORTHFLANK_API_TOKEN: "" }, fetchImpl: successfulFetch(), now: () => 1000 }),
    /NORTHFLANK_API_TOKEN.*Project > Workflows > Runs > Read/,
  );
  await assert.rejects(
    verifyNorthflankRelease({ env: { ...baseEnv, RELEASE_SHA: "a".repeat(12) }, fetchImpl: successfulFetch(), now: () => 1000 }),
    /full lowercase release SHA/,
  );
});
