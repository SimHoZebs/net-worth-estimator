# Flat projection cache

One-time operator script. It replaces the partitioned projection cache with
the current flat, revision-keyed shape:

- `projection_states.dirty_from` becomes a coarse `dirty` flag. A state with a
  pending dirty date or an unpublished revision is marked dirty; the next
  canonical request recomputes the full window.
- `projection_slices` and `projection_rows` are removed. One assembled
  deterministic payload lives in `projection_results` keyed by
  `(user, state, revision)`.
- Generated projected events move out of `transactions` into
  `projection_events` keyed by `(user, state, revision, date, sequence)`. Only
  rows carrying a `projection_slice_id` are removed from `transactions`; owner
  and bank rows are preserved byte-identically.
- `monte_carlo_statistics` is rebuilt empty and keyed by projection state and
  date instead of by slice.

The derived cache is invalidated by the dirty flag, so no cached value is
converted. Canonical financial rows are never rewritten or deleted.

This is an offline tool. Neither the server nor `setupdb` calls it. It is
pending in `deploy/MIGRATIONS.md` and is not part of `deploy/migrate.sh` until
its operator window is recorded on every target.

## Maintenance window

1. Stop every API writer, including the scheduler, and confirm no process is
   writing the database.
2. Take and verify a private backup with SQLite's backup API.
3. Inspect the shape with `--dry-run` first:

```sh
cd backend
go run ./scripts/one-time/projection-cache-flat --db /path/to/waypoint.db --dry-run
```

4. Run the conversion against the real database path:

```sh
go run ./scripts/one-time/projection-cache-flat --db /path/to/waypoint.db
```

The tool fails closed on an unrecognized or partial shape. It rebuilds the
state table, provisions the new cache tables, drops the old tables and retired
columns, verifies canonical transaction rows are unchanged, and requires
`PRAGMA integrity_check = ok` with no foreign-key violations before publishing.
It is idempotent: a current-shape database is a no-op.

## Verify

```sh
sqlite3 -readonly /path/to/waypoint.db \
  "SELECT name FROM sqlite_master WHERE name IN ('projection_slices','projection_rows');
   SELECT COUNT(*) FROM pragma_table_info('projection_states') WHERE name='dirty';
   SELECT COUNT(*) FROM pragma_table_info('transactions') WHERE name='projection_slice_id';
   PRAGMA integrity_check;"
```

The first query returns no rows, both counts are `1` and `0` respectively, and
integrity is `ok`. Start the API only after the checks pass.

## Retire

Keep this script until every supported target records the upgrade and the
flat cache is live everywhere. Remove it only through the migration ledger
after the target release checklist records a green migration and readiness.
