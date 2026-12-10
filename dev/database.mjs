import { DatabaseSync, backup } from "node:sqlite";
import { randomUUID } from "node:crypto";
import { open, chmod, unlink } from "node:fs/promises";
import { join, resolve } from "node:path";
import { createReadStream } from "node:fs";
import { pipeline } from "node:stream/promises";
import { ensureDevTmp } from "../scripts/lib/dev-tmp.mjs";
import { runIfCli } from "./lib/entry.mjs";

export const databaseName = "net-worth-estimator.db";

export function validateSnapshot(path) {
  const db = new DatabaseSync(path, { readOnly: true });
  try {
    if (db.prepare("PRAGMA quick_check").get().quick_check !== "ok") {
      throw new Error("SQLite snapshot failed its integrity check");
    }
    db.prepare("SELECT user_id, id, document_present FROM model_metadata LIMIT 0").all();
    db.prepare("SELECT id FROM users LIMIT 0").all();
  } finally {
    db.close();
  }
}

// SQLite's backup API includes committed WAL pages without pausing the source.
export async function snapshotFile(source, destination) {
  if (resolve(source) === resolve(destination))
    throw new Error("Snapshot source and destination must differ");
  const file = await open(destination, "wx", 0o600);
  await file.close();
  let db;
  try {
    db = new DatabaseSync(source, { readOnly: true, timeout: 5000 });
    await backup(db, destination);
    await chmod(destination, 0o600);
    validateSnapshot(destination);
  } catch (error) {
    await unlink(destination);
    throw error;
  } finally {
    db?.close();
  }
}

async function cli(args) {
  process.umask(0o077);
  const [source, destination] = args;
  if (!source || !destination) throw new Error("Usage: snapshot.mjs SOURCE_DB DESTINATION_DB");
  if (destination !== "--stdout") {
    await snapshotFile(source, destination);
    return;
  }
  // Stream through a unique private file under the on-disk dev temp root,
  // never a fixed /tmp path; snapshotFile creates it mode 0600.
  const target = join(ensureDevTmp().tmpdir, `snapshot-${process.pid}-${randomUUID()}.db`);
  try {
    await snapshotFile(source, target);
    await pipeline(createReadStream(target), process.stdout);
  } finally {
    // A validated-then-opened snapshot can leave WAL sidecars behind.
    for (const suffix of ["", "-wal", "-shm", "-journal"])
      await unlink(`${target}${suffix}`).catch(() => {});
  }
}

runIfCli(import.meta.url, process.argv, cli);
