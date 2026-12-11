# Northflank Sandbox deployment

Co-locating Go and the ML sidecar is a **Northflank Sandbox deployment decision**, not a
feature requirement. The application depends only on the judgment provider
contract. Other deployments can use the default Go-only image and any compatible
separate provider at `ML_JUDGMENT_URL`, or omit it for deterministic analysis.

The explicit `northflank` target in `backend/Dockerfile` is published as
`ghcr.io/simhozebs/net-worth-estimator-backend-northflank:sha-<commit>`. It adds Python, the ML sidecar, and
a small process supervisor. The ML sidecar runs on loopback port 8766 and the API runs on
its public port. The supervisor starts the API first, then optionally starts
the ML sidecar; it does not wait for ML sidecar readiness, and an ML sidecar exit is reported and
reaped without terminating the API. An API exit still stops the deployment, and
SIGTERM is forwarded to both children with a bounded shutdown grace period.
`ML_DISABLE=1` skips the ML sidecar and removes `ML_JUDGMENT_URL` from the API
environment for deterministic-only operation. The image healthcheck and API
readiness depend only on the API.

Use `python /app/northflank-runtime.py` as the API service's custom command and
leave it unchanged across releases. Project workflows cannot invoke team
templates, so `release.json` is self-contained: it creates the durable marker
`/data/waypoint-maintenance` on the volume before deploying the target image,
and the supervisor answers `/readyz` as `maintenance` from
`/tmp/waypoint-maintenance` when the marker was present at boot, starting
neither the ML sidecar nor `/app/server`. After a successful migration the workflow removes
the marker and restarts the service; the supervisor runs
`/app/api-boot.sh` immediately and that wrapper provisions or validates the
shared application database before `/app/server`. An unavailable ML provider
never delays or blocks this boot. Do not change the identity provider or issuer
as part of adopting this packaging.

The existing API volume holds three current application databases whose paths
come from the service environment:

- `$NET_WORTH_ESTIMATOR_DB` (live `/data/waypoint.db`): owner-scoped evidence and
  feedback audit.
- `$NET_WORTH_ESTIMATOR_AUTHZ_DB` (live `/data/authorization.db`): embedded
  Casbin policy assignments and rules.
- `$ML_MODEL_PATH` (live `/data/ml-v2.sqlite3`): ML model, deduplication
  receipts, and owner cursors.

The volume also retains older files from earlier revisions, including
`/data/net-worth-estimator.db` and `/data/ml.sqlite3`. They are not live.
Backup, verification, and restore must use the environment variables rather
than those names.

Provision the policy database once before the first API start. The server fails
closed when the policy database is missing, and `api-boot.sh` does not create it:

```bash
/app/authzctl --setup --db "$NET_WORTH_ESTIMATOR_AUTHZ_DB" \
  --issuer "$NET_WORTH_ESTIMATOR_AUTH_ISSUER" \
  --guest "$NET_WORTH_ESTIMATOR_GUEST_SUBJECT"
```

No extra service, database addon, volume, GPU, or external model subscription is
needed. Keep the existing single API instance and `nf-compute-10` allocation
(0.1 vCPU, 256 MiB). BLAS threading is limited to one and Go's soft memory target
is 96 MiB in this target only. Measure the combined workload under those limits;
a successful image build does not prove capacity. The constrained image test
exercises startup, feedback, duplicate delivery, provider failure, persisted
restart, and graceful shutdown at those limits.

The ML service commits model and delivery state atomically. Back up persistent storage with SQLite's backup API; the application migration backup does not include the ML database. The Sandbox volume has no snapshots, so a nightly job on this machine copies all three databases off the volume (see Backups and restore below).

## Backups and restore

A nightly job on this machine runs [`scripts/backup-production.mjs`](../../scripts/backup-production.mjs)
through [`../backup/cron.sh`](../backup/cron.sh). For each database named by the service environment it takes a
consistent copy with `sqlite3 SRC ".backup DEST"` into a private temporary directory on `/data`, checks
`PRAGMA integrity_check` and `foreign_key_check` there, downloads the copies, always removes the remote
temporary directory and verifies the removal, then rechecks integrity and foreign keys locally. It records
SHA-256 hashes in `SHA256SUMS` and `manifest.json`, proves the financial copy opens with the current
application by running `setupdb` on a scratch copy without changing it, publishes the dated directory
atomically under `${XDG_DATA_HOME:-~/.local/share}/net-worth-estimator/production-backups/` (directories
0700, files 0600), and prunes to the newest 14 complete backups. A backup counts as complete only when all
six published files (the three databases, `identity.sql.gz`, `manifest.json`, `SHA256SUMS`) are present
and the manifest parses as JSON; anything else is never counted or deleted, and a destination that cannot
be read fails the run instead of silently skipping the prune. A run killed by a signal cannot remove its
remote temporary directory, so each run first sweeps stranded leftovers older than 12 hours by the
timestamp embedded in their names: real directories under `/data/.nwe-backup-*` on the volume (never
symlinks, never this run's own path, removed in one exec) and local `*.partial` directories in the
destination root; the summary line and any failure report name what was swept. Remote creation refuses
an already-existing path and must print its confirmation token, which the caller asserts before any
database copy starts. The cron wrapper extracts
the scripts and the backend tree from the fetched `origin/main` into its state directory and builds
`setupdb` there, so the restore test always validates against the code production runs rather than the
canonical checkout's working tree, which is often stale or dirty; the extracted backend tree is removed
after the build. The wrapper archives the commit SHA it captured after fetching, never the movable
`origin/main` ref itself, and it captures the fetch result: when fetching fails it still runs the backup
from the last fetched ref and records `fetchOk: false` with the ref's commit time and last-fetch time in
the manifest and summary line, unless the last successful fetch was more than 7 days ago, in which case
the run fails and posts its report. The manifest
records that commit and source as `restoreTest.setupdbCommit` and `restoreTest.setupdbSource`
(`origin/main` for cron runs). A manual run of the script instead builds `setupdb` from the checkout it runs
in (`NWE_BACKUP_ROOT`, defaulting to the tree the script lives in) and records that checkout's `HEAD` commit
with source `checkout`, unless `NWE_BACKUP_SETUPDB` supplies a prebuilt binary with
`NWE_BACKUP_SETUPDB_COMMIT` and `NWE_BACKUP_SETUPDB_SOURCE`. A failed run publishes and prunes nothing,
and the cron wrapper posts its report into the deployment-incident session, including when extracting
`origin/main` or building `setupdb` fails. Install it nightly with:

```
17 3 * * * /home/simho/projects/net-worth-estimator/deploy/backup/cron.sh >/dev/null 2>&1
```

The identity PostgreSQL addon already carries a weekly Northflank dump schedule (gzip, 7-day retention).
Each nightly run also copies the newest completed dump from addon `nwe-casdoor-db` into the same dated
directory as `identity.sql.gz`: it lists the addon backups, selects the newest `completed` entry, and
downloads it through the temporary link printed by
`northflank get addon backup download --project net-worth --addon nwe-casdoor-db --backup BACKUP_ID`.
It never triggers a new backup or a restore. The link is a credential, so it is held only in memory and
never printed, logged, or stored; error messages omit it. Links must use HTTPS — plain HTTP is accepted
only for loopback hosts — and every redirect hop is validated the same way, so an HTTPS link cannot
downgrade to a non-loopback HTTP URL. The copy must download completely at the listed
size, be non-empty, and pass a full gzip decompression check, and the manifest records it under
`identityBackup` with its Northflank backup ID, creation time, byte count, and SHA-256 hash (also listed
in `SHA256SUMS`). The run fails and publishes nothing when no completed dump exists, when fetching or
verifying it fails, or when the newest completed dump is more than 8 days old — the weekly schedule plus
a day of slack — with a message naming the stale dump and its creation time. The cron wrapper's
production defaults can be overridden for tests with `NWE_BACKUP_CRON_REPO`, `NWE_BACKUP_CRON_STATE`, and
`NWE_BACKUP_CRON_SESSION`; the wrapper's tests in `scripts/backup-production.test.mjs` point it at a
fixture repository and fake `northflank` and `opencode` binaries, and prove that a failed run posts its
report to the session exactly once while a successful run posts nothing.

To restore a backup, stop the API first so it cannot write during publication:

1. Verify the backup: `sha256sum -c SHA256SUMS` in the backup directory, plus `PRAGMA integrity_check`
   answering `ok` and `PRAGMA foreign_key_check` returning no rows on each database.
2. Write the maintenance marker and restart, then confirm `/readyz` answers `maintenance`:

   ```bash
   northflank exec service --project net-worth --service nwe-api --user 10001 --group 10001 \
     --shell-cmd 'sh -c' --cmd 'touch /data/waypoint-maintenance'
   northflank restart service --project net-worth --service nwe-api
   ```

3. Upload each backup file and publish it over the live path from the service environment with SQLite's
   backup API (shown for the financial database; repeat for the others):

   ```bash
   northflank upload service file --project net-worth --service nwe-api \
     --localPath BACKUP/application.db --remotePath /data/waypoint-restore.db
   northflank exec service --project net-worth --service nwe-api --user 10001 --group 10001 \
     --shell-cmd 'sh -c' --cmd 'sqlite3 /data/waypoint-restore.db ".backup main $NET_WORTH_ESTIMATOR_DB"'
   ```

4. Remove the marker, restart, and confirm `/readyz` answers exactly `ok`; also confirm SQL integrity on
   the live files. Restoring discards writes made after the backup, so reconcile or accept that loss first.
   The `identity.sql.gz` in the same directory is a copy of that run's newest completed weekly identity
   dump (verify it with `gzip -t identity.sql.gz`); restore identity data separately through Northflank's
   addon backup restore for `nwe-casdoor-db` using the backup ID recorded in `manifest.json`.

## Service facts

| Fact | Value |
| --- | --- |
| API service | `nwe-api` in project `net-worth`, region us-central, on the Sandbox plan |
| API URL | `https://http--nwe-api--bc5m9smksgps.code.run`; the `http--` prefix is part of the hostname |
| Listener and health | Port 10000, `/readyz` |
| Volume | One 6 GB volume at `/data`. The plan has no volume snapshots; nightly off-volume backups run from this machine (see Backups and restore) |
| Identity service | Better Auth from `auth/better-auth/Dockerfile`, port 8000, `/healthz`. Keep its existing issuer and subjects |
| Budget | About $15 of a $20 monthly allowance. Check dashboard billing before adding resources |

Use the authenticated CLI for operations:

```bash
northflank list workflow-runs --project net-worth --workflow waypoint-release
northflank get workflow-run --project net-worth --workflow waypoint-release --run RUN_ID
northflank get service logs --project net-worth --service nwe-api
```

Platform behavior to plan around:

- An environment PATCH replaces every variable, so send the complete set.
- The boot command nests under `deployment.docker` in the service definition.
- Builds run one at a time, and Dockerfile names must match exactly.

## Release webhook

At installation, replace `INJECT_PRIVATE_WEBHOOK_TOKEN` in `release.json`
with a new private token and keep that value when applying later definition
updates. Save the resulting webhook URL as the GitHub Actions secret through
standard input, never command arguments, and never commit the token or URL.
Northflank accepts `RELEASE_SHA`, `API_IMAGE`, `IDENTITY_IMAGE`,
`IDENTITY_SERVICE_ID`, and `IDENTITY_DATABASE_ADDON_ID` in the URL query, not a
POST body. `RELEASE_SHA` is recorded for identification; the image references
drive the deployment. The two identity IDs are prepared Northflank IDs that the
gated workflow supplies automatically; they are needed explicitly only for a
manual run. [`release.json`](release.json) owns the argument list.

The dispatch name is `main-<12-char-sha>`, within Northflank's 39-character run-name limit. After dispatch, a separate GitHub job
reads Northflank through the public REST API and requires that exact run to be
concluded and successful, its `prepare-migration` reset to have succeeded, its
`migrate` dispatch to have succeeded, its `wait-migration-1` through
`wait-migration-10` steps to have succeeded, its
`await-migration` step to have succeeded with exit code zero (await-migration
exit 0, meaning migrate.sh exited 0 and wrote ok), and public `/readyz` to
return exactly `ok`. This is read-only. It requires
a repository secret named `NORTHFLANK_API_TOKEN` with
**Project > Workflows > Runs > Read** permission; this is distinct from the
expired local Komodo token and no token value belongs in Git. Without that
secret the verification job fails after dispatch, so configure it before
relying on the release workflow.

## Release window and recovery

The release waits for the running API container, writes the marker into its
volume, and deploys the target image. The restarted supervisor sees the marker,
answers `/readyz` with `maintenance`, and starts no ML or API writer, so the
migration owns the only write path. Before the migration, the workflow reads
that local `/readyz` and fails unless the body is exactly `maintenance`. A
target that is not in maintenance answers `ok`, so the release fails instead of
migrating under live writers. That target keeps serving writers after the
failure; stop it and ensure a marker-aware image boots with the marker before
any manual migration. The migration runs inside that single
container on the real volume. Only a zero exit removes the marker and restarts
the API. For a marker-aware image, a failed step leaves the marker in place, so
the maintenance answer survives retries; any other target keeps answering
`ok`. The identity backup and API image deploy run in parallel because
they touch different resources (identity addon vs API service); the identity
image still deploys after that parallel block, so the backup completes first
and the API container is already settled when the migration attaches to it.

If the service is not running before a release, restart it before requesting
the release so the marker execute action has a container to reach.

The workflow first resets the migration status with a synchronous
`prepare-migration` step: it refuses while a previous migration is still running
under a live non-zombie PID and otherwise removes the status file and verifies
the removal, so the wait chain can never read a stale verdict from an earlier
release. It then dispatches that migration as a detached execute action
(`dispatchOnly: true`), so the 15-second execute cap no longer bounds a real
conversion: the detached inner wrapper records `running` in
`/data/waypoint-migration.status`, runs `/app/migrate.sh` with its output in
`/data/waypoint-migration.log` (mode 0600, overwritten per run), and writes the
final `ok` or `failed` verdict, all with checked writes. Then `wait-migration-1`
through `wait-migration-10` each poll the status for about 12 seconds and exit
zero as soon as they see `ok`, or when the window ends with `running` or a
missing status; any of them exits nonzero at once on `failed`. The final
`await-migration` verdict step polls the same way but only accepts `ok`. The
chain holds the release for about 11 times 12 seconds, roughly a 2.2-minute
budget, with no Northflank retry feature involved; a genuinely failed migration
fails the release at the first step that sees `failed`. Measure a new conversion
against that budget before its window and recover an overrun with the CLI path
below, then request a green release.

Northflank can still refuse that command with `No running container found`
when the container was replaced moments earlier. The migration never mutates
the database before it publishes, so a refused command leaves the API in
maintenance with the database unchanged. Request the release again. A GitHub
manual dispatch of the release workflow requests the current `main` commit and
its published images, so use it while `main` still points at the failed commit.
To release the failed target exactly, run the workflow from the Northflank UI
or API with `RELEASE_SHA`, `API_IMAGE`, `IDENTITY_IMAGE`, `IDENTITY_SERVICE_ID`,
and `IDENTITY_DATABASE_ADDON_ID` overridden to that target's values, as
[the migration SOP](../MIGRATIONS.md) describes. The identity IDs are prepared
Northflank IDs supplied automatically by the gated workflow and needed explicitly
only for this manual run; [`release.json`](release.json) owns the full list. A
release that fails after the migration published must release that same
reviewed target, or a newer commit that contains that migration, and never
older code. A second release queues behind the first and never overlaps it.

The policy for a failed release lives in [the migration SOP](../MIGRATIONS.md):
inspect the failed stage, repair and retry the same reviewed target, and never
promote old code over partial changes. A failed step leaves a marker-aware API
stopped or in maintenance. When the API is in maintenance, recovering the
window takes these steps. If verification failed because `/readyz` answered
`ok`, the target is not in maintenance and may still be serving writers: stop
it and ensure a marker-aware image boots with the marker before any manual
migration.

1. Read the migration status and the log tail to see what the detached body
   reported.
2. When the status says `running` with a live non-zombie PID, wait and never
   start a second `migrate.sh` against the same database. Wait until `/readyz`
   answers `maintenance`: that answer shows the maintenance container is
   serving. If the migration command is refused again with `No running
   container found`, wait for that answer and run it again. When nothing serves
   `/readyz`, the container is not up; restart the service before requesting
   the release again instead of running the migration.
3. Run the migration as the API user and require exit zero. This synchronous
   path has no execute wall, so a conversion that outgrew the wait budget
   finishes here; requesting the release again then takes the no-op path.
4. Request the release again for the same reviewed target. Prepare-migration
   resets the status, the migration verifies with nothing to do, and the
   workflow clears maintenance and restarts the API. Do not remove the marker
   by hand while a migration is running; the marker-removal CLI below stays a
   recovery of last resort, not a shortcut around a live conversion.

```bash
northflank exec service --project net-worth --service nwe-api --user 10001 --group 10001 \
  --shell-cmd 'sh -c' --cmd 'test -f "$NET_WORTH_ESTIMATOR_DB" && exec /app/migrate.sh'
northflank exec service --project net-worth --service nwe-api --user 10001 --group 10001 \
  --shell-cmd 'sh -c' --cmd 'rm -f /data/waypoint-maintenance'
northflank restart service --project net-worth --service nwe-api
```

`--shell-cmd 'sh -c'` runs the command through the container shell, so
`$NET_WORTH_ESTIMATOR_DB` expands inside the container rather than locally.
Confirm `/readyz` answers `ok` and never `maintenance` afterwards. A release
that fails after the API was stopped still requires a full green release of the
reviewed target before it is complete.

If the API image cannot boot at all, so no container accepts `exec`, the manual
service-command patch remains the last-resort path, and only when no migration
is running: patch the command to
`rm -f /data/waypoint-maintenance`, restart, then restore
`python /app/northflank-runtime.py` and restart again. Never clear the marker
while a migration is still converting the database. The patch changes only
the command and leaves credentials, ports, volumes, and identity settings
untouched.
