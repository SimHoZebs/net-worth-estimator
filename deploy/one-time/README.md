# Retained standalone migration primitives

The `drop-analysis-run-input-json.sh` and `drop-monte-carlo-summary-columns.sh`
scripts are offline operator primitives. Their schema changes are also part of
the shared target-image `/app/migrate.sh` candidate-copy migration, which is
the normal release path for every supported target. Keep these scripts for
explicit stopped-API recovery or rehearsal until migration retirement is
approved; neither is called from server startup.

The evaluation-output converter in `evaluation-outputs/` is likewise retained
as a primitive while the shared candidate-copy path runs its conversion. Its
self-test `evaluation-outputs/test.sh` is wired into `scripts/test-contracts`.

The category sidecars, their indexes and invalidation triggers, plus
`gmail_credentials` and `email_receipts` are now mandatory. Runtime setup fails
closed on an existing database until they match the current schema, so the
shared candidate-copy body provisions them during the offline window. No
standalone script is kept for them: the only supported path is the stopped-API
release command below. The body uses `CREATE TABLE IF NOT EXISTS` so rows a
legacy runtime self-healed survive, validates the exact shape after creation,
and fails closed on a partial or incompatible shape before the backup. A
current target takes the read-only no-op path. Retire this provisioning step
only after every supported target has verified the upgrade; do not retire any
other primitive in this directory before that same verification. Friendships
and the split/settlement tables stay untouched where they exist and are not
provisioned on a current target.

## Shared release path

Stop every API writer, use a verified backup, and run the target-image shared
body:

```sh
NET_WORTH_ESTIMATOR_DB=/data/waypoint.db /app/migrate.sh
```

The body creates its own private verified backup and candidate, applies the
retained changes in order, verifies rows, schema, integrity, and foreign keys,
and publishes only on success.

<a id="commands"></a>

## Standalone recovery commands

Only use these commands with every writer stopped, a verified backup, and the
reviewed target image:

```sh
NET_WORTH_ESTIMATOR_DB=/data/waypoint.db /app/one-time/drop-analysis-run-input-json.sh
NET_WORTH_ESTIMATOR_DB=/data/waypoint.db /app/one-time/drop-monte-carlo-summary-columns.sh
```

The standalone scripts are idempotent, backup-first, and fail closed on partial
shapes. Record backup paths, pre- and post-migration schema, hashes, target,
and release run ID in the deployment checklist. Do not retire any script until
every supported target has verified the upgrade through the shared body.
