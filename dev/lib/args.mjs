import { parseArgs } from "node:util";

// Single option table for every dev entry point. The dispatcher and each
// purpose script parse the same flags so direct invocation
// (`node dev/setup.mjs ...`) and router invocation (`scripts/dev setup ...`)
// accept and reject identically; each purpose module owns its semantic checks.
export const devOptions = {
  from: { type: "string" },
  user: { type: "string" },
  "source-user": { type: "string" },
  bulk: { type: "string" },
  clear: { type: "boolean" },
  pack: { type: "string" },
  slot: { type: "string" },
  "app-port": { type: "string" },
  "auth-port": { type: "string" },
  "backend-port": { type: "string" },
  port: { type: "string" },
  tailnet: { type: "boolean" },
  help: { type: "boolean", short: "h" },
};

export function parseDevArgs(args) {
  return parseArgs({ args, allowPositionals: true, options: devOptions });
}
