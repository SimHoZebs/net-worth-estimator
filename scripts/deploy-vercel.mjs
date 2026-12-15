#!/usr/bin/env node
// Creates the forced Vercel production deployment for the tested release
// commit and polls it to READY. Read-only against GitHub; all credentials
// come from the caller and no token is logged.
//
// Reads its context from the caller's env: RELEASE_SHA, VERCEL_TOKEN,
// VERCEL_ORG_ID, and VERCEL_PROJECT_ID.
import { pathToFileURL } from "node:url";

const DEFAULT_POLL_INTERVAL_MS = 10_000;
const DEFAULT_TIMEOUT_MS = 40 * 60 * 1000;

export async function deployVercel({
  env = process.env,
  fetchImpl = fetch,
  sleep = (milliseconds) => new Promise((resolve) => setTimeout(resolve, milliseconds)),
  now = Date.now,
  pollIntervalMs = DEFAULT_POLL_INTERVAL_MS,
  timeoutMs = DEFAULT_TIMEOUT_MS,
  log = (message) => console.log(message),
} = {}) {
  const teamId = env.VERCEL_ORG_ID;
  const projectId = env.VERCEL_PROJECT_ID;
  const token = env.VERCEL_TOKEN;
  const sha = env.RELEASE_SHA;
  if (!/^[a-f0-9]{40}$/.test(sha ?? "")) throw new Error("A full release SHA is required");
  if (!teamId || !projectId || !token) throw new Error("Vercel deployment settings are incomplete");

  const headers = { Authorization: `Bearer ${token}`, Accept: "application/json" };
  const projectResponse = await fetchImpl(`https://api.vercel.com/v9/projects/${projectId}?teamId=${teamId}`, { headers });
  if (!projectResponse.ok) throw new Error(`Cannot read the Vercel project (HTTP ${projectResponse.status})`);
  const project = await projectResponse.json();
  const repoId = project.link?.repoId;
  if (!repoId) throw new Error("The Vercel project has no GitHub repository link");

  const createResponse = await fetchImpl(`https://api.vercel.com/v13/deployments?teamId=${teamId}&forceNew=1`, {
    method: "POST",
    headers: { ...headers, "Content-Type": "application/json" },
    body: JSON.stringify({
      name: project.name,
      project: projectId,
      target: "production",
      gitSource: { type: "github", repoId, ref: "main", sha },
    }),
  });
  const created = await createResponse.json();
  if (!createResponse.ok) throw new Error(`Vercel rejected the deployment (HTTP ${createResponse.status}): ${created.error?.message ?? "unknown error"}`);
  log(`Created ${created.id} for ${sha} at ${created.url}.`);

  const deadline = now() + timeoutMs;
  while (now() < deadline) {
    await sleep(pollIntervalMs);
    const response = await fetchImpl(`https://api.vercel.com/v13/deployments/${created.id}?teamId=${teamId}`, { headers });
    if (!response.ok) throw new Error(`Cannot read the deployment (HTTP ${response.status})`);
    const deployment = await response.json();
    if (deployment.readyState === "READY") {
      log(`Deployment ${created.id} is ready at ${deployment.url}.`);
      return { id: created.id, url: deployment.url, sha };
    }
    if (deployment.readyState === "ERROR" || deployment.readyState === "CANCELED") {
      throw new Error(`Deployment ${created.id} ended in ${deployment.readyState}: ${deployment.error?.message ?? "no error message"}`);
    }
  }
  const timeoutLabel = timeoutMs === DEFAULT_TIMEOUT_MS ? "40 minutes" : `${timeoutMs} milliseconds`;
  throw new Error(`Deployment did not finish within ${timeoutLabel}`);
}

if (process.argv[1] && import.meta.url === pathToFileURL(process.argv[1]).href) {
  try {
    await deployVercel();
  } catch (error) {
    console.error(`deploy-vercel: ${error.message}`);
    process.exitCode = 1;
  }
}
