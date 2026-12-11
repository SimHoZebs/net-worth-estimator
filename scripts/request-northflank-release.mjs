#!/usr/bin/env node
// Requests one Northflank release run by webhook. Request-only on the
// GitHub side: the webhook secret can trigger a run and nothing else.
//
// Modes:
//   full  waypoint-release: API and identity images plus the prepared
//         identity service/addon IDs.
//   api   waypoint-deploy: only the pinned API image.
//
// Reads its context from the caller's env: RELEASE_SHA, GITHUB_REPOSITORY,
// RELEASE_WEBHOOK, and (full only) IDENTITY_SERVICE_ID and
// IDENTITY_DATABASE_ADDON_ID. The webhook URL is never logged.
import { pathToFileURL } from "node:url";

export async function requestNorthflankRelease({ mode, env = process.env, fetchImpl = fetch } = {}) {
  if (mode !== "full" && mode !== "api") throw new Error('mode must be "full" or "api"');
  const isFull = mode === "full";
  const label = isFull ? "Full release" : "API deploy";
  const sha = env.RELEASE_SHA;
  if (!/^[a-f0-9]{40}$/.test(sha ?? "")) throw new Error("A full release SHA is required");
  if (!env.GITHUB_REPOSITORY) throw new Error("GITHUB_REPOSITORY is required");
  const repository = env.GITHUB_REPOSITORY.toLowerCase();
  const apiImage = `ghcr.io/${repository}-backend-northflank:sha-${sha}`;
  let identityImage = null;
  let identityService = null;
  let identityDatabase = null;
  if (isFull) {
    identityImage = `ghcr.io/${repository}-auth:sha-${sha}`;
    identityService = env.IDENTITY_SERVICE_ID;
    identityDatabase = env.IDENTITY_DATABASE_ADDON_ID;
    if (!identityService || !identityDatabase) throw new Error("Prepared identity service and database IDs are required");
  }

  let url;
  try {
    url = new URL(env.RELEASE_WEBHOOK);
  } catch {
    throw new Error(`${label} webhook is not configured`);
  }
  if (url.protocol !== "https:" || url.hostname !== "webhooks.northflank.com" ||
      url.username || url.password || url.search || url.hash ||
      !url.pathname.startsWith("/workflows/")) {
    throw new Error("Unexpected release webhook target");
  }
  url.searchParams.set("RELEASE_SHA", sha);
  url.searchParams.set("API_IMAGE", apiImage);
  if (isFull) {
    url.searchParams.set("IDENTITY_IMAGE", identityImage);
    url.searchParams.set("IDENTITY_SERVICE_ID", identityService);
    url.searchParams.set("IDENTITY_DATABASE_ADDON_ID", identityDatabase);
  }
  url.searchParams.set("name", `main-${sha.slice(0, 12)}`);

  let response;
  try {
    response = await fetchImpl(url, { method: "POST", redirect: "error", signal: AbortSignal.timeout(60000) });
  } catch {
    throw new Error(`${label} request failed. Northflank may still have accepted the ${isFull ? "release" : "deploy"}, so check its workflow runs before requesting it again.`);
  }
  if (!response.ok) {
    throw new Error(`Northflank did not confirm the ${isFull ? "full release" : "API deploy"} request (HTTP ${response.status}). It may still have accepted the ${isFull ? "release" : "deploy"}, so check its workflow runs before requesting it again.`);
  }
  const message = isFull
    ? `Requested waypoint-release workflow for ${sha} with pinned images.`
    : `Requested waypoint-deploy workflow for ${sha} with the pinned API image.`;
  return { message };
}

if (process.argv[1] && import.meta.url === pathToFileURL(process.argv[1]).href) {
  try {
    const result = await requestNorthflankRelease({ mode: process.argv[2] });
    console.log(result.message);
  } catch (error) {
    console.error(`request-northflank-release: ${error.message}`);
    process.exitCode = 1;
  }
}
