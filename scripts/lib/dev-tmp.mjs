// Shared on-disk development temp root for this repo.
//
// /tmp is RAM-backed on the dev machine, so development temp files and Go
// work directories live under
// ${XDG_CACHE_HOME:-$HOME/.cache}/net-worth-estimator/tmp instead. An
// explicit non-/tmp TMPDIR (CI, an operator choice) is respected; an unset,
// empty, relative-to-/tmp, canonical-/tmp, or /tmp TMPDIR is redirected to
// the dev temp root. Relative TMPDIR/GOTMPDIR values are absolutized
// first. NWE_DEV_TMP_ROOT (exported by a parent shell helper) is accepted
// only when absolute and not under /tmp. The shell twin is
// scripts/lib/dev-tmp.sh; keep the two definitions in step.
import {
	chmodSync,
	existsSync,
	lstatSync,
	mkdirSync,
	mkdtempSync,
	readdirSync,
	realpathSync,
	renameSync,
	rmSync,
} from "node:fs";
import { homedir } from "node:os";
import { basename, dirname, isAbsolute, join, resolve } from "node:path";

const DAY_MS = 24 * 60 * 60 * 1000;
export const STALE_GO_BUILD_MS = 2 * DAY_MS;

const TMP_ROOTS = ["/tmp", "/private/tmp"];

export function isTmpPath(path) {
	return TMP_ROOTS.some(
		(root) => path === root || path.startsWith(`${root}/`),
	);
}

// Resolve symlinks in the nearest existing ancestor so a path that enters
// /tmp through a symlink (or /tmp itself, which is /private/tmp on macOS)
// is still detected.
function canonicalPath(path) {
	const rest = [];
	let current = path;
	for (;;) {
		try {
			return join(realpathSync(current), ...rest);
		} catch {
			const parent = dirname(current);
			if (parent === current) return path;
			rest.unshift(basename(current));
			current = parent;
		}
	}
}

function pointsAtTmp(absolutePath) {
	return isTmpPath(absolutePath) || isTmpPath(canonicalPath(absolutePath));
}

function explicitValue(env, name) {
	const value = env[name]?.trim();
	return value ? value : undefined;
}

export function cacheHome(env = process.env, home = homedir()) {
	const xdg = explicitValue(env, "XDG_CACHE_HOME");
	if (xdg && isAbsolute(xdg) && !pointsAtTmp(xdg)) return xdg;
	return join(home, ".cache");
}

function acceptedDevTmpRoot(env) {
	const root = explicitValue(env, "NWE_DEV_TMP_ROOT");
	if (root && isAbsolute(root) && !pointsAtTmp(root)) return root;
	return null;
}

export function devTmpRoot(env = process.env, home = homedir()) {
	return (
		acceptedDevTmpRoot(env) ??
		join(cacheHome(env, home), "net-worth-estimator", "tmp")
	);
}

function absolutized(env, name, cwd) {
	const value = explicitValue(env, name);
	if (!value) return undefined;
	return isAbsolute(value) ? value : resolve(cwd, value);
}

export function resolveDevTmp(env = process.env, home = homedir(), cwd = process.cwd()) {
	const root = devTmpRoot(env, home);
	const explicitTmp = absolutized(env, "TMPDIR", cwd);
	const tmpdir = explicitTmp && !pointsAtTmp(explicitTmp) ? explicitTmp : root;
	const explicitGo = absolutized(env, "GOTMPDIR", cwd);
	const gotmpdir =
		explicitGo && !pointsAtTmp(explicitGo) ? explicitGo : tmpdir;
	return { devTmpRoot: root, tmpdir, gotmpdir };
}

// Interrupted Go builds leave go-build* work directories behind. They are
// useless days later, but a live build keeps refreshing files inside its
// directory, so a directory is dropped only when it is a real directory
// (never a symlink or plain file) and the newest mtime anywhere inside its
// tree is also stale.
function newestMtimeMs(dir) {
	let newest = lstatSync(dir).mtimeMs;
	const stack = [dir];
	while (stack.length > 0) {
		const current = stack.pop();
		let names;
		try {
			names = readdirSync(current);
		} catch {
			continue;
		}
		for (const name of names) {
			const path = join(current, name);
			let info;
			try {
				info = lstatSync(path);
			} catch {
				continue;
			}
			if (info.mtimeMs > newest) newest = info.mtimeMs;
			if (info.isDirectory()) stack.push(path);
		}
	}
	return newest;
}

function pruneStaleGoBuildDirs(dir, now, maxAgeMs) {
	let names;
	try {
		names = readdirSync(dir);
	} catch {
		return;
	}
	for (const name of names) {
		if (!name.startsWith("go-build")) continue;
		const path = join(dir, name);
		try {
			const info = lstatSync(path);
			if (!info.isDirectory() || info.isSymbolicLink()) continue;
			// The newest mtime in the tree is at least the directory's own,
			// so a fresh top-level mtime settles it without walking.
			if (now - info.mtimeMs <= maxAgeMs) continue;
			if (now - newestMtimeMs(path) > maxAgeMs)
				rmSync(path, { recursive: true, force: true });
		} catch {
			// A parallel session may prune or use the same directory.
		}
	}
}

export function ensureDevTmp(env = process.env, home = homedir(), options = {}) {
	const resolved = resolveDevTmp(env, home, options.cwd ?? process.cwd());
	mkdirSync(resolved.tmpdir, { recursive: true, mode: 0o700 });
	if (resolved.gotmpdir !== resolved.tmpdir)
		mkdirSync(resolved.gotmpdir, { recursive: true, mode: 0o700 });
	if (resolved.tmpdir === resolved.devTmpRoot) {
		try {
			chmodSync(resolved.devTmpRoot, 0o700);
		} catch {
			// The directory was just created with mode 0o700.
		}
	}
	env.TMPDIR = resolved.tmpdir;
	env.GOTMPDIR = resolved.gotmpdir;
	env.NWE_DEV_TMP_ROOT = resolved.devTmpRoot;
	pruneStaleGoBuildDirs(
		resolved.gotmpdir,
		options.now ?? Date.now(),
		options.staleGoBuildMs ?? STALE_GO_BUILD_MS,
	);
	return resolved;
}

// A per-run owned temp directory. Nothing temporary outlives its run: the
// directory is removed on normal process exit, and on SIGINT, SIGTERM, and
// SIGHUP the signal handler removes it synchronously, unregisters every
// handler, and re-raises the signal so the parent still sees death by that
// signal (the 'exit' event alone never fires for a signal death). A hard
// kill (SIGKILL, crash) can still strand the directory, so it is named with
// the owning pid (`<prefix><pid>-XXXXXX`) and the next creator sweeps
// sibling directories whose owner pid is dead; a sibling whose pid is
// alive is never touched.
const OWNED_TEMP_SIGNALS = ["SIGINT", "SIGTERM", "SIGHUP"];
const OWNED_TEMP_PREFIX = "nwe-migration-tools-";

// Removal can race a dying writer (a Go linker from the interrupted run
// still finishing its output file): rmSync then fails with ENOTEMPTY part
// way through. Rename the directory aside first — one atomic syscall, so
// writers can no longer create entries under the original path — then
// retry the removal briefly until it is actually gone; the writers are
// dying from the same signal or are already dead. A hard kill landing
// mid-removal can still strand the renamed sibling, which the dead-owner
// sweep recognizes by its leading dot and removes on the next run. The
// sleep is a synchronous Atomics.wait because cleanup runs in signal and
// 'exit' handlers where no async work is possible.
function removeDirSync(dir) {
	const targets = [];
	try {
		const trash = join(dirname(dir), `.${basename(dir)}.removing`);
		renameSync(dir, trash);
		targets.push(trash);
	} catch {
		// Already gone, or the rename raced a parallel removal.
	}
	targets.push(dir);
	const wait = new Int32Array(new SharedArrayBuffer(4));
	for (let attempt = 0; attempt < 100; attempt += 1) {
		let gone = true;
		for (const target of targets) {
			try {
				rmSync(target, { recursive: true, force: true });
			} catch {
				// Retried below while the path still exists.
			}
			if (existsSync(target)) gone = false;
		}
		if (gone) return;
		Atomics.wait(wait, 0, 0, 10);
	}
	for (const target of targets) {
		try {
			rmSync(target, { recursive: true, force: true });
		} catch {
			// The temp directory is already gone or cannot be removed.
		}
	}
}

function pidAlive(pid) {
	try {
		process.kill(pid, 0);
		return true;
	} catch (error) {
		// ESRCH means no such process; EPERM means it exists under another
		// user. Anything unexpected keeps the directory.
		return error.code !== "ESRCH";
	}
}

export function sweepDeadOwnedTempDirs(parentDir, prefix = OWNED_TEMP_PREFIX) {
	let names;
	try {
		names = readdirSync(parentDir);
	} catch {
		return [];
	}
	const removed = [];
	for (const name of names) {
		// A sibling renamed aside mid-removal (leading dot, ".removing"
		// suffix) is still this run's directory for sweep purposes.
		const bare = name.startsWith(".") ? name.slice(1) : name;
		if (!bare.startsWith(prefix)) continue;
		const match = /^(\d+)-/.exec(bare.slice(prefix.length));
		if (!match) continue;
		const pid = Number(match[1]);
		if (!pid || pid === process.pid || pidAlive(pid)) continue;
		const path = join(parentDir, name);
		try {
			const info = lstatSync(path);
			if (!info.isDirectory() || info.isSymbolicLink()) continue;
			removeDirSync(path);
			removed.push(name);
		} catch {
			// A parallel session may have removed it first.
		}
	}
	return removed;
}

export function createOwnedTempDir(parentDir, prefix = OWNED_TEMP_PREFIX) {
	sweepDeadOwnedTempDirs(parentDir, prefix);
	const dir = mkdtempSync(join(parentDir, `${prefix}${process.pid}-`));
	let cleaned = false;
	const handlers = new Map(
		OWNED_TEMP_SIGNALS.map((signal) => [
			signal,
			() => {
				cleanup();
				process.kill(process.pid, signal);
			},
		]),
	);
	function cleanup() {
		if (cleaned) return;
		cleaned = true;
		// Remove first, unregister after: while the signal listeners are
		// still registered, a second signal (for example the test runner
		// terminating this process after an interrupt) queues in libuv
		// instead of taking the default action and killing the process
		// mid-removal. The signal handler re-raises only after cleanup
		// returns, by which point no listeners remain.
		removeDirSync(dir);
		process.off("exit", cleanup);
		for (const [signal, handler] of handlers) process.off(signal, handler);
	}
	process.on("exit", cleanup);
	// Registered with `on`, not `once`: `once` drops the listener before
	// invoking it, so a second identical signal arriving during cleanup
	// (double Ctrl-C, a supervisor's repeat) would find no listener and
	// take the default action, killing the process mid-removal. With `on`
	// the listener stays registered until cleanup unregisters it; the
	// synchronous removal cannot recurse, and the handler re-raises only
	// after cleanup returns.
	for (const [signal, handler] of handlers) process.on(signal, handler);
	return { dir, cleanup };
}
