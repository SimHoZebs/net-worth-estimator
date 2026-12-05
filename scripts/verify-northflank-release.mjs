#!/usr/bin/env node
// Post-dispatch Northflank verification. Read-only against Northflank and the
// public API; all credentials come from the caller and no token is logged.

import { pathToFileURL } from "node:url";

const DEFAULT_API_URL = "https://api.northflank.com";
const DEFAULT_PROJECT_ID = "net-worth";
const DEFAULT_WORKFLOW_ID = "waypoint-release";
const DEFAULT_READINESS_URL = "https://http--nwe-api--bc5m9smksgps.code.run/readyz";

function positiveInteger(value, name, fallback) {
  if (value === undefined || value === "") return fallback;
  const parsed = Number(value);
  if (!Number.isInteger(parsed) || parsed <= 0) throw new Error(`${name} must be a positive integer`);
  return parsed;
}

async function northflankGet(path, { token, apiUrl, fetchImpl, timeoutMs }) {
  let response;
  try {
    response = await fetchImpl(`${apiUrl}${path}`, {
      method: "GET",
      headers: { Authorization: `Bearer ${token}`, Accept: "application/json" },
      signal: AbortSignal.timeout(timeoutMs),
    });
  } catch (error) {
    throw new Error(`Northflank request failed for ${path}: ${error.message}`);
  }
  if (!response.ok) throw new Error(`Northflank request failed for ${path} (HTTP ${response.status})`);
  try {
    return await response.json();
  } catch {
    throw new Error(`Northflank returned invalid JSON for ${path}`);
  }
}

function findStep(value, ref, seen = new Set()) {
  if (!value || typeof value !== "object" || seen.has(value)) return null;
  seen.add(value);
  if (value.ref === ref && value.kind === "Action") return value;
  for (const child of Object.values(value)) {
    const found = findStep(child, ref, seen);
    if (found) return found;
  }
  return null;
}

function explicitExitCodes(migration) {
  const response = migration?.response ?? {};
  return [
    response.exitCode,
    response.exit_code,
    response.data?.exitCode,
    response.data?.exit_code,
    response.attempts?.exitCode,
    response.attempts?.exit_code,
  ].filter((code) => code !== undefined && code !== null);
}

export async function verifyNorthflankRelease({
  env = process.env,
  fetchImpl = fetch,
  sleep = (milliseconds) => new Promise((resolve) => setTimeout(resolve, milliseconds)),
  now = Date.now,
} = {}) {
  const token = env.NORTHFLANK_API_TOKEN;
  if (!token) {
    throw new Error("Required repository secret NORTHFLANK_API_TOKEN is missing; create a read-only Northflank API token with Project > Workflows > Runs > Read permission");
  }
  const sha = env.RELEASE_SHA;
  if (!/^[a-f0-9]{40}$/.test(sha ?? "")) throw new Error("A full lowercase release SHA is required");
  const dispatchedAt = Date.parse(env.DISPATCHED_AT ?? "");
  if (!Number.isFinite(dispatchedAt)) throw new Error("DISPATCHED_AT must be an ISO-8601 timestamp recorded before dispatch");
  const projectId = env.NORTHFLANK_PROJECT_ID ?? DEFAULT_PROJECT_ID;
  const workflowId = env.NORTHFLANK_WORKFLOW_ID ?? DEFAULT_WORKFLOW_ID;
  const apiUrl = (env.NORTHFLANK_API_URL ?? DEFAULT_API_URL).replace(/\/$/, "");
  const readinessUrl = env.RELEASE_READINESS_URL ?? DEFAULT_READINESS_URL;
  const pollIntervalMs = positiveInteger(env.NORTHFLANK_VERIFY_POLL_MS, "NORTHFLANK_VERIFY_POLL_MS", 5000);
  const timeoutMs = positiveInteger(env.NORTHFLANK_VERIFY_TIMEOUT_MS, "NORTHFLANK_VERIFY_TIMEOUT_MS", 30 * 60 * 1000);
  const runName = `main-${sha.slice(0, 12)}`;
  const runsPath = `/v1/projects/${encodeURIComponent(projectId)}/workflows/${encodeURIComponent(workflowId)}/runs`;
  const startedAt = now();
  const deadline = startedAt + timeoutMs;
  const maxPolls = Math.max(1, Math.ceil(timeoutMs / pollIntervalMs) + 1);
  const apiOptions = { token, apiUrl, fetchImpl, timeoutMs: 15000 };

  let selectedRun = null;
  for (let poll = 0; poll < maxPolls && now() < deadline; poll++) {
    const listed = await northflankGet(`${runsPath}?per_page=100&page=1`, apiOptions);
    const runs = listed?.data?.runs;
    if (!Array.isArray(runs)) throw new Error("Northflank workflow-run listing has no data.runs array");
    selectedRun = runs
      .filter((run) =>
        run?.name === runName &&
        typeof run?.id === "string" &&
        Number.isFinite(Date.parse(run?.createdAt ?? "")) &&
        Date.parse(run.createdAt) >= dispatchedAt,
      )
      .sort((left, right) => Date.parse(right.createdAt) - Date.parse(left.createdAt))[0] ?? null;

    if (selectedRun?.concluded === true) {
      if (selectedRun.status !== "success") {
        throw new Error(`Northflank run ${selectedRun.id} concluded with status ${selectedRun.status}`);
      }
      const detail = await northflankGet(
        `${runsPath}/${encodeURIComponent(selectedRun.id)}`,
        apiOptions,
      );
      const run = detail?.data;
      if (!run) throw new Error(`Northflank returned no run detail for ${selectedRun.id}`);
      const prepared = findStep(run.spec ?? run, "prepare-migration");
      if (!prepared) throw new Error(`Northflank run ${selectedRun.id} has no prepare-migration step`);
      if (prepared.response?.status !== "success") {
        throw new Error(`Northflank prepare-migration step in run ${selectedRun.id} did not succeed`);
      }
      const dispatch = findStep(run.spec ?? run, "migrate");
      if (!dispatch) throw new Error(`Northflank run ${selectedRun.id} has no migrate step`);
      if (dispatch.response?.status !== "success") {
        throw new Error(`Northflank migrate dispatch in run ${selectedRun.id} did not succeed`);
      }
      for (let attempt = 1; attempt <= 10; attempt++) {
        const waited = findStep(run.spec ?? run, `wait-migration-${attempt}`);
        if (!waited) throw new Error(`Northflank run ${selectedRun.id} has no wait-migration-${attempt} step`);
        if (waited.response?.status !== "success") {
          throw new Error(`Northflank wait-migration-${attempt} step in run ${selectedRun.id} did not succeed`);
        }
      }
      const migration = findStep(run.spec ?? run, "await-migration");
      if (!migration) throw new Error(`Northflank run ${selectedRun.id} has no await-migration step`);
      if (migration.response?.status !== "success") {
        throw new Error(`Northflank await-migration step in run ${selectedRun.id} did not succeed`);
      }
      const exitCodes = explicitExitCodes(migration);
      if (exitCodes.some((code) => typeof code !== "number" || !Number.isFinite(code) || code !== 0)) {
        throw new Error(`Northflank await-migration step in run ${selectedRun.id} did not exit 0`);
      }

      // The release can conclude before the API finishes booting. Readiness is
      // still part of the post-dispatch contract and must not be polluted by
      // maintenance or whitespace.
      for (let readinessPoll = 0; readinessPoll < maxPolls && now() < deadline; readinessPoll++) {
        try {
          const response = await fetchImpl(readinessUrl, {
            method: "GET",
            redirect: "error",
            signal: AbortSignal.timeout(10000),
          });
          if (response.ok && await response.text() === "ok") {
            const message = `Northflank run ${selectedRun.id} (${runName}) succeeded; await-migration exit 0 (migrate.sh exited 0 and wrote ok); public readiness exactly ok.`;
            return { run: selectedRun, migration, message };
          }
        } catch {
          // Retry transport/boot errors until the bounded deadline.
        }
        if (now() + pollIntervalMs >= deadline) break;
        await sleep(pollIntervalMs);
      }
      throw new Error(`Public readiness did not return exactly ok before the deadline: ${readinessUrl}`);
    }

    if (now() + pollIntervalMs >= deadline) break;
    await sleep(pollIntervalMs);
  }
  throw new Error(`No concluded exact Northflank run named ${runName} created after dispatch before the deadline`);
}

const isMain = process.argv[1] && import.meta.url === pathToFileURL(process.argv[1]).href;
if (isMain) {
  try {
    const result = await verifyNorthflankRelease();
    console.log(result.message);
  } catch (error) {
    console.error(`verify-northflank-release: ${error.message}`);
    process.exitCode = 1;
  }
}
