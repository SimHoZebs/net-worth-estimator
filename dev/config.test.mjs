import test from "node:test";
import assert from "node:assert/strict";
import { mkdtemp, readFile, rm, stat, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import { resolve } from "node:path";
import { spawnSync } from "node:child_process";
import { DatabaseSync } from "node:sqlite";
import {
  composeEnvironment,
  loadConfig,
  newConfig,
  originProfile,
  saveConfig,
  settings,
  tailnetOrigins,
  withLock,
  writeComposeEnv,
} from "./config.mjs";
import { composeArgs } from "./lib/compose.mjs";
import { snapshot } from "./lib/snapshot.mjs";

const fileSource = { file: "/private/backup.db" };

test("dev has one dedicated Compose file and exports only its runtime settings", () => {
  const config = newConfig(fileSource);
  const env = composeEnvironment(config);
  assert.equal(env.DEV_OWNER_SUBJECT, undefined);
  assert.equal(env.DEV_GUEST_SUBJECT, "");
  assert.equal(env.DEV_AUTH_CLIENT_SECRET, config.identity.AUTH_CLIENT_SECRET);
  assert.equal(env.TEST_AUTH_USER_PASSWORD, undefined);
  assert.equal(env.AUTH_STATE_DIR, undefined);
  assert.equal(env.DEV_BETTER_AUTH_SECRET, config.identity.BETTER_AUTH_SECRET);
  const args = composeArgs(["up"]);
  assert.equal(args.filter((item) => item === "-f").length, 1);
  assert.ok(args.some((item) => item.endsWith("/docker-compose.dev.yml")));
  assert.equal(args.at(-1), "up");
  assert.throws(() => settings({ ...config, source: {} }), /absolute file path/);
  assert.throws(() => settings({ ...config, guestSubject: "*" }), /provisioned guest/);
  assert.throws(() => settings({ ...config, guestSubject: " " }), /provisioned guest/);
  assert.equal(
    composeEnvironment({ ...config, guestSubject: "verified-guest" }).DEV_GUEST_SUBJECT,
    "verified-guest",
  );
});

test("production Compose forwards an explicitly trusted ingress IP header", () => {
  const result = spawnSync(
    "docker",
    [
      "compose",
      "--env-file",
      "/dev/null",
      "-f",
      "docker-compose.yml",
      "-f",
      "auth/compose.auth.yml",
      "config",
      "--format",
      "json",
    ],
    {
      encoding: "utf8",
      env: {
        PATH: process.env.PATH,
        HOME: process.env.HOME,
        AUTH_PUBLIC_URL: "https://identity.test",
        APP_PUBLIC_URL: "https://app.test",
        AUTH_STATE_DIR: "/private/identity",
        AUTH_CLIENT_ID: "waypoint",
        AUTH_CLIENT_SECRET: "client-secret-fixture",
        BETTER_AUTH_SECRET: "auth-secret-fixture",
        AUTH_CLIENT_IP_HEADER: "x-envoy-external-address",
      },
    },
  );
  assert.equal(result.status, 0, result.stderr);
  assert.equal(
    JSON.parse(result.stdout).services.auth.environment.AUTH_CLIENT_IP_HEADER,
    "x-envoy-external-address",
  );
});

test("runtime environment export is private, repeatable, and preserves existing edits", async () => {
  const dir = await mkdtemp(resolve(tmpdir(), "waypoint-dev-env-"));
  const path = resolve(dir, ".env.dev");
  const config = newConfig(fileSource);
  try {
    await writeComposeEnv(config, path);
    const contents = await readFile(path, "utf8");
    assert.equal((await stat(path)).mode & 0o777, 0o600);
    assert.ok(!contents.includes(config.identity.TEST_AUTH_USER_PASSWORD));
    const modified = (await stat(path)).mtimeMs;
    await writeComposeEnv(config, path);
    assert.equal((await stat(path)).mtimeMs, modified);
    await writeFile(path, contents + "# operator edit\n");
    await assert.rejects(() => writeComposeEnv(config, path), /differs/);
    assert.equal(await readFile(path, "utf8"), contents + "# operator edit\n");
  } finally {
    await rm(dir, { recursive: true, force: true });
  }
});

test("native Compose consumes the exported environment and isolates dev from production settings", async () => {
  const dir = await mkdtemp(resolve(tmpdir(), "waypoint-dev-compose-"));
  const path = resolve(dir, ".env.dev");
  const config = {
    ...newConfig(fileSource, "test-node.example.ts.net"),
    guestSubject: "guest-opaque'${NOT_A_SECRET}",
  };
  try {
    await writeComposeEnv(config, path);
    const args = ["compose", "--env-file", path, "-f", resolve("docker-compose.dev.yml"), "config"];
    const options = {
      encoding: "utf8",
      env: {
        PATH: process.env.PATH,
        HOME: process.env.HOME,
        APP_PUBLIC_URL: "https://production.invalid",
        AUTH_CLIENT_SECRET: "production-secret",
        COMPOSE_FILE: "/nonexistent/production-compose.yml",
        COMPOSE_PROFILES: "unused-production-profile",
        DEV_STATE_DIR: "/production",
        AUTH_STATE_DIR: "/production",
      },
    };
    const result = spawnSync("docker", [...args, "--format", "json"], options);
    assert.equal(result.status, 0, result.stderr);
    const model = JSON.parse(result.stdout);
    assert.equal(model.name, "waypoint-dev");
    assert.deepEqual(Object.keys(model.services).sort(), ["auth", "backend", "frontend"]);
    assert.equal(model.volumes, undefined);
    const { backend, auth, frontend } = model.services;
    assert.equal(backend.build.dockerfile, "backend/Dockerfile");
    assert.equal(frontend.build.dockerfile, "frontend/Dockerfile");
    assert.equal(backend.image, "waypoint-dev-backend");
    assert.equal(frontend.image, "waypoint-dev-frontend");
    assert.equal(auth.image, "waypoint-dev-auth");
    assert.equal(
      backend.environment.NET_WORTH_ESTIMATOR_AUTH_ISSUER,
      config.identity.AUTH_PUBLIC_URL,
    );
    assert.equal(
      backend.environment.NET_WORTH_ESTIMATOR_AUTH_CLIENT_SECRET,
      config.identity.AUTH_CLIENT_SECRET,
    );
    // Compose escapes dollars when it serializes a reusable Compose document.
    assert.equal(
      backend.environment.NET_WORTH_ESTIMATOR_GUEST_SUBJECT,
      config.guestSubject.replaceAll("$", () => "$$"),
    );
    const interpolation = spawnSync("docker", [...args, "--environment"], options);
    assert.equal(interpolation.status, 0, interpolation.stderr);
    assert.ok(
      interpolation.stdout.split("\n").includes(`DEV_GUEST_SUBJECT=${config.guestSubject}`),
    );
    assert.equal(backend.environment.NET_WORTH_ESTIMATOR_AUTH_PROVIDER, "better-auth");
    assert.equal(backend.environment.NET_WORTH_ESTIMATOR_AUTHZ_DB, "/data/authorization.db");
    assert.equal(backend.environment.NET_WORTH_ESTIMATOR_DB, "/data/net-worth-estimator.db");
    assert.equal(backend.user, `${process.getuid()}:${process.getgid()}`);
    assert.equal(backend.volumes[0].source, resolve("tmp/dev/data"));
    assert.deepEqual(
      auth.volumes.map((v) => v.source),
      [resolve("tmp/dev/auth")],
    );
    for (const service of Object.values(model.services))
      assert.equal(service.ports[0].host_ip, "127.0.0.1");
    assert.equal(backend.depends_on.auth.condition, "service_healthy");
    assert.equal(frontend.depends_on.backend.condition, "service_healthy");
  } finally {
    await rm(dir, { recursive: true, force: true });
  }
});

test("dev Compose image names are isolated by project", () => {
  const imagesFor = (source) => {
    const config = { ...source, guestSubject: source.guestSubject || "fixture-guest" };
    const result = spawnSync(
      "docker",
      ["compose", "--env-file", "/dev/null", "-f", resolve("docker-compose.dev.yml"), "config", "--format", "json"],
      { encoding: "utf8", env: { PATH: process.env.PATH, HOME: process.env.HOME, ...composeEnvironment(config) } },
    );
    assert.equal(result.status, 0, result.stderr);
    const model = JSON.parse(result.stdout);
    assert.equal(model.name, composeEnvironment(config).DEV_PROJECT);
    return Object.values(model.services).map((service) => service.image).sort();
  };
  const canonical = imagesFor(newConfig(fileSource));
  const slot = imagesFor(newConfig(fileSource, undefined, { slot: "shots" }));
  assert.deepEqual(canonical, ["waypoint-dev-auth", "waypoint-dev-backend", "waypoint-dev-frontend"]);
  assert.deepEqual(slot, ["waypoint-dev-shots-auth", "waypoint-dev-shots-backend", "waypoint-dev-shots-frontend"]);
  assert.ok(slot.every((image) => !canonical.includes(image)));
});

test("generated configuration persists without replacing credentials", async () => {
  const dir = await mkdtemp(resolve(tmpdir(), "waypoint-dev-config-"));
  try {
    const config = await loadConfig(dir, true, fileSource);
    assert.equal((await stat(resolve(dir, "config.json"))).mode & 0o777, 0o600);
    const again = await loadConfig(dir, true, fileSource);
    assert.ok(config.identity.AUTH_CLIENT_SECRET === again.identity.AUTH_CLIENT_SECRET);
    config.source = { file: "/private/other-backup.db" };
    await saveConfig(dir, config);
    assert.deepEqual((await loadConfig(dir, false)).source, config.source);
    assert.ok(
      (await loadConfig(dir, false)).identity.TEST_AUTH_USER_PASSWORD ===
        again.identity.TEST_AUTH_USER_PASSWORD,
    );
  } finally {
    await rm(dir, { recursive: true, force: true });
  }
});

test("tailnet origins require HTTPS, the same full DNS name, and the fixed public ports", () => {
  const host = "test-node.example.ts.net";
  const config = newConfig(fileSource, host);
  assert.equal(config.identity.APP_PUBLIC_URL, `https://${host}:5178`);
  assert.equal(config.identity.AUTH_PUBLIC_URL, `https://${host}:8000`);
  assert.equal(
    originProfile(config.identity.APP_PUBLIC_URL, config.identity.AUTH_PUBLIC_URL),
    host,
  );
  assert.equal(settings(config).appUrl, config.identity.APP_PUBLIC_URL);
  assert.throws(() => tailnetOrigins("100.100.100.100"), /DNS name/);
  assert.throws(() => tailnetOrigins("outside.example.com"), /DNS name/);
  for (const issuer of [
    `http://${host}:8000`,
    "https://other.example.ts.net:8000",
    `https://${host}:9000`,
  ]) {
    assert.throws(() =>
      settings({ ...config, identity: { ...config.identity, AUTH_PUBLIC_URL: issuer } }),
    );
  }
});

test("changing origin profiles does not silently overwrite existing identity configuration", async () => {
  const dir = await mkdtemp(resolve(tmpdir(), "waypoint-dev-origins-"));
  try {
    const config = await loadConfig(dir, true, fileSource);
    await assert.rejects(
      () => loadConfig(dir, true, fileSource, "test-node.example.ts.net"),
      /another origin/,
    );
    assert.ok(
      (await loadConfig(dir, false)).identity.AUTH_CLIENT_SECRET ===
        config.identity.AUTH_CLIENT_SECRET,
    );
    assert.equal((await loadConfig(dir, false)).identity.APP_PUBLIC_URL, "http://localhost:5178");
  } finally {
    await rm(dir, { recursive: true, force: true });
  }
});

test("operation locks reject overlap and recover an interrupted process", async () => {
  const dir = await mkdtemp(resolve(tmpdir(), "waypoint-dev-lock-"));
  try {
    await withLock(dir, async () => {
      assert.equal(Number(await readFile(resolve(dir, "operation.lock"), "utf8")), process.pid);
      await assert.rejects(() => withLock(dir, async () => {}), /active/);
    });
    await writeFile(resolve(dir, "operation.lock"), "2147483647", { mode: 0o600 });
    let completed = false;
    await withLock(dir, async () => {
      completed = true;
    });
    assert.equal(completed, true);
    await assert.rejects(() => stat(resolve(dir, "operation.lock")), { code: "ENOENT" });
    await assert.rejects(
      () =>
        withLock(dir, async () => {
          throw new Error("operation failed");
        }),
      /operation failed/,
    );
    await assert.rejects(() => stat(resolve(dir, "operation.lock")), { code: "ENOENT" });
  } finally {
    await rm(dir, { recursive: true, force: true });
  }
});

test("non-file and relative snapshot sources are rejected", async () => {
  const dir = await mkdtemp(resolve(tmpdir(), "waypoint-dev-nosource-"));
  try {
    assert.throws(() => newConfig(), /Snapshot source must be an absolute file path/);
    assert.throws(() => newConfig({ file: "relative/backup.db" }), /absolute file path/);
    assert.throws(() => newConfig("backup.db"), /absolute file path/);
    assert.throws(
      () => settings({ ...newConfig(fileSource), source: { file: "relative/backup.db" } }),
      /absolute file path/,
    );
    await assert.rejects(() => loadConfig(dir, true), /absolute file path/);
    await assert.rejects(() => stat(resolve(dir, "config.json")), { code: "ENOENT" });
  } finally {
    await rm(dir, { recursive: true, force: true });
  }
});

test("snapshot copies from a file source", async () => {
  const dir = await mkdtemp(resolve(tmpdir(), "waypoint-dev-snapshot-"));
  try {
    const sourcePath = resolve(dir, "backup.db");
    const sourceDb = new DatabaseSync(sourcePath);
    sourceDb.exec(
      "CREATE TABLE model_metadata (user_id TEXT, id TEXT, document_present INTEGER); CREATE TABLE users (id TEXT);",
    );
    sourceDb.close();
    const destination = await snapshot({ source: { file: sourcePath } }, dir);
    const copies = new DatabaseSync(destination, { readOnly: true });
    copies.close();
  } finally {
    await rm(dir, { recursive: true, force: true });
  }
});
