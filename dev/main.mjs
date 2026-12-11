import { run as runSetup } from "./setup.mjs";
import { run as runRefresh } from "./refresh-db.mjs";
import { run as runPublish } from "./publish-sample.mjs";
import { run as runSeed } from "./seed.mjs";
import { run as runDemo } from "./demo.mjs";
import { run as runStatus } from "./ps-all.mjs";
import { run as runCheck } from "./check.mjs";
import { parseDevArgs } from "./lib/args.mjs";
import { runIfCli } from "./lib/entry.mjs";

const commands = {
  setup: runSetup,
  "refresh-db": runRefresh,
  "publish-sample": runPublish,
  seed: runSeed,
  demo: runDemo,
  "ps-all": runStatus,
  check: runCheck,
};

export async function main(args) {
  process.umask(0o077);
  const { values, positionals } = parseDevArgs(args);
  if (values.help) {
    console.log(
      "Usage: scripts/dev setup [--tailnet] [--from /absolute/path/backup.db] [--source-user SOURCE_ID] [--slot NAME] [--app-port N] [--auth-port N] [--backend-port N] | refresh-db --user USER_ID --source-user SOURCE_ID [--from /absolute/path/backup.db] [--slot NAME] | publish-sample --user users/<guest-hash> --source-user SOURCE_ID [--from /absolute/path/approved-snapshot.db] [--slot NAME] | seed (--bulk NxM[:seed] | --clear) [--user USER_ID] [--slot NAME] | demo [--pack NAME] | ps-all | check --port N",
    );
    return;
  }
  const [command, ...rest] = positionals;
  if (command === "grant")
    throw new Error(
      "Access is automatic for each user's own data. Go Casbin manages resource permissions; no global editor grant is needed.",
    );
  const run = commands[command];
  if (!run)
    throw new Error(
      "Run scripts/dev setup --from /absolute/path/backup.db once for first-time setup. Use docker compose --env-file .env.dev -f docker-compose.dev.yml for up, down, ps, and logs. Use scripts/dev check --port N before an ad hoc server.",
    );
  await run(values, rest);
}

runIfCli(import.meta.url, process.argv, main);
