import test from "node:test";
import assert from "node:assert/strict";
import { once } from "node:events";
import { mkdir, mkdtemp, rm, writeFile } from "node:fs/promises";
import { createServer } from "node:net";
import { tmpdir } from "node:os";
import { resolve } from "node:path";
import { pickFreePorts, usedSlotPorts } from "./lib/slots.mjs";
import { databaseName } from "./database.mjs";
import { stateDirFor } from "./config.mjs";
import { exists } from "./lib/shell.mjs";
import { resolveSetupScope, validateSetup } from "./setup.mjs";

test("new slot setup rejects an explicit port that is already listening", async () => {
  const scopeRoot = await mkdtemp(resolve(tmpdir(), "waypoint-dev-setup-"));
  const server = createServer();
  try {
    const [appPort, authPort, backendPort] = await pickFreePorts(3, [
      ...(await usedSlotPorts("shots", scopeRoot)),
    ]);
    server.listen(appPort, "127.0.0.1");
    await once(server, "listening");
    await assert.rejects(
      () =>
        resolveSetupScope(
          {
            slot: "shots",
            from: "/private/backup.db",
            "app-port": String(appPort),
            "auth-port": String(authPort),
            "backend-port": String(backendPort),
          },
          scopeRoot,
        ),
      /already in use on a loopback address/,
    );
  } finally {
    if (server.listening)
      await new Promise((resolveClose, reject) =>
        server.close((error) => (error ? reject(error) : resolveClose())),
      );
    await rm(scopeRoot, { recursive: true, force: true });
  }
});

test("setup binds a user to its verified identity and keeps canonical ports fixed", () => {
  assert.throws(() => validateSetup({ user: "users/private" }), /only to refresh-db/);
  assert.throws(() => validateSetup({ bulk: "20x200" }), /only to seed/);
  assert.throws(() => validateSetup({ clear: true }), /only to seed/);
  assert.throws(() => validateSetup({ pack: "safe-spending" }), /only to demo/);
  assert.doesNotThrow(() =>
    validateSetup({ from: "shared.db", "source-user": "users/reviewed-owner" }),
  );
  assert.throws(
    () => validateSetup({ "app-port": "5180" }),
    /Canonical ports are fixed/,
  );
});

test("new slot without --from clones the canonical dev database", async () => {
  const scopeRoot = await mkdtemp(resolve(tmpdir(), "waypoint-dev-setup-"));
  try {
    const canonicalDb = resolve(stateDirFor(scopeRoot, ""), "data", databaseName);
    await mkdir(resolve(stateDirFor(scopeRoot, ""), "data"), { recursive: true });
    await writeFile(canonicalDb, "canonical dev database\n");
    const scope = await resolveSetupScope({ slot: "shots" }, scopeRoot);
    assert.deepEqual(scope.source, { file: canonicalDb });
    assert.equal(scope.stateDir, stateDirFor(scopeRoot, "shots"));
    assert.equal(await exists(scope.stateDir), false);
  } finally {
    await rm(scopeRoot, { recursive: true, force: true });
  }
});

test("new slot with neither --from nor a canonical database fails before creating state", async () => {
  const scopeRoot = await mkdtemp(resolve(tmpdir(), "waypoint-dev-setup-"));
  try {
    await assert.rejects(
      () => resolveSetupScope({ slot: "shots" }, scopeRoot),
      /New slot setup has no snapshot source to clone\. Pass --from \/absolute\/path\/backup\.db.*clone it/s,
    );
    assert.equal(await exists(stateDirFor(scopeRoot, "shots")), false);
  } finally {
    await rm(scopeRoot, { recursive: true, force: true });
  }
});

test("first-time canonical setup without --from fails before creating state", async () => {
  const scopeRoot = await mkdtemp(resolve(tmpdir(), "waypoint-dev-setup-"));
  try {
    await assert.rejects(
      () => resolveSetupScope({}, scopeRoot),
      /First-time canonical setup requires an explicit snapshot source\. Pass --from \/absolute\/path\/backup\.db/,
    );
    assert.equal(await exists(stateDirFor(scopeRoot, "")), false);
  } finally {
    await rm(scopeRoot, { recursive: true, force: true });
  }
});
