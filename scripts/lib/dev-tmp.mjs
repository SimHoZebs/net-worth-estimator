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
	lstatSync,
	mkdirSync,
	readdirSync,
	realpathSync,
	rmSync,
} from "node:fs";
import { mkdir, open, readdir, rm, stat, utimes } from "node:fs/promises";
import { homedir } from "node:os";
import { basename, dirname, isAbsolute, join, resolve } from "node:path";

const DAY_MS = 24 * 60 * 60 * 1000;
export const STALE_GO_BUILD_MS = 2 * DAY_MS;
export const CACHE_PRUNE_MAX_AGE_MS = 2 * DAY_MS;
export const CACHE_PRUNE_KEEP_NEWEST = 3;
export const CACHE_PRUNE_RECENT_MS = 60 * 60 * 1000;
export const CACHE_LOCK_STALE_MS = 15 * 60 * 1000;
export const CACHE_LAST_USED_NAME = ".last-used";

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

export function devCacheRoot(env = process.env, home = homedir()) {
	return join(cacheHome(env, home), "net-worth-estimator");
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

export function migrationToolsRoot(env = process.env, home = homedir()) {
	return join(devCacheRoot(env, home), "migration-tools");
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

// Take the builder's lock (an atomic mkdir) so no builder can start work
// in this entry while it is being removed; a builder already waiting on
// the lock recreates the entry when it wakes. Returns the lock path when
// claimed, null when the entry must be kept. A stale lock left by a killed
// builder may be taken over only when allowStaleTakeover is set (the
// age-based path); for rank-based deletion any existing lock keeps the
// entry.
async function claimPruneLock(path, lockName, { now, lockStaleMs, allowStaleTakeover }) {
	const lock = join(path, lockName);
	for (let attempt = 0; attempt < 2; attempt += 1) {
		try {
			await mkdir(lock);
			return lock;
		} catch (error) {
			if (error.code === "ENOENT") return null;
			if (error.code !== "EEXIST") return null;
		}
		let info = null;
		try {
			info = await stat(lock);
		} catch {
			continue;
		}
		if (!allowStaleTakeover || now - info.mtimeMs <= lockStaleMs) return null;
		await rm(lock, { recursive: true, force: true }).catch(() => {});
	}
	return null;
}

// Usage tracking for cache entries lives in a marker file inside the
// entry, touched on every use. Directory mtimes cannot carry this signal:
// creating the prune lock bumps the parent directory's mtime, and filesystems
// do not guarantee that bump equals the lock's own mtime, so comparisons
// against the directory self-destruct. The marker is a separate file the
// claim never touches, so its mtime can be compared exactly before/after.
export async function touchLastUsed(entryPath, markerName = CACHE_LAST_USED_NAME) {
	const marker = join(entryPath, markerName);
	const handle = await open(marker, "a", 0o644);
	await handle.close();
	const stamp = new Date();
	await utimes(marker, stamp, stamp);
}

async function markerMtime(entryPath, markerName) {
	try {
		return (await stat(join(entryPath, markerName))).mtimeMs;
	} catch {
		return null;
	}
}

// The usage time of an entry: the marker's mtime, falling back to the
// entry directory's mtime for entries created before markers existed.
async function lastUsedAt(entryPath, markerName) {
	const marker = await markerMtime(entryPath, markerName);
	if (marker !== null) return marker;
	return (await stat(entryPath)).mtimeMs;
}

// Prune one content-keyed cache entry per directory under root. An entry
// is removed only when it is not the current key, was not used within the
// recent window, and is either unused for longer than maxAgeMs (with a
// stale-or-absent lock) or ranks beyond the newest keepNewest entries
// (with no lock at all). The marker is statted authoritatively before
// claiming the lock and again after: any change (a use that landed during
// the scan or after the claim) aborts the removal under the claimed lock.
// options.onClaimed(entryPath) is a test seam invoked after a successful
// claim and before the post-claim marker check.
export async function pruneCacheEntries(root, options = {}) {
	const {
		currentKey = null,
		now = Date.now(),
		maxAgeMs = CACHE_PRUNE_MAX_AGE_MS,
		keepNewest = CACHE_PRUNE_KEEP_NEWEST,
		recentMs = CACHE_PRUNE_RECENT_MS,
		lockStaleMs = CACHE_LOCK_STALE_MS,
		lockName = "lock",
		markerName = CACHE_LAST_USED_NAME,
		onClaimed = null,
	} = options;
	let entries;
	try {
		entries = await readdir(root, { withFileTypes: true });
	} catch {
		return [];
	}
	const candidates = [];
	for (const entry of entries) {
		if (!entry.isDirectory() || entry.name.startsWith(".")) continue;
		const path = join(root, entry.name);
		try {
			candidates.push({
				name: entry.name,
				path,
				usedAt: await lastUsedAt(path, markerName),
			});
		} catch {
			// A parallel session removed it first.
		}
	}
	candidates.sort((a, b) => b.usedAt - a.usedAt);
	const removed = [];
	for (const [index, candidate] of candidates.entries()) {
		if (candidate.name === currentKey) continue;
		// Authoritative stat before claiming: using the scan-time mtime
		// alone would miss a use that landed during the scan.
		let beforeMarker;
		let beforeUsedAt;
		try {
			beforeMarker = await markerMtime(candidate.path, markerName);
			beforeUsedAt =
				beforeMarker ??
				(await stat(candidate.path)).mtimeMs;
		} catch {
			continue;
		}
		if (now - beforeUsedAt <= recentMs) continue;
		const tooOld = now - beforeUsedAt > maxAgeMs;
		if (!tooOld && index < keepNewest) continue;
		const lock = await claimPruneLock(candidate.path, lockName, {
			now,
			lockStaleMs,
			allowStaleTakeover: tooOld,
		});
		if (!lock) continue;
		if (onClaimed) await onClaimed(candidate.path);
		let abort = true;
		try {
			await stat(candidate.path);
			const afterMarker = await markerMtime(candidate.path, markerName);
			abort =
				beforeMarker === null
					? afterMarker !== null
					: afterMarker !== beforeMarker;
		} catch {
			abort = true;
		}
		if (abort) {
			await rm(lock, { recursive: true, force: true }).catch(() => {});
			continue;
		}
		await rm(candidate.path, { recursive: true, force: true }).catch(() => {});
		removed.push(candidate.name);
	}
	return removed;
}
