#!/usr/bin/env node
// Nightly off-volume backup of the Northflank API databases.
//
// For each live database (paths read from the service environment inside
// the container, never hard-coded), take a consistent copy with SQLite's
// backup API into a private temporary directory on /data, verify it there,
// download it, always remove the remote temporary directory, then verify
// the local copies and prove the financial copy opens with the current
// application (setupdb on a scratch copy, unchanged). A run killed by a
// signal cannot clean up after itself, so each run first sweeps stale
// leftovers older than 12 hours by their embedded timestamps: remote
// /data/.nwe-backup-* directories and local *.partial directories (real
// directories only, never symlinks). The nightly cron
// wrapper builds that setupdb from the fetched origin/main tree, builds
// never come from a possibly stale or dirty checkout, and the manifest
// records the commit the restore test used. Each run also copies the
// newest completed weekly identity dump from the Northflank addon into
// the same dated directory, verified as a non-empty gzip; the temporary
// download link is a credential and is never printed or stored. A
// complete backup is published atomically as a dated directory; only the
// newest 14 complete backups are kept. See deploy/northflank/README.md.
import { spawnSync } from "node:child_process";
import { createHash, randomBytes } from "node:crypto";
import {
	chmodSync,
	closeSync,
	copyFileSync,
	createReadStream,
	createWriteStream,
	existsSync,
	lstatSync,
	mkdirSync,
	openSync,
	readFileSync,
	readSync,
	readdirSync,
	renameSync,
	rmSync,
	statSync,
	writeFileSync,
} from "node:fs";
import { homedir } from "node:os";
import { dirname, join, resolve } from "node:path";
import { pipeline } from "node:stream/promises";
import { Transform, Writable } from "node:stream";
import { fileURLToPath } from "node:url";
import { createGunzip } from "node:zlib";

import { createOwnedTempDir, ensureDevTmp } from "./lib/dev-tmp.mjs";

export const DATABASES = Object.freeze([
	Object.freeze({ envVar: "NET_WORTH_ESTIMATOR_DB", name: "application.db" }),
	Object.freeze({ envVar: "NET_WORTH_ESTIMATOR_AUTHZ_DB", name: "authorization.db" }),
	Object.freeze({ envVar: "ML_MODEL_PATH", name: "ml.db" }),
]);
const IDENTITY_NAME = "identity.sql.gz";
const IDENTITY_MAX_AGE_MS = 8 * 24 * 60 * 60 * 1000;
const STALE_THRESHOLD_MS = 12 * 60 * 60 * 1000;
const MAX_IDENTITY_REDIRECTS = 5;
const BACKUP_NAME = /^\d{8}T\d{6}Z(-\d+)?$/;
const PARTIAL_NAME = /^(\d{8}T\d{6}Z)(-\d+)?\.partial$/;
const PUBLISHED_FILES = Object.freeze([
	...DATABASES.map((database) => database.name),
	IDENTITY_NAME,
	"manifest.json",
	"SHA256SUMS",
]);
const DEFAULT_KEEP = 14;
const DEFAULT_OVERALL_MS = 10 * 60 * 1000;
const DEFAULT_EXEC_MS = 120 * 1000;
const DEFAULT_DOWNLOAD_MS = 300 * 1000;

export function usage() {
	return [
		"Usage: scripts/backup-production.mjs [--dest DIR] [--project NAME] [--service NAME] [--identity-addon NAME] [--keep N]",
		"  --dest DIR     backup root (default: $XDG_DATA_HOME/net-worth-estimator/production-backups)",
		"  --project NAME Northflank project (default: net-worth)",
		"  --service NAME Northflank API service (default: nwe-api)",
		"  --identity-addon NAME Northflank identity database addon (default: nwe-casdoor-db)",
		"  --keep N       complete backups to keep (default: 14)",
	].join("\n");
}

function usageError(message) {
	const error = new Error(message);
	error.code = 2;
	return error;
}

function positiveInt(value, flag) {
	const number = Number(value);
	if (!Number.isInteger(number) || number < 1) {
		throw usageError(`${flag} needs a positive integer, got: ${value}`);
	}
	return number;
}

export function defaultDest(env = process.env) {
	const dataHome = env.XDG_DATA_HOME?.trim();
	const base = dataHome ? resolve(dataHome) : join(homedir(), ".local", "share");
	return join(base, "net-worth-estimator", "production-backups");
}

export function parseArgs(argv) {
	const options = {
		dest: defaultDest(),
		project: "net-worth",
		service: "nwe-api",
		identityAddon: "nwe-casdoor-db",
		keep: DEFAULT_KEEP,
		help: false,
	};
	for (let index = 0; index < argv.length; index += 1) {
		const argument = argv[index];
		const [flag, inline] = argument.includes("=")
			? argument.split(/=(.*)/s).slice(0, 2)
			: [argument, undefined];
		const value = (name) => {
			const found = inline ?? argv[index + 1];
			if (found === undefined || found === "") {
				throw usageError(`${name} needs a value`);
			}
			if (inline === undefined) index += 1;
			return found;
		};
		if (flag === "--dest") options.dest = resolve(value("--dest"));
		else if (flag === "--project") options.project = value("--project");
		else if (flag === "--service") options.service = value("--service");
		else if (flag === "--identity-addon") options.identityAddon = value("--identity-addon");
		else if (flag === "--keep") options.keep = positiveInt(value("--keep"), "--keep");
		else if (argument === "--help" || argument === "-h") options.help = true;
		else throw usageError(`Unknown option: ${argument}`);
	}
	return options;
}

function envMs(name, fallback) {
	const parsed = Number(process.env[name]);
	return Number.isFinite(parsed) && parsed > 0 ? parsed : fallback;
}

function stamp(date = new Date()) {
	return `${date.toISOString().slice(0, 19).replace(/[-:]/g, "")}Z`;
}

function clip(text, limit = 400) {
	const flat = String(text ?? "").replace(/\s+/g, " ").trim();
	return flat.length > limit ? `${flat.slice(0, limit - 1)}…` : flat;
}

function hashFile(path) {
	const hash = createHash("sha256");
	const fd = openSync(path, "r");
	try {
		const buffer = Buffer.alloc(1024 * 1024);
		for (;;) {
			const read = readSync(fd, buffer, 0, buffer.length, null);
			if (read === 0) break;
			hash.update(buffer.subarray(0, read));
		}
	} finally {
		closeSync(fd);
	}
	return hash.digest("hex");
}

let overallDeadline = 0;
function remainingMs(label) {
	const left = overallDeadline - Date.now();
	if (left <= 0) throw new Error(`timed out during ${label}`);
	return left;
}

function runBounded(command, args, { label, timeoutMs, encoding = "utf8", stdio } = {}) {
	const timeout = Math.min(timeoutMs, remainingMs(label));
	const result = spawnSync(command, args, {
		timeout,
		encoding,
		maxBuffer: 64 * 1024 * 1024,
		...(stdio ? { stdio } : {}),
	});
	if (result.error?.code === "ETIMEDOUT") {
		throw new Error(`${label} timed out after ${timeout} ms`);
	}
	if (result.error) throw new Error(`${label} could not run: ${result.error.message}`);
	return result;
}

function northflank(args, { label, timeoutMs }) {
	const result = runBounded("northflank", args, { label, timeoutMs });
	if (result.status !== 0) {
		const detail = clip(result.stderr) || clip(result.stdout) || `exit ${result.status}`;
		throw new Error(`${label} failed: ${detail}`);
	}
	return result.stdout ?? "";
}

function remoteExec(script, project, service, execMs, label) {
	return northflank(
		[
			"exec", "service",
			"--project", project,
			"--service", service,
			"--user", "10001",
			"--group", "10001",
			"--quiet",
			"--shell-cmd", "sh -c",
			"--cmd", script,
		],
		{ label, timeoutMs: execMs },
	);
}

function remoteBackupScript(remoteTmp, database) {
	const dest = `${remoteTmp}/${database.name}`;
	return [
		"set -eu",
		"umask 077",
		`src="$${database.envVar}"`,
		`dest='${dest}'`,
		`name='${database.name}'`,
		'[ -n "$src" ] && [ -f "$src" ] || { echo "missing source for $name" >&2; exit 1; }',
		'sqlite3 "$src" ".backup $dest"',
		`integ=$(sqlite3 "$dest" 'PRAGMA integrity_check;')`,
		'[ "$integ" = ok ] || { echo "integrity_check failed for $name" >&2; exit 1; }',
		`fk=$(sqlite3 "$dest" 'PRAGMA foreign_key_check;')`,
		'[ -z "$fk" ] || { echo "foreign_key_check failed for $name" >&2; exit 1; }',
		'chmod 600 "$dest"',
		`echo "backup-ok $name $(stat -c%s "$dest")"`,
	].join("\n");
}

// A run killed by the wrapper timeout or a signal never reaches its
// remote cleanup, stranding full database copies on the volume. The
// next run sweeps them: real directories under /data/.nwe-backup-*
// (never symlinks) whose embedded timestamp is older than the cutoff
// stamp, excluding this run's own path. Embedded UTC stamps in the
// fixed format compare correctly as strings.
function remoteSweepScript(currentPath, cutoffStamp) {
	return [
		"set -eu",
		`current='${currentPath}'`,
		`cutoff='${cutoffStamp}'`,
		"count=0",
		"for entry in /data/.nwe-backup-*; do",
		'  [ -e "$entry" ] || continue',
		'  [ -d "$entry" ] || continue',
		'  [ ! -L "$entry" ] || continue',
		'  [ "$entry" != "$current" ] || continue',
		"  base=${entry##*/}",
		"  rest=${base#.nwe-backup-}",
		"  stamp=$(printf '%s' \"$rest\" | cut -c 1-16)",
		'  case "$stamp" in',
		"    [0-9][0-9][0-9][0-9][0-9][0-9][0-9][0-9]T[0-9][0-9][0-9][0-9][0-9][0-9]Z) ;;",
		"    *) continue ;;",
		"  esac",
		'  if [ "$stamp" \\< "$cutoff" ]; then',
		'    rm -rf -- "$entry"',
		'    if [ -e "$entry" ]; then echo "remote sweep could not remove $base" >&2; exit 1; fi',
		'    echo "remote-sweep-removed $base"',
		"    count=$((count + 1))",
		"  fi",
		"done",
		'echo "remote-sweep-ok removed=$count"',
	].join("\n");
}

function sweepStaleRemoteBackups(currentPath, project, service, execMs) {
	const cutoff = stamp(new Date(Date.now() - STALE_THRESHOLD_MS));
	const output = remoteExec(
		remoteSweepScript(currentPath, cutoff),
		project,
		service,
		execMs,
		"remote stale backup sweep",
	);
	if (!output.split(/\r?\n/).some((line) => line.trim().startsWith("remote-sweep-ok"))) {
		throw new Error("remote stale backup sweep did not confirm completion");
	}
	return output
		.split(/\r?\n/)
		.map((line) => /^remote-sweep-removed (\S+)$/.exec(line.trim())?.[1])
		.filter(Boolean)
		.sort();
}

function remoteCreateScript(remoteTmp) {
	return [
		"set -eu",
		"umask 077",
		`path='${remoteTmp}'`,
		'if [ -e "$path" ]; then echo "remote backup path already exists" >&2; exit 1; fi',
		'mkdir -m 700 "$path"',
		'chmod 700 "$path"',
		"echo remote-created",
	].join("\n");
}

function embeddedStampTime(stampText) {
	const match = /^(\d{4})(\d{2})(\d{2})T(\d{2})(\d{2})(\d{2})Z$/.exec(stampText);
	if (!match) return NaN;
	return Date.parse(`${match[1]}-${match[2]}-${match[3]}T${match[4]}:${match[5]}:${match[6]}Z`);
}

// Local counterpart of the remote sweep for .partial directories a
// killed run left in the destination root. Fresh partials (including
// a concurrent manual run's) and foreign entries are kept.
function sweepStaleLocalPartials(destRoot) {
	let names;
	try {
		names = readdirSync(destRoot);
	} catch (error) {
		throw new Error(`local stale partial sweep could not read ${destRoot}: ${clip(error.message)}`);
	}
	const removed = [];
	for (const name of names) {
		const match = PARTIAL_NAME.exec(name);
		if (!match) continue;
		const time = embeddedStampTime(match[1]);
		if (!Number.isFinite(time) || Date.now() - time <= STALE_THRESHOLD_MS) continue;
		const path = join(destRoot, name);
		let info;
		try {
			info = lstatSync(path);
		} catch {
			continue;
		}
		if (info.isSymbolicLink() || !info.isDirectory()) continue;
		rmSync(path, { recursive: true, force: true });
		removed.push(name);
	}
	return removed.sort();
}

function sqliteLocal(args, label) {
	const result = runBounded("sqlite3", args, { label, timeoutMs: remainingMs(label) });
	if (result.error && result.error.code === "ENOENT") {
		throw new Error("sqlite3 CLI not found locally; it is required to verify backups");
	}
	return result;
}

// A downloaded copy is standalone: immutable=1 reads it without creating
// -wal/-shm sidecars next to it in the backup directory.
function immutableUri(path) {
	return `file:${path.split("/").map(encodeURIComponent).join("/")}?immutable=1`;
}

function verifyLocal(file, name) {
	const integrity = sqliteLocal(
		["-readonly", immutableUri(file), "PRAGMA integrity_check;"],
		`local integrity_check for ${name}`,
	);
	if (integrity.status !== 0 || (integrity.stdout ?? "").trim() !== "ok") {
		throw new Error(
			`integrity_check failed for ${name}: ${clip(integrity.stderr) || clip(integrity.stdout) || `exit ${integrity.status}`}`,
		);
	}
	const foreign = sqliteLocal(
		["-readonly", immutableUri(file), "PRAGMA foreign_key_check;"],
		`local foreign_key_check for ${name}`,
	);
	if (foreign.status !== 0 || (foreign.stdout ?? "").trim() !== "") {
		throw new Error(
			`foreign_key_check failed for ${name}: ${clip(foreign.stderr) || clip(foreign.stdout) || `exit ${foreign.status}`}`,
		);
	}
}

function dumpDigest(dbPath, dumpPath, label) {
	const fd = openSync(dumpPath, "w");
	let result;
	try {
		result = runBounded(
			"sqlite3",
			["-readonly", immutableUri(dbPath), ".dump"],
			{ label, timeoutMs: remainingMs(label), stdio: ["ignore", fd, "pipe"] },
		);
	} finally {
		closeSync(fd);
	}
	if (result.status !== 0) {
		throw new Error(`${label} failed: ${clip(result.stderr) || `exit ${result.status}`}`);
	}
	return hashFile(dumpPath);
}

function gitHeadCommit(root) {
	try {
		const result = runBounded("git", ["-C", root, "rev-parse", "HEAD"], {
			label: "restore-test checkout commit lookup",
			timeoutMs: remainingMs("restore-test checkout commit lookup"),
		});
		if (result.status !== 0) return null;
		const sha = (result.stdout ?? "").trim();
		return /^[a-f0-9]{40,64}$/.test(sha) ? sha : null;
	} catch {
		return null;
	}
}

// The setupdb that proves a restore comes from a known commit, never from
// an unrecorded working tree. The nightly cron builds it from the fetched
// origin/main tree and passes it through the NWE_BACKUP_SETUPDB override
// together with NWE_BACKUP_SETUPDB_COMMIT and NWE_BACKUP_SETUPDB_SOURCE.
// A manual run keeps the sensible default: build from this checkout
// (NWE_BACKUP_ROOT, or the tree this script lives in) and record its HEAD.
function setupdbForRestoreTest(scratchDir) {
	const override = process.env.NWE_BACKUP_SETUPDB?.trim();
	if (override) {
		if (!existsSync(override)) {
			throw new Error(`restore-test setupdb override not found: ${override}`);
		}
		return {
			binary: override,
			commit: process.env.NWE_BACKUP_SETUPDB_COMMIT?.trim() || null,
			source: process.env.NWE_BACKUP_SETUPDB_SOURCE?.trim() || "override",
		};
	}
	const root = resolve(
		process.env.NWE_BACKUP_ROOT?.trim() || join(dirname(fileURLToPath(import.meta.url)), ".."),
	);
	const output = join(scratchDir, "setupdb");
	const result = runBounded(
		"go",
		["-C", join(root, "backend"), "build", "-o", output, "./cmd/setupdb"],
		{ label: "restore-test setupdb build", timeoutMs: remainingMs("restore-test setupdb build") },
	);
	if (result.status !== 0) {
		throw new Error(
			`restore-test setupdb build failed: ${clip(result.stderr) || clip(result.stdout) || `exit ${result.status}`}`,
		);
	}
	chmodSync(output, 0o700);
	return { binary: output, commit: gitHeadCommit(root), source: "checkout" };
}

function restoreTest(partialDir, scratchDir) {
	const setupdb = setupdbForRestoreTest(scratchDir);
	const binary = setupdb.binary;
	const scratchDb = join(scratchDir, "restore-test.db");
	copyFileSync(join(partialDir, "application.db"), scratchDb);
	chmodSync(scratchDb, 0o600);
	const before = dumpDigest(
		scratchDb,
		join(scratchDir, "before.sql"),
		"restore-test dump before setupdb",
	);
	const result = runBounded(binary, ["--db", scratchDb], {
		label: "restore-test setupdb run",
		timeoutMs: remainingMs("restore-test setupdb run"),
	});
	if (result.status !== 0) {
		// Corruption was already excluded by the integrity and foreign-key
		// checks, so a setupdb rejection here is a schema mismatch.
		throw new Error(
			`schema-mismatch: setupdb rejected the financial copy: ${clip(result.stderr) || clip(result.stdout) || `exit ${result.status}`}`,
		);
	}
	const after = dumpDigest(
		scratchDb,
		join(scratchDir, "after.sql"),
		"restore-test dump after setupdb",
	);
	if (before !== after) {
		throw new Error("schema-mismatch: setupdb changed the scratch financial copy");
	}
	return setupdb;
}

function parseNorthflankJson(text, label) {
	try {
		return JSON.parse(text);
	} catch {
		throw new Error(`${label} did not return valid JSON`);
	}
}

function isTimeoutError(error) {
	return error?.name === "TimeoutError" || error?.name === "AbortError";
}

function isLoopbackHost(hostname) {
	const host = hostname.toLowerCase().replace(/^\[/, "").replace(/\]$/, "");
	return (
		host === "localhost" ||
		host.endsWith(".localhost") ||
		host === "::1" ||
		/^127(?:\.\d{1,3}){3}$/.test(host)
	);
}

// Download links must be HTTPS, except plain HTTP to a loopback host
// (the test server). The URL itself is a credential, so rejections
// never echo any part of it.
function assertDownloadUrlAllowed(url) {
	if (url.protocol === "https:") return;
	if (url.protocol === "http:" && isLoopbackHost(url.hostname)) return;
	throw new Error("identity backup download link has an unsupported protocol or host");
}

function parseDownloadUrl(text) {
	let url;
	try {
		url = new URL(text);
	} catch {
		throw new Error("identity backup download link is invalid");
	}
	assertDownloadUrlAllowed(url);
	return url;
}

// The temporary download link is a credential: it stays in memory only and
// never reaches stdout, stderr, the report, or the manifest, so every
// failure here is reported without it.
async function fetchIdentityBackup(partialDir, options, downloadMs) {
	const addon = options.identityAddon;
	const listText = northflank(
		["get", "addon", "backups", "--project", options.project, "--addon", addon, "--output", "json"],
		{ label: "identity backup list", timeoutMs: downloadMs },
	);
	const listed = parseNorthflankJson(listText, "identity backup list");
	const backups = Array.isArray(listed?.backups) ? listed.backups : [];
	const completed = backups
		.filter(
			(entry) =>
				entry &&
				entry.status === "completed" &&
				typeof entry.id === "string" &&
				entry.id !== "",
		)
		.map((entry) => ({ entry, time: Date.parse(entry.createdAt ?? entry.completedAt ?? "") }));
	if (completed.length === 0) {
		throw new Error(`no completed identity backup found for addon ${addon}`);
	}
	completed.sort(
		(left, right) =>
			(Number.isFinite(right.time) ? right.time : -Infinity) -
			(Number.isFinite(left.time) ? left.time : -Infinity),
	);
	const newest = completed[0];
	if (!Number.isFinite(newest.time)) {
		throw new Error(
			`newest completed identity backup ${newest.entry.id} for addon ${addon} has no valid creation time`,
		);
	}
	const backup = newest.entry;
	const createdAt = typeof backup.createdAt === "string" ? backup.createdAt : null;
	if (Date.now() - newest.time > IDENTITY_MAX_AGE_MS) {
		throw new Error(
			`identity backup is stale: newest completed dump ${backup.id} for addon ${addon} was created at ${createdAt ?? "an unknown time"}, more than 8 days ago`,
		);
	}
	const compression = backup.config?.compressionType;
	if (compression !== undefined && compression !== "gz") {
		throw new Error(
			`identity backup ${backup.id} for addon ${addon} has unsupported compression ${compression}`,
		);
	}
	const expectedSize = Number(backup.config?.size);
	const expectedBytes =
		Number.isFinite(expectedSize) && expectedSize > 0 ? Math.trunc(expectedSize) : null;

	const linkText = northflank(
		[
			"get", "addon", "backup", "download",
			"--project", options.project,
			"--addon", addon,
			"--backup", backup.id,
			"--output", "json",
		],
		{ label: "identity backup download link", timeoutMs: downloadMs },
	);
	const linkPayload = parseNorthflankJson(linkText, "identity backup download link");
	const link = typeof linkPayload?.downloadLink === "string" ? linkPayload.downloadLink : "";
	let currentUrl = parseDownloadUrl(link);

	const dest = join(partialDir, IDENTITY_NAME);
	const timeoutMs = Math.min(downloadMs, remainingMs("identity backup download"));
	const signal = AbortSignal.timeout(timeoutMs);
	let response;
	let redirects = 0;
	for (;;) {
		try {
			response = await fetch(currentUrl, { signal, redirect: "manual" });
		} catch (error) {
			if (isTimeoutError(error)) {
				throw new Error(`identity backup download timed out after ${timeoutMs} ms`);
			}
			throw new Error("identity backup download failed");
		}
		if (![301, 302, 303, 307, 308].includes(response.status)) break;
		const location = response.headers.get("location");
		try {
			await response.body?.cancel();
		} catch {
			// The redirect body is discarded either way.
		}
		if (!location) {
			throw new Error("identity backup download redirect had no location");
		}
		redirects += 1;
		if (redirects > MAX_IDENTITY_REDIRECTS) {
			throw new Error("identity backup download redirect limit exceeded");
		}
		let nextUrl;
		try {
			nextUrl = new URL(location, currentUrl);
			assertDownloadUrlAllowed(nextUrl);
		} catch {
			throw new Error("identity backup download redirect rejected");
		}
		currentUrl = nextUrl;
	}
	if (!response.ok) {
		throw new Error(`identity backup download failed with HTTP ${response.status}`);
	}
	if (!response.body) {
		throw new Error("identity backup download returned no body");
	}
	let bytes = 0;
	const counter = new Transform({
		transform(chunk, _encoding, callback) {
			bytes += chunk.length;
			callback(null, chunk);
		},
	});
	try {
		await pipeline(response.body, counter, createWriteStream(dest, { mode: 0o600, flags: "wx" }));
	} catch (error) {
		if (isTimeoutError(error)) {
			throw new Error(`identity backup download timed out after ${timeoutMs} ms`);
		}
		throw new Error("identity backup download failed");
	}
	chmodSync(dest, 0o600);
	if (bytes === 0) {
		throw new Error(`identity backup ${backup.id} downloaded as an empty file`);
	}
	if (expectedBytes !== null && bytes !== expectedBytes) {
		throw new Error(
			`identity backup download size mismatch: listed ${expectedBytes} bytes, downloaded ${bytes} bytes`,
		);
	}

	let decompressed = 0;
	const sink = new Writable({
		write(chunk, _encoding, callback) {
			decompressed += chunk.length;
			callback();
		},
	});
	try {
		await pipeline(createReadStream(dest), createGunzip(), sink);
	} catch {
		throw new Error(`identity backup gzip verification failed for ${backup.id}`);
	}
	if (decompressed === 0) {
		throw new Error(`identity backup ${backup.id} decompresses to an empty dump`);
	}

	return {
		name: IDENTITY_NAME,
		addon,
		backupId: backup.id,
		createdAt,
		completedAt: typeof backup.completedAt === "string" ? backup.completedAt : null,
		bytes,
		sha256: hashFile(dest),
		gzipCheck: "ok",
	};
}

export function isCompleteBackup(root, name) {
	if (!BACKUP_NAME.test(name)) return false;
	const dir = join(root, name);
	try {
		if (!statSync(dir).isDirectory()) return false;
		for (const file of PUBLISHED_FILES) {
			if (!statSync(join(dir, file)).isFile()) return false;
		}
		JSON.parse(readFileSync(join(dir, "manifest.json"), "utf8"));
	} catch {
		return false;
	}
	return true;
}

export function prune(root, keep) {
	let names;
	try {
		names = readdirSync(root);
	} catch (error) {
		throw new Error(`backup prune could not read ${root}: ${clip(error.message)}`);
	}
	const complete = names
		.filter((name) => isCompleteBackup(root, name))
		.sort()
		.reverse();
	for (const old of complete.slice(keep)) {
		rmSync(join(root, old), { recursive: true, force: true });
	}
}

// The cron wrapper records whether its git fetch of origin/main
// succeeded for this run (and the ref's commit and last-fetch times)
// through the environment. A manual run has no fetch, so every field
// stays null here and "unknown" in the summary line.
function sourceRefInfo() {
	const fetchRaw = process.env.NWE_BACKUP_FETCH_OK?.trim().toLowerCase();
	return {
		fetchOk: fetchRaw === "true" ? true : fetchRaw === "false" ? false : null,
		refCommitTime: process.env.NWE_BACKUP_REF_COMMIT_TIME?.trim() || null,
		refLastFetchTime: process.env.NWE_BACKUP_REF_LAST_FETCH_TIME?.trim() || null,
	};
}

export async function runBackup(argv = process.argv.slice(2)) {
	const options = parseArgs(argv);
	if (options.help) {
		process.stdout.write(`${usage()}\n`);
		return 0;
	}
	ensureDevTmp();
	const overallMs = envMs("NWE_BACKUP_OVERALL_TIMEOUT_MS", DEFAULT_OVERALL_MS);
	const execMs = envMs("NWE_BACKUP_EXEC_TIMEOUT_MS", DEFAULT_EXEC_MS);
	const downloadMs = envMs("NWE_BACKUP_DOWNLOAD_TIMEOUT_MS", DEFAULT_DOWNLOAD_MS);
	overallDeadline = Date.now() + overallMs;

	const destRoot = options.dest;
	const createdStamp = stamp();
	let backupName = createdStamp;
	for (let suffix = 2; ; suffix += 1) {
		if (
			!existsSync(join(destRoot, backupName)) &&
			!existsSync(join(destRoot, `${backupName}.partial`))
		) {
			break;
		}
		backupName = `${createdStamp}-${suffix}`;
	}
	const partialDir = join(destRoot, `${backupName}.partial`);
	const finalDir = join(destRoot, backupName);
	const remoteTmp = `/data/.nwe-backup-${createdStamp}-${randomBytes(6).toString("hex")}`;

	const scratch = createOwnedTempDir(process.env.TMPDIR, "nwe-backup-restore-");
	let published = false;
	let remoteSweepRemoved = [];
	let localSweepRemoved = [];
	try {
		mkdirSync(destRoot, { recursive: true, mode: 0o700 });
		chmodSync(destRoot, 0o700);
		localSweepRemoved = sweepStaleLocalPartials(destRoot);
		mkdirSync(partialDir, { mode: 0o700 });
		chmodSync(partialDir, 0o700);
		const remoteSizes = new Map();
		let remoteAttempted = false;
		let primary = null;
		try {
			remoteAttempted = true;
			remoteSweepRemoved = sweepStaleRemoteBackups(remoteTmp, options.project, options.service, execMs);
			const createdOutput = remoteExec(
				remoteCreateScript(remoteTmp),
				options.project,
				options.service,
				execMs,
				"remote backup directory creation",
			);
			if (!createdOutput.split(/\r?\n/).some((line) => line.trim() === "remote-created")) {
				throw new Error("remote backup directory creation did not confirm completion");
			}
			for (const database of DATABASES) {
				const output = remoteExec(
					remoteBackupScript(remoteTmp, database),
					options.project,
					options.service,
					execMs,
					`remote backup of ${database.name}`,
				);
				const match = output
					.split(/\r?\n/)
					.map((line) => /^backup-ok (\S+) (\d+)$/.exec(line.trim()))
					.find((entry) => entry?.[1] === database.name);
				if (!match) {
					throw new Error(`remote backup of ${database.name} did not confirm completion`);
				}
				remoteSizes.set(database.name, Number(match[2]));
			}
			for (const database of DATABASES) {
				const local = join(partialDir, database.name);
				northflank(
					[
						"download", "service", "file",
						"--project", options.project,
						"--service", options.service,
						"--localPath", local,
						"--remotePath", `${remoteTmp}/${database.name}`,
					],
					{ label: `download of ${database.name}`, timeoutMs: downloadMs },
				);
				if (!existsSync(local)) {
					throw new Error(`download of ${database.name} produced no file`);
				}
				chmodSync(local, 0o600);
				const size = statSync(local).size;
				if (size !== remoteSizes.get(database.name)) {
					throw new Error(
						`download of ${database.name} size mismatch: remote ${remoteSizes.get(database.name)} bytes, local ${size} bytes`,
					);
				}
			}
		} catch (error) {
			primary = error;
		}

		let cleanupError = null;
		if (remoteAttempted) {
			try {
				const output = remoteExec(
					[
						`rm -rf -- '${remoteTmp}'`,
						`if [ -e '${remoteTmp}' ]; then echo 'remote temp still exists' >&2; exit 1; fi`,
						"echo remote-cleanup-ok",
					].join("\n"),
					options.project,
					options.service,
					execMs,
					"remote backup cleanup",
				);
				if (!output.includes("remote-cleanup-ok")) {
					throw new Error("remote backup cleanup did not confirm removal");
				}
			} catch (error) {
				cleanupError = error;
			}
		}
		if (primary) {
			throw cleanupError
				? new Error(`${primary.message}; remote cleanup also failed: ${cleanupError.message}`)
				: primary;
		}
		if (cleanupError) throw cleanupError;

		// The remote temporary directory is already gone at this point, so
		// a failure fetching the identity dump cannot strand it.
		const identity = await fetchIdentityBackup(partialDir, options, downloadMs);

		const files = DATABASES.map((database) => {
			const file = join(partialDir, database.name);
			verifyLocal(file, database.name);
			return {
				name: database.name,
				envVar: database.envVar,
				bytes: statSync(file).size,
				sha256: hashFile(file),
				integrityCheck: "ok",
				foreignKeyCheck: "ok",
			};
		});

		const restore = restoreTest(partialDir, scratch.dir);

		writeFileSync(
			join(partialDir, "SHA256SUMS"),
			`${[...files.map((file) => `${file.sha256}  ${file.name}`), `${identity.sha256}  ${identity.name}`].join("\n")}\n`,
			{ mode: 0o600 },
		);
		chmodSync(join(partialDir, "SHA256SUMS"), 0o600);
		const sourceRef = sourceRefInfo();
		writeFileSync(
			join(partialDir, "manifest.json"),
			`${JSON.stringify(
				{
					createdAt: new Date().toISOString(),
					project: options.project,
					service: options.service,
					files,
					identityBackup: identity,
					fetchOk: sourceRef.fetchOk,
					refCommitTime: sourceRef.refCommitTime,
					refLastFetchTime: sourceRef.refLastFetchTime,
					restoreTest: {
						status: "ok",
						setupdbCommit: restore.commit,
						setupdbSource: restore.source,
					},
				},
				null,
				2,
			)}\n`,
			{ mode: 0o600 },
		);
		chmodSync(join(partialDir, "manifest.json"), 0o600);
		chmodSync(partialDir, 0o700);

		renameSync(partialDir, finalDir);
		published = true;
		chmodSync(finalDir, 0o700);
		prune(destRoot, options.keep);

		const sizes = files.map((file) => `${file.name}=${file.bytes}`).join(" ");
		process.stdout.write(
			`backup-production: ok ${finalDir} ${sizes} ${identity.name}=${identity.bytes} sha256=${join(finalDir, "SHA256SUMS")} restore-test=ok setupdb-commit=${restore.commit ?? "unknown"} setupdb-source=${restore.source} remote-sweep-removed=${remoteSweepRemoved.join(",") || "none"} local-sweep-removed=${localSweepRemoved.join(",") || "none"} fetch-ok=${sourceRef.fetchOk ?? "unknown"} ref-commit-time=${sourceRef.refCommitTime ?? "unknown"} ref-last-fetch-time=${sourceRef.refLastFetchTime ?? "unknown"}\n`,
		);
		return 0;
	} catch (error) {
		if (!published) {
			try {
				rmSync(partialDir, { recursive: true, force: true });
			} catch {
				// The original failure is the report.
			}
		}
		const swept = [
			...remoteSweepRemoved.map((name) => `remote ${name}`),
			...localSweepRemoved.map((name) => `local ${name}`),
		];
		if (swept.length > 0) {
			throw new Error(`${error.message}; swept stale temp entries: ${swept.join(", ")}`);
		}
		throw error;
	} finally {
		scratch.cleanup();
	}
}

async function main() {
	try {
		process.exitCode = await runBackup(process.argv.slice(2));
	} catch (error) {
		process.stderr.write(`backup-production: ${error.message}\n`);
		process.exitCode = typeof error.code === "number" ? error.code : 1;
	}
}

if (process.argv[1] && fileURLToPath(import.meta.url) === resolve(process.argv[1])) {
	await main();
}
