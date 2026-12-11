import { parseDevArgs } from "./lib/args.mjs";
import { runIfCli } from "./lib/entry.mjs";
import { runRefreshCommand } from "./lib/refresh.mjs";
import {
  rejectBulkClearExceptSeed,
  rejectCheckPort,
  rejectPackExceptDemo,
  rejectPortsAfterCreation,
  rejectTailnet,
} from "./lib/validate.mjs";

export function validateRefresh(values) {
  rejectCheckPort(values);
  rejectBulkClearExceptSeed(values);
  rejectPackExceptDemo(values);
  rejectTailnet(values);
  rejectPortsAfterCreation(values);
  if (!values["source-user"])
    throw new Error("--source-user is required. Select the reviewed financial scope explicitly.");
  if (!values.user)
    throw new Error("refresh-db requires --user for an existing user");
}

export async function run(values, positionals) {
  await runRefreshCommand(values, positionals, validateRefresh, false);
}

export async function main(args) {
  process.umask(0o077);
  const { values, positionals } = parseDevArgs(args);
  if (values.help) {
    console.log(
      "Usage: scripts/dev refresh-db --user USER_ID --source-user SOURCE_ID [--from /absolute/path/backup.db] [--slot NAME]",
    );
    return;
  }
  await run(values, positionals);
}

runIfCli(import.meta.url, process.argv, main);
