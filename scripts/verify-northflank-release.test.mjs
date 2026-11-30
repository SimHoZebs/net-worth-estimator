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
const migration = { kind: "Action", ref: "migrate", response: { status: "success", attempts: 1 } };

function successfulFetch({ runs = [exactRun], detail = { data: { ...exactRun, spec: { kind: "Workflow", spec: { type: "sequential", steps: [migration] } } } }, readiness = "ok", calls = [] } = {}) {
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
  assert.match(result.message, /migrate exit 0/);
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

test("rejects unsuccessful run and migrate status", async () => {
  await assert.rejects(
    verifyNorthflankRelease({
      env: baseEnv,
      fetchImpl: successfulFetch({ runs: [{ ...exactRun, status: "failure" }] }),
      sleep: async () => {},
      now: () => 1000,
    }),
    /concluded with status failure/,
  );
  const detail = { data: { ...exactRun, spec: { kind: "Workflow", spec: { type: "sequential", steps: [{ kind: "Action", ref: "migrate", response: { status: "failure" } }] } } } };
  await assert.rejects(
    verifyNorthflankRelease({
      env: baseEnv,
      fetchImpl: successfulFetch({ detail }),
      sleep: async () => {},
      now: () => 1000,
    }),
    /migrate step.*did not succeed/,
  );
});

test("rejects an explicit nonzero migrate exit code", async () => {
  const detail = { data: { ...exactRun, spec: { kind: "Workflow", spec: { type: "sequential", steps: [{ kind: "Action", ref: "migrate", response: { status: "success", data: { exitCode: 1 } } }] } } } };
  await assert.rejects(
    verifyNorthflankRelease({
      env: baseEnv,
      fetchImpl: successfulFetch({ detail }),
      sleep: async () => {},
      now: () => 1000,
    }),
    /migrate step.*did not exit 0/,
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
