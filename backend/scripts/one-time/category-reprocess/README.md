# Category reprocess (one-time operator script)

Prepares a database for category reprocessing after a classifier change. It
deletes every `source = 'inferred'` row from `transaction_categories` and
every non-deferred row from `category_evaluations`, and resets
`category_scan_progress`, so the running worker reclassifies bank
transactions with the current classifier composition.

`bank` assignments and the `category_feedback` journal are never touched.
Owner (`user`) assignments already holding an assignable key are likewise
untouched. Stored keys are checked verbatim: a key with surrounding
whitespace is not assignable, so it converts like any other
non-assignable key. The exception: a user assignment still holding a
non-assignable key (a pre-leaf broad category such as `FOOD_AND_DRINK`, a
padded key, or an unknown key) is converted in the same transaction,
chosen by running the current keyword classifier on the row's current bank
evidence (name, direction, and source facts). Automatic conversion stays
within the stored group: if a row gets no leaf, or gets a leaf outside its
stored group, the tool refuses without writing anything and prints the
transaction IDs. Start with `--dry-run`, collect the unresolved IDs, and
supply each one explicitly:

```sh
/app/category-reprocess --db /private/path/waypoint-candidate.db --map TRANSACTION_ID=FOOD_AND_DRINK_DINING_OUT
```

`--map ID=KEY` is repeatable. Each key must be assignable, each ID must
name a user assignment needing conversion, and duplicates are refused. An
explicit map is an owner decision and may target any assignable key,
including a leaf of another group (for example a `TRANSPORTATION` row
mapped to `LOAN_PAYMENTS`) or a leafless group; it also overrides a
classifier leaf that falls outside the stored group.

Deferred evaluations are kept, so their retry schedule survives. Before
the tool exits zero it proves, inside the same transaction as the deletes
and conversions, that the protected rows are unchanged in count and
content except the converted user rows (each proven to have changed
exactly from its stored key to the planned key, all other fields
unchanged), that no user row remains non-assignable when its stored key
is checked verbatim, that no inferred
assignment, non-deferred evaluation, or scan cursor remains, that the
deferred count is unchanged, and that integrity and foreign-key checks
pass. Any mismatch rolls the whole change back. A dry run reports the
planned conversions (one `convert user category ID OLD -> NEW` line per
row) without writing, and refuses with the same ID list when a row cannot
be converted without a mapping.

This is an offline tool. Neither the server nor `setupdb` calls it, and
`deploy/migrate.sh` does not run it: an operator runs it by hand against a
verified candidate copy. It is pending in `deploy/MIGRATIONS.md` and is
retired through that ledger only after every supported target records a run.

## Maintenance window

Run it only with every API writer stopped (on Northflank, inside the
maintenance window described in `deploy/MIGRATIONS.md`), so the candidate
copy is consistent and no writer races the publication.
`$NET_WORTH_ESTIMATOR_DB` names the live database throughout. On Northflank
the service environment sets it to `/data/waypoint.db`, so the Northflank
snippets below spell that path out and use `/data/waypoint-candidate.db` for
the candidate on the same volume. Everywhere else the candidate and backup
paths below are private per-window paths on the database host.

1. Take a private verified backup of the live database with SQLite's backup
   API. Never copy an active database file alone, and never overwrite a
   backup on retry.

   ```sh
   sqlite3 -readonly "$NET_WORTH_ESTIMATOR_DB" ".backup '/private/path/waypoint-before.db'"
   sqlite3 -readonly /private/path/waypoint-before.db "PRAGMA integrity_check; SELECT COUNT(*) FROM pragma_foreign_key_check;"
   ```

   Both checks must read `ok` and zero rows.

2. Stage the candidate copy from the verified backup and inspect it with
   `--dry-run` first. Add `--dry-run` to count rows and list the planned
   user-category conversions without writing. Staging with the `sqlite3
   .backup` API yields a checkpointed candidate (absent or empty `-wal`);
   the tool refuses a non-empty WAL before opening anything, in dry and
   real runs alike. If the dry run refuses and names transaction IDs,
   collect those unresolved IDs and supply each one as `--map
   ID=ASSIGNABLE_KEY`, then dry-run again until it reports cleanly. An
   explicit map may target any assignable key, including another group:
   it is an owner decision, not a classifier guess.

   ```sh
   sqlite3 -readonly /private/path/waypoint-before.db ".backup '/private/path/waypoint-candidate.db'"
   /app/category-reprocess --db /private/path/waypoint-candidate.db --dry-run
   ```

   On Northflank, run the target-image binary against the volume copy the
   same way the migration recovery path runs `/app/migrate.sh`:

   ```sh
   northflank exec service --project net-worth --service nwe-api --user 10001 --group 10001 \
     --shell-cmd 'sh -c' --cmd '/app/category-reprocess --db /data/waypoint-candidate.db --dry-run'
   ```

3. Run the reprocess against the candidate copy only:

   ```sh
   /app/category-reprocess --db /private/path/waypoint-candidate.db
   ```

   On Northflank, run the same target-image binary against the volume copy:

   ```sh
   northflank exec service --project net-worth --service nwe-api --user 10001 --group 10001 \
     --shell-cmd 'sh -c' --cmd '/app/category-reprocess --db /data/waypoint-candidate.db'
   ```

   From a source checkout, the equivalent command is:

   ```sh
   CGO_ENABLED=0 go -C backend run ./scripts/one-time/category-reprocess --db /private/path/waypoint-candidate.db
   ```

4. Verify the candidate before publishing: integrity is `ok`, no foreign-key
   violations, zero inferred assignments, zero non-deferred evaluations, and
   zero scan cursors remain, while bank assignments and journal rows still
   match the verified backup and user assignments match except the rows the
   dry run (or a `--map` run) reported as converted to their planned keys.
   No user assignment remains non-assignable by its raw stored key.

   ```sh
   sqlite3 -readonly /private/path/waypoint-candidate.db \
     "PRAGMA integrity_check;
      SELECT COUNT(*) FROM pragma_foreign_key_check;
      SELECT COUNT(*) FROM transaction_categories WHERE source = 'inferred';
      SELECT COUNT(*) FROM category_evaluations WHERE outcome != 'deferred';
      SELECT COUNT(*) FROM category_scan_progress;"
   ```

5. Publish the verified candidate over the live database with SQLite's backup
   API, which keeps the destination path, permissions, and ownership. Keep
   the API stopped until the published database passes the same checks.

   ```sh
   sqlite3 /private/path/waypoint-candidate.db ".backup main '$NET_WORTH_ESTIMATOR_DB'"
   ```

   On Northflank, spell the live path out as `/data/waypoint.db`, which is
   what `$NET_WORTH_ESTIMATOR_DB` names there:

   ```sh
   northflank exec service --project net-worth --service nwe-api --user 10001 --group 10001 \
     --shell-cmd 'sh -c' --cmd 'sqlite3 /data/waypoint-candidate.db ".backup main /data/waypoint.db"'
   ```

6. Restart the API (on Northflank, clear the maintenance marker and restart
   the service). The worker rescans from the head because the cursors are
   reset, and reclassifies with the current composition. Verify readiness
   answers exactly `ok` before treating the window as complete.

A hot rollback journal or a non-regular database path is refused, and any
`-wal` or `-shm` sidecar must be a regular file. The candidate must be
checkpointed: a non-empty `-wal` is refused before any connection opens,
in dry and real runs alike, so the refusal leaves the main file, `-wal`,
and `-shm` byte-identical. Stage the candidate with `sqlite3 .backup`
from the verified backup so it is checkpointed. A database missing any of
the four category tables, or carrying any other column set in one of them,
fails closed before any write. Planning runs on a read-only, immutable
connection, so a planning refusal writes nothing and creates no sidecars
on a checkpointed candidate; the real run opens read-write only after
planning succeeds and re-plans inside its write transaction. The tool is
idempotent: a second run deletes nothing and keeps deferred rows.

## Retire

Keep this script until every supported target records a reprocess run in
`deploy/MIGRATIONS.md`. Remove it only through that ledger after the target
checklist records a verified run and readiness.
