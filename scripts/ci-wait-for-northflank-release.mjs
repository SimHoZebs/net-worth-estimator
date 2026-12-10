#!/usr/bin/env node
// Waits until the Northflank release for the exact release SHA has verified,
// so the Vercel frontend deploy never runs ahead of the API it calls.
//
// The Northflank release workflow and this workflow both start on the same
// green Tests run. Northflank waits for pinned images, runs the migration,
// and verifies readiness, which takes minutes longer than a Vercel deploy.
// Deploying the frontend first left a window where the new frontend called
// endpoints the old API did not have yet.
//
// The runs API head_sha cannot identify the released SHA for
// workflow_run-triggered runs: it is the default-branch tip when the run was
// created, so two runs created after a second push both list under the newer
// SHA, and querying the older SHA returns neither. The Northflank workflow
// stamps the payload SHA from the triggering Tests run into its request and
// verify job names, so this script lists recent runs and selects the newest
// one whose job names carry the target SHA.
//
// Reads its context from the caller's env in CLI mode: RELEASE_SHA,
// GH_TOKEN, and GITHUB_REPOSITORY, with optional GITHUB_API_URL and
// NORTHFLANK_POLL_TIMEOUT_MS / NORTHFLANK_POLL_INTERVAL_MS overrides.
import { pathToFileURL } from "node:url";

export const NORTHFLANK_WORKFLOW_FILE = "northflank-release.yml";
export const VERIFY_JOB_NAME = "Verify exact Northflank release";
export const REQUEST_JOB_NAME = "Request Northflank release";
export const GUARD_JOB_NAME = "Code change guard";
export const DEFAULT_TIMEOUT_MS = 25 * 60 * 1000;
export const DEFAULT_INTERVAL_MS = 30 * 1000;
export const RATE_LIMIT_BASE_MS = 120 * 1000;
export const MAX_BACKOFF_MS = 5 * 60 * 1000;
export const FETCH_TIMEOUT_MS = 30 * 1000;

export function parseRetryAfter(value, nowMs = Date.now()) {
  if (value == null || String(value).trim() === "") return null;
  const seconds = Number(value);
  if (Number.isFinite(seconds)) return Math.max(0, seconds * 1000);
  const dateMs = Date.parse(value);
  if (Number.isFinite(dateMs)) return Math.max(0, dateMs - nowMs);
  return null;
}

// Delay before the next poll after a 403/429. The first backoff is 120
// seconds, per the repo guidance for secondary rate limits, and it doubles on
// each consecutive rate-limited response up to MAX_BACKOFF_MS. A Retry-After
// value is honoured when it asks for longer. The caller counts consecutive
// limits across both the runs and jobs endpoints.
export function rateLimitDelayMs({
  retryAfterMs = null,
  consecutiveRateLimits = 1,
  intervalMs = DEFAULT_INTERVAL_MS,
} = {}) {
  const baseMs = Math.max(RATE_LIMIT_BASE_MS, intervalMs);
  const exponent = Math.max(0, consecutiveRateLimits - 1);
  const exponential = Math.min(MAX_BACKOFF_MS, baseMs * 2 ** exponent);
  if (retryAfterMs == null) return exponential;
  return Math.max(exponential, retryAfterMs);
}

export function releaseShaFromJobName(job) {
  const match = /([a-f0-9]{40})\s*$/.exec(job?.name ?? "");
  return match?.[1] ?? null;
}

function jobNamed(jobs, name) {
  const list = jobs ?? [];
  // Jobs from a reusable workflow such as the shared code guard may carry a
  // caller prefix in the API name, and the request and verify jobs carry the
  // release SHA after their base name, so accept exact, suffixed, and
  // prefixed forms.
  return (
    list.find(
      (job) =>
        typeof job?.name === "string" &&
        (job.name === name ||
          job.name.startsWith(`${name} `) ||
          job.name.startsWith(`${name}/`) ||
          job.name.endsWith(` / ${name}`) ||
          job.name.endsWith(`/${name}`)),
    ) ?? null
  );
}

function shaBearingJob(jobs, sha) {
  return (
    (jobs ?? []).find(
      (job) =>
        releaseShaFromJobName(job) === sha &&
        (jobNamed([job], VERIFY_JOB_NAME) || jobNamed([job], REQUEST_JOB_NAME)),
    ) ?? null
  );
}

export function runCarriesReleaseSha(jobs, sha) {
  return shaBearingJob(jobs, sha) != null;
}

// Entries are {run, jobs} pairs. The newest entry whose request or verify
// job name carries sha wins. The API head_sha is never consulted.
export function selectTargetRun(entries, sha) {
  const sorted = [...(entries ?? [])].sort((a, b) => (b?.run?.id ?? 0) - (a?.run?.id ?? 0));
  return sorted.find((entry) => runCarriesReleaseSha(entry?.jobs, sha)) ?? null;
}

// Decides what a completed or still-running Northflank run means for the
// frontend deploy. Deploy is allowed only when the verify job succeeded for
// this SHA, or when the run was legitimately not needed because the shared
// code guard ran and skipped the release as documentation-only. The only
// fail-fast outcome is the verify job itself failing, and the caller only
// evaluates the newest run carrying this SHA, so no newer run exists then.
// Guard-stage and request-stage failures wait: an operator re-dispatch or a
// duplicate automatic run can still satisfy the wait before the timeout.
export function evaluateNorthflankRun(run, jobs = [], sha = null) {
  if (!run) return { action: "wait", reason: "no Northflank release run for this SHA yet" };
  if (run.status !== "completed") {
    return { action: "wait", reason: `Northflank run ${run.id} is ${run.status ?? "not started"}` };
  }
  const verify = jobNamed(jobs, VERIFY_JOB_NAME);
  const request = jobNamed(jobs, REQUEST_JOB_NAME);
  const guard = jobNamed(jobs, GUARD_JOB_NAME);
  if (sha && !runCarriesReleaseSha(jobs, sha)) {
    return {
      action: "wait",
      reason: `jobs of Northflank run ${run.id} do not carry release SHA ${sha}`,
    };
  }
  if (verify?.conclusion === "success" && run.conclusion === "success") {
    return { action: "deploy", reason: "the Northflank release verified for this SHA" };
  }
  // Documentation-only detection pins this assumption about
  // northflank-release.yml: request-release runs only when the code guard
  // outputs code=true, and verify-release runs only after request-release.
  // A successful guard with both downstream jobs skipped therefore means the
  // guard output code=false. A guard failure reports conclusion failure, so
  // it cannot pass this check and falls through to waiting below.
  const docsOnlySkip =
    verify?.conclusion === "skipped" &&
    request?.conclusion === "skipped" &&
    guard?.conclusion === "success" &&
    (run.conclusion === "success" || run.conclusion === "skipped");
  if (docsOnlySkip) {
    return {
      action: "deploy",
      reason: "the Northflank release was skipped as documentation-only, so no API change is needed",
    };
  }
  if (verify?.conclusion === "failure") {
    return {
      action: "fail",
      reason: `Northflank run ${run.id} failed at "${VERIFY_JOB_NAME}"`,
    };
  }
  return {
    action: "wait",
    reason:
      `Northflank run ${run.id} concluded ${run.conclusion ?? "unknown"} before verification ` +
      `(guard: ${guard?.conclusion ?? "missing"}, request: ${request?.conclusion ?? "missing"}, ` +
      `verify: ${verify?.conclusion ?? "missing"})`,
  };
}

function retryAfterMsOf(response, nowImpl) {
  const header = response?.headers?.get?.("retry-after") ?? response?.headers?.get?.("Retry-After");
  return parseRetryAfter(header, nowImpl());
}

export async function waitForNorthflankRelease({
  sha,
  repository,
  token,
  apiUrl = "https://api.github.com",
  fetchImpl = fetch,
  sleepImpl = (ms) => new Promise((resolve) => setTimeout(resolve, ms)),
  nowImpl = Date.now,
  timeoutMs = DEFAULT_TIMEOUT_MS,
  intervalMs = DEFAULT_INTERVAL_MS,
  log = console.log,
} = {}) {
  if (!/^[a-f0-9]{40}$/.test(sha || "")) throw new Error("A full release SHA is required");
  if (!repository) throw new Error("GITHUB_REPOSITORY is required");
  if (!token) throw new Error("GH_TOKEN is required");
  if (!Number.isFinite(timeoutMs) || timeoutMs < 0) throw new Error("Northflank poll timeout must be non-negative");
  if (!Number.isFinite(intervalMs) || intervalMs <= 0) throw new Error("Northflank poll interval must be positive");

  const headers = {
    Authorization: `Bearer ${token}`,
    Accept: "application/vnd.github+json",
  };
  const api = String(apiUrl).replace(/\/+$/, "");
  // No head_sha filter: for workflow_run runs the API head_sha is the
  // default-branch tip at run creation, not the payload SHA. Recent runs are
  // matched by the SHA in their job names instead.
  const runsUrl = `${api}/repos/${repository}/actions/workflows/${NORTHFLANK_WORKFLOW_FILE}/runs?${new URLSearchParams({ per_page: "20" })}`;
  const deadline = nowImpl() + timeoutMs;
  let consecutiveRateLimits = 0;
  let lastReason = "no Northflank release run for this SHA yet";
  // Completed runs never change, and a run proven to carry another SHA never
  // will, so their jobs are fetched once per wait.
  const jobsByRunId = new Map();
  const runsWithoutTargetSha = new Set();

  const handleHttpFailure = (what, response) => {
    const status = response?.status ?? 0;
    if (status === 403 || status === 429) {
      consecutiveRateLimits += 1;
      const delayMs = rateLimitDelayMs({
        retryAfterMs: retryAfterMsOf(response, nowImpl),
        consecutiveRateLimits,
        intervalMs,
      });
      log(`${what} was rate limited (HTTP ${status}); backing off for ${Math.round(delayMs / 1000)}s.`);
      return { action: "wait", reason: `${what} was rate limited (HTTP ${status})`, delayMs };
    }
    if (status >= 500 || status === 0) {
      log(`${what} failed (HTTP ${status}); retrying on the next poll.`);
      return { action: "wait", reason: `${what} failed (HTTP ${status})`, delayMs: intervalMs };
    }
    throw new Error(`Cannot read ${what} (HTTP ${status})`);
  };

  const fetchJson = async (url, what) => {
    const response = await fetchImpl(url, {
      headers,
      signal: AbortSignal.timeout(FETCH_TIMEOUT_MS),
    });
    if (!response.ok) return { handled: handleHttpFailure(what, response) };
    return { body: await response.json() };
  };

  for (;;) {
    let decision = null;
    let delayMs = intervalMs;
    try {
      const runsResult = await fetchJson(runsUrl, "Northflank release runs");
      if (runsResult.handled) {
        decision = runsResult.handled;
        delayMs = runsResult.handled.delayMs;
      } else {
        let readOk = true;
        const runs = [...(runsResult.body.workflow_runs ?? [])].sort(
          (a, b) => (b?.id ?? 0) - (a?.id ?? 0),
        );
        for (const run of runs) {
          if (run?.id == null || runsWithoutTargetSha.has(run.id)) continue;
          // A re-run keeps the run id and bumps run_attempt, so cache per attempt;
          // otherwise a re-run during the wait would keep reading attempt one.
          const cacheKey = `${run.id}:${run.run_attempt ?? 1}`;
          let jobs = jobsByRunId.get(cacheKey);
          if (!jobs) {
            const jobsUrl = `${api}/repos/${repository}/actions/runs/${run.id}/jobs?per_page=100`;
            const jobsResult = await fetchJson(jobsUrl, `jobs of Northflank run ${run.id}`);
            if (jobsResult.handled) {
              decision = jobsResult.handled;
              delayMs = jobsResult.handled.delayMs;
              readOk = false;
              break;
            }
            jobs = jobsResult.body.jobs ?? [];
            if (run.status === "completed") jobsByRunId.set(cacheKey, jobs);
            if (!runCarriesReleaseSha(jobs, sha)) {
              const proofOfOtherSha = jobs.some(
                (job) =>
                  releaseShaFromJobName(job) &&
                  (jobNamed([job], VERIFY_JOB_NAME) || jobNamed([job], REQUEST_JOB_NAME)),
              );
              if (run.status === "completed" || proofOfOtherSha) runsWithoutTargetSha.add(run.id);
              continue;
            }
          } else if (!runCarriesReleaseSha(jobs, sha)) {
            continue;
          }
          decision = evaluateNorthflankRun(run, jobs, sha);
          break;
        }
        if (!decision) decision = evaluateNorthflankRun(null, []);
        // Only a fully read poll resets the shared rate-limit counter, so a
        // success from one endpoint does not erase a limit from the other.
        if (readOk) consecutiveRateLimits = 0;
      }
    } catch (error) {
      if (/^Cannot read /.test(error?.message ?? "")) throw error;
      log(`Reading the Northflank release failed (${error?.message ?? "unknown error"}); retrying on the next poll.`);
      decision = { action: "wait", reason: `reading the Northflank release failed: ${error?.message ?? "unknown error"}` };
    }

    if (decision?.action === "deploy") {
      log(`Deploying the frontend for ${sha} because ${decision.reason}.`);
      return decision;
    }
    if (decision?.action === "fail") {
      throw new Error(
        `Refusing to deploy the frontend for ${sha}: ${decision.reason}. ` +
          `Production keeps the previous frontend, which is safe against the current API. ` +
          `If no Northflank run is in progress, dispatch "Request Northflank release", wait for it to verify, then re-run this workflow.`,
      );
    }
    lastReason = decision?.reason ?? lastReason;
    const remainingMs = deadline - nowImpl();
    if (remainingMs <= 0) break;
    await sleepImpl(Math.min(delayMs, remainingMs));
  }

  const waitSeconds = Math.round(timeoutMs / 1000);
  const waited =
    waitSeconds >= 60
      ? `${Math.round(waitSeconds / 60)} minute${Math.round(waitSeconds / 60) === 1 ? "" : "s"}`
      : `${waitSeconds} second${waitSeconds === 1 ? "" : "s"}`;
  throw new Error(
    `Timed out after ${waited} waiting for the Northflank release for ${sha} to verify ` +
      `(last state: ${lastReason}). Production keeps the previous frontend, which is safe against the current API. ` +
      `If no Northflank run for this SHA is in progress, dispatch "Request Northflank release", wait for it to verify, then re-run this workflow.`,
  );
}

export function pollTimingFromEnv(env) {
  const parse = (name, fallback) => {
    const raw = env?.[name];
    if (raw == null || raw === "") return fallback;
    const value = Number(raw);
    if (!Number.isFinite(value) || value < 0) throw new Error(`${name} must be a non-negative number`);
    return value;
  };
  return {
    timeoutMs: parse("NORTHFLANK_POLL_TIMEOUT_MS", DEFAULT_TIMEOUT_MS),
    intervalMs: parse("NORTHFLANK_POLL_INTERVAL_MS", DEFAULT_INTERVAL_MS),
  };
}

if (process.argv[1] && import.meta.url === pathToFileURL(process.argv[1]).href) {
  await waitForNorthflankRelease({
    sha: process.env.RELEASE_SHA,
    repository: process.env.GITHUB_REPOSITORY,
    token: process.env.GH_TOKEN,
    apiUrl: process.env.GITHUB_API_URL ?? "https://api.github.com",
    ...pollTimingFromEnv(process.env),
  });
}
