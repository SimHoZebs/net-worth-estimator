import assert from "node:assert/strict";
import { spawn, spawnSync } from "node:child_process";
import { existsSync, lstatSync, mkdirSync, mkdtempSync, readdirSync, rmSync, statSync, symlinkSync, utimesSync, writeFileSync } from "node:fs";
import { homedir } from "node:os";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";
import test from "node:test";
import {
  createOwnedTempDir,
  devTmpRoot,
  ensureDevTmp,
  isTmpPath,
  resolveDevTmp,
  sweepDeadOwnedTempDirs,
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

// Owned temp dirs (the migration tools build dir) must not outlive their
// run: not on normal exit, not on a termination signal, and not after a
// hard kill. Signal behavior is exercised in a child process because the
// handler re-raises the signal, which would kill this test runner.
const ownedChildSource = `
import { writeFileSync } from "node:fs";
import { join } from "node:path";
import { createOwnedTempDir } from ${JSON.stringify(new URL("./lib/dev-tmp.mjs", import.meta.url).href)};
const { dir } = createOwnedTempDir(process.argv[3]);
writeFileSync(join(dir, "dummy.txt"), "x");
if (process.argv[2] === "wait-many") {
  for (let i = 0; i < 3000; i++) writeFileSync(join(dir, "f" + i + ".txt"), "x");
}
process.stdout.write(dir + "\\n");
if (process.argv[2].startsWith("wait")) setInterval(() => {}, 1000);
`;

async function spawnOwnedChild(t, mode) {
  const scratch = makeScratch("nwe-owned-child-");
  t.after(() => rmSync(scratch, { recursive: true, force: true }));
  const script = join(scratch, "child.mjs");
  writeFileSync(script, ownedChildSource);
  const child = spawn(process.execPath, [script, mode, scratch]);
  let stderr = "";
  child.stderr.setEncoding("utf8");
  child.stderr.on("data", (chunk) => {
    stderr += chunk;
  });
  const exitPromise = new Promise((resolve) => {
    child.once("exit", (code, signal) => resolve({ code, signal }));
  });
  const dir = await new Promise((resolve, reject) => {
    let out = "";
    child.stdout.setEncoding("utf8");
    child.stdout.on("data", (chunk) => {
      out += chunk;
      const newline = out.indexOf("\n");
      if (newline >= 0) resolve(out.slice(0, newline));
    });
    child.once("exit", () => reject(new Error(`owned-temp child exited before ready: ${stderr}`)));
  });
  return { child, dir, exitPromise };
}

test("an owned temp dir is removed on normal exit", async (t) => {
  const { dir, exitPromise } = await spawnOwnedChild(t, "exit");
  const { code, signal } = await exitPromise;
  assert.equal(code, 0);
  assert.equal(signal, null);
  assert.equal(existsSync(dir), false);
});

for (const signal of ["SIGTERM", "SIGINT", "SIGHUP"]) {
  test(`an owned temp dir is removed on ${signal} and the child still dies by ${signal}`, async (t) => {
    const { child, dir, exitPromise } = await spawnOwnedChild(t, "wait");
    assert.ok(existsSync(join(dir, "dummy.txt")));
    child.kill(signal);
    const { code, signal: exitSignal } = await exitPromise;
    assert.equal(code, null);
    assert.equal(exitSignal, signal);
    assert.equal(existsSync(dir), false);
  });
}

// A second identical signal lands while the first cleanup is still
// removing thousands of files. The listener stays registered during
// removal (registered with `on`, not `once`), so the repeat queues
// instead of taking the default action and killing the child mid-removal.
for (const signal of ["SIGTERM", "SIGINT"]) {
  test(`an owned temp dir with many files is removed despite a second ${signal} during cleanup`, async (t) => {
    const { child, dir, exitPromise } = await spawnOwnedChild(t, "wait-many");
    assert.ok(existsSync(join(dir, "f2999.txt")));
    child.kill(signal);
    await new Promise((resolve) => setTimeout(resolve, 15));
    child.kill(signal);
    const { code, signal: exitSignal } = await exitPromise;
    assert.equal(code, null);
    assert.equal(exitSignal, signal);
    assert.equal(existsSync(dir), false);
    // Not even the renamed-aside trash sibling may remain.
    const leftovers = readdirSync(dirname(dir)).filter((name) => name.includes("nwe-migration-tools-"));
    assert.deepEqual(leftovers, []);
  });
}

test("a hard-killed owned temp dir is swept by the next createOwnedTempDir", async (t) => {
  const { child, dir, exitPromise } = await spawnOwnedChild(t, "wait");
  child.kill("SIGKILL");
  const { code, signal } = await exitPromise;
  assert.equal(code, null);
  assert.equal(signal, "SIGKILL");
  assert.ok(existsSync(dir), "SIGKILL strands the directory for the next run to sweep");
  const owned = createOwnedTempDir(dirname(dir));
  t.after(() => owned.cleanup());
  assert.equal(existsSync(dir), false);
  owned.cleanup();
});

test("owned temp dirs are swept only when their owner pid is dead", (t) => {
  const scratch = makeScratch("nwe-owned-sweep-");
  t.after(() => rmSync(scratch, { recursive: true, force: true }));
  const deadPid = spawnSync(process.execPath, ["-e", ""]).pid;
  assert.ok(deadPid);
  assert.throws(() => process.kill(deadPid, 0), (error) => error.code === "ESRCH");

  const deadName = `nwe-migration-tools-${deadPid}-dead00`;
  const deadDir = join(scratch, deadName);
  mkdirSync(join(deadDir, "bin"), { recursive: true });
  writeFileSync(join(deadDir, "bin", "tool"), "x");
  // A directory renamed aside mid-removal by a hard-killed run.
  const removingName = `.nwe-migration-tools-${deadPid}-dead00.removing`;
  const removingDir = join(scratch, removingName);
  mkdirSync(removingDir, { recursive: true });
  writeFileSync(join(removingDir, "tool"), "x");
  const deadFileName = `nwe-migration-tools-${deadPid}-afile0`;
  writeFileSync(join(scratch, deadFileName), "x");
  const linkTarget = join(scratch, "link-target");
  mkdirSync(linkTarget);
  writeFileSync(join(linkTarget, "tool"), "x");
  const deadLinkName = `nwe-migration-tools-${deadPid}-link00`;
  symlinkSync(linkTarget, join(scratch, deadLinkName));
  const liveName = `nwe-migration-tools-${process.pid}-live00`;
  mkdirSync(join(scratch, liveName));
  mkdirSync(join(scratch, "unrelated-fixture"));

  assert.deepEqual([...sweepDeadOwnedTempDirs(scratch)].sort(), [deadName, removingName].sort());
  assert.equal(existsSync(deadDir), false);
  assert.equal(existsSync(removingDir), false);
  assert.ok(existsSync(join(scratch, liveName)), "a live owner's directory is kept");
  assert.ok(existsSync(join(scratch, deadFileName)), "a plain file is never swept");
  assert.ok(lstatSync(join(scratch, deadLinkName)).isSymbolicLink(), "a symlink is never swept");
  assert.ok(existsSync(join(linkTarget, "tool")), "the symlink target is untouched");
  assert.ok(existsSync(join(scratch, "unrelated-fixture")));

  const signals = ["SIGINT", "SIGTERM", "SIGHUP", "exit"];
  const listenerCounts = Object.fromEntries(signals.map((name) => [name, process.listenerCount(name)]));
  const owned = createOwnedTempDir(scratch);
  t.after(() => owned.cleanup());
  assert.ok(owned.dir.startsWith(join(scratch, `nwe-migration-tools-${process.pid}-`)));
  assert.ok(existsSync(owned.dir));
  assert.ok(existsSync(join(scratch, liveName)), "creating a dir keeps live-owner siblings");
  writeFileSync(join(owned.dir, "dummy.txt"), "x");
  owned.cleanup();
  assert.equal(existsSync(owned.dir), false);
  owned.cleanup();
  for (const name of signals) assert.equal(process.listenerCount(name), listenerCounts[name], name);
});
