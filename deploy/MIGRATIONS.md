# Database migrations

## Contract

`deploy/migrate.sh` is a small generic safety frame. The API image carries
it at `/app/migrate.sh`, beside an optional `/app/pending-migration.sh`.
The full Northflank release (`waypoint-release`) runs the frame from the
target image with the API stopped; see [the Northflank deployment
guide](northflank/README.md) for the release window, execute limits, and
stranded-window recovery. The server never invokes the frame. The short
`waypoint-deploy` path never runs it. Northflank is the only production
database target.

Financial data must survive every schema upgrade. Never remove or reset
the live database to accommodate a schema change, and never put a
conversion in server startup, `setupdb`, or a normal import path. A reset
is not a migration.

The frame has two states:

- **No pending migration.** When no `pending-migration.sh` sits beside
  `migrate.sh`, the frame checks that the database named by
  `NET_WORTH_ESTIMATOR_DB` exists, prints `no pending migration, nothing
  to do`, and exits 0 with no writes and no backup. This tree carries one
  cumulative pending script covering three conversions:
  `account-classification-v1` additively adds the nullable
  `accounts.kind_source` column (existing rows keep nil provenance),
  creates the empty `account_classifications` table, and records its
  marker; `card-total-shares-v1` creates the empty `card_total_shares`
  table with its indexes, records its marker, and rebuilds
  `sharing_audit` with the widened kind CHECK (setupdb's
  `CREATE TABLE IF NOT EXISTS` never migrates an existing audit table,
  so the rebuild — rows and AUTOINCREMENT sequence preserved — is part
  of the conversion); `sync-dead-columns-v1` drops the never-read
  `sync_credentials.cards_json` column and the never-read
  `provider_connections.sync_cursor` and `last_synced_at` columns and
  records its marker, preserving every remaining column of both tables.
  No financial row is rewritten by any conversion. `account-classification-v1` already
  applied in production (verified in the Northflank release), so the
  script remains cumulative — a no-op for the v1 part where its
  marker/shape is present, a full v1 application where it is absent —
  until all three conversions retire together under the retirement rule
  below.
- **Pending migration present.** The frame runs the preflight guards,
  snapshots the database with SQLite's backup API into a new private
  `mktemp` directory on the same volume, settles the copy out of WAL mode
  so later read-only opens cannot move its bytes, verifies it and records
  its sha256, converts a candidate copy, validates the complete current
  schema on the candidate with `setupdb` (proving setup itself changed
  nothing), rechecks integrity and foreign keys, and proves row
  preservation for every undeclared table. Immediately before
  publication it proves the retained backup still hashes to the recorded
  sha256 and that the live database still logically equals that backup
  at the pre-publication check; a live write present at the check aborts
  publication and survives in the live database. Only then does it
  publish the candidate over the original with the backup API, re-verify
  the published database, and delete the candidate. Any failure before
  publication leaves the
  original byte-identical with the verified backup — and the candidate,
  for inspection — retained.

There is no registry, no numbered chain, and no plugin system. A pending
migration is one file that exists only while the upgrade is pending.

## Pending script contract

`deploy/pending-migration.sh` is a POSIX sh executable with four
commands. The frame invokes it; it never invokes the frame. Every
invocation runs with `NET_WORTH_ESTIMATOR_DB` unset, so the pending
script can only address the databases the frame passes as arguments;
addressing the live path from inside `convert` is still possible for a
buggy script, which is exactly what the pre-publication live check
catches.

| Command | Contract |
| --- | --- |
| `check-applied <db>` | Read-only probe (open the database read-only). Exit 0 when the upgrade is already applied, 1 when it is not, anything else fails closed. The frame calls this before taking a backup, so a rerun after publication is a safe no-op. |
| `changed-tables` | Print one line of space-separated table names it may change, create, or drop. Include tables changed indirectly by triggers (writing a canonical model table bumps `model_revisions`). |
| `convert <candidate-db>` | Apply the conversion to the candidate only. |
| `verify <candidate-db> <backup-db>` | Read-only postcondition check. Exit 0 only when the conversion is complete and correctly scoped. The frame digests the database before and after each verify and fails closed if verify changed it (a mutating verify would double-apply on publication), and the published digest must still equal the candidate's pre-verify digest. The frame requires it on the candidate and again after publication. |

Row preservation is fail-closed. Every application table present in the
backup must be present and row-identical in the candidate unless
`changed-tables` declares it. An undeclared row change, an undeclared
dropped table, and an undeclared new table each abort publication. A
declared table is acceptable only when `verify` passes, so the pending
script carries the proof for the changes it declares. Recording progress
in `schema_migrations` is a convenient marker for `check-applied`;
declare that table too when the conversion writes it.

One preflight guard is inherited from the retired combined body and
stays: a hot rollback journal (`<db>-journal`) refuses.

The current pending script is cumulative across its three conversions and
accepts these shapes: the v1/v2 shapes above (both absent, v1 only, v1+v2
with the old audit CHECK still present as a repairable audit-rebuild-only
path, and everything applied), crossed independently with the v3 shape:
dead columns present with no marker (the drops apply) or absent with the
marker (a no-op). Any conversion half-applied (including some but not all
dead columns present, or the v3 marker without the drops), or v2 applied
without v1, refuses before any write. Its `verify` keeps the original v1
provenance invariants — existing accounts keep nil provenance and the
conversion creates no classification rows — only on the path where v1
newly applies; on the v1-already-applied paths it instead proves the v1
tables unchanged. Every path also proves `sharing_audit` rows and its
AUTOINCREMENT sequence identical to the backup, and every remaining column
of `sync_credentials` and `provider_connections` row-identical to the
backup. All three conversions retire together: delete
`deploy/pending-migration.sh` in a separate reviewed commit only after
every supported target has applied all three (audit rebuild and dead-column
drops included) and a rerun has reported `already applied`.

## Writing, rehearsing, releasing, retiring

1. Write `deploy/pending-migration.sh` against the exact source and
   target shapes. Reject unknown, partial, and inconsistent shapes
   before any write. Make `convert` transactional where the change can
   be, and make `check-applied` and `verify` exact rather than
   best-effort.
2. Rehearse with `node --test deploy/migrate.test.mjs`, which drives the
   frame against a synthetic pending script (success, conversion,
   setup, and postcondition failure, environment isolation, a live write
   after the backup, a tampered backup, a mutating verify, undeclared
   change/drop/creation, candidate cleanup on success and retention on
   failure, retry after failure, rerun after success, hot journal,
   missing database, uncheckpointed WAL, backup privacy, and restore).
   Add conversion-specific rehearsal against a disposable copy of the
   real source shape before any production window.
3. Land the pending script with the schema change it belongs to. The
   Docker build glob-copies `deploy/pending-migration.sh*` beside
   `migrate.sh`, so the image succeeds with or without the file and
   carries it only when present. While the file is present in the release
   commit, the release decision always takes the full `waypoint-release`
   workflow, never the short API deploy; the frame runs with the API
   stopped by the maintenance window.
4. Verify the release: migration exit 0, the published database passes
   integrity and foreign-key checks plus the pending postconditions,
   and readiness returns exactly `ok` (owned by the full Northflank
   release verification; see the Northflank guide).
5. Delete `deploy/pending-migration.sh` in a separate reviewed commit
   only after the production database has applied it and a rerun has
   reported `already applied`. The next release then takes the
   no-pending path.

## Recovery

The frame never restores automatically and never resumes the API after a
failure. On any failure before publication the original database is
byte-identical and the verified backup set (private directory beside the
database, `before.db` plus `sha256sum.txt`) is retained, with the
candidate kept beside it for inspection: fix the pending
script and rerun, or restore by hand with every writer stopped — verify
the backup's integrity and hash, publish it over the database with
SQLite's backup API (`sqlite3 <backup> ".backup main '<db>'"`), and
re-verify. Publication is the point of no return: restoring an older
backup after new writes requires an explicit reconciliation or an
accepted-loss decision. For a stranded Northflank maintenance window,
follow [the Northflank guide](northflank/README.md), which owns that
procedure.

## Older databases

Every completed conversion was retired on 2026-12-11 after production
(Northflank, the only target) verified current for every ledger entry.
The Git tag `migrations-complete-2026-12` preserves the previous
combined body and its one-time tools for any older database that still
needs them; the ledger history lives in that tag's `deploy/MIGRATIONS.md`.

The `category-reprocess` tool under `backend/scripts/one-time/` is not a
migration and is not retired: it is the ongoing operator tool for
classifier-composition changes, owned by
[docs/categories.md](../docs/categories.md).
