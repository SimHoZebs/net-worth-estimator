import assert from "node:assert/strict";
import { execFileSync, spawn, spawnSync } from "node:child_process";
import {
	chmodSync,
	copyFileSync,
	existsSync,
	mkdirSync,
	mkdtempSync,
	readdirSync,
	readFileSync,
	rmSync,
	statSync,
	symlinkSync,
	utimesSync,
	writeFileSync,
} from "node:fs";
import { createServer } from "node:http";
import { createServer as createHttpsServer } from "node:https";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { test } from "node:test";
import { fileURLToPath } from "node:url";
import { gzipSync } from "node:zlib";

const root = fileURLToPath(new URL("..", import.meta.url));
const script = join(root, "scripts", "backup-production.mjs");
const DATABASE_FILES = ["application.db", "authorization.db", "ml.db"];

const fakeNorthflank = `#!/bin/sh
# Fake northflank CLI for backup-production tests. The remote /data tree is
# mapped under $FAKE_NF_ROOT; fixtures are copied from $FAKE_NF_FIXTURES.
printf '%s\\n' "$*" >> "$FAKE_NF_LOG"
cmd=""
prev=""
for a in "$@"; do
  if [ "$prev" = "--cmd" ]; then cmd="$a"; fi
  prev="$a"
done
case "$1" in
  exec)
    # The remote shell would reject a malformed script; mirror that here.
    if ! printf '%s' "$cmd" | sh -n; then
      echo "fake northflank: remote script syntax error" >&2
      exit 1
    fi
    tmp=$(printf '%s' "$cmd" | sed -n 's|.*\\(/data/\\.nwe-backup-[A-Za-z0-9-]*\\).*|\\1|p' | head -n 1)
    localtmp="$FAKE_NF_ROOT$tmp"
    case "$cmd" in
      *"remote-sweep-ok"*)
        # Run the real sweep script against the fake /data tree by
        # rewriting the /data prefix, so the production shell logic
        # itself (embedded timestamps, symlink refusal) is exercised.
        printf '%s' "$cmd" | sed "s|/data|$FAKE_NF_ROOT/data|g" | sh
        exit $?
        ;;
      *"rm -rf"*)
        rm -rf "$localtmp"
        if [ -e "$localtmp" ]; then echo "still exists" >&2; exit 1; fi
        echo "remote-cleanup-ok"
        exit 0
        ;;
      *"remote-created"*)
        if [ -e "$localtmp" ]; then echo "fake: remote path already exists" >&2; exit 1; fi
        mkdir "$localtmp"
        if [ "$FAKE_NF_MODE" = "remote-create-no-token" ]; then
          echo "created without the confirmation token"
          exit 0
        fi
        echo "remote-created"
        exit 0
        ;;
      *backup-ok*)
        name=$(printf '%s' "$cmd" | sed -n "s|.*name='\\([a-z]*\\.db\\)'.*|\\1|p" | head -n 1)
        cp "$FAKE_NF_FIXTURES/$name" "$localtmp/$name"
        if [ "$FAKE_NF_MODE" = "integrity-fail" ] && [ "$name" = "application.db" ]; then
          printf 'not a database\\n' > "$localtmp/$name"
        fi
        echo "backup-ok $name $(stat -c%s "$localtmp/$name")"
        exit 0
        ;;
    esac
    echo "fake northflank: unhandled exec" >&2
    exit 1
    ;;
  download)
    local=""
    remote=""
    prev=""
    for a in "$@"; do
      if [ "$prev" = "--localPath" ]; then local="$a"; fi
      if [ "$prev" = "--remotePath" ]; then remote="$a"; fi
      prev="$a"
    done
    if [ "$FAKE_NF_MODE" = "download-fail" ]; then
      echo "fake download failed" >&2
      exit 1
    fi
    mkdir -p "$(dirname "$local")"
    cp "$FAKE_NF_ROOT$remote" "$local"
    exit 0
    ;;
  get)
    case "$2 $3" in
      "addon backups")
        if [ "$FAKE_NF_MODE" = "identity-list-fail" ]; then
          echo "fake identity list failed" >&2
          exit 1
        fi
        # A pending dump dated in the future and an old completed dump
        # surround the real newest completed one, so picking anything
        # but the newest completed entry fails the manifest assertions.
        printf '{"backups":[{"id":"fake-pending-newer","status":"pending","createdAt":"2999-01-01T00:00:00.000Z","config":{"compressionType":"gz","size":"1"}},{"id":"fake-older-completed","status":"completed","createdAt":"2020-01-01T00:00:00.000Z","completedAt":"2020-01-01T00:01:00.000Z","config":{"compressionType":"gz","size":"1"}},{"id":"%s","status":"completed","createdAt":"%s","completedAt":"%s","config":{"compressionType":"gz","size":"%s"}}]}\\n' \
          "$FAKE_IDENTITY_ID" "$FAKE_IDENTITY_CREATED_AT" "$FAKE_IDENTITY_CREATED_AT" "$FAKE_IDENTITY_SIZE"
        exit 0
        ;;
      "addon backup")
        if [ "$FAKE_NF_MODE" = "identity-link-fail" ]; then
          echo "fake identity link failed" >&2
          exit 1
        fi
        printf '{"downloadLink":"%s"}\\n' "$FAKE_IDENTITY_URL"
        exit 0
        ;;
    esac
    echo "fake northflank: unhandled get" >&2
    exit 1
    ;;
esac
echo "fake northflank: unhandled command $1" >&2
exit 1
`;

const IDENTITY_BACKUP_ID = "test-identity-backup-1";
const IDENTITY_SECRET = "SECRET-LINK-TOKEN-DO-NOT-PRINT";

function identityCreatedAt(mode) {
	const when = mode === "identity-stale" ? Date.now() - 9 * 24 * 60 * 60 * 1000 : Date.now() - 60 * 60 * 1000;
	return new Date(when).toISOString();
}

function writeDatabaseFixtures(fixtures) {
	mkdirSync(fixtures, { recursive: true });
	for (const name of DATABASE_FILES) {
		const table = `t_${name.replace(".", "_")}`;
		// The financial fixture uses WAL journal mode like production, so a
		// correct run must not leave -wal/-shm sidecars in the backup.
		const wal = name === "application.db" ? "PRAGMA journal_mode=WAL; " : "";
		const created = spawnSync(
			"sqlite3",
			[join(fixtures, name), `${wal}CREATE TABLE ${table}(id INTEGER PRIMARY KEY, note TEXT); INSERT INTO ${table} VALUES (1, 'fixture');`],
			{ encoding: "utf8" },
		);
		assert.equal(created.status, 0, created.stderr);
	}
}

function writeFakeNorthflank(bin) {
	mkdirSync(bin, { recursive: true });
	const fake = join(bin, "northflank");
	writeFileSync(fake, fakeNorthflank, { mode: 0o755 });
	chmodSync(fake, 0o755);
}

function remoteLeftoversIn(remoteRoot) {
	const dataDir = join(remoteRoot, "data");
	return readdirSync(dataDir).filter((name) => name.startsWith(".nwe-backup-"));
}

// The identity download link handed out by the fake northflank points at
// this loopback server, so the real fetch and gzip verification run
// against it. The token in the URL stands in for a presigned credential:
// no assertion output, report, or manifest may ever contain it.
async function startIdentityServer(t, mode) {
	const payload =
		mode === "identity-corrupt"
			? Buffer.from("this is not a gzip stream at all\n")
			: gzipSync("-- fixture identity dump\nCREATE TABLE fixture_identity(id INTEGER);\n");
	const hits = [];
	const server = createServer((request, response) => {
		hits.push(request.url ?? "");
		if (mode === "identity-http-fail") {
			response.writeHead(500, { "content-type": "text/plain" });
			response.end("fake http failure");
			return;
		}
		response.writeHead(200, {
			"content-type": "application/gzip",
			"content-length": payload.length,
		});
		response.end(payload);
	});
	t.after(async () => {
		server.closeAllConnections();
		await new Promise((resolve) => server.close(resolve));
	});
	await new Promise((resolve, reject) => {
		server.once("error", reject);
		server.listen(0, "127.0.0.1", resolve);
	});
	const { port } = server.address();
	return {
		url: `http://127.0.0.1:${port}/identity.sql.gz?token=${IDENTITY_SECRET}`,
		payload,
		hits,
		createdAt: identityCreatedAt(mode),
	};
}

function testStamp(date = new Date()) {
	return `${date.toISOString().slice(0, 19).replace(/[-:]/g, "")}Z`;
}

// An HTTPS loopback server that redirects to a non-loopback HTTP URL.
// The child fetches it with NODE_TLS_REJECT_UNAUTHORIZED=0 (self-signed
// fixture certificate), so the redirect hop is the only thing that can
// stop the downgrade.
async function startHttpsRedirectServer(t) {
	const dir = mkdtempSync(join(tmpdir(), "nwe-https-redirect-"));
	t.after(() => rmSync(dir, { recursive: true, force: true }));
	const keyPath = join(dir, "key.pem");
	const certPath = join(dir, "cert.pem");
	execFileSync("openssl", [
		"req", "-x509", "-newkey", "rsa:2048",
		"-keyout", keyPath, "-out", certPath,
		"-days", "1", "-nodes", "-subj", "/CN=127.0.0.1",
	], { stdio: "pipe" });
	const hits = [];
	const server = createHttpsServer(
		{ key: readFileSync(keyPath), cert: readFileSync(certPath) },
		(request, response) => {
			hits.push(request.url ?? "");
			response.writeHead(302, {
				location: `http://identity.invalid/identity.sql.gz?token=${IDENTITY_SECRET}`,
			});
			response.end();
		},
	);
	t.after(async () => {
		server.closeAllConnections();
		await new Promise((resolve) => server.close(resolve));
	});
	await new Promise((resolve, reject) => {
		server.once("error", reject);
		server.listen(0, "127.0.0.1", resolve);
	});
	const { port } = server.address();
	return {
		url: `https://127.0.0.1:${port}/identity.sql.gz?token=${IDENTITY_SECRET}`,
		payload: Buffer.alloc(0),
		hits,
		createdAt: identityCreatedAt("ok"),
	};
}

// Runs must stay async: the identity download server lives in this test
// process, and a blocking spawnSync would freeze the event loop the
// server needs to answer the child backup script's fetch.
function runProcess(command, args, { cwd, env, timeoutMs }) {
	return new Promise((resolve, reject) => {
		const child = spawn(command, args, { cwd, env });
		let stdout = "";
		let stderr = "";
		child.stdout.setEncoding("utf8");
		child.stderr.setEncoding("utf8");
		child.stdout.on("data", (chunk) => {
			stdout += chunk;
		});
		child.stderr.on("data", (chunk) => {
			stderr += chunk;
		});
		const timer = setTimeout(() => child.kill("SIGKILL"), timeoutMs);
		child.once("error", (error) => {
			clearTimeout(timer);
			reject(error);
		});
		child.once("close", (status) => {
			clearTimeout(timer);
			resolve({ status, stdout, stderr });
		});
	});
}

function identityEnv(identity, mode) {
	return {
		FAKE_IDENTITY_URL: identity.url,
		FAKE_IDENTITY_ID: IDENTITY_BACKUP_ID,
		FAKE_IDENTITY_CREATED_AT: identity.createdAt,
		FAKE_IDENTITY_SIZE: String(identity.payload.length),
		FAKE_NF_MODE: mode,
	};
}

async function makeFixture(
	t,
	{
		mode = "ok",
		setupdbExit = 0,
		setupdbStderr = "",
		setupdbCommit = "",
		fakeGoCheckout = false,
		seedStaleRemote = false,
		seedStaleLocal = false,
		identityUrlOverride = "",
		insecureTls = false,
		httpsRedirectToHttp = false,
	} = {},
) {
	const dir = mkdtempSync(join(tmpdir(), "nwe-backup-test-"));
	t.after(() => rmSync(dir, { recursive: true, force: true }));

	const identity = httpsRedirectToHttp
		? await startHttpsRedirectServer(t)
		: await startIdentityServer(t, mode);
	const fixtures = join(dir, "fixtures");
	writeDatabaseFixtures(fixtures);

	const bin = join(dir, "bin");
	writeFakeNorthflank(bin);

	const fakeSetupdb = join(dir, "setupdb");
	writeFileSync(
		fakeSetupdb,
		`#!/bin/sh\n${setupdbStderr ? `echo ${JSON.stringify(setupdbStderr)} >&2\n` : ""}exit ${setupdbExit}\n`,
		{ mode: 0o755 },
	);
	chmodSync(fakeSetupdb, 0o755);

	// The default-build path resolves its checkout through NWE_BACKUP_ROOT
	// and reads the commit from that tree's HEAD, so the fixture is a real
	// one-commit git repo behind a fake go that only writes the -o output.
	let checkout = "";
	let checkoutCommit = "";
	let fakeGoBin = "";
	const goLog = join(dir, "go.log");
	if (fakeGoCheckout) {
		checkout = join(dir, "checkout");
		mkdirSync(join(checkout, "backend", "cmd", "setupdb"), { recursive: true });
		writeFileSync(join(checkout, "backend", "go.mod"), "module example.invalid/fakebackend\n");
		writeFileSync(
			join(checkout, "backend", "cmd", "setupdb", "main.go"),
			"package main\n\nfunc main() {}\n",
		);
		const git = (...args) => execFileSync("git", ["-C", checkout, ...args], { encoding: "utf8" }).trim();
		git("init", "-q");
		git("config", "user.email", "backup-test@example.test");
		git("config", "user.name", "backup-test");
		git("add", "-A");
		git("commit", "-q", "-m", "fixture checkout");
		checkoutCommit = git("rev-parse", "HEAD");

		fakeGoBin = join(dir, "fake-go-bin");
		mkdirSync(fakeGoBin);
		const fakeGo = join(fakeGoBin, "go");
		writeFileSync(
			fakeGo,
			[
				"#!/bin/sh",
				"printf '%s\\n' \"$*\" >> \"$FAKE_GO_LOG\"",
				"out=\"\"",
				"prev=\"\"",
				"for a in \"$@\"; do",
				"  if [ \"$prev\" = \"-o\" ]; then out=\"$a\"; fi",
				"  prev=\"$a\"",
				"done",
				"printf '#!/bin/sh\\nexit 0\\n' > \"$out\"",
				"chmod 700 \"$out\"",
				"",
			].join("\n"),
			{ mode: 0o755 },
		);
		chmodSync(fakeGo, 0o755);
	}

	const remoteRoot = join(dir, "remote");
	mkdirSync(join(remoteRoot, "data"), { recursive: true });
	const dest = join(dir, "backups");
	mkdirSync(dest, { mode: 0o700 });

	// Stale leftovers from a killed run: a real directory whose embedded
	// timestamp is days old (seeds a following successful run with the
	// sweep under test; its mtime stays fresh on purpose, so only the
	// embedded timestamp can condemn it), a fresh real directory, a
	// stale symlink, and a stale regular file. Only the stale real
	// directory may be swept.
	const seededRemote = {};
	if (seedStaleRemote) {
		const dataDir = join(remoteRoot, "data");
		seededRemote.stale = ".nwe-backup-20200101T000000Z-deadbeef01";
		mkdirSync(join(dataDir, seededRemote.stale));
		writeFileSync(join(dataDir, seededRemote.stale, "application.db"), "stranded copy\n");
		seededRemote.fresh = `.nwe-backup-${testStamp(new Date(Date.now() - 60 * 60 * 1000))}-abcdef0123`;
		mkdirSync(join(dataDir, seededRemote.fresh));
		writeFileSync(join(dataDir, seededRemote.fresh, "application.db"), "recent copy\n");
		seededRemote.target = "3280-target";
		mkdirSync(join(dataDir, seededRemote.target));
		writeFileSync(join(dataDir, seededRemote.target, "keep.txt"), "keep me\n");
		seededRemote.symlink = ".nwe-backup-20190101T000000Z-link00001";
		symlinkSync(seededRemote.target, join(dataDir, seededRemote.symlink));
		seededRemote.file = ".nwe-backup-20180101T000000Z-file00001";
		writeFileSync(join(dataDir, seededRemote.file), "not a directory\n");
	}

	const seededLocal = {};
	if (seedStaleLocal) {
		seededLocal.stale = "20200102T000000Z.partial";
		mkdirSync(join(dest, seededLocal.stale));
		writeFileSync(join(dest, seededLocal.stale, "application.db"), "stranded copy\n");
		seededLocal.fresh = `${testStamp(new Date(Date.now() - 60 * 60 * 1000))}.partial`;
		mkdirSync(join(dest, seededLocal.fresh));
		writeFileSync(join(dest, seededLocal.fresh, "application.db"), "recent copy\n");
		seededLocal.target = "local-target";
		mkdirSync(join(dest, seededLocal.target));
		writeFileSync(join(dest, seededLocal.target, "keep.txt"), "keep me\n");
		seededLocal.symlink = "20190102T000000Z.partial";
		symlinkSync(seededLocal.target, join(dest, seededLocal.symlink));
		seededLocal.file = "20180102T000000Z.partial";
		writeFileSync(join(dest, seededLocal.file), "not a directory\n");
	}
	const log = join(dir, "northflank.log");
	writeFileSync(log, "");

	async function run(args = []) {
		return runProcess(process.execPath, [script, "--dest", dest, ...args], {
			cwd: root,
			timeoutMs: 120_000,
			env: {
				...process.env,
				PATH: fakeGoCheckout
					? `${fakeGoBin}:${bin}:${process.env.PATH}`
					: `${bin}:${process.env.PATH}`,
				FAKE_NF_ROOT: remoteRoot,
				FAKE_NF_FIXTURES: fixtures,
				FAKE_NF_LOG: log,
				...identityEnv(identity, mode),
				FAKE_IDENTITY_URL: identityUrlOverride || identity.url,
				...(insecureTls ? { NODE_TLS_REJECT_UNAUTHORIZED: "0" } : {}),
				NWE_BACKUP_SETUPDB: fakeGoCheckout ? "" : fakeSetupdb,
				NWE_BACKUP_SETUPDB_COMMIT: fakeGoCheckout ? "" : setupdbCommit,
				NWE_BACKUP_SETUPDB_SOURCE: fakeGoCheckout ? "" : setupdbCommit ? "origin/main" : "",
				NWE_BACKUP_ROOT: fakeGoCheckout ? checkout : "",
				FAKE_GO_LOG: goLog,
			},
		});
	}

	return {
		dir,
		dest,
		log,
		goLog,
		checkout,
		checkoutCommit,
		identity,
		seededRemote,
		seededLocal,
		run,
		remoteLeftovers: () => remoteLeftoversIn(remoteRoot),
	};
}

function completeBackup(dest, name) {
	const dir = join(dest, name);
	mkdirSync(dir, { mode: 0o700 });
	writeFileSync(join(dir, "manifest.json"), "{}\n", { mode: 0o600 });
	writeFileSync(join(dir, "SHA256SUMS"), "hash  application.db\n", { mode: 0o600 });
	for (const file of [...DATABASE_FILES, "identity.sql.gz"]) {
		writeFileSync(join(dir, file), "fixture bytes\n", { mode: 0o600 });
	}
	return dir;
}

function publishedNames(dest) {
	return readdirSync(dest).sort();
}

test("a successful run publishes a verified, private backup and removes the remote temp directory", async (t) => {
	const { dest, log, run, remoteLeftovers, identity } = await makeFixture(t);
	const result = await run();
	assert.equal(result.status, 0, result.stdout + result.stderr);
	assert.match(result.stdout, /^backup-production: ok /);
	assert.match(result.stdout, /restore-test=ok/);
	assert.match(result.stdout, /setupdb-commit=unknown setupdb-source=override/);
	assert.match(result.stdout, /remote-sweep-removed=none local-sweep-removed=none/);
	assert.match(result.stdout, /fetch-ok=unknown ref-commit-time=unknown ref-last-fetch-time=unknown/);
	assert.match(result.stdout, /identity\.sql\.gz=\d+/);
	assert.equal(identity.hits.length, 1);
	assert.doesNotMatch(result.stdout + result.stderr, new RegExp(IDENTITY_SECRET));

	const names = publishedNames(dest);
	assert.equal(names.length, 1);
	assert.match(names[0], /^\d{8}T\d{6}Z$/);
	assert.doesNotMatch(names[0], /\.partial$/);
	const published = join(dest, names[0]);
	assert.deepEqual(
		readdirSync(published).sort(),
		[...DATABASE_FILES, "identity.sql.gz", "SHA256SUMS", "manifest.json"].sort(),
	);
	assert.equal(statSync(published).mode & 0o777, 0o700);
	for (const name of [...DATABASE_FILES, "identity.sql.gz", "SHA256SUMS", "manifest.json"]) {
		assert.equal(statSync(join(published, name)).mode & 0o777, 0o600, name);
	}

	const sums = readFileSync(join(published, "SHA256SUMS"), "utf8").trim().split("\n");
	assert.equal(sums.length, 4);
	for (const line of sums) {
		const [hash, name] = line.split(/\s+/);
		const check = spawnSync("sha256sum", [join(published, name)], { encoding: "utf8" });
		assert.equal(check.status, 0, check.stderr);
		assert.equal(check.stdout.split(/\s+/)[0], hash, name);
	}
	assert.match(sums[3], /  identity\.sql\.gz$/);
	const gzipCheck = spawnSync("gzip", ["-t", join(published, "identity.sql.gz")], { encoding: "utf8" });
	assert.equal(gzipCheck.status, 0, gzipCheck.stderr);

	const manifestText = readFileSync(join(published, "manifest.json"), "utf8");
	assert.doesNotMatch(manifestText, new RegExp(IDENTITY_SECRET));
	assert.doesNotMatch(readFileSync(join(published, "SHA256SUMS"), "utf8"), new RegExp(IDENTITY_SECRET));
	const manifest = JSON.parse(manifestText);
	assert.deepEqual(
		manifest.files.map((file) => file.name),
		DATABASE_FILES,
	);
	for (const file of manifest.files) assert.match(file.sha256, /^[a-f0-9]{64}$/);
	assert.deepEqual(manifest.identityBackup, {
		name: "identity.sql.gz",
		addon: "nwe-casdoor-db",
		backupId: IDENTITY_BACKUP_ID,
		createdAt: identity.createdAt,
		completedAt: identity.createdAt,
		bytes: identity.payload.length,
		sha256: sums[3].split(/\s+/)[0],
		gzipCheck: "ok",
	});
	assert.deepEqual(manifest.restoreTest, {
		status: "ok",
		setupdbCommit: null,
		setupdbSource: "override",
	});
	assert.equal(manifest.fetchOk, null);
	assert.equal(manifest.refCommitTime, null);
	assert.equal(manifest.refLastFetchTime, null);

	assert.deepEqual(remoteLeftovers(), []);
	const northflankLog = readFileSync(log, "utf8");
	assert.match(northflankLog, /rm -rf -- '\/data\/\.nwe-backup-/);
	assert.doesNotMatch(northflankLog, new RegExp(IDENTITY_SECRET));
});

test("a download failure still removes the remote temp directory and publishes nothing", async (t) => {
	const { dest, run, remoteLeftovers } = await makeFixture(t, { mode: "download-fail" });
	const kept = completeBackup(dest, "20260101T000000Z");
	const result = await run();
	assert.notEqual(result.status, 0);
	assert.match(result.stderr, /download of application\.db failed/);
	assert.deepEqual(remoteLeftovers(), []);
	assert.deepEqual(publishedNames(dest), ["20260101T000000Z"]);
	assert.ok(existsSync(kept));
});

test("an integrity failure publishes nothing and prunes nothing", async (t) => {
	const { dest, run, remoteLeftovers } = await makeFixture(t, { mode: "integrity-fail" });
	const names = [];
	for (let day = 1; day <= 16; day += 1) {
		const name = `202601${String(day).padStart(2, "0")}T000000Z`;
		names.push(name);
		completeBackup(dest, name);
	}
	const result = await run();
	assert.notEqual(result.status, 0);
	assert.match(result.stderr, /integrity_check failed for application\.db/);
	assert.deepEqual(remoteLeftovers(), []);
	assert.deepEqual(publishedNames(dest), names.toSorted());
});

test("a setupdb rejection is reported as a schema-mismatch and publishes nothing", async (t) => {
	const { dest, run, remoteLeftovers } = await makeFixture(t, {
		setupdbExit: 1,
		setupdbStderr: "current database schema required",
	});
	const result = await run();
	assert.notEqual(result.status, 0);
	assert.match(result.stderr, /schema-mismatch: setupdb rejected the financial copy/);
	assert.deepEqual(remoteLeftovers(), []);
	assert.deepEqual(publishedNames(dest), []);
});

test("pruning keeps the newest 14 complete backups and ignores foreign directories", async (t) => {
	const { dest, run } = await makeFixture(t);
	for (let day = 1; day <= 16; day += 1) {
		completeBackup(dest, `202601${String(day).padStart(2, "0")}T000000Z`);
	}
	// Foreign entries: a plain directory, a backup-shaped directory with no
	// manifest (never deleted, never counted), and a leftover partial.
	mkdirSync(join(dest, "operator-notes"));
	writeFileSync(join(dest, "operator-notes", "note.txt"), "keep me\n");
	mkdirSync(join(dest, "20200101T000000Z"));
	// A fresh partial: prune ignores it, and the stale-partial sweep
	// (which only removes partials older than 12 hours) keeps it too.
	const freshPartial = `${testStamp(new Date(Date.now() - 60 * 60 * 1000))}.partial`;
	mkdirSync(join(dest, freshPartial));

	const result = await run();
	assert.equal(result.status, 0, result.stdout + result.stderr);

	const names = publishedNames(dest);
	const complete = names.filter((name) => /^\d{8}T\d{6}Z$/.test(name) && existsSync(join(dest, name, "manifest.json")));
	assert.equal(complete.length, 14);
	assert.ok(!names.includes("20260101T000000Z"), names.join(","));
	assert.ok(!names.includes("20260102T000000Z"), names.join(","));
	assert.ok(!names.includes("20260103T000000Z"), names.join(","));
	assert.ok(names.includes("20260116T000000Z"));
	assert.ok(names.includes("operator-notes"));
	assert.ok(names.includes("20200101T000000Z"));
	assert.ok(names.includes(freshPartial));
});

test("a weekly identity dump older than 8 days fails the run before any download", async (t) => {
	const { dest, run, remoteLeftovers, identity } = await makeFixture(t, { mode: "identity-stale" });
	const result = await run();
	assert.notEqual(result.status, 0);
	assert.match(
		result.stderr,
		new RegExp(
			`identity backup is stale: newest completed dump ${IDENTITY_BACKUP_ID} for addon nwe-casdoor-db was created at .*more than 8 days ago`,
		),
	);
	assert.equal(identity.hits.length, 0);
	assert.deepEqual(remoteLeftovers(), []);
	assert.deepEqual(publishedNames(dest), []);
});

test("a corrupt identity dump fails gzip verification, publishes nothing, and never prints the download link", async (t) => {
	const { dest, run, remoteLeftovers, identity } = await makeFixture(t, { mode: "identity-corrupt" });
	const result = await run();
	assert.notEqual(result.status, 0);
	assert.match(result.stderr, /identity backup gzip verification failed/);
	assert.equal(identity.hits.length, 1);
	assert.doesNotMatch(result.stdout + result.stderr, new RegExp(IDENTITY_SECRET));
	assert.deepEqual(remoteLeftovers(), []);
	assert.deepEqual(publishedNames(dest), []);
});

test("an identity download-link failure fails the run and publishes nothing", async (t) => {
	const { dest, run, remoteLeftovers, identity } = await makeFixture(t, { mode: "identity-link-fail" });
	const result = await run();
	assert.notEqual(result.status, 0);
	assert.match(result.stderr, /identity backup download link failed/);
	assert.equal(identity.hits.length, 0);
	assert.doesNotMatch(result.stdout + result.stderr, new RegExp(IDENTITY_SECRET));
	assert.deepEqual(remoteLeftovers(), []);
	assert.deepEqual(publishedNames(dest), []);
});

test("an override setupdb records the commit and source it was built from", async (t) => {
	const commit = "0123456789abcdef0123456789abcdef01234567";
	const { dest, run } = await makeFixture(t, { setupdbCommit: commit });
	const result = await run();
	assert.equal(result.status, 0, result.stdout + result.stderr);
	assert.match(result.stdout, new RegExp(`setupdb-commit=${commit} setupdb-source=origin/main`));
	const [name] = publishedNames(dest);
	const manifest = JSON.parse(readFileSync(join(dest, name, "manifest.json"), "utf8"));
	assert.deepEqual(manifest.restoreTest, {
		status: "ok",
		setupdbCommit: commit,
		setupdbSource: "origin/main",
	});
});

test("the default setupdb build comes from the named checkout and records its HEAD commit", async (t) => {
	const { dest, run, checkout, checkoutCommit, goLog } = await makeFixture(t, { fakeGoCheckout: true });
	const result = await run();
	assert.equal(result.status, 0, result.stdout + result.stderr);
	assert.match(readFileSync(goLog, "utf8"), new RegExp(`-C ${checkout}/backend build -o \\S+ ./cmd/setupdb`));
	assert.match(result.stdout, new RegExp(`setupdb-commit=${checkoutCommit} setupdb-source=checkout`));
	const [name] = publishedNames(dest);
	const manifest = JSON.parse(readFileSync(join(dest, name, "manifest.json"), "utf8"));
	assert.deepEqual(manifest.restoreTest, {
		status: "ok",
		setupdbCommit: checkoutCommit,
		setupdbSource: "checkout",
	});
});

// The cron wrapper extracts the scripts and backend tree from
// origin/main into its state directory. The fixture repository commits
// the real backup script and a minimal setupdb, then dirties both in the
// working tree: a wrapper that built from the working tree would run a
// setupdb exiting 3 (and a script throwing), while the correct archive
// path publishes a backup whose manifest names the committed HEAD.
async function makeCronFixture(t, { mode = "ok", fetchFails = false, staleFetch = false, movedRef = false } = {}) {
	const dir = mkdtempSync(join(tmpdir(), "nwe-backup-cron-test-"));
	t.after(() => rmSync(dir, { recursive: true, force: true }));

	const identity = await startIdentityServer(t, mode);
	const fixtures = join(dir, "fixtures");
	writeDatabaseFixtures(fixtures);

	const bin = join(dir, "bin");
	writeFakeNorthflank(bin);
	const fakeOpencode = join(bin, "opencode");
	writeFileSync(fakeOpencode, "#!/bin/sh\nprintf '%s\\n' \"$*\" >> \"$FAKE_OC_LOG\"\nexit 0\n", {
		mode: 0o755,
	});
	chmodSync(fakeOpencode, 0o755);

	const repo = join(dir, "repo");
	mkdirSync(join(repo, "scripts", "lib"), { recursive: true });
	mkdirSync(join(repo, "backend", "cmd", "setupdb"), { recursive: true });
	copyFileSync(join(root, "scripts", "backup-production.mjs"), join(repo, "scripts", "backup-production.mjs"));
	copyFileSync(join(root, "scripts", "lib", "dev-tmp.mjs"), join(repo, "scripts", "lib", "dev-tmp.mjs"));
	copyFileSync(join(root, "scripts", "lib", "dev-tmp.sh"), join(repo, "scripts", "lib", "dev-tmp.sh"));
	writeFileSync(join(repo, "backend", "go.mod"), "module example.invalid/fakebackend\n");
	writeFileSync(join(repo, "backend", "cmd", "setupdb", "main.go"), "package main\n\nfunc main() {}\n");
	const git = (...args) => execFileSync("git", ["-C", repo, ...args], { encoding: "utf8" }).trim();
	git("init", "-q");
	git("checkout", "-q", "-b", "main");
	git("config", "user.email", "backup-test@example.test");
	git("config", "user.name", "backup-test");
	git("add", "-A");
	git("commit", "-q", "-m", "fixture main");
	const commit = git("rev-parse", "HEAD");
	const commitTime = git("log", "-1", "--format=%cI", commit);
	// The fixture repository is its own origin, so the wrapper's fetch
	// and `git archive origin/main` run entirely offline.
	git("remote", "add", "origin", repo);
	git("fetch", "-q", "origin", "main");

	// A second commit on a side branch with a rejecting setupdb. The
	// fake git below substitutes it whenever a command names the
	// movable origin/main ref in an archive, simulating the ref moving
	// between the wrapper's rev-parse and its archive step. Archiving
	// the captured commit SHA is immune; archiving the ref is not.
	let movedRefCommit = "";
	let realGit = "";
	if (movedRef) {
		git("checkout", "-q", "-b", "moved-ref");
		writeFileSync(
			join(repo, "backend", "cmd", "setupdb", "main.go"),
			"package main\n\nimport \"os\"\n\nfunc main() { os.Exit(3) }\n",
		);
		git("add", "-A");
		git("commit", "-q", "-m", "moved ref tip");
		movedRefCommit = git("rev-parse", "HEAD");
		git("checkout", "-q", "main");
		realGit = execFileSync("which", ["git"], { encoding: "utf8" }).trim();
		const fakeGit = join(bin, "git");
		writeFileSync(
			fakeGit,
			[
				"#!/bin/sh",
				"printf '%s\\n' \"$*\" >> \"$FAKE_GIT_LOG\"",
				"args=\"\"",
				"for a in \"$@\"; do",
				"  if [ \"$1\" = \"archive\" ] && [ \"$a\" = \"origin/main\" ]; then a=\"$FAKE_MOVED_REF\"; fi",
				"  args=\"$args $a\"",
				"done",
				"set -- $args",
				"exec \"$FAKE_REAL_GIT\" \"$@\"",
				"",
			].join("\n"),
			{ mode: 0o755 },
		);
		chmodSync(fakeGit, 0o755);
	}

	if (fetchFails || staleFetch) {
		// Break the remote after origin/main and FETCH_HEAD exist, so
		// the wrapper's fetch fails against a still-usable local ref.
		git("remote", "set-url", "origin", join(dir, "missing-origin.git"));
		if (staleFetch) {
			const eightDaysAgo = new Date(Date.now() - 8 * 24 * 60 * 60 * 1000);
			utimesSync(join(repo, ".git", "FETCH_HEAD"), eightDaysAgo, eightDaysAgo);
		}
	}

	// Dirty the working tree after the commit. Neither change may leak
	// into a cron run, which extracts origin/main instead.
	writeFileSync(
		join(repo, "backend", "cmd", "setupdb", "main.go"),
		"package main\n\nimport \"os\"\n\nfunc main() { os.Exit(3) }\n",
	);
	writeFileSync(join(repo, "scripts", "backup-production.mjs"), "throw new Error('dirty working tree');\n");

	const state = join(dir, "state");
	const dataHome = join(dir, "data");
	const remoteRoot = join(dir, "remote");
	mkdirSync(join(remoteRoot, "data"), { recursive: true });
	const nfLog = join(dir, "northflank.log");
	writeFileSync(nfLog, "");
	const ocLog = join(dir, "opencode.log");

	async function runCron() {
		return runProcess("bash", [join(root, "deploy", "backup", "cron.sh")], {
			cwd: repo,
			timeoutMs: 180_000,
			env: {
				...process.env,
				PATH: `${bin}:${process.env.PATH}`,
				XDG_DATA_HOME: dataHome,
				NWE_BACKUP_CRON_REPO: repo,
				NWE_BACKUP_CRON_STATE: state,
				NWE_BACKUP_CRON_SESSION: "ses_fakeCronSessionForTest",
				NWE_BACKUP_SETUPDB: "",
				NWE_BACKUP_SETUPDB_COMMIT: "",
				NWE_BACKUP_SETUPDB_SOURCE: "",
				FAKE_NF_ROOT: remoteRoot,
				FAKE_NF_FIXTURES: fixtures,
				FAKE_NF_LOG: nfLog,
				...identityEnv(identity, mode),
				FAKE_OC_LOG: ocLog,
				FAKE_GIT_LOG: join(dir, "git.log"),
				FAKE_REAL_GIT: realGit,
				FAKE_MOVED_REF: movedRefCommit,
			},
		});
	}

	return {
		dir,
		repo,
		commit,
		commitTime,
		movedRefCommit,
		state,
		dataHome,
		dest: join(dataHome, "net-worth-estimator", "production-backups"),
		nfLog,
		ocLog,
		identity,
		runCron,
		remoteLeftovers: () => remoteLeftoversIn(remoteRoot),
	};
}

test("cron.sh builds setupdb from the fetched origin/main archive, and a successful run posts nothing", async (t) => {
	const fx = await makeCronFixture(t);
	const result = await fx.runCron();
	assert.equal(result.status, 0, result.stdout + result.stderr);

	// The fake opencode records every invocation; success posts nothing.
	assert.equal(existsSync(fx.ocLog), false);

	const names = publishedNames(fx.dest);
	assert.equal(names.length, 1);
	const published = join(fx.dest, names[0]);
	const manifestText = readFileSync(join(published, "manifest.json"), "utf8");
	const manifest = JSON.parse(manifestText);
	assert.deepEqual(manifest.restoreTest, {
		status: "ok",
		setupdbCommit: fx.commit,
		setupdbSource: "origin/main",
	});
	assert.equal(manifest.fetchOk, true);
	assert.equal(manifest.refCommitTime, fx.commitTime);
	assert.match(manifest.refLastFetchTime, /^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}Z$/);
	assert.equal(manifest.identityBackup.backupId, IDENTITY_BACKUP_ID);
	assert.equal(manifest.identityBackup.createdAt, fx.identity.createdAt);
	assert.equal(manifest.identityBackup.bytes, fx.identity.payload.length);
	assert.match(
		readFileSync(join(published, "SHA256SUMS"), "utf8"),
		/  identity\.sql\.gz\n$/,
	);

	const report = readFileSync(join(fx.state, "report.txt"), "utf8");
	assert.match(report, /backup-production: ok /);
	for (const text of [report, manifestText, result.stdout, result.stderr]) {
		assert.doesNotMatch(text, new RegExp(IDENTITY_SECRET));
	}
	assert.equal(fx.identity.hits.length, 1);
	assert.equal(existsSync(join(fx.state, "source", "backend")), false);
	assert.deepEqual(fx.remoteLeftovers(), []);
});

test("cron.sh posts the failure report exactly once when the backup run fails", async (t) => {
	const fx = await makeCronFixture(t, { mode: "download-fail" });
	const result = await fx.runCron();
	assert.equal(result.status, 1, result.stdout + result.stderr);
	assert.doesNotMatch(result.stdout + result.stderr, new RegExp(IDENTITY_SECRET));

	const report = readFileSync(join(fx.state, "report.txt"), "utf8");
	assert.match(report, /download of application\.db failed/);
	assert.doesNotMatch(report, new RegExp(IDENTITY_SECRET));

	const posts = readFileSync(fx.ocLog, "utf8").trim().split("\n").filter(Boolean);
	assert.equal(posts.length, 1);
	assert.match(posts[0], /^api post \/api\/session\/ses_fakeCronSessionForTest\/shell /);
	assert.ok(posts[0].includes(`cat ${join(fx.state, "report.txt")}`), posts[0]);
	assert.doesNotMatch(posts[0], new RegExp(IDENTITY_SECRET));

	assert.deepEqual(existsSync(fx.dest) ? publishedNames(fx.dest) : [], []);
	assert.deepEqual(fx.remoteLeftovers(), []);
});

test("the start-of-run sweep removes stale remote temp directories and keeps fresh, symlink, and file entries", async (t) => {
	const { dest, run, remoteLeftovers, seededRemote } = await makeFixture(t, { seedStaleRemote: true });
	const result = await run();
	assert.equal(result.status, 0, result.stdout + result.stderr);
	assert.match(result.stdout, new RegExp(`remote-sweep-removed=${seededRemote.stale}`));
	assert.equal(existsSync(join(dest, "..", "remote", "data", seededRemote.stale)), false);
	assert.deepEqual(
		remoteLeftovers().sort(),
		[seededRemote.fresh, seededRemote.symlink, seededRemote.file].sort(),
	);
});

test("the start-of-run sweep removes stale local partial directories and keeps fresh, symlink, and file entries", async (t) => {
	const { dest, run, seededLocal } = await makeFixture(t, { seedStaleLocal: true });
	const result = await run();
	assert.equal(result.status, 0, result.stdout + result.stderr);
	assert.match(result.stdout, new RegExp(`local-sweep-removed=${seededLocal.stale}`));
	assert.equal(existsSync(join(dest, seededLocal.stale)), false);
	assert.ok(existsSync(join(dest, seededLocal.fresh)));
	assert.ok(existsSync(join(dest, seededLocal.symlink)));
	assert.ok(existsSync(join(dest, seededLocal.target, "keep.txt")));
	assert.ok(existsSync(join(dest, seededLocal.file)));
});

test("remote creation without its confirmation token fails the run and publishes nothing", async (t) => {
	const { dest, run, remoteLeftovers } = await makeFixture(t, { mode: "remote-create-no-token" });
	const result = await run();
	assert.notEqual(result.status, 0);
	assert.match(result.stderr, /remote backup directory creation did not confirm/);
	assert.deepEqual(remoteLeftovers(), []);
	assert.deepEqual(publishedNames(dest), []);
});

test("a non-loopback HTTP identity download link is rejected before any fetch", async (t) => {
	const url = `http://identity.invalid/identity.sql.gz?token=${IDENTITY_SECRET}`;
	const { dest, run, identity } = await makeFixture(t, { identityUrlOverride: url });
	const result = await run();
	assert.notEqual(result.status, 0);
	assert.match(result.stderr, /identity backup download link has an unsupported protocol or host/);
	assert.equal(identity.hits.length, 0);
	assert.doesNotMatch(result.stdout + result.stderr, new RegExp(IDENTITY_SECRET));
	assert.deepEqual(publishedNames(dest), []);
});

test("an HTTPS identity download redirecting to non-loopback HTTP is rejected at the redirect hop", async (t) => {
	const { dest, run, identity } = await makeFixture(t, {
		httpsRedirectToHttp: true,
		insecureTls: true,
	});
	const result = await run();
	assert.notEqual(result.status, 0);
	assert.match(result.stderr, /identity backup download redirect rejected/);
	assert.equal(identity.hits.length, 1);
	assert.doesNotMatch(result.stdout + result.stderr, new RegExp(IDENTITY_SECRET));
	assert.deepEqual(publishedNames(dest), []);
});

test("an identity HTTP 500 fails the run and publishes nothing", async (t) => {
	const { dest, run, remoteLeftovers, identity } = await makeFixture(t, { mode: "identity-http-fail" });
	const result = await run();
	assert.notEqual(result.status, 0);
	assert.match(result.stderr, /identity backup download failed with HTTP 500/);
	assert.equal(identity.hits.length, 1);
	assert.doesNotMatch(result.stdout + result.stderr, new RegExp(IDENTITY_SECRET));
	assert.deepEqual(remoteLeftovers(), []);
	assert.deepEqual(publishedNames(dest), []);
});

test("an identity backup list failure fails the run and publishes nothing", async (t) => {
	const { dest, run, remoteLeftovers, identity } = await makeFixture(t, { mode: "identity-list-fail" });
	const result = await run();
	assert.notEqual(result.status, 0);
	assert.match(result.stderr, /identity backup list failed/);
	assert.equal(identity.hits.length, 0);
	assert.doesNotMatch(result.stdout + result.stderr, new RegExp(IDENTITY_SECRET));
	assert.deepEqual(remoteLeftovers(), []);
	assert.deepEqual(publishedNames(dest), []);
});

test("pruning counts only complete backups with every published file and a parseable manifest", async (t) => {
	const { dest, run } = await makeFixture(t);
	for (let day = 1; day <= 15; day += 1) {
		completeBackup(dest, `202601${String(day).padStart(2, "0")}T000000Z`);
	}
	// Oldest shapes that must never be counted or deleted: one missing
	// the published files, one with every file but an unparseable manifest.
	const incomplete = join(dest, "20251201T000000Z");
	mkdirSync(incomplete, { mode: 0o700 });
	writeFileSync(join(incomplete, "manifest.json"), "{}\n", { mode: 0o600 });
	writeFileSync(join(incomplete, "SHA256SUMS"), "hash  application.db\n", { mode: 0o600 });
	const badManifest = completeBackup(dest, "20251202T000000Z");
	writeFileSync(join(badManifest, "manifest.json"), "{not json\n", { mode: 0o600 });

	const result = await run();
	assert.equal(result.status, 0, result.stdout + result.stderr);

	const names = publishedNames(dest);
	assert.ok(!names.includes("20260101T000000Z"), names.join(","));
	assert.ok(!names.includes("20260102T000000Z"), names.join(","));
	assert.ok(names.includes("20260115T000000Z"));
	assert.ok(names.includes("20251201T000000Z"), names.join(","));
	assert.ok(names.includes("20251202T000000Z"), names.join(","));
});

test("isCompleteBackup requires every published file and a manifest that parses", async () => {
	const { isCompleteBackup } = await import("./backup-production.mjs");
	const dir = mkdtempSync(join(tmpdir(), "nwe-backup-complete-"));
	try {
		const dest = join(dir, "backups");
		mkdirSync(dest, { recursive: true });
		const good = completeBackup(dest, "20260101T000000Z");
		assert.equal(isCompleteBackup(dest, "20260101T000000Z"), true);
		rmSync(join(good, "identity.sql.gz"));
		assert.equal(isCompleteBackup(dest, "20260101T000000Z"), false);
		writeFileSync(join(good, "identity.sql.gz"), "fixture\n", { mode: 0o600 });
		writeFileSync(join(good, "manifest.json"), "{not json\n", { mode: 0o600 });
		assert.equal(isCompleteBackup(dest, "20260101T000000Z"), false);
		assert.equal(isCompleteBackup(dest, "20260101T000000Z.partial"), false);
	} finally {
		rmSync(dir, { recursive: true, force: true });
	}
});

test("prune fails the run when the destination cannot be read", async () => {
	const { prune } = await import("./backup-production.mjs");
	assert.equal(typeof prune, "function");
	const dir = mkdtempSync(join(tmpdir(), "nwe-backup-prune-"));
	try {
		assert.throws(() => prune(join(dir, "does-not-exist"), 14), /could not read/);
	} finally {
		rmSync(dir, { recursive: true, force: true });
	}
});

test("cron.sh still backs up when git fetch fails, recording fetchOk false and the ref commit time", async (t) => {
	const fx = await makeCronFixture(t, { fetchFails: true });
	const result = await fx.runCron();
	assert.equal(result.status, 0, result.stdout + result.stderr);
	assert.equal(existsSync(fx.ocLog), false);

	const [name] = publishedNames(fx.dest);
	const manifest = JSON.parse(readFileSync(join(fx.dest, name, "manifest.json"), "utf8"));
	assert.equal(manifest.fetchOk, false);
	assert.equal(manifest.refCommitTime, fx.commitTime);
	assert.match(manifest.refLastFetchTime, /^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}Z$/);
	assert.deepEqual(manifest.restoreTest, {
		status: "ok",
		setupdbCommit: fx.commit,
		setupdbSource: "origin/main",
	});
	const report = readFileSync(join(fx.state, "report.txt"), "utf8");
	assert.match(report, /fetch-ok=false/);
	assert.match(report, new RegExp(`ref-commit-time=${fx.commitTime.replace(/:/g, "\\:")}`));
});

test("cron.sh refuses a ref whose last successful fetch is older than 7 days and posts the failure", async (t) => {
	const fx = await makeCronFixture(t, { staleFetch: true });
	const result = await fx.runCron();
	assert.equal(result.status, 1, result.stdout + result.stderr);

	const report = readFileSync(join(fx.state, "report.txt"), "utf8");
	assert.match(report, /last successful fetch is more than 7 days old/);
	const posts = readFileSync(fx.ocLog, "utf8").trim().split("\n").filter(Boolean);
	assert.equal(posts.length, 1);
	assert.match(posts[0], /^api post \/api\/session\/ses_fakeCronSessionForTest\/shell /);
	assert.deepEqual(existsSync(fx.dest) ? publishedNames(fx.dest) : [], []);
});

test("cron.sh archives the captured commit, not the movable origin/main ref", async (t) => {
	const fx = await makeCronFixture(t, { movedRef: true });
	const result = await fx.runCron();
	assert.equal(result.status, 0, result.stdout + result.stderr);
	const [name] = publishedNames(fx.dest);
	const manifest = JSON.parse(readFileSync(join(fx.dest, name, "manifest.json"), "utf8"));
	assert.equal(manifest.restoreTest.setupdbCommit, fx.commit);
	assert.notEqual(fx.movedRefCommit, fx.commit);
});
