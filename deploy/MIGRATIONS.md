# Financial database reset SOP

## Policy

The financial SQLite database named by `NET_WORTH_ESTIMATOR_DB` is disposable.
Schema changes reset it; they do not upgrade or convert existing rows. A reset
removes every financial workspace, application session, provider credential,
and cached result in that file. Existing Better Auth users keep their identity
and receive a blank workspace on first authorized access.

Better Auth state, the Casbin policy database, and the ML database are separate.
Do not remove or rewrite them. Keep the existing issuer, subjects, grants, and
identity provisioning.

## Maintenance window

1. Pin the reviewed API image and release SHA. Pause overlapping deploys.
2. Stop every API writer, including the scheduler and any maintenance shell that
   can write SQLite. Verify that no API process or replica remains active.
3. Confirm the real data mount and the value of `NET_WORTH_ESTIMATOR_DB` inside
   the maintenance container. A job without that mount cannot reset production.
4. A financial backup is optional because the data is disposable. If one is
   required, stop writers first and use SQLite's backup API or `sqlite3 .backup`.
   Verify `PRAGMA integrity_check` and `PRAGMA foreign_key_check` on the backup,
   keep it private, and record its hash. Never copy an active database file alone.
5. Keep identity backup and provisioning steps in the release. They do not back
   up or convert the financial database.

## Reset command

Run as the normal non-root API user with the real data mount attached. Remove
the disposable database and create the current schema in one gated command:

```sh
/bin/sh -c 'set -eu; rm -f "$NET_WORTH_ESTIMATOR_DB" "$NET_WORTH_ESTIMATOR_DB-wal" "$NET_WORTH_ESTIMATOR_DB-shm"; exec /app/setupdb --db "$NET_WORTH_ESTIMATOR_DB"'
```

The removal is idempotent and touches only the configured financial database and
its WAL/SHM sidecars. `setupdb` creates a fresh current schema and validates an
existing current schema; it does not convert old rows or provision user
workspaces. A nonzero setup exit keeps the maintenance marker in place.

### Northflank

`deploy/northflank/release.json` owns the existing maintenance sequence. It:

1. waits for the API container and writes `/data/waypoint-maintenance`;
2. deploys the pinned images and preserves the identity backup and identity
   image release;
3. requires local `/readyz` to answer exactly `maintenance`;
4. runs the reset-plus-setup command above in the action still named `migrate`,
   because release verification requires that ref and a zero exit code;
5. clears the marker only after reset and setup both succeed and restarts the
   API;
6. lets `/app/api-boot.sh` revalidate the schema before `/app/server` starts.

For manual recovery while the maintenance container is running, use the same
reset-plus-setup command as UID/GID `10001`, then clear the marker and restart:

```bash
northflank exec service --project net-worth --service nwe-api --user 10001 --group 10001 \
  --shell-cmd 'sh -c' --cmd 'set -eu; rm -f "$NET_WORTH_ESTIMATOR_DB" "$NET_WORTH_ESTIMATOR_DB-wal" "$NET_WORTH_ESTIMATOR_DB-shm"; exec /app/setupdb --db "$NET_WORTH_ESTIMATOR_DB"'
northflank exec service --project net-worth --service nwe-api --user 10001 --group 10001 \
  --shell-cmd 'sh -c' --cmd 'rm -f /data/waypoint-maintenance'
northflank restart service --project net-worth --service nwe-api
```

Prefer rerunning the reviewed release when its reset action was refused or the
later release step failed. The reset is safe to repeat.

### Komodo and other container hosts

Build or pin the target API image. Stop the frontend and API, then run a one-off
container from that image with the existing financial data volume attached.
Use the host's actual volume name and database path in place of the examples:

```bash
docker run --rm --user 10001:10001 \
  --mount type=volume,source=<financial-data-volume>,target=/data \
  --env NET_WORTH_ESTIMATOR_DB=/data/waypoint.db \
  <api-image> /bin/sh -c '
    set -eu
    rm -f "$NET_WORTH_ESTIMATOR_DB" "$NET_WORTH_ESTIMATOR_DB-wal" "$NET_WORTH_ESTIMATOR_DB-shm"
    /app/setupdb --db "$NET_WORTH_ESTIMATOR_DB"
  '
```

Start the API only after setup exits zero. On a host whose normal command is
`/app/api-boot.sh`, the restart performs the setup instead. Render and similar
hosts must use an attached-disk maintenance shell or process; pre-deploy jobs
cannot access the disk. See [the Render guide](render.md#explicit-disk-maintenance-on-render).

Vercel contains no financial database and needs no reset step.

## Verify before closing the window

1. Require the reset and `setupdb` steps to exit zero.
2. Require public `/readyz` to return exactly `ok`, never `maintenance`.
3. Sign in with an existing Better Auth user. Confirm the financial workspace is
   blank and created on first authorized access.
4. Make one authorized write, restart the API, and confirm the write persists.
5. Confirm another user's workspace remains isolated and the existing identity,
   session, issuer, subjects, and Casbin grants still work.
6. Record the target, release SHA, workflow or deployment run ID, reset result,
   readiness result, and login/persistence result. Record a backup hash only when
   a backup was taken.

## Failure handling

Keep the API stopped or in maintenance until the reset and current-schema setup
succeed. A failure before the reset leaves the old file in place; a failure after
the reset leaves it absent or freshly provisioned. Do not start old code against
a partial state. Repair the failed step and retry the same reviewed target or a
newer one. Infrastructure rollback cannot restore discarded financial data.
