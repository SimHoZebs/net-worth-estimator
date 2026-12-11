import { randomUUID } from "node:crypto";
import { mkdir } from "node:fs/promises";
import { resolve } from "node:path";
import { snapshotFile } from "../database.mjs";

export async function snapshot(config, stateDir) {
  const directory = resolve(stateDir, "snapshots");
  await mkdir(directory, { recursive: true, mode: 0o700 });
  const destination = resolve(directory, `${Date.now()}-${randomUUID()}.db`);
  await snapshotFile(config.source.file, destination);
  return destination;
}
