import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import test from "node:test";
import {
  evaluateNorthflankRun,
  parseRetryAfter,
  pollTimingFromEnv,
  rateLimitDelayMs,
  selectTargetRun,
  waitForNorthflankRelease,
} from "./ci-wait-for-northflank-release.mjs";

const sha = "a".repeat(40);
const repository = "owner/repo";
// For workflow_run runs the API head_sha is the default-branch tip at run
// creation, so fixtures deliberately point it away from the target SHA.
const apiTipSha = "9".repeat(40);

const job = (name, conclusion, status = "completed") => ({ name, status, conclusion });
const guardSuccess = job("Code change guard", "success");
const requestJob = (value, conclusion = "success", status = "completed") =>
  job(`Request Northflank release ${value}`, conclusion, status);
const verifyJob = (value, conclusion = "success", status = "completed") =>
  job(`Verify exact Northflank release ${value}`, conclusion, status);
const verifiedJobsFor = (value) => [guardSuccess, requestJob(value), verifyJob(value)];
const verifiedJobs = verifiedJobsFor(sha);

function run(overrides = {}) {
  return {
    id: 42,
    status: "completed",
    conclusion: "success",
    head_sha: apiTipSha,
    head_branch: "main",
    ...overrides,
  };
}

function response(body, { status = 200, headers = {} } = {}) {
  return {
    ok: status >= 200 && status < 300,
    status,
    headers: {
      get: (name) => headers[name.toLowerCase()] ?? null,
    },
    json: async () => body,
  };
}

const runsResponse = (runs) => response({ workflow_runs: runs });
const jobsResponse = (jobs) => response({ jobs });

// Serves queued runs-list replies in order (the last one repeats) and jobs
// replies: a fixed job list, or a function of the jobs URL for per-run
// replies. Records every call so tests can pin the endpoints used.
function stubFetch({ runsQueue, jobs = verifiedJobs }) {
  const calls = [];
  let runsCalls = 0;
  const fetchImpl = async (url, options) => {
    calls.push({ url: String(url), options });
    if (String(url).includes("/actions/workflows/northflank-release.yml/runs")) {
      const reply = runsQueue[Math.min(runsCalls, runsQueue.length - 1)];
      runsCalls += 1;
      return typeof reply === "function" ? reply() : reply;
    }
    if (/\/actions\/runs\/\d+\/jobs/.test(String(url))) {
      return typeof jobs === "function" ? jobs(String(url)) : jobsResponse(jobs);
    }
    assert.fail(`unexpected fetch: ${url}`);
  };
  return { fetchImpl, calls, runsCalls: () => runsCalls };
}

function fakeClock() {
  let now = 0;
  const sleeps = [];
  return {
    sleeps,
    nowImpl: () => now,
    sleepImpl: async (ms) => {
      sleeps.push(ms);
      now += ms;
    },
  };
}

function waitOptions(overrides = {}) {
  const clock = fakeClock();
  return {
    clock,
    options: {
      sha,
      repository,
      token: "fixture-token",
      apiUrl: "https://api.github.test",
      timeoutMs: 10 * 60 * 1000,
      intervalMs: 1000,
      nowImpl: clock.nowImpl,
      sleepImpl: clock.sleepImpl,
      log: () => {},
      ...overrides,
    },
  };
}

test("decision deploys only after verification or a docs-only skip and fails fast only on verify failure", () => {
  assert.equal(evaluateNorthflankRun(run(), verifiedJobs, sha).action, "deploy");

  const docsOnly = evaluateNorthflankRun(
    run(),
    [guardSuccess, requestJob(sha, "skipped"), verifyJob(sha, "skipped")],
    sha,
  );
  assert.equal(docsOnly.action, "deploy");
  assert.match(docsOnly.reason, /documentation-only/);

  const failedVerify = evaluateNorthflankRun(
    run({ conclusion: "failure" }),
    [guardSuccess, requestJob(sha), verifyJob(sha, "failure")],
    sha,
  );
  assert.equal(failedVerify.action, "fail");
  assert.match(failedVerify.reason, /Verify exact Northflank release/);

  // Early-stage failures wait instead of failing fast, so a re-dispatch can
  // still satisfy the wait. A skipped verify after a failed request waits.
  const failedRequest = evaluateNorthflankRun(
    run({ conclusion: "failure" }),
    [guardSuccess, requestJob(sha, "failure"), verifyJob(sha, "skipped")],
    sha,
  );
  assert.equal(failedRequest.action, "wait");
  assert.match(failedRequest.reason, /before verification/);

  const failedGuard = evaluateNorthflankRun(
    run({ conclusion: "failure" }),
    [job("Code change guard", "failure"), requestJob(sha, "skipped"), verifyJob(sha, "skipped")],
    sha,
  );
  assert.equal(failedGuard.action, "wait");

  // The reusable guard job may arrive with a caller-prefixed API name.
  const prefixedGuard = evaluateNorthflankRun(
    run(),
    [job("code-guard / Code change guard", "success"), requestJob(sha, "skipped"), verifyJob(sha, "skipped")],
    sha,
  );
  assert.equal(prefixedGuard.action, "deploy");

  // A skipped guard never proved docs-only, so it must not deploy.
  const skippedGuard = evaluateNorthflankRun(
    run(),
    [job("Code change guard", "skipped"), requestJob(sha, "skipped"), verifyJob(sha, "skipped")],
    sha,
  );
  assert.equal(skippedGuard.action, "wait");

  // Jobs carrying a different SHA never satisfy this SHA.
  const otherSha = "b".repeat(40);
  const wrongSha = evaluateNorthflankRun(run(), verifiedJobsFor(otherSha), sha);
  assert.equal(wrongSha.action, "wait");
  assert.match(wrongSha.reason, /do not carry release SHA/);

  assert.equal(evaluateNorthflankRun(run({ conclusion: "cancelled" }), [], sha).action, "wait");
  assert.equal(evaluateNorthflankRun(run({ status: "in_progress", conclusion: null }), [], sha).action, "wait");
  assert.equal(evaluateNorthflankRun(run({ status: "queued", conclusion: null }), []).action, "wait");
  assert.equal(evaluateNorthflankRun(null, []).action, "wait");
});

test("target run is the newest entry whose job names carry the SHA", () => {
  const entry = (value) => ({ run: value, jobs: verifiedJobsFor(sha) });
  const older = entry(run({ id: 7 }));
  const newer = entry(run({ id: 9, status: "in_progress", conclusion: null }));
  const otherSha = "b".repeat(40);
  const otherEntry = { run: run({ id: 99 }), jobs: verifiedJobsFor(otherSha) };
  assert.equal(selectTargetRun([otherEntry, older, newer], sha).run.id, 9);
  assert.equal(selectTargetRun([otherEntry, older, newer], otherSha).run.id, 99);
  assert.equal(selectTargetRun([otherEntry], sha), null);
  assert.equal(selectTargetRun([], sha), null);
});

test("rate-limit delay starts at 120s, honours Retry-After, and backs off exponentially", () => {
  assert.equal(rateLimitDelayMs({ intervalMs: 1000, consecutiveRateLimits: 1 }), 120 * 1000);
  assert.equal(rateLimitDelayMs({ intervalMs: 1000, consecutiveRateLimits: 2 }), 240 * 1000);
  assert.equal(rateLimitDelayMs({ intervalMs: 1000, consecutiveRateLimits: 3 }), 5 * 60 * 1000);
  assert.equal(rateLimitDelayMs({ intervalMs: 1000, consecutiveRateLimits: 30 }), 5 * 60 * 1000);
  assert.equal(rateLimitDelayMs({ intervalMs: 1000, consecutiveRateLimits: 1, retryAfterMs: 400 * 1000 }), 400 * 1000);
  assert.equal(rateLimitDelayMs({ intervalMs: 1000, consecutiveRateLimits: 1, retryAfterMs: 9000 }), 120 * 1000);
  assert.equal(rateLimitDelayMs({ intervalMs: 10 * 60 * 1000, consecutiveRateLimits: 1 }), 5 * 60 * 1000);

  assert.equal(parseRetryAfter("90", 0), 90000);
  assert.equal(parseRetryAfter("", 0), null);
  assert.equal(parseRetryAfter(null, 0), null);
  assert.equal(parseRetryAfter("not a date", 0), null);
  const now = Date.parse("2026-12-10T08:00:00Z");
  assert.equal(parseRetryAfter("Thu, 10 Dec 2026 08:01:30 GMT", now), 90000);
  assert.equal(parseRetryAfter("Thu, 10 Dec 2026 07:59:00 GMT", now), 0);
});

test("poll timing env overrides are parsed and validated", () => {
  assert.deepEqual(pollTimingFromEnv({}), { timeoutMs: 25 * 60 * 1000, intervalMs: 30 * 1000 });
  assert.deepEqual(
    pollTimingFromEnv({ NORTHFLANK_POLL_TIMEOUT_MS: "60000", NORTHFLANK_POLL_INTERVAL_MS: "5000" }),
    { timeoutMs: 60000, intervalMs: 5000 },
  );
  assert.throws(() => pollTimingFromEnv({ NORTHFLANK_POLL_INTERVAL_MS: "soon" }), /must be a non-negative number/);
});

test("wait returns at once when the Northflank release already verified", async () => {
  const { fetchImpl, calls } = stubFetch({ runsQueue: [runsResponse([run()])] });
  const { clock, options } = waitOptions({ fetchImpl });
  const decision = await waitForNorthflankRelease(options);
  assert.equal(decision.action, "deploy");
  assert.deepEqual(clock.sleeps, []);
  assert.match(calls[0].url, /actions\/workflows\/northflank-release\.yml\/runs\?/);
  const runsQuery = new URL(calls[0].url);
  assert.equal(runsQuery.searchParams.get("head_sha"), null);
  assert.equal(runsQuery.searchParams.get("per_page"), "20");
  assert.ok(calls[0].options.signal instanceof AbortSignal, "fetch carries a timeout signal");
  assert.match(calls[1].url, /actions\/runs\/42\/jobs/);
});

test("live pair: two runs under one API head_sha, each wait finds only its own SHA", async () => {
  // Modelled on 2026-12-10: 0ffd099f landed, then 7ad4ea45 landed during its
  // Tests run. Both Northflank runs listed under API head_sha=7ad4ea45; the
  // older run verified its own SHA (0ffd) and the newer released 7ad4.
  const shaOld = `0ffd099f778e${"0".repeat(28)}`;
  const shaNew = `7ad4ea45${"1".repeat(32)}`;
  const oldRunId = 48484245897;
  const newRunId = 48484734387;
  const oldRun = run({ id: oldRunId, head_sha: shaNew });
  const newRunning = run({ id: newRunId, head_sha: shaNew, status: "in_progress", conclusion: null });
  const newDone = run({ id: newRunId, head_sha: shaNew });
  const oldJobs = [guardSuccess, requestJob(shaOld), verifyJob(shaOld)];
  const newRunningJobs = [
    guardSuccess,
    requestJob(shaNew),
    verifyJob(shaNew, null, "in_progress"),
  ];

  const jobsByRun = (url) => {
    if (url.includes(`/${oldRunId}/`)) return jobsResponse(oldJobs);
    if (url.includes(`/${newRunId}/`)) return jobsResponse(newRunningJobs);
    assert.fail(`unexpected jobs fetch: ${url}`);
  };

  // The older SHA wait skips the newer in-progress run and finds its own.
  {
    const { fetchImpl } = stubFetch({
      runsQueue: [runsResponse([newRunning, oldRun])],
      jobs: jobsByRun,
    });
    const { clock, options } = waitOptions({ fetchImpl, sha: shaOld });
    const decision = await waitForNorthflankRelease(options);
    assert.equal(decision.action, "deploy");
    assert.deepEqual(clock.sleeps, []);
  }

  // The newer SHA wait never accepts the older verified run: it waits for
  // its own run to finish, then deploys.
  {
    let newJobsCalls = 0;
    const newJobsReplies = [jobsResponse(newRunningJobs), jobsResponse(verifiedJobsFor(shaNew))];
    const { fetchImpl } = stubFetch({
      runsQueue: [runsResponse([newRunning, oldRun]), runsResponse([newDone, oldRun])],
      jobs: (url) => {
        if (url.includes(`/${oldRunId}/`)) return jobsResponse(oldJobs);
        const reply = newJobsReplies[Math.min(newJobsCalls, newJobsReplies.length - 1)];
        newJobsCalls += 1;
        return reply;
      },
    });
    const { clock, options } = waitOptions({ fetchImpl, sha: shaNew });
    const decision = await waitForNorthflankRelease(options);
    assert.equal(decision.action, "deploy");
    assert.deepEqual(clock.sleeps, [1000]);
  }
});

test("wait polls through a missing then running release until it verifies", async () => {
  const { fetchImpl } = stubFetch({
    runsQueue: [
      runsResponse([]),
      runsResponse([run({ status: "in_progress", conclusion: null })]),
      runsResponse([run()]),
    ],
  });
  const { clock, options } = waitOptions({ fetchImpl });
  const decision = await waitForNorthflankRelease(options);
  assert.equal(decision.action, "deploy");
  assert.deepEqual(clock.sleeps, [1000, 1000]);
});

test("wait deploys after a docs-only skipped Northflank run", async () => {
  const { fetchImpl } = stubFetch({
    runsQueue: [runsResponse([run()])],
    jobs: [guardSuccess, requestJob(sha, "skipped"), verifyJob(sha, "skipped")],
  });
  const { options } = waitOptions({ fetchImpl });
  const decision = await waitForNorthflankRelease(options);
  assert.match(decision.reason, /documentation-only/);
});

test("wait keeps waiting after a transient guard failure until a re-dispatch verifies", async () => {
  const failedRun = run({ id: 50, conclusion: "failure" });
  const retryRun = run({ id: 51 });
  const { fetchImpl } = stubFetch({
    runsQueue: [runsResponse([failedRun]), runsResponse([retryRun, failedRun])],
    jobs: (url) =>
      url.includes("/50/")
        ? jobsResponse([
            job("Code change guard", "failure"),
            requestJob(sha, "skipped"),
            verifyJob(sha, "skipped"),
          ])
        : jobsResponse(verifiedJobs),
  });
  const { clock, options } = waitOptions({ fetchImpl });
  const decision = await waitForNorthflankRelease(options);
  assert.equal(decision.action, "deploy");
  assert.deepEqual(clock.sleeps, [1000]);
});

test("wait reads a re-run attempt of the same run instead of its cached first attempt", async () => {
  // An operator re-runs the failed Northflank run: same run id, run_attempt 2.
  const firstAttempt = run({ id: 60, run_attempt: 1, conclusion: "failure" });
  const secondAttempt = run({ id: 60, run_attempt: 2 });
  let jobsCalls = 0;
  const { fetchImpl } = stubFetch({
    runsQueue: [runsResponse([firstAttempt]), runsResponse([secondAttempt])],
    jobs: () => {
      jobsCalls += 1;
      return jobsCalls === 1
        ? jobsResponse([
            job("Code change guard", "failure"),
            requestJob(sha, "skipped"),
            verifyJob(sha, "skipped"),
          ])
        : jobsResponse(verifiedJobs);
    },
  });
  const { clock, options } = waitOptions({ fetchImpl });
  const decision = await waitForNorthflankRelease(options);
  assert.equal(decision.action, "deploy");
  assert.equal(jobsCalls, 2);
  assert.deepEqual(clock.sleeps, [1000]);
});

test("wait does not fail fast on an older verify failure when a newer run exists", async () => {
  const failedRun = run({ id: 60, conclusion: "failure" });
  const runningRun = run({ id: 61, status: "in_progress", conclusion: null });
  const doneRun = run({ id: 61 });
  let retryJobsCalls = 0;
  const retryJobsReplies = [
    jobsResponse([guardSuccess, requestJob(sha), verifyJob(sha, null, "in_progress")]),
    jobsResponse(verifiedJobs),
  ];
  const { fetchImpl } = stubFetch({
    runsQueue: [runsResponse([runningRun, failedRun]), runsResponse([doneRun, failedRun])],
    jobs: (url) => {
      if (url.includes("/60/")) {
        return jobsResponse([guardSuccess, requestJob(sha), verifyJob(sha, "failure")]);
      }
      const reply = retryJobsReplies[Math.min(retryJobsCalls, retryJobsReplies.length - 1)];
      retryJobsCalls += 1;
      return reply;
    },
  });
  const { clock, options } = waitOptions({ fetchImpl });
  const decision = await waitForNorthflankRelease(options);
  assert.equal(decision.action, "deploy");
  assert.deepEqual(clock.sleeps, [1000]);
});

test("wait fails the deploy when the newest Northflank run fails verification", async () => {
  const { fetchImpl } = stubFetch({
    runsQueue: [runsResponse([run({ conclusion: "failure" })])],
    jobs: [guardSuccess, requestJob(sha), verifyJob(sha, "failure")],
  });
  const { clock, options } = waitOptions({ fetchImpl });
  await assert.rejects(waitForNorthflankRelease(options), (error) => {
    assert.match(error.message, /Refusing to deploy the frontend/);
    assert.match(error.message, /previous frontend, which is safe/);
    assert.match(error.message, /If no Northflank run is in progress, dispatch "Request Northflank release", wait for it to verify, then re-run this workflow/);
    return true;
  });
  assert.deepEqual(clock.sleeps, []);
});

test("wait times out without deploying when no release appears", async () => {
  const { fetchImpl, runsCalls } = stubFetch({ runsQueue: [runsResponse([])] });
  const { clock, options } = waitOptions({ fetchImpl, timeoutMs: 1000, intervalMs: 400 });
  await assert.rejects(waitForNorthflankRelease(options), (error) => {
    assert.match(error.message, /Timed out after 1 second waiting/);
    assert.match(error.message, /previous frontend, which is safe/);
    assert.match(error.message, /If no Northflank run for this SHA is in progress, dispatch "Request Northflank release", wait for it to verify/);
    return true;
  });
  // Polls at 0, 400, 800, and once more at the deadline, then gives up.
  assert.deepEqual(clock.sleeps, [400, 400, 200]);
  assert.equal(runsCalls(), 4);
});

test("wait backs off on 403/429 and honours a longer Retry-After, then deploys", async () => {
  const { fetchImpl } = stubFetch({
    runsQueue: [
      response({}, { status: 403, headers: { "retry-after": "90" } }),
      response({}, { status: 429 }),
      runsResponse([run()]),
    ],
  });
  const { clock, options } = waitOptions({ fetchImpl, intervalMs: 1000 });
  const decision = await waitForNorthflankRelease(options);
  assert.equal(decision.action, "deploy");
  // First backoff is the 120s floor (Retry-After asked for only 90s), the
  // second consecutive limit doubles it.
  assert.deepEqual(clock.sleeps, [120 * 1000, 240 * 1000]);
});

test("rate limits count consecutively across the runs and jobs endpoints", async () => {
  let jobsCalls = 0;
  const jobsReplies = [
    response({}, { status: 403 }),
    response({}, { status: 429 }),
    jobsResponse(verifiedJobs),
  ];
  const { fetchImpl } = stubFetch({
    runsQueue: [runsResponse([run()])],
    jobs: () => {
      const reply = jobsReplies[Math.min(jobsCalls, jobsReplies.length - 1)];
      jobsCalls += 1;
      return reply;
    },
  });
  const { clock, options } = waitOptions({ fetchImpl, intervalMs: 1000 });
  const decision = await waitForNorthflankRelease(options);
  assert.equal(decision.action, "deploy");
  // The successful runs read between the two limited jobs reads does not
  // reset the counter, so the second backoff doubles the first.
  assert.deepEqual(clock.sleeps, [120 * 1000, 240 * 1000]);
});

test("wait retries transient 5xx and network failures on the next poll", async () => {
  const { fetchImpl } = stubFetch({
    runsQueue: [
      response({}, { status: 502 }),
      () => {
        throw new Error("socket hang up");
      },
      runsResponse([run()]),
    ],
  });
  const { clock, options } = waitOptions({ fetchImpl });
  const decision = await waitForNorthflankRelease(options);
  assert.equal(decision.action, "deploy");
  assert.deepEqual(clock.sleeps, [1000, 1000]);
});

test("wait fails at once on a non-retryable API error and on a bad SHA", async () => {
  const { fetchImpl } = stubFetch({ runsQueue: [response({}, { status: 401 })] });
  const { clock, options } = waitOptions({ fetchImpl });
  await assert.rejects(waitForNorthflankRelease(options), /Cannot read Northflank release runs \(HTTP 401\)/);
  assert.deepEqual(clock.sleeps, []);

  await assert.rejects(waitForNorthflankRelease({ ...options, sha: "abc" }), /A full release SHA is required/);
});

test("Vercel workflow waits for Northflank inside the deploy job before deploying", () => {
  const workflow = readFileSync(new URL("../.github/workflows/vercel-release.yml", import.meta.url), "utf8");
  const northflank = readFileSync(new URL("../.github/workflows/northflank-release.yml", import.meta.url), "utf8");
  assert.match(workflow, /actions: read/);
  assert.match(workflow, /node scripts\/ci-wait-for-northflank-release\.mjs/);
  assert.match(workflow, /GH_TOKEN: \$\{\{ github\.token \}\}/);
  assert.ok(
    workflow.indexOf("ci-wait-for-northflank-release.mjs") <
      workflow.indexOf("Deploy the tested commit to production"),
    "the wait step must run before the Vercel deploy step",
  );
  // The wait step takes the payload SHA from the triggering Tests run, never
  // an API head_sha.
  const waitStep = workflow.slice(
    workflow.indexOf("name: Wait for the verified Northflank release"),
    workflow.indexOf("actions/setup-node@"),
  );
  assert.match(waitStep, /github\.event\.workflow_run\.head_sha/);
  assert.match(waitStep, /ci-wait-for-northflank-release\.mjs/);
  // Both Northflank jobs that identify a run carry the payload SHA.
  const shaExpression =
    /github\.event_name == 'workflow_run' && github\.event\.workflow_run\.head_sha \|\| github\.sha/;
  assert.match(northflank, new RegExp(`name: Request Northflank release \\$\\{\\{ ${shaExpression.source} \\}\\}`));
  assert.match(northflank, new RegExp(`name: Verify exact Northflank release \\$\\{\\{ ${shaExpression.source} \\}\\}`));
});
