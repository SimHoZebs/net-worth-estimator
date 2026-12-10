import assert from "node:assert/strict";
import { spawnSync } from "node:child_process";
import { existsSync, mkdirSync, mkdtempSync, rmSync, statSync, symlinkSync, utimesSync, writeFileSync } from "node:fs";
import { homedir } from "node:os";
import { join } from "node:path";
import { fileURLToPath } from "node:url";
import test from "node:test";
import {
  CACHE_LAST_USED_NAME,
  devTmpRoot,
  ensureDevTmp,
  isTmpPath,
  pruneCacheEntries,
  resolveDevTmp,
  touchLastUsed,
} from "./lib/dev-tmp.mjs";

// Fixtures live under the resolved dev temp root, never os.tmpdir(): this
// suite exists to keep development temp files off /tmp. The resolved (and
// created) tmpdir, not devTmpRoot(), is the parent: with an explicit
// non-/tmp TMPDIR (the CI gate shape) the formula root may not exist yet.
const scratchBase = ensureDevTmp().tmpdir;
const makeScratch = (prefix) => mkdtempSync(join(scratchBase, prefix));

function passwdHome() {
  const result = spawnSync("getent", ["passwd", String(process.getuid?.() ?? "")], { encoding: "utf8" });
  const homeField = result.status === 0 ? result.stdout.split(":")[5]?.trim() : "";
  return homeField || homedir();
}

const home = "/home/tester";
const expectedRoot = "/home/tester/.cache/net-worth-estimator/tmp";

function shellWithTmp(env, options = {}) {
  const helper = fileURLToPath(new URL("./lib/dev-tmp.sh", import.meta.url));
  const childEnv = { ...process.env, ...env };
  for (const name of ["TMPDIR", "GOTMPDIR", "HOME", "XDG_CACHE_HOME", "NWE_DEV_TMP_ROOT"]) {
    if (!(name in env)) delete childEnv[name];
  }
  const result = spawnSync(
    "sh",
    ["-c", '. "$1"; printf "%s|%s" "${TMPDIR:-}" "${GOTMPDIR:-}"', "sh", helper],
    { encoding: "utf8", env: childEnv, cwd: options.cwd },
  );
  assert.equal(result.status, 0, result.stderr);
  return { values: result.stdout.split("|"), stderr: result.stderr };
}

test("resolveDevTmp redirects unset, empty, and /tmp TMPDIR to the on-disk dev root", () => {
  assert.deepEqual(resolveDevTmp({}, home), {
    devTmpRoot: expectedRoot,
    tmpdir: expectedRoot,
    gotmpdir: expectedRoot,
  });
  for (const tmp of ["/tmp", "/tmp/", "/tmp/opencode", "/tmp/someone/else", "/private/tmp", "/private/tmp/x"]) {
    assert.equal(isTmpPath(tmp), true, tmp);
    assert.equal(resolveDevTmp({ TMPDIR: tmp }, home).tmpdir, expectedRoot, tmp);
    assert.equal(resolveDevTmp({ GOTMPDIR: tmp }, home).gotmpdir, expectedRoot, tmp);
  }
  assert.equal(resolveDevTmp({ TMPDIR: "", GOTMPDIR: "   " }, home).tmpdir, expectedRoot);
  assert.equal(resolveDevTmp({ TMPDIR: "", GOTMPDIR: "   " }, home).gotmpdir, expectedRoot);
  assert.equal(isTmpPath("/tmpfoo"), false);
  assert.equal(isTmpPath("/var/tmp"), false);
});

test("resolveDevTmp respects an explicit non-/tmp TMPDIR and GOTMPDIR", () => {
  assert.deepEqual(
    resolveDevTmp({ TMPDIR: "/ci/workspace/tmp/gate" }, home),
    {
      devTmpRoot: expectedRoot,
      tmpdir: "/ci/workspace/tmp/gate",
      gotmpdir: "/ci/workspace/tmp/gate",
    },
  );
  const both = resolveDevTmp(
    { TMPDIR: "/ci/workspace/tmp/gate", GOTMPDIR: "/ci/go-work" },
    home,
  );
  assert.equal(both.tmpdir, "/ci/workspace/tmp/gate");
  assert.equal(both.gotmpdir, "/ci/go-work");
  const padded = resolveDevTmp({ TMPDIR: "  /ci/workspace/tmp/gate  " }, home);
  assert.equal(padded.tmpdir, "/ci/workspace/tmp/gate");
});

test("resolveDevTmp absolutizes relative TMPDIR and GOTMPDIR against the cwd", () => {
  const cwd = "/work/project";
  assert.deepEqual(resolveDevTmp({ TMPDIR: "chosen/tmp" }, home, cwd), {
    devTmpRoot: expectedRoot,
    tmpdir: "/work/project/chosen/tmp",
    gotmpdir: "/work/project/chosen/tmp",
  });
  const go = resolveDevTmp({ TMPDIR: "chosen", GOTMPDIR: "go-work" }, home, cwd);
  assert.equal(go.tmpdir, "/work/project/chosen");
  assert.equal(go.gotmpdir, "/work/project/go-work");
  // A relative value that lands under /tmp is redirected like /tmp itself.
  assert.equal(resolveDevTmp({ TMPDIR: "x" }, home, "/tmp").tmpdir, expectedRoot);
});

test("resolveDevTmp detects /tmp through a symlink ancestor", (t) => {
  // Link straight at /tmp itself: no fixture needs creating under /tmp.
  const linkBase = makeScratch("nwe-dev-tmp-link-");
  t.after(() => rmSync(linkBase, { recursive: true, force: true }));
  const link = join(linkBase, "link-into-tmp");
  symlinkSync("/tmp", link);
  assert.equal(resolveDevTmp({ TMPDIR: link }, home).tmpdir, expectedRoot);
  assert.equal(resolveDevTmp({ GOTMPDIR: link }, home).gotmpdir, expectedRoot);
});

test("the dev root honors an absolute XDG_CACHE_HOME outside /tmp and falls back under /tmp", () => {
  assert.equal(
    devTmpRoot({ XDG_CACHE_HOME: "/xdg/cache" }, home),
    "/xdg/cache/net-worth-estimator/tmp",
  );
  assert.equal(devTmpRoot({ XDG_CACHE_HOME: "relative/cache" }, home), expectedRoot);
  assert.equal(devTmpRoot({ XDG_CACHE_HOME: "" }, home), expectedRoot);
  assert.equal(devTmpRoot({ XDG_CACHE_HOME: "/tmp/xdg-cache" }, home), expectedRoot);
  assert.equal(devTmpRoot({ XDG_CACHE_HOME: "/private/tmp/xdg-cache" }, home), expectedRoot);
});

test("NWE_DEV_TMP_ROOT is accepted only when absolute and outside /tmp", () => {
  const accepted = resolveDevTmp({ NWE_DEV_TMP_ROOT: "/custom/devtmp" }, home);
  assert.equal(accepted.devTmpRoot, "/custom/devtmp");
  assert.equal(accepted.tmpdir, "/custom/devtmp");
  assert.equal(accepted.gotmpdir, "/custom/devtmp");
  // An explicit non-/tmp TMPDIR still wins over the accepted root.
  assert.equal(
    resolveDevTmp({ NWE_DEV_TMP_ROOT: "/custom/devtmp", TMPDIR: "/ci/gate" }, home).tmpdir,
    "/ci/gate",
  );
  assert.equal(
    resolveDevTmp({ NWE_DEV_TMP_ROOT: "  /custom/devtmp  " }, home).devTmpRoot,
    "/custom/devtmp",
  );
  assert.equal(devTmpRoot({ NWE_DEV_TMP_ROOT: "relative/root" }, home), expectedRoot);
  assert.equal(devTmpRoot({ NWE_DEV_TMP_ROOT: "/tmp/root" }, home), expectedRoot);
});

test("ensureDevTmp creates the dev root mode 700 and exports both variables", (t) => {
  const scratch = makeScratch("nwe-dev-tmp-");
  t.after(() => rmSync(scratch, { recursive: true, force: true }));
  const env = { XDG_CACHE_HOME: join(scratch, "cache") };
  const resolved = ensureDevTmp(env);
  const root = join(scratch, "cache", "net-worth-estimator", "tmp");
  assert.equal(resolved.tmpdir, root);
  assert.equal(env.TMPDIR, root);
  assert.equal(env.GOTMPDIR, root);
  assert.equal(env.NWE_DEV_TMP_ROOT, root);
  assert.equal(statSync(root).mode & 0o777, 0o700);

  const explicit = { TMPDIR: join(scratch, "chosen"), GOTMPDIR: join(scratch, "go-work") };
  const kept = ensureDevTmp(explicit);
  assert.equal(kept.tmpdir, explicit.TMPDIR);
  assert.equal(kept.gotmpdir, explicit.GOTMPDIR);
  assert.ok(existsSync(explicit.TMPDIR));
  assert.ok(existsSync(explicit.GOTMPDIR));
});

test("ensureDevTmp prunes only wholly stale real go-build directories under GOTMPDIR", (t) => {
  const scratch = makeScratch("nwe-dev-tmp-go-");
  t.after(() => rmSync(scratch, { recursive: true, force: true }));
  const now = Date.now();
  const day = 24 * 60 * 60 * 1000;
  const old = new Date(now - 3 * day);
  const goRoot = join(scratch, "go-root");
  const tmpRoot = join(scratch, "tmp-root");

  const staleEmpty = join(goRoot, "go-build-old");
  const recentEmpty = join(goRoot, "go-buildrecent");
  const staleTreeRecentFile = join(goRoot, "go-build-tree");
  const other = join(goRoot, "waypoint-fixture");
  const staleInTmpRoot = join(tmpRoot, "go-build-old");
  for (const dir of [staleEmpty, recentEmpty, staleTreeRecentFile, other, staleInTmpRoot])
    mkdirSync(dir, { recursive: true });
  const recentFile = join(staleTreeRecentFile, "work.o");
  writeFileSync(recentFile, "x");
  const linkTarget = join(scratch, "link-target");
  mkdirSync(linkTarget, { recursive: true });
  const goLink = join(goRoot, "go-build-link");
  symlinkSync(linkTarget, goLink);
  const goFile = join(goRoot, "go-build-file");
  writeFileSync(goFile, "x");
  for (const path of [staleEmpty, other, staleInTmpRoot, linkTarget, goFile])
    utimesSync(path, old, old);
  utimesSync(staleTreeRecentFile, old, old);

  ensureDevTmp({ TMPDIR: tmpRoot, GOTMPDIR: goRoot }, undefined, { now });

  assert.equal(existsSync(staleEmpty), false);
  assert.ok(existsSync(staleTreeRecentFile), "a recent file inside keeps the tree");
  assert.ok(existsSync(recentEmpty));
  assert.ok(existsSync(other));
  assert.ok(existsSync(goLink), "a symlink is never pruned");
  assert.ok(existsSync(linkTarget));
  assert.ok(existsSync(goFile), "a plain file is never pruned");
  assert.ok(existsSync(staleInTmpRoot), "pruning is scoped to GOTMPDIR, not TMPDIR");
});

test("the shell helper redirects /tmp and respects explicit directories", (t) => {
  const scratch = makeScratch("nwe-dev-tmp-sh-");
  t.after(() => rmSync(scratch, { recursive: true, force: true }));
  const cacheHome = join(scratch, "cache");
  const root = join(cacheHome, "net-worth-estimator", "tmp");

  assert.deepEqual(shellWithTmp({ XDG_CACHE_HOME: cacheHome }).values, [root, root]);
  assert.equal(statSync(root).mode & 0o777, 0o700);
  assert.deepEqual(
    shellWithTmp({ XDG_CACHE_HOME: cacheHome, TMPDIR: "/tmp", GOTMPDIR: "/tmp/opencode" }).values,
    [root, root],
  );
  assert.deepEqual(
    shellWithTmp({ XDG_CACHE_HOME: cacheHome, TMPDIR: "  /tmp  ", GOTMPDIR: "   " }).values,
    [root, root],
  );

  const chosen = makeScratch("nwe-dev-tmp-chosen-");
  t.after(() => rmSync(chosen, { recursive: true, force: true }));
  assert.deepEqual(
    shellWithTmp({ XDG_CACHE_HOME: cacheHome, TMPDIR: `  ${chosen}  ` }).values,
    [chosen, chosen],
  );
});

test("the shell helper falls back to the passwd home when HOME is unset", () => {
  const expected = join(passwdHome(), ".cache", "net-worth-estimator", "tmp");
  assert.deepEqual(shellWithTmp({}).values, [expected, expected]);
});

test("the shell helper absolutizes a relative TMPDIR against $PWD", (t) => {
  const scratch = makeScratch("nwe-dev-tmp-rel-");
  t.after(() => rmSync(scratch, { recursive: true, force: true }));
  const cacheHome = join(scratch, "cache");
  const chosen = join(scratch, "relative-chosen");
  assert.deepEqual(
    shellWithTmp({ XDG_CACHE_HOME: cacheHome, TMPDIR: "relative-chosen" }, { cwd: scratch }).values,
    [chosen, chosen],
  );
});

test("the shell helper warns and leaves TMPDIR unchanged when the root is unwritable", () => {
  const result = shellWithTmp({ XDG_CACHE_HOME: "/proc/nwe-dev-tmp-cache" });
  assert.deepEqual(result.values, ["", ""]);
  assert.match(result.stderr, /warning: cannot create \/proc\/nwe-dev-tmp-cache\/net-worth-estimator\/tmp/);
});

test("the shell helper prunes only wholly stale real go-build directories under GOTMPDIR", (t) => {
  const scratch = makeScratch("nwe-dev-tmp-sh-go-");
  t.after(() => rmSync(scratch, { recursive: true, force: true }));
  const cacheHome = join(scratch, "cache");
  const root = join(cacheHome, "net-worth-estimator", "tmp");
  const old = new Date(Date.now() - 3 * 24 * 60 * 60 * 1000);
  const stale = join(root, "go-build-old");
  mkdirSync(stale, { recursive: true });
  utimesSync(stale, old, old);
  const target = join(scratch, "link-target");
  mkdirSync(target, { recursive: true });
  const link = join(root, "go-build-link");
  symlinkSync(target, link);
  const file = join(root, "go-build-file");
  writeFileSync(file, "x");
  utimesSync(file, old, old);

  shellWithTmp({ XDG_CACHE_HOME: cacheHome });
  assert.equal(existsSync(stale), false);
  assert.ok(existsSync(link));
  assert.ok(existsSync(target));
  assert.ok(existsSync(file));
});

test("pruneCacheEntries removes old and surplus entries but spares current, recent, and locked ones", async (t) => {
  const scratch = makeScratch("nwe-prune-cache-");
  t.after(() => rmSync(scratch, { recursive: true, force: true }));
  // Real-clock ages on the marker file: claiming the prune lock bumps the
  // entry *directory* mtime, so usage must ride on the marker, and a fixed
  // past `now` would mask a broken post-claim recheck anyway.
  const now = Date.now();
  const minute = 60 * 1000;
  const hour = 60 * minute;
  const day = 24 * hour;

  const make = (name, usedAgoMs, lockAgoMs = null) => {
    const dir = join(scratch, name);
    mkdirSync(join(dir, "bin"), { recursive: true });
    writeFileSync(join(dir, "bin", "tool"), "x");
    if (lockAgoMs !== null) {
      mkdirSync(join(dir, "lock"));
      const lockTime = new Date(now - lockAgoMs);
      utimesSync(join(dir, "lock"), lockTime, lockTime);
    }
    const usedAt = new Date(now - usedAgoMs);
    const marker = join(dir, CACHE_LAST_USED_NAME);
    writeFileSync(marker, "");
    utimesSync(marker, usedAt, usedAt);
    utimesSync(dir, usedAt, usedAt);
    return dir;
  };

  const kept = [
    make("current", 10 * day),
    // Fresh lock: a builder is working in this very old entry.
    make("locked", 10 * day, 0),
    make("recent", 5 * minute),
    make("newest-a", 90 * minute),
    make("newest-b", 100 * minute),
    // Surplus by rank, but a (stale) lock exists: rank-based deletion
    // keeps any locked entry; only age-based deletion may take a stale lock.
    make("surplus-stale-lock", 130 * minute, day),
  ];
  const removedDirs = [
    // Age-based: lock is stale and the entry is over maxAge, so the pruner
    // takes the lock over and removes it.
    make("locked-stale", 10 * day, day),
    make("too-old", 3 * day),
    make("surplus-c", 110 * minute),
    make("surplus-d", 120 * minute),
  ];
  const plainFile = join(scratch, "a-file");
  writeFileSync(plainFile, "x");
  const oldTime = new Date(now - 10 * day);
  utimesSync(plainFile, oldTime, oldTime);
  const hidden = make(".hidden", 10 * day);

  const removed = await pruneCacheEntries(scratch, { currentKey: "current", now });
  assert.deepEqual([...removed].sort(), ["locked-stale", "surplus-c", "surplus-d", "too-old"]);
  for (const dir of kept) assert.ok(existsSync(dir), dir);
  for (const dir of removedDirs) assert.equal(existsSync(dir), false, dir);
  assert.ok(existsSync(plainFile));
  assert.ok(existsSync(hidden));
  // The kept locked entries still hold their builder locks untouched.
  assert.ok(existsSync(join(scratch, "locked", "lock")));
  assert.ok(existsSync(join(scratch, "surplus-stale-lock", "lock")));

  // A missing cache root is a no-op, not an error.
  assert.deepEqual(await pruneCacheEntries(join(scratch, "absent"), { now }), []);
});

test("pruneCacheEntries actually removes a real stale entry under a real clock", async (t) => {
  const scratch = makeScratch("nwe-prune-stale-");
  t.after(() => rmSync(scratch, { recursive: true, force: true }));
  const stale = new Date(Date.now() - 3 * 24 * 60 * 60 * 1000);
  // Marker-based usage: the marker is three days old.
  const marked = join(scratch, "stale-key");
  mkdirSync(join(marked, "bin"), { recursive: true });
  writeFileSync(join(marked, "bin", "tool"), "x");
  const marker = join(marked, CACHE_LAST_USED_NAME);
  writeFileSync(marker, "");
  utimesSync(marker, stale, stale);
  // Fallback: no marker (an entry from before markers existed), judged by
  // the entry directory mtime.
  const legacy = join(scratch, "legacy-key");
  mkdirSync(join(legacy, "bin"), { recursive: true });
  writeFileSync(join(legacy, "bin", "tool"), "x");
  utimesSync(legacy, stale, stale);

  const removed = await pruneCacheEntries(scratch, {});
  assert.deepEqual([...removed].sort(), ["legacy-key", "stale-key"]);
  assert.equal(existsSync(marked), false);
  assert.equal(existsSync(legacy), false);
});

test("pruneCacheEntries aborts when the marker is touched between claim and delete", async (t) => {
  const scratch = makeScratch("nwe-prune-touch-race-");
  t.after(() => rmSync(scratch, { recursive: true, force: true }));
  const dir = join(scratch, "raced-key");
  mkdirSync(join(dir, "bin"), { recursive: true });
  writeFileSync(join(dir, "bin", "tool"), "x");
  const marker = join(dir, CACHE_LAST_USED_NAME);
  writeFileSync(marker, "");
  const stale = new Date(Date.now() - 3 * 24 * 60 * 60 * 1000);
  utimesSync(marker, stale, stale);
  utimesSync(dir, stale, stale);

  const removed = await pruneCacheEntries(scratch, {
    onClaimed: async (entryPath) => {
      // A suite uses the entry after the pruner claimed its lock.
      await touchLastUsed(entryPath);
    },
  });
  assert.deepEqual(removed, []);
  assert.ok(existsSync(dir));
  // The claimed lock is released on abort; only the builder may hold one.
  assert.equal(existsSync(join(dir, "lock")), false);
  assert.ok(statSync(marker).mtimeMs > stale.getTime());
});

test("claiming the prune lock never changes the marker mtime", async (t) => {
  const scratch = makeScratch("nwe-prune-claim-marker-");
  t.after(() => rmSync(scratch, { recursive: true, force: true }));
  const dir = join(scratch, "claimed-key");
  mkdirSync(join(dir, "bin"), { recursive: true });
  writeFileSync(join(dir, "bin", "tool"), "x");
  const marker = join(dir, CACHE_LAST_USED_NAME);
  writeFileSync(marker, "");
  const stale = new Date(Date.now() - 3 * 24 * 60 * 60 * 1000);
  utimesSync(marker, stale, stale);
  const beforeClaim = statSync(marker).mtimeMs;

  let markerAtClaim = null;
  const removed = await pruneCacheEntries(scratch, {
    onClaimed: (entryPath) => {
      markerAtClaim = statSync(join(entryPath, CACHE_LAST_USED_NAME)).mtimeMs;
    },
  });
  assert.equal(markerAtClaim, beforeClaim);
  assert.deepEqual(removed, ["claimed-key"]);
  assert.equal(existsSync(dir), false);
});
