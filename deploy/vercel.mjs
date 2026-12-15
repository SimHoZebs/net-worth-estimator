import { readFileSync } from "node:fs";

const secretVariable = "NET_WORTH_ESTIMATOR_PROXY_SECRET";
const pinnedBun = readFileSync(new URL("../.bun-version", import.meta.url), "utf8").trim();
if (!/^\d+\.\d+\.\d+$/.test(pinnedBun)) throw new Error(".bun-version must contain an exact Bun version");
const [bunMajor, bunMinor] = pinnedBun.split(".");
// Vercel manages patch releases and accepts a major/minor channel.
const bunVersion = `${bunMajor}.${bunMinor}.x`;

const securityHeaders = {
  "X-Content-Type-Options": "nosniff",
  "X-Frame-Options": "DENY",
};

export function vercelConfig(env) {
  const backend = origin(env.BACKEND_URL, "BACKEND_URL");
  const publicOrigin = origin(env.NET_WORTH_ESTIMATOR_PUBLIC_URL, "NET_WORTH_ESTIMATOR_PUBLIC_URL");
  if (backend === publicOrigin) throw new Error("BACKEND_URL must differ from the frontend origin");
  if (!/^[A-Za-z0-9_-]{32,256}$/.test(env[secretVariable] || ""))
    throw new Error(`${secretVariable} must contain 32–256 URL-safe characters`);

  return {
    $schema: "https://openapi.vercel.sh/vercel.json",
    framework: null,
    bunVersion,
    installCommand: "bun install --frozen-lockfile",
    buildCommand: "bun --filter ./frontend api:generate && bun --filter ./frontend typecheck && bun --filter ./frontend build",
    outputDirectory: "frontend/dist",
    devCommand: "bun --filter ./frontend dev",
    // Production deploys come from the gated workflow, not a Git push.
    git: { deploymentEnabled: { main: false } },
    routes: [
      // Curated catalog logos are public immutable assets. This narrow route
      // keeps the API proxy's no-store header off them so the versioned SVG
      // can use its long-lived cache. No user data or object key is served.
      {
        src: "^/(v1/assets/business-logos(?:/[^/]+){1,2}/?)$",
        has: [{ type: "host", value: { eq: new URL(publicOrigin).host } }],
        dest: `${backend}/$1`,
        transforms: [
          {
            type: "request.headers",
            op: "set",
            target: { key: "Waypoint-Proxy-Secret" },
            args: `$${secretVariable}`,
            env: [secretVariable],
          },
          {
            type: "request.headers",
            op: "set",
            target: { key: "Waypoint-Public-Origin" },
            args: publicOrigin,
          },
        ],
      },
      {
        src: "^/(v1(?:/.*)?|healthz|readyz)$",
        has: [{ type: "host", value: { eq: new URL(publicOrigin).host } }],
        dest: `${backend}/$1`,
        headers: { "Cache-Control": "no-store" },
        transforms: [
          {
            type: "request.headers",
            op: "set",
            target: { key: "Waypoint-Proxy-Secret" },
            args: `$${secretVariable}`,
            env: [secretVariable],
          },
          {
            type: "request.headers",
            op: "set",
            target: { key: "Waypoint-Public-Origin" },
            args: publicOrigin,
          },
        ],
      },
      // Handler routes allow only `handle`, so the security headers for
      // filesystem responses ride on a continue route placed immediately
      // before it. The catalog and API proxy routes above terminate, so
      // their responses never reach this route and stay unchanged.
      { src: "/(.*)", continue: true, headers: securityHeaders },
      { handle: "filesystem" },
      { src: "/(.*)", dest: "/index.html", headers: securityHeaders },
    ],
  };
}

function origin(raw, name) {
  let url;
  try {
    url = new URL(raw);
  } catch {
    throw new Error(`${name} must be an absolute HTTPS origin`);
  }
  if (
    url.protocol !== "https:" || url.username || url.password ||
    url.pathname !== "/" || url.search || url.hash
  ) throw new Error(`${name} must be an absolute HTTPS origin without credentials, path, query, or fragment`);
  return url.origin;
}
