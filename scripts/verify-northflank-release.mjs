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

function findStep(value, ref, seen = new Set(), kinds = null) {
  if (!value || typeof value !== "object" || seen.has(value)) return null;
  seen.add(value);
  if (value.ref === ref && (!kinds || kinds.includes(value.kind))) return value;
  for (const child of Object.values(value)) {
    const found = findStep(child, ref, seen, kinds);
    if (found) return found;
  }
  return null;
}

// Action steps (the migration chain) match by Action kind; Release steps
// carry no Action kind, so image deploys match by ref alone.
const findActionStep = (value, ref) => findStep(value, ref, new Set(), ["Action"]);
const findAnyStep = (value, ref) => findStep(value, ref);

function requireStepSuccess(runDetail, runId, ref, label, finder = findAnyStep) {
  const step = finder(runDetail, ref);
  if (!step) throw new Error(`Northflank run ${runId} has no ${label} step`);
  if (step.response?.status !== "success") {
    throw new Error(`Northflank ${label} step in run ${runId} did not succeed`);
  }
  return step;
}

function collectSteps(value, out = [], seen = new Set()) {
  if (!value || typeof value !== "object" || seen.has(value)) return out;
  seen.add(value);
  if (typeof value.ref === "string") out.push(value);
  for (const child of Object.values(value)) collectSteps(child, out, seen);
  return out;
}

// The wait-migration chain length belongs to the run definition, not to
// this verifier: derive the expected steps from the run detail by prefix,
// sorted numerically, and require them contiguous from 1. Only Action
// steps count (a Release step reusing the ref is not a wait), and
// numbering starts at 1, so wait-migration-0 never satisfies the chain.
// Adding wait-migration-11 to the workflow therefore extends the
// contract instead of silently accepting a run whose eleventh step
// never ran.
function requireWaitMigrationSteps(runDetail, runId) {
  const waits = new Map();
  for (const step of collectSteps(runDetail)) {
    if (step.kind !== "Action") continue;
    const match = /^wait-migration-(\d+)$/.exec(step.ref);
    if (!match) continue;
    const number = Number(match[1]);
    if (number < 1) continue;
    const existing = waits.get(number);
    if (!existing || (step.kind === "Action" && existing.kind !== "Action")) {
      waits.set(number, step);
    }
  }
  if (waits.size === 0) {
    throw new Error(`Northflank run ${runId} has no wait-migration-1 step`);
  }
  const highest = Math.max(...waits.keys());
  for (let number = 1; number <= highest; number++) {
    const ref = `wait-migration-${number}`;
    const step = waits.get(number);
    if (!step) throw new Error(`Northflank run ${runId} has no ${ref} step`);
    if (step.response?.status !== "success") {
      throw new Error(`Northflank ${ref} step in run ${runId} did not succeed`);
    }
  }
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
      const spec = run.spec ?? run;
      const isDeploy = workflowId === "waypoint-deploy";
      let migration = null;
      let verifiedDetail;
      if (isDeploy) {
        // The short deploy refuses a stranded maintenance marker, replaces
        // only the API image, and waits for the new container. There is no
        // migration step to check; readiness below closes the contract.
        requireStepSuccess(spec, selectedRun.id, "refuse-maintenance-marker", "refuse-maintenance-marker", findActionStep);
        requireStepSuccess(spec, selectedRun.id, "deploy-api-image", "deploy-api-image");
        verifiedDetail = "refuse-maintenance-marker and deploy-api-image succeeded";
      } else {
        requireStepSuccess(spec, selectedRun.id, "prepare-migration", "prepare-migration", findActionStep);
        requireStepSuccess(spec, selectedRun.id, "migrate", "migrate dispatch", findActionStep);
        requireWaitMigrationSteps(spec, selectedRun.id);
        migration = requireStepSuccess(spec, selectedRun.id, "await-migration", "await-migration", findActionStep);
        const exitCodes = explicitExitCodes(migration);
        if (exitCodes.some((code) => typeof code !== "number" || !Number.isFinite(code) || code !== 0)) {
          throw new Error(`Northflank await-migration step in run ${selectedRun.id} did not exit 0`);
        }
        verifiedDetail = "await-migration exit 0 (migrate.sh exited 0 and wrote ok)";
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
            const message = `Northflank run ${selectedRun.id} (${runName}) succeeded; ${verifiedDetail}; public readiness exactly ok.`;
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
