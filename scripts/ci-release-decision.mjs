#!/usr/bin/env node
// Decides what a release commit needs from Northflank, and prints the
// decision as GitHub job outputs for the unified release workflow.
//
// The comparison is between image digests, not commits: image reuse means a
// frontend-only commit can carry a new sha tag on the exact same digest.
//
//   - frontend-only: both pinned digests equal the last successful
//     production release, so no Northflank run is needed at all.
//   - api: only the API digest changed and no pending migration is present,
//     so the short waypoint-deploy workflow replaces just the API image.
//   - full: the identity digest changed, a pending migration is present, the
//     last successful production release cannot be determined, the short
//     deploy webhook is not configured yet, or the run was dispatched with
//     the force-full input. Full is always the fail-safe.
//
// The last API digest comes from the newest concluded-successful Northflank
// run named main-<12-char-sha> in either waypoint-release or
// waypoint-deploy. The last identity digest comes only from the newest
// concluded-successful waypoint-release run: a short deploy never ships an
// identity image, so its commit's identity tag says nothing about
// production. With no successful full release on record the identity digest
// is undetermined and the decision falls to full. If a failed, aborted, or
// still-open run was created after the newest successful run that supplies
// a digest (either run, for API; the full run, for identity), that digest
// is likewise unknown (full is also the recovery path for a stranded
// window). Runs are read through the Northflank REST
// API with the existing read-only token. Run details hide their arguments,
// so digests are resolved from the runs' sha tags in GHCR, the same tags the
// publish job created for those commits. Short SHAs resolve through the
// local checkout. Any doubt in that chain reports "unknown" and the
// decision falls to full.
//
// Reads its context from the caller's env in CLI mode: RELEASE_SHA,
// NORTHFLANK_API_TOKEN, optional NORTHFLANK_PROJECT_ID, NORTHFLANK_API_URL,
// FORCE_FULL, and NORTHFLANK_DEPLOY_WEBHOOK (presence only, never logged).
import { execFileSync } from "node:child_process";
import { createHash } from "node:crypto";
import { appendFileSync, existsSync } from "node:fs";
import { pathToFileURL } from "node:url";

export const RELEASE_TYPES = ["frontend-only", "api", "full"];
export const NORTHFLANK_WORKFLOWS = ["waypoint-release", "waypoint-deploy"];
const DIGEST_PATTERN = /^sha256:[a-f0-9]{64}$/;

function digestOf(value) {
  return typeof value === "string" && DIGEST_PATTERN.test(value) ? value : null;
}

// Pure decision. Missing current digests (the publish job failed to produce
// a resolvable tag) also fall to full rather than skipping Northflank.
export function decideReleaseType({
  forceFull = false,
  pendingMigration = false,
  deployWebhookConfigured = false,
  currentApiDigest = null,
  currentIdentityDigest = null,
  lastApiDigest = null,
  lastIdentityDigest = null,
} = {}) {
  const currentApi = digestOf(currentApiDigest);
  const currentIdentity = digestOf(currentIdentityDigest);
  const lastApi = digestOf(lastApiDigest);
  const lastIdentity = digestOf(lastIdentityDigest);
  if (forceFull) return { type: "full", reason: "dispatched with the force-full input" };
  if (pendingMigration) return { type: "full", reason: "deploy/pending-migration.sh is present in the release commit" };
  if (!currentApi || !currentIdentity) {
    return { type: "full", reason: "the current image digests could not be determined" };
  }
  if (!lastApi || !lastIdentity) {
    return { type: "full", reason: "the last successful production release could not be determined" };
  }
  if (currentApi === lastApi && currentIdentity === lastIdentity) {
    return { type: "frontend-only", reason: "both pinned digests equal the last successful production release" };
  }
  if (currentIdentity !== lastIdentity) {
    return { type: "full", reason: "the identity image digest changed" };
  }
  if (!deployWebhookConfigured) {
    return { type: "full", reason: "only the API digest changed but the waypoint-deploy webhook is not configured" };
  }
  return { type: "api", reason: "only the API image digest changed and no pending migration is present" };
}

const runTime = (run) => Date.parse(run?.createdAt ?? run?.startedAt ?? "");
const isSuccessfulRun = (run) => run?.concluded === true && run?.status === "success";

export function selectLastSuccessfulRun(entries, workflowId = null) {
  const candidates = (entries ?? []).filter((entry) => {
    if (workflowId && entry?.workflowId !== workflowId) return false;
    const run = entry?.run ?? entry;
    return (
      run &&
      /^main-[a-f0-9]{12}$/.test(run.name ?? "") &&
      isSuccessfulRun(run) &&
      Number.isFinite(runTime(run))
    );
  });
  candidates.sort((left, right) => runTime(right.run ?? right) - runTime(left.run ?? left));
  return candidates[0] ?? null;
}

// A run created after the selected success that failed, was aborted, or has
// not concluded yet means production state after that success is not the
// success the decision would compare against.
export function findNewerUnsettledRun(entries, selected) {
  if (!selected) return null;
  const selectedAt = runTime(selected.run ?? selected);
  for (const entry of entries ?? []) {
    const run = entry?.run ?? entry;
    if (!run || run === (selected.run ?? selected)) continue;
    if (!/^main-[a-f0-9]{12}$/.test(run.name ?? "")) continue;
    const createdAt = runTime(run);
    if (!Number.isFinite(createdAt) || createdAt <= selectedAt) continue;
    if (!isSuccessfulRun(run)) return entry;
  }
  return null;
}

const ACCEPT = [
  "application/vnd.oci.image.index.v1+json",
  "application/vnd.docker.distribution.manifest.list.v2+json",
  "application/vnd.docker.distribution.manifest.v2+json",
  "application/vnd.oci.image.manifest.v1+json",
].join(", ");

// Resolves one GHCR tag to its manifest digest. Public packages answer an
// anonymous token request, as the retired image-wait step relied on.
export async function resolveImageDigest(name, tag, { fetchImpl = fetch, registry = "https://ghcr.io" } = {}) {
  const tokenResponse = await fetchImpl(
    `${registry}/token?scope=${encodeURIComponent(`repository:${name}:pull`)}&service=ghcr.io`,
    { signal: AbortSignal.timeout(30000) },
  );
  if (!tokenResponse.ok) throw new Error(`Cannot read a pull token for ${name} (HTTP ${tokenResponse.status})`);
  const { token } = await tokenResponse.json();
  if (!token) throw new Error(`The registry returned no pull token for ${name}`);
  const response = await fetchImpl(`${registry}/v2/${name}/manifests/${encodeURIComponent(tag)}`, {
    headers: { Authorization: `Bearer ${token}`, Accept: ACCEPT },
    signal: AbortSignal.timeout(30000),
  });
  if (!response.ok) throw new Error(`Cannot resolve ${name}:${tag} (HTTP ${response.status})`);
  const header = digestOf(response.headers?.get?.("docker-content-digest"));
  if (header) return header;
  const body = Buffer.from(await response.arrayBuffer());
  return `sha256:${createHash("sha256").update(body).digest("hex")}`;
}

async function northflankGet(path, { token, apiUrl, fetchImpl }) {
  let response;
  try {
    response = await fetchImpl(`${apiUrl}${path}`, {
      method: "GET",
      headers: { Authorization: `Bearer ${token}`, Accept: "application/json" },
      signal: AbortSignal.timeout(15000),
    });
  } catch (error) {
    throw new Error(`Northflank request failed for ${path}: ${error.message}`);
  }
  if (!response.ok) throw new Error(`Northflank request failed for ${path} (HTTP ${response.status})`);
  return response.json();
}

function defaultResolveShortSha(short) {
  return execFileSync("git", ["rev-parse", "--verify", `${short}^{commit}`], { encoding: "utf8" }).trim();
}

// Never throws: every failure is reported as unknown so the caller falls
// back to a full release instead of skipping Northflank on a guess.
export async function findLastProductionDigests({
  token,
  projectId = "net-worth",
  apiUrl = "https://api.northflank.com",
  workflowIds = NORTHFLANK_WORKFLOWS,
  repository,
  fetchImpl = fetch,
  resolveShortSha = defaultResolveShortSha,
  resolveDigest = resolveImageDigest,
} = {}) {
  const unknown = (reason) => ({ status: "unknown", reason });
  if (!token) return unknown("NORTHFLANK_API_TOKEN is missing");
  if (!repository) return unknown("GITHUB_REPOSITORY is missing");
  const base = String(apiUrl).replace(/\/$/, "");
  const entries = [];
  for (const workflowId of workflowIds) {
    let listed;
    try {
      listed = await northflankGet(
        `/v1/projects/${encodeURIComponent(projectId)}/workflows/${encodeURIComponent(workflowId)}/runs?per_page=100&page=1`,
        { token, apiUrl: base, fetchImpl },
      );
    } catch (error) {
      return unknown(`${workflowId} runs could not be listed (${error.message})`);
    }
    const runs = listed?.data?.runs;
    if (!Array.isArray(runs)) return unknown(`${workflowId} run listing has no data.runs array`);
    for (const run of runs) entries.push({ workflowId, run });
  }
  const selected = selectLastSuccessfulRun(entries);
  if (!selected) return unknown("no successful waypoint-release or waypoint-deploy run exists yet");
  const newer = findNewerUnsettledRun(entries, selected);
  if (newer) {
    const newerRun = newer.run ?? newer;
    return unknown(
      `newer ${newer.workflowId} run ${newerRun.name} (${newerRun.id}) was created after the last successful run ${selected.run.name} and did not succeed or has not concluded`,
    );
  }
  // Identity ships only in a full release, so its last digest comes from
  // the newest successful waypoint-release run even when a short deploy
  // for a newer commit succeeded after it.
  const identitySelected = selectLastSuccessfulRun(entries, "waypoint-release");
  const resolveEntrySha = (entry) => {
    if (!entry) return null;
    try {
      const resolved = resolveShortSha(entry.run.name.slice("main-".length));
      return /^[a-f0-9]{40}$/.test(String(resolved ?? "")) ? resolved : null;
    } catch {
      return null;
    }
  };
  const fullSha = resolveEntrySha(selected);
  if (!fullSha) return unknown(`run ${selected.run.name} does not resolve to a full commit SHA in this checkout`);
  // A failed or still-open run after the identity-selected full release
  // (even one a later short deploy superseded for the API) may have
  // replaced the identity image before failing, so identity is unknown
  // even though the API digest above is known.
  const identityNewer = identitySelected ? findNewerUnsettledRun(entries, identitySelected) : null;
  const identitySha = identityNewer ? null : resolveEntrySha(identitySelected);
  const repo = String(repository).toLowerCase();
  let apiDigest;
  try {
    apiDigest = digestOf(await resolveDigest(`${repo}-backend-northflank`, `sha-${fullSha}`, { fetchImpl }));
  } catch (error) {
    return unknown(`API digest for ${selected.run.name} could not be resolved (${error.message})`);
  }
  if (!apiDigest) return unknown(`API digest for ${selected.run.name} could not be resolved`);
  let identityDigest = null;
  if (identitySelected && identitySha) {
    try {
      identityDigest = digestOf(await resolveDigest(`${repo}-auth`, `sha-${identitySha}`, { fetchImpl }));
    } catch {
      identityDigest = null;
    }
  }
  return {
    status: "known",
    sha: fullSha,
    workflowId: selected.workflowId,
    run: selected.run,
    apiDigest,
    identitySha,
    identityWorkflowId: identitySelected && !identityNewer ? "waypoint-release" : null,
    identityRun: identitySelected?.run ?? null,
    identityDigest,
  };
}

export async function assessReleaseDecision({
  env = process.env,
  fetchImpl = fetch,
  resolveShortSha,
  resolveDigest = resolveImageDigest,
  pendingMigration,
} = {}) {
  const sha = env.RELEASE_SHA;
  if (!/^[a-f0-9]{40}$/.test(sha ?? "")) throw new Error("A full lowercase release SHA is required");
  const repo = (env.GITHUB_REPOSITORY ?? "").toLowerCase();
  let currentApiDigest = null;
  let currentIdentityDigest = null;
  let currentReason = null;
  if (!repo) {
    currentReason = "GITHUB_REPOSITORY is missing";
  } else {
    try {
      [currentApiDigest, currentIdentityDigest] = await Promise.all([
        resolveDigest(`${repo}-backend-northflank`, `sha-${sha}`, { fetchImpl }),
        resolveDigest(`${repo}-auth`, `sha-${sha}`, { fetchImpl }),
      ]);
    } catch (error) {
      currentReason = error.message;
    }
  }
  const last = await findLastProductionDigests({
    token: env.NORTHFLANK_API_TOKEN,
    projectId: env.NORTHFLANK_PROJECT_ID || "net-worth",
    apiUrl: env.NORTHFLANK_API_URL || "https://api.northflank.com",
    repository: env.GITHUB_REPOSITORY,
    fetchImpl,
    resolveShortSha,
    resolveDigest,
  });
  const hasPending = pendingMigration ?? existsSync("deploy/pending-migration.sh");
  const decision = decideReleaseType({
    forceFull: env.FORCE_FULL === "true",
    pendingMigration: hasPending,
    deployWebhookConfigured: Boolean(env.NORTHFLANK_DEPLOY_WEBHOOK),
    currentApiDigest,
    currentIdentityDigest,
    lastApiDigest: last.status === "known" ? last.apiDigest : null,
    lastIdentityDigest: last.status === "known" ? last.identityDigest : null,
  });
  const reason = currentReason && decision.type === "full" && !env.FORCE_FULL && !hasPending
    ? `${decision.reason} (${currentReason})`
    : decision.reason;
  return {
    sha,
    type: decision.type,
    reason,
    pendingMigration: hasPending,
    currentApiDigest: digestOf(currentApiDigest),
    currentIdentityDigest: digestOf(currentIdentityDigest),
    lastStatus: last.status,
    lastReason: last.status === "unknown" ? last.reason : null,
    lastSha: last.status === "known" ? last.sha : null,
    lastWorkflowId: last.status === "known" ? last.workflowId : null,
    lastApiDigest: last.status === "known" ? last.apiDigest : null,
    lastIdentitySha: last.status === "known" ? last.identitySha : null,
    lastIdentityWorkflowId: last.status === "known" ? last.identityWorkflowId : null,
    lastIdentityDigest: last.status === "known" ? last.identityDigest : null,
  };
}

export function outputLines(result) {
  const outputs = [
    ["release_type", result.type],
    ["release_sha", result.sha],
    ["api_digest", result.currentApiDigest ?? ""],
    ["identity_digest", result.currentIdentityDigest ?? ""],
    ["last_release_sha", result.lastSha ?? ""],
    ["last_identity_release_sha", result.lastIdentitySha ?? ""],
    ["last_api_digest", result.lastApiDigest ?? ""],
    ["last_identity_digest", result.lastIdentityDigest ?? ""],
    ["northflank_workflow", result.type === "api" ? "waypoint-deploy" : result.type === "full" ? "waypoint-release" : ""],
    ["reason", result.reason],
  ];
  return outputs.map(([key, value]) => `${key}=${String(value).replace(/[\r\n]+/g, " ")}`);
}

export function summaryLines(result) {
  const note = result.lastStatus === "unknown"
    ? `Last release: undetermined (${result.lastReason}).`
    : `Last API release: ${result.lastSha} via ${result.lastWorkflowId}. Last identity release: ${(result.lastIdentityDigest && result.lastIdentitySha) || "undetermined"}${result.lastIdentityWorkflowId ? ` via ${result.lastIdentityWorkflowId}` : ""}.`;
  return [
    `## Release decision: ${result.type}`,
    "",
    result.reason,
    note,
    `API digest: ${result.currentApiDigest ?? "undetermined"}`,
    `Identity digest: ${result.currentIdentityDigest ?? "undetermined"}`,
    "",
  ];
}

if (process.argv[1] && import.meta.url === pathToFileURL(process.argv[1]).href) {
  try {
    const result = await assessReleaseDecision();
    if (process.env.GITHUB_OUTPUT) appendFileSync(process.env.GITHUB_OUTPUT, `${outputLines(result).join("\n")}\n`);
    if (process.env.GITHUB_STEP_SUMMARY) appendFileSync(process.env.GITHUB_STEP_SUMMARY, `${summaryLines(result).join("\n")}\n`);
    console.log(`Release type for ${result.sha}: ${result.type} (${result.reason}).`);
  } catch (error) {
    console.error(`ci-release-decision: ${error.message}`);
    process.exitCode = 1;
  }
}
