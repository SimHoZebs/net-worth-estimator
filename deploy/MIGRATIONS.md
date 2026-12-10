# Migration SOP for every deployment

## One contract

`deploy/migrate.sh` is the single replaceable migration body. The API image
contains it at `/app/migrate.sh`. Deployment adapters run it from the **target
image**, with its normal environment, non-root user, and actual data mount.
A nonzero exit prevents API startup. The server never invokes this script.

Financial data must survive every upgrade. Never remove or reset the live
database to accommodate a schema change. Every step converts a verified
candidate copy and publishes it only after the canonical financial rows and
every row retained by the target schema are proven preserved. Explicitly
retired or derived rows follow the exceptions recorded in this ledger. A reset
is not a migration.

Keep one-time SQL and provider edits in this file. Do not add a migration
registry, numbered chain, or historical-model converter to the backend.
Use existing `setupdb` and `refreshmodel` tools where appropriate.
The image also provides `sqlite3` for offline SQL and SQLite-safe backups.

The authoritative step list is the body itself; this SOP states the contract
around it, not the step list. In short: every conversion runs inside a candidate copy of a verified backup,
`setupdb` validates the complete current schema on that candidate, and only
the verified candidate is published over the original database. Failed
conversion, setup, or postconditions leave the original database
byte-identical with the verified backup retained. No automatic rollback
resumes the API and the body never restores over the data file. The private
`<database>.analysis-migration-pending` file from an actual previous attempt
is recognized fail-closed. Retain this body until every supported target
verifies it.

Databases that still carry pre-rename tables must first run the one-time
`/app/upgrade-transaction-rename` tool (with the API stopped), then run this
body. See [its README](../backend/scripts/one-time/transaction-rename/README.md)
for the exact command.

`api-boot.sh` provisions or validates current schema on hosts configured
for that command. It does not provision users. This is fresh/current schema
setup, not the deployment migration hook. Keep the two separate.

## Pending one-time migrations

Retire each script through this ledger only after every supported target
verifies the upgrade. Do not auto-release a pending migration to an existing
target before its operator window is complete. Entries marked mandatory are
not optional cleanups: the API now fails closed until the offline body has
provisioned them on that target.

| Migration | Operator doc | Status and notes |
| --- | --- | --- |
| Payment patterns | [payment-patterns README](../backend/scripts/one-time/payment-patterns/README.md) | Unverified on Compose, dev, and Northflank. Existing income targets need the offline upgrade and a fresh learner database. |
| Account displays | [Existing databases](../docs/account-displays.md#existing-databases) | The shared candidate-copy body provisions `account_displays`, backfills only well-formed 1:1 passthroughs, and verifies original rows; the unique `backend/scripts/one-time/account-displays/upgrade.py` tool remains only for explicitly reviewed loan-link creation. Target verification remains pending. |
| Transaction simulation split | Tool at `backend/scripts/one-time/transaction-sim-split` | Retain until every supported target records the split. Never run the planned-purchase conversion against a pre-split target on its own; the body orders the split first. |
| Planned purchases | [planned-purchases README](../backend/scripts/one-time/planned-purchases/README.md) | Runs inside the body after the split and converts retired purchase policies. Unsafe inputs leave the original unchanged. |
| Bank source normalization | [bank-source README](../backend/scripts/one-time/bank-source/README.md); shared candidate-copy body in `deploy/migrate.sh` | The shared body rewrites legacy `simplefin` transaction/checkpoint sources to `banksync`, preserves provider identity, verifies every other row, and runs on every supported target before the strict settlement matcher. Both legacy counts must read zero before the API starts. The standalone script remains a retained primitive until migration retirement is approved. |
| No-op checkpoint prune | [noop-checkpoints README](../backend/scripts/one-time/noop-checkpoints/README.md) | Unverified on Compose, dev, and Northflank. Runs inside the body after provisioning; deletes only forward sync-owned zero-delta checkpoints. |
| SimpleFIN v2 keys | Tool usage: `simplefin-v2-keys --db PATH (--mapping PATH \| --write-mapping PATH)` | Runs inside the body. When bare keys exist, supply `SIMPLEFIN_V2_MAPPING` as a mode-0600 JSON map produced by `--write-mapping` before the window; the map tool performs the only provider read. A missing, ambiguous, or colliding mapping fails before publication. No-op when no SimpleFIN rows exist. |
| Planned-purchase set-aside per paycheck | Body in `deploy/migrate.sh` (additive `planned_purchases.set_aside_per_paycheck`) | Verified on Northflank for release `main-e67841c8ec9c`. The first run (`e5d41171-73d6-4ac4-a6c9-b6d63a7939c1`) exceeded the 15-second execute cap, but the body published at 06:45:09 UTC on 2026-12-03 with backup `/data/waypoint.db.analysis-backup.gHOjFd/before.db` (sha256 `2a06055baeade61559af89ce8f05f5cea26064cfc75c9b36e5e0a282f145b027`). The CLI recovery run reported nothing to do, the live database read one `set_aside_per_paycheck` column and zero `plannedPurchases` evaluation rows, and `PRAGMA quick_check` returned `ok`. The green release `a473a9cc-0904-4756-b19b-6b0f4adde1ba` for `main-8f7a97291433` took the no-op path. Unverified on Compose and dev. Adds `set_aside_per_paycheck REAL` (nullable) to existing purchases with no row rewrites; null means buy from one paycheck, otherwise 0 < S <= cost. Fresh databases carry the column from `setupdb`. Postcondition proves the column exists; runtime setup fails closed until it matches the current schema. |
| Closing-day provenance | Body in `deploy/migrate.sh` (additive `accounts.statement_closing_day_source` plus owner backfill) | Verified on Northflank. The first release containing it, `main-6f66110501ba` run `7a802177-02c7-4962-ace3-a896332eb058`, failed at the migrate step on the 15-second execute cap, but the body published with backup `/data/waypoint.db.analysis-backup.hVB3VF/before.db` (sha256 `2481e9f6854827b0780b3dc708a14d66bce56c8d3ec44097b9ca3a14ca679fec`). The next release, `main-3bf10cba2b53` run `69ecb066-7419-4f97-b751-28e0e71a33e8`, succeeded. A read-only check of the live database found a nullable `statement_closing_day_source` with no default, both credit cards keeping their day with source `owner`, every other account with no day and no source, and `PRAGMA quick_check` returning `ok`. Unverified on Compose and dev. Adds `statement_closing_day_source TEXT` (nullable, no default) to existing accounts with no row rewrites, then marks `owner` on every `credit_card` row that already carries a day; those days predate detection and must never be overwritten. Fresh databases carry the column from `setupdb`. Postconditions prove the column exists with only `owner`, `detected`, or NULL values, no provenance on non-cards, no `detected` without a day, and every card day carrying provenance; runtime setup fails closed until it matches the current schema. |
| Retire plannedPurchases evaluation | Body in `deploy/migrate.sh` | Verified on Northflank for the same release as Planned-purchase set-aside per paycheck above; see that entry for the full release evidence. Unverified on Compose and dev. Deletes stored `evaluations` rows with type `plannedPurchases` on the candidate copy (pinned rows cascade); production has none, Compose and dev might. Postcondition reads zero. Idempotent no-op on rerun. Planned purchases remain model data; the `plannedPurchases` projection evaluation is retired. |
| Retire whatIf evaluation | Body in `deploy/migrate.sh` | Verified on Northflank at release `main-d56d269e9254`: run `4bca7345-4c9b-4b4d-be98-a3d365061df1` reported migrate exit 0 with `ok` and public readiness `ok`, and the next release, `main-1b654c50467c` (run `d43fb1b4-186d-4bcc-9d24-50502323eec3`), also succeeded. Both possible paths leave zero what-if evaluations. The verify gate takes the no-op path only when the live database reads zero, and the full path publishes only after its zero postconditions pass. The path actually taken was not recorded. Unverified on Compose and dev. The shared body captures stored `evaluations` rows with type `whatIf` on the candidate copy into `_retired_whatif_instances`, deletes every `evaluation_outputs` row matching those `(user_id, instance_id)` pairs whatever its kind (outputs have no foreign key to evaluations, and their `kind` is `deterministic` or `stochastic`, never the evaluation type), then deletes the evaluation rows (pinned rows cascade) and drops the captured table. Candidate postconditions read zero what-if evaluations and zero outputs joining the captured pairs, with the captured table verified gone; the published database reads zero what-if evaluations. Output rows orphaned by earlier instance deletes have no evaluation row to identify their type; they are derived cache rows the reader ignores, so they stay in place. Idempotent no-op on rerun. Request-level `ModelOverrides` on projection requests remain; the `whatIf` projection evaluation is retired. |
| Promotion merchant key | Body in `deploy/migrate.sh` (additive `analysis_promotions.merchant_key`) | The Northflank database carries the column with no NULL keys across its promotions, so the add path ran there; the release that applied it is not recorded. Unverified on Compose and dev. Adds `merchant_key TEXT NOT NULL DEFAULT ''` to existing promotions with no row rewrites; the frozen offline DDL carries it for fresh sources. |
| Schedule recurrences | Body in `deploy/migrate.sh` (recurrence columns plus frequency backfill) | Verified on Northflank: the first attempt of release `main-ece20d55ae00` (run `a2f1eb8b-1c08-4448-835c-c68c31a8e811`) converted all nine monthly rules to unit `month` with interval 1 and `byDate`, passed the candidate postconditions, and published them; the green retry `691f6dab-9cc0-4822-8e46-0cf484e0b483` then took the no-op path. Unverified on Compose and dev. Rebuilds `recurrence_rules` from the retired `frequency` column (daily to every day, weekly to the start weekday, monthly to the clamped start day, quarterly to every third month, annual to the yearly date) with row-count and mapping postconditions; unknown frequencies and undated weekly rows fail the source preflight. Fresh databases carry the recurrence columns from `setupdb` with no legacy path. |
| Statement closing day nullable | [statement-closing-day-nullable tool](../backend/scripts/one-time/statement-closing-day-nullable/main.go) | Verified on Northflank for release `main-cfdef65ac2fd`. The first run (`b7504a67-4cd9-4927-b7f9-408efdf17d38`) exceeded the 15-second execute cap, but the body published with backup `/data/waypoint.db.analysis-backup.mk5qTh/before.db` (sha256 `0438ace2653232516bc6cd011b6d166840f7d9e3856f9328edbb4501da5e9bcd`). The CLI recovery run reported nothing to do; the live database read both markers, a nullable `statement_closing_day` with no default, every non-card account `NULL`, both credit cards keeping their stored day, and `PRAGMA quick_check` returned `ok`. The re-requested release `be4f48cf-6e9a-4e9c-bfe9-049ab056388e` succeeded with migrate exit 0 and public readiness `ok`. Unverified on Compose and dev. Runs inside the body after the statement-closing-day reconciliation. Rebuilds `accounts` (SQLite twelve-step rebuild, `PRAGMA foreign_keys` off before the transaction, `PRAGMA foreign_key_check` inside it, indexes/triggers recreated) so `statement_closing_day` is nullable with no default; `NULL` means unknown. `statement_closing_day` is set to `NULL` for every non-`credit_card` account; credit cards keep their stored value unchanged. Every original account row is preserved with every other column byte-equal; foreign keys/indexes/triggers on `accounts` are intact. Idempotent through the `statement-closing-day-nullable-v1` schema_migrations marker; inconsistent shapes (missing column, legacy `payment_terms.statement_day`, missing `statement-closing-day-v1`, non-integer or out-of-range stored day, non-card carrying a day, marked but not nullable) fail closed before any write. The `statement_closing_nullable_state` check in `deploy/migrate.sh` fails closed. Fresh databases carry the nullable column from `setupdb`. The earlier statement-closing-day tool's verify-only path accepts `NULL` and only requires a stored non-`NULL` day to be in `1..31`, treating the superseding marker as converted. No closing day is detected or inferred. |
| Statement closing day | [statement-closing-day tool](../backend/scripts/one-time/statement-closing-day/main.go) | Runs inside the body. Reconciles the retired household cycle start in `safe_spending_settings.settings_json` and the optional per-card `payment_terms.statement_day` into one authoritative `accounts.statement_closing_day` (1..31) on every account, including cards with no payment terms; an authored card value is preserved unchanged; the household cycle start moves back one day (1 wraps to 31) only where no card value was authored. The superseding statement-closing-day-nullable-v1 step below then makes the column nullable and nulls non-card accounts. The tool strips the retired JSON keys, drops the retired terms column, and marks the source. The source and target shapes are mutually exclusive and fail closed otherwise. Northflank carries the `statement-closing-day-v1` marker, read on 2026-12-04 during the `main-cfdef65ac2fd` release, so the reconciliation ran there; the release that applied it is not recorded. Unverified on Compose and dev. |
| Safe Spending settings and savings goal | Body in `deploy/migrate.sh` | Verified on Northflank at `main-c9a16df800c0`: run `d9b2b5a5-a893-48e1-b994-1f70b37dbc16` published the conversion but its execute attach hit the 15-second wall; a same-image `northflank exec` rerun reported verified with nothing to do, and retry run `6af96933-bb09-4c1e-946b-11d999846167` completed with migrate exit 0 and readiness `ok`. Backup retained at `/data/waypoint.db.analysis-backup.x2nAL6/before.db` (sha256 `4a4ecbaf26be9e96d9eda40737b5203d4d8145aa12af11a17819b28cde744c59`); `PRAGMA integrity_check` returned `ok`. No settings document retains a retired key. Unverified on Compose and dev. After the closing-day reconciliation, fills missing or explicitly null `cardPayoffDay` (30) and `savingsTarget` (0) in each saved settings document (an explicit JSON null reads as absent everywhere: validation, missing-day detection, and the goal fill), then carries the retired `reserve` into `savingsTarget` where the goal is missing or zero, preserves a nonzero goal, and removes `reserve`. A second step renames the retired wire keys to the Go names (`paydayDay` to `cardPayoffDay`, `accountIds` to `cardAccountIds`, `spendingAccountIds` to `cashAccountIds`, `transactionIds` to `billScheduleIds`), moving each non-null saved value and dropping the retired key; an explicit-null `paydayDay` is dropped while an authored `cardPayoffDay` is preserved. A third step strips the retired `cycleStartDay` spending reset day outright, since the paycheck ledger replaces the spending cycle and current writers no longer store it. Postconditions prove every settings row converted with its selections carried over and no other row or key changed. Only saved documents are edited; no row is created for an unsaved user. |
| Financial profile and monthly savings goal | Body in `deploy/migrate.sh` (new `financial_profiles` table plus `financial-profile-v1` marker; `savingsTarget` retired from `safe_spending_settings.settings_json`) | **Mandatory offline upgrade.** Verified on Northflank at release `main-d91fafc40256`: run `519e58ad-a1e5-4fdd-b1b2-56e0eb498049` succeeded with await-migration exit 0 and public readiness `ok`. Backup retained at `/data/waypoint.db.analysis-backup.Ggtre0/before.db` (sha256 `fe6f2616fd143eb43f25fae1ad2c37f320a3a06775a64d7e28478b3a3ab7af76`). A read-only check of the live database found the `financial-profile-v1` marker, one onboarded profile per user (three of three) carrying each saved goal, zero settings documents with `savingsTarget`, and `PRAGMA quick_check` returning `ok`. Unverified on Compose and dev. Runtime setup fails closed unless `financial_profiles` matches the current schema exactly (columns `user_id, id, profile_json`, composite primary key, users foreign key with cascade, `CHECK (id = 1)`) and the decoder requires no `savingsTarget` key in any stored settings document, so every existing target must run this body with the API stopped before the API starts again. The body runs the profile step after the Safe Spending settings conversions (reserve carry, payoff-day fill, wire-key rename), so it consumes their intermediate `savingsTarget`: a nonzero authored goal wins, otherwise the retired `reserve` becomes the goal, otherwise zero. While the `financial-profile-v1` marker is absent, on the candidate it creates the table with the current DDL when absent, inserts one profile per user who has none (`city` null, `statedAnnualIncome` null, `monthlySavingsGoal` carried unchanged from the intermediate value or 0 for a user with no settings document, `onboardedAt` set to the run timestamp because existing users are already set up; every stored or carried amount must be within 0..1e15, and any user whose carried goal exceeds 1e15 fails closed before any write), preserves any pre-existing profile row byte-identical (a partially converted target therefore converges: new rows come from the documents still carrying the key, existing rows are never overwritten, and a malformed pre-existing profile document fails closed), and strips `savingsTarget` from every settings document leaving every other key identical in JSON value, and inserts the `financial-profile-v1` marker in the same transaction. A present table that does not match the exact shape fails closed on the candidate before any write to it, with the verified backup retained and the original database byte-identical. Postconditions: the exact table shape, the marker present, and, only on the marker-inserting run, a valid four-key profile document and one profile row per user with profile count equal to user count, each newly created goal equal to the pre-conversion `savingsTarget` after the reserve carry (or 0), each pre-existing row unchanged, zero settings documents containing `savingsTarget`, each settings document equal to its intermediate form with only that key removed, and integrity/foreign-key checks passing. The verify-mode gate takes the read-only no-op path only when the marker is present, the table is exact, every existing profile document is valid, and no document carries the key; a user with no profile row has simply not onboarded yet and never gains one from a migration run, so the conversion runs only on the marker-inserting path and releases on converted targets stay on the cheap no-op path. A database with no users gains the empty table, no rows, and the marker, and fresh databases receive the table and marker from `setupdb`. Marker-present targets with a missing or malformed table or any stored `savingsTarget` key fail closed on the candidate before any write to it. |
| Safe Spending reset day retirement | Body in `deploy/migrate.sh` | Verified on Northflank for release `main-0e6259657878`. The first run (`a825ea84-2d82-4c81-8eb0-ccb953bda0d6`) exceeded the 15-second execute cap, but the body still published at 00:39:57 UTC on 2026-12-03 with backup `/data/waypoint.db.analysis-backup.a9PxqM/before.db` (sha256 `203e939b15f93b25fb69e17e7b6830ec2ccc0ab497302036bc4db891b1e57526`). The CLI recovery run then reported nothing to do, the one stored document read zero `cycleStartDay` keys, and `PRAGMA quick_check` returned `ok`. The green retry `7e830daa-e800-430b-8f2f-f80c4939c93d` took the no-op path. Unverified on Compose and dev. The paycheck ledger replaces the spending cycle, so the retired `cycleStartDay` reset day is stripped from each saved settings document on the candidate copy with a postcondition that reads zero; missing-day detection and the goal fill no longer consider it. |
| Derived card statements | Body in `deploy/migrate.sh` (rekey `statement_allocations`, drop `card_statements`, `derived-card-statements-v1` marker) | Unverified on Compose, dev, and Northflank. Statements are now derived from the card's closing-day cadence plus bank evidence, so `card_statements` is removed. On a legacy target every allocation is mapped through the row it references to `closingDate~accountId` before that table is dropped; unmappable allocations fail closed. The allocations table is rebuilt without the retired statement FK and events are preserved. Fresh targets provision only `statement_allocations`, `statement_allocation_events`, and the new marker, all empty. Fails closed on any partial table, marker, or key shape. |
| Claimed posted-time repair | [repair-claimed-posted-time README](../backend/scripts/one-time/repair-claimed-posted-time/README.md); target-image command: `repair-claimed-posted-time --db PATH [--dry-run]` | Unverified on Compose, dev, and Northflank. `deploy/migrate.sh` runs the tool on the verified candidate after the transaction satellite split and before provisional-posting retirement. It copies `transaction_time` into `posted_time` only for settled bank rows with a non-positive posted time and a positive transaction time. Owner, pending, and void rows stay unchanged. Postcondition: every settled bank row has a positive integer `posted_time`, with candidate integrity and foreign-key checks passing before publication. Use the standalone command only against a verified backup copy during an explicit stopped-API recovery or rehearsal. |
| Provisional posting state | Historical record; the `provisional-postings` tool is retired and its README removed. Superseded by provisional posting retirement below ([retire-provisional-postings README](../backend/scripts/one-time/retire-provisional-postings/README.md)). Historical Northflank evidence retained: verified at `main-23ef1920fa01` (run `59b25972-3b93-40c7-8c80-d7002791b457` published the satellite with 0 legacy markers, backup `/data/waypoint.db.analysis-backup.2c8VpE/before.db` sha256 `12c7df83b48a7cb347c4b097ab428846fa53d4225a442b2cc8d5b1de0762aa13`; retry `0ef8d54a-e616-4a73-9e70-9da6e29900fe` migrate exit 0, readiness `ok`). Unverified on Compose and dev. |
| Provisional posting retirement | [retire-provisional-postings README](../backend/scripts/one-time/retire-provisional-postings/README.md); target-image command: `retire-provisional-postings --db PATH [--dry-run]` | Verified on Northflank for the same release as Safe Spending settings and savings goal above; see that entry for the full release evidence. The tool re-pended 1 claimed row and dropped the satellite. Unverified on Compose and dev. `deploy/migrate.sh` runs the tool on the verified candidate after the claimed posted-time repair. It re-pends (`pending = 1`, `posted_time = 0`) every claimed bank row that is either listed in `transaction_provisional_postings` or proven legacy-provisional by persisted source facts (`pending` exactly boolean `true` with numeric `postedTime` exactly `0`, plus the lifecycle and equality conditions), preserving claims, amounts, and enablement, then drops the satellite. Unknown or malformed facts keep rows unchanged; malformed candidate facts abort before publication. The verify-mode no-op gate dry-runs the tool and takes the full path while rows remain. Row counts for transactions and claims must match before and after; the table must be absent afterwards. Already retired databases take the no-op path. Use the standalone command only against a verified backup copy during an explicit stopped-API recovery or rehearsal. |
| Declared credit-card kind | Body in `deploy/migrate.sh` | Unverified on Compose, dev, and Northflank. Idempotent data promotion: an account still labelled `debt` that is explicitly named in a saved `accountIds` selection becomes `credit_card`, so an owner's tracked cards survive the switch to declared-card-only Safe Spending. Names and the generic debt fallback are never used to classify; an unselected debt account that only looks like a card by name is flagged in the migration output for operator review, not changed. Fails closed when an explicitly selected debt account survives the promotion. |
| Analysis run input snapshot | [one-time README](one-time/README.md#standalone-recovery-commands) (`drop-analysis-run-input-json.sh`); shared candidate-copy body in `deploy/migrate.sh` | The shared body drops `analysis_runs.input_json` on the verified candidate, preserves every retained run value, checks integrity/foreign keys, and runs before API startup. The standalone script remains a retained primitive until migration retirement is approved. Historical Northflank evidence: verified on release `main-2f93a9b2c4c1` (run `89cd6ad4-0c4f-4f2f-87d5-26f16584e58a`) published the claim INSERT first, so claims failed under the retained `NOT NULL` column until a manual maintenance window on 2026-11-23 dropped it; retained all 90 runs, `PRAGMA integrity_check` returned `ok`, backup retained at `/data/waypoint.db.analysis-input-json-backup.dxaIAl/before.db` (sha256 `82c403298c00c90305759bf7685b7f7a3b7b4ce1bcb8d0574dfbcf43cb003850`). Compose/dev status remains unverified. The stored snapshot is never read back. Idempotent, backup-first, fails closed on partial shape. |
| Monte Carlo summary columns | [one-time README](one-time/README.md#standalone-recovery-commands) (`drop-monte-carlo-summary-columns.sh`); shared candidate-copy body in `deploy/migrate.sh` | The shared body drops the five summary columns on the verified candidate, retains every live band value, checks integrity/foreign keys, and runs before API startup. The standalone script remains a retained primitive until migration retirement is approved. Historical Northflank evidence: verified in the same 2026-11-23 window: the table was empty, `PRAGMA integrity_check` returned `ok`, backup retained at `/data/waypoint.db.mc-summary-backup.F40zi0/before.db` (sha256 `e1e489241597acb6bee79ff79ada948f5b1678003357c59555f31ae2e53c3eff`). Unverified on Compose and dev. Drops `sample_count`, `mean`, `median`, `std_dev`, and `probability_below_zero` from `monte_carlo_statistics`; only `as_of_at` and P10-P90 remain live. Discards duplicate computed output without touching retained rows. Idempotent, backup-first, fails closed on partial shape. |
| Identity disabled flag | [identity one-time README](../auth/better-auth/one-time/README.md) (`retire-user-disabled.ts`) | Northflank was repaired by a manual drop under verified backup `pre-disabled-column-drop-47103b8`; release `main-47103b8bd974` (run `7201ff80-87b2-4276-9134-dbff815d93c2`) then answered discovery `200` and preserved all three user rows. The script's PostgreSQL mutation path is unexercised, so run it against a disposable PostgreSQL before the first PostgreSQL target. Unverified on Compose and dev. Drops `better_auth."user".disabled`; the shipped auth code never writes or reads it, and Better Auth's schema validation rejects a `NOT NULL` column with no default on every API call, so the leftover column takes the identity service to `503` and blocks user inserts. Idempotent, backup-first, fails closed on a foreign or partial schema. |
| Range statistics historical flag | Body in `deploy/migrate.sh` (additive `monte_carlo_statistics.is_historical` plus derived-row clear); contract test `deploy/migrations.test.mjs` | Verified on Northflank for the same release as Safe Spending settings and savings goal above; see that entry for the full release evidence. Unverified on Compose and dev. The shared body adds `is_historical INTEGER NOT NULL DEFAULT 0` to the verified candidate and clears its derived rows, because existing rows predate the flag and cannot be backfilled offline. The next range request rebuilds the statistics with the accumulator's boundary decision. A target that already carries the column keeps its rows. Runtime setup fails closed until the column matches the current schema. Idempotent, backup-first, and fails closed on partial shape. |
| Evaluation outputs | [one-time converter](one-time/evaluation-outputs/migrate-evaluation-outputs.sh); self-test `one-time/evaluation-outputs/test.sh`, wired into `scripts/test-contracts`; shared candidate-copy body in `deploy/migrate.sh` | **Unverified on Compose, dev, and Northflank.** The shared body copies every row from `net_worth_threshold_outputs`, `account_balance_outputs`, `transaction_fulfillment_outputs`, `cycle_fulfillment_outputs`, `planned_purchases_outputs`, `financial_independence_outputs`, and `whatif_outputs` into `evaluation_outputs`, rebuilding each deterministic and probabilistic payload in the exact shape the retired reader served. Idempotent through `INSERT OR IGNORE`, backup-first, and fails closed unless all seven legacy tables are present with their current columns (or none are). The old tables are left in place and harmless. Converted payloads reproduce the retired reader's shape; freshly computed rows store the domain payload verbatim, so a stale result can differ in shape until its next recompute. |
| Category, Gmail, and email-receipt schema | Body in `deploy/migrate.sh` (frozen category, Gmail, and email-receipt DDL mirroring `backend/internal/store/adapters/sqlite`) | **Mandatory offline upgrade; unverified on Compose, dev, and Northflank.** Runtime setup now fails closed unless `transaction_categories`, `category_scan_progress`, `category_evaluations`, `category_feedback`, their three indexes, the four category invalidation triggers, `gmail_credentials`, and `email_receipts` all match the current schema. Every existing target must run this body with the API stopped before the API starts again. The body creates absent objects with `CREATE TABLE IF NOT EXISTS`, preserves rows a legacy runtime already self-healed, validates exact column sets, keys, indexes, and triggers after creation, and fails closed on partial or incompatible shapes before taking a backup. A current target is a read-only no-op. Friendships and the split/settlement tables are retired: absent on current targets, preserved byte-identical on existing volumes, and never provisioned or required here. No standalone primitive is needed; retire this provisioning path only after every supported target records a green migration and readiness. |
| Stored model revision | Body in `deploy/migrate.sh` (additive `model_revisions` table plus bump triggers on the canonical model tables, mirroring `backend/internal/store/adapters/sqlite/model_revision.go`) | **Mandatory offline upgrade; verified on Northflank, unverified on Compose and dev.** Northflank release `main-32c7277d4fc4` run `784b2a0e-5f7b-4d8b-9eb2-d66e125c4561` published on 2026-12-10 with `await-migration` reporting `ok` and public readiness exactly `ok`, after the backup `/data/waypoint.db.analysis-backup.kYCTf5/before.db` (sha256 `d8953878b9cf737d372210181bcfb8a88b0cc27ad9e55cc2325c5aee1960411b`). A read-only check of the live database found all 36 `model_revision_*` triggers, one `model_revisions` row for each of the 3 users whose model is present, and `PRAGMA quick_check` returning `ok`. The next release, `main-153fc3b7862c` run `7fd7922f-4554-4c13-b952-80382f8f47ff`, succeeded. Runtime setup now fails closed unless `model_revisions` matches the current schema and every one of its 36 bump triggers is present with its exact current body. Every existing target must run this body with the API stopped before the API starts again. The body creates the table when absent, seeds one row at revision 1 per user whose model is present (`model_metadata.document_present = 1`), and drops and recreates each missing or stale trigger with the current body so partial trigger sets converge while current definitions stay byte-identical; existing counters and rows are otherwise preserved, and a current target re-verifies read-only. Seeding and trigger refresh run after every table-rebuilding step and before the no-op prune opens the candidate. The `model_metadata` triggers fire only on presence or source-path changes. Fresh databases carry the table and triggers from `setupdb`. Contract tests in `deploy/migrations.test.mjs` cover provisioning, seeding, refresh, fail-closed table shapes, and the no-op rerun. |
| Flat projection cache | [projection-cache-flat README](../backend/scripts/one-time/projection-cache-flat/README.md); self-test `go test ./scripts/one-time/projection-cache-flat/...`; tool in `deploy/migrate.sh` | **Unverified on Compose, dev, and Northflank.** Now part of the shared candidate-copy offline body, run on the verified candidate before setup validation, no-op checkpoint prune, and the remaining current-schema steps. Replaces `dirty_from` with a coarse `dirty` flag, drops `projection_slices` and `projection_rows`, provisions `projection_results` and `projection_events`, rebuilds empty `monte_carlo_statistics` keyed by state and date, and deletes only generated transactions carrying a slice key. Cached values are discarded rather than converted because the dirty flag invalidates the whole window. Canonical owner and bank transaction rows are snapshotted before and after and must be byte-identical; the body rechecks them against the backup, then requires current flat schema, integrity `ok`, and no foreign-key violations before publication. A fully absent projection group is provisioned flat; a partial or mixed shape fails closed before any backup. Idempotent: a current flat target takes the read-only no-op path. Run only with every API writer stopped. |
| Category reprocess | [category-reprocess README](../backend/scripts/one-time/category-reprocess/README.md); target-image command: `category-reprocess --db PATH [--dry-run] [--map ID=KEY ...]`; self-test `go test ./scripts/one-time/category-reprocess/...` | **Verified on Northflank; unverified on Compose and dev.** Northflank evidence: run on 2026-12-10 after release `main-7ad4ea45d92f` (waypoint-release run `067dc389-5f2c-452f-98d3-e44f36d8c21a`) inside a manual maintenance window with the release workflow paused; backup `/data/waypoint.db.category-reprocess-backup.M9AAds/before.db` (sha256 `716b72d22b6535cca3c293adf940bf7c5395894f00d4dd806d01d36d6f92d06c`, integrity `ok`, no foreign-key violations); the dry run refused on the two expected owner rows, the owner-mapped run deleted 296 inferred assignments and 149 non-deferred evaluations, kept 1 deferred evaluation, reset 1 cursor, and converted 4 user assignments (2 automatic, 2 by `--map`); every table outside the three category tables hashed identically before and after; public `/readyz` returned exactly `ok` after restart and the worker reclassified history. Operator-run against a verified candidate copy after a classifier-composition change; not part of `deploy/migrate.sh`. With every API writer stopped (on Northflank, inside the maintenance window below), the operator takes a private verified backup with `sqlite3 .backup`, stages the candidate from that backup, dry-runs then runs `/app/category-reprocess` on the candidate (on Northflank via `northflank exec service --project net-worth --service nwe-api --user 10001 --group 10001 --shell-cmd 'sh -c' --cmd '/app/category-reprocess --db /data/waypoint-candidate.db'`, with `--dry-run` added for the dry run), verifies the candidate, and publishes it over the live database named by `$NET_WORTH_ESTIMATOR_DB` (`/data/waypoint.db` on Northflank) with `sqlite3 <candidate> ".backup main '$NET_WORTH_ESTIMATOR_DB'"` before restarting the API. The tool deletes only `source = 'inferred'` rows from `transaction_categories`, non-deferred `category_evaluations`, and `category_scan_progress` cursors, so the worker reclassifies with the current composition; deferred evaluations are kept. Bank assignments and the `category_feedback` journal are never touched, and user assignments holding an assignable key are untouched. User assignments are checked by their raw stored key verbatim, so a padded key is not assignable. A non-assignable stored key converts in the same transaction only to a keyword leaf within its stored group on the row's current bank evidence; otherwise the run refuses with no writes and prints the transaction IDs, so the operator starts with `--dry-run`, collects the unresolved IDs, and supplies `--map ID=KEY` for each. An explicit map is an owner decision validated as assignable and may target any assignable key, including another group. The candidate must be checkpointed (absent or empty `-wal`): a non-empty WAL is refused before any connection opens, leaving the main file, `-wal`, and `-shm` byte-identical, and planning runs read-only with a re-plan inside the write transaction. The tool proves protected rows unchanged in count and content except the converted user rows (each changed exactly from its stored key to the planned key), no user row remaining non-assignable verbatim, the deferred count unchanged, zero inferred/non-deferred/cursor rows remaining, and integrity `ok` with no foreign-key violations inside the transaction, and rolls back on any mismatch. A dry run reports the planned conversions without writing. Idempotent on rerun. Retire through this ledger only after every supported target records a verified run. |

## Supported execution paths

| Target | Adapter | Storage access and gate |
| --- | --- | --- |
| Home-server Komodo | Infrastructure `net-worth-estimator/migrate.sh` | Build target images, stop frontend/API, run `/app/migrate.sh` with `net-worth-data`; continue Compose only on exit 0. |
| Northflank | `northflank/release.json` | Deploy pinned GHCR images, back up identity, set the durable maintenance marker on the existing volume, verify `/readyz` answers `maintenance`, run `/app/migrate.sh`, clear the marker and restart only on success. |
| Other container hosts | Explicit stopped-API maintenance operation | Run the same image command with the real disk attached. A job without that disk does not migrate production. |

Vercel contains no financial database and needs no database migration hook.
Render disks are unavailable to pre-deploy jobs. Use [explicit disk maintenance](render.md#explicit-disk-maintenance-on-render).
A new host is covered only after its adapter passes failure and storage checks.
Do not infer coverage from a successful build.

## 1. Prepare and review

1. List every target, current app SHA, database schema, and identity version.
2. Inspect actual mounts. Preserve issuer, subjects, credentials, keys, and ownership.
3. Define exact source and target states. Reject unknown or partial states before mutation.
4. Define retry behavior from actual data. Never reset existing users on retry.
5. Define rollback and the point after which new writes require reconciliation.
6. Replace `deploy/migrate.sh`. Keep platform orchestration outside the body.
7. Rehearse with disposable state, including failure, retry, and repeat success,
   and record the full-conversion wall time against the target's execute-action
   budget.
8. Verify migration and API use the same immutable target image.
9. Run affected tests, image checks, shell syntax, and adapter contract checks.
10. Review the exact staged diff before the semantic commit and push.

Run `node --test deploy/analysis-migration.test.mjs deploy/migrations.test.mjs`
for the current body's preflight, backup, row-preservation, failure, retry, and
repeat checks. These local checks need Go and SQLite CLI, not live credentials.
The fixture builds its Go tools once per test process into a temporary
directory under the on-disk dev temp root (never `/tmp`, which is RAM-backed
on the dev machine) and deletes it when the process ends, including on
`SIGINT`, `SIGTERM`, and `SIGHUP` (the directory is removed synchronously
and the signal is re-raised). The directory carries its owning pid, so one
left by a hard-killed process is swept by the next run once that pid is
dead; see the temp file rules in [TESTING.md](../TESTING.md#testing).

SQL conversion and provider-policy updates use the same path. Their bodies
differ; their deployment contract does not. Pass target-specific values through
private runtime settings. Do not embed host paths or provider names in the body.
Keep credentials out of Git, command arguments, workflow arguments, and logs.

## 2. Open the maintenance window

1. Record and pause deploy triggers. Check active builds, deploys, syncs, and backups.
2. Disable paths that bypass the adapter before pushing a pending migration.
3. Pin the reviewed app SHA. Build before stopping services where possible.
4. Stop every API writer, including its scheduler. Keep one SQLite writer only.
5. Confirm the maintenance process has the original data mount.

For provider edits, stop applicable provider writers or use a documented
provider-consistent backup and mutation procedure. A financial backup is not an
identity backup. Preserve provider credentials, signing keys, config, subjects,
and sessions required for paired recovery.

## 3. Back up, execute, and verify

1. Create a new private backup set. Never overwrite it on retry.
2. Use SQLite's backup API or `sqlite3 .backup`. Never copy an active database file alone.
3. Verify restored backup integrity and foreign keys before production mutation.
4. Record backup hashes, source/target SHAs, target name, and deployment/workflow run ID.
5. Run `/app/migrate.sh` with the API stopped and the real database mounted.
6. Require exit 0 and explicit postconditions before allowing API startup.
7. Compare preserved identities and private rows with the backup.
8. Verify exact images, readiness, login/logout, permissions, isolation, and persistence.

For an API contract change, Vercel production deploys are held automatically
and no manual hold is needed. The Vercel deploy job waits for the Northflank
release of the same commit and deploys only when its `Verify exact Northflank
release` job succeeded, or when that run was legitimately skipped as
documentation-only. If the Northflank release does not verify within the
25 minute wait, the Vercel job fails without deploying and production keeps
the previous frontend, which is safe against the current API. If no
Northflank run is in progress, dispatch `Request Northflank release`, wait
for it to verify, then re-run the Vercel job. Manual dispatch of the Vercel
workflow follows the same rule; it proceeds at once when a verified Northflank
run for the current `main` commit already exists, and otherwise waits for the
in-flight run. The workflow
deploys the matching tested frontend commit; Git production deployments stay
disabled and preview builds can continue throughout.

Require exactly `ok` from `PRAGMA integrity_check` and no rows from
`PRAGMA foreign_key_check`. A candidate database permits checks before
publication. Keep backup paths private and preserve numeric ownership.

On failure, the adapter leaves a marker-aware API stopped or in maintenance; a
target that is not in maintenance can keep running, so stop it
before any manual migration. Inspect the
failed stage. Repair and retry the same reviewed target or perform paired
restore. Never automatically resume old code against partial changes.
After new writes, restore an older backup only after an explicit reconciliation
or accepted-data-loss decision. Infrastructure rollback cannot undo data.

## 4. Complete every target before retiring the body

Keep one release checklist with deployment evidence:

| Target | Source/target SHA | Backup/restore checks | Migration/deployment run ID | Runtime checks | Result |
| --- | --- | --- | --- | --- | --- |
| Komodo | Record | Record | Record | Record | Pending/pass/fail |
| Northflank | Record | Record | Record | Record | Pending/pass/fail |

1. Keep the body until every supported target passes its postconditions.
2. Resolve failed or offline targets before declaring the release complete.
3. Replace the completed body with a no-op in a separate reviewed commit.
4. Keep the executed body and rehearsal tests in Git history.
5. Deploy and verify the retired body on each target.
6. Restore recorded triggers through the gated adapters. Read them back.

Do not retire a migration after only one host succeeds. A delayed target still
needs that image's migration. Retain its exact image and recovery set.

## Northflank adapter

The files in `northflank/` define only the `waypoint-release` project workflow.
Project workflows cannot invoke team templates, so the definition is
self-contained and references no team template.

The release waits for the running API container, creates the durable marker
`/data/waypoint-maintenance` with an execute action, and deploys the target
image. On boot, `/app/northflank-runtime.py` sees the marker and answers
`/readyz` as `maintenance` from `/tmp/waypoint-maintenance`. It starts neither
the ML sidecar nor `/app/server`, and its docroot never includes `/data`.
Before it runs the migration, the workflow reads the container's local
`/readyz` and requires the body to be exactly `maintenance`. A target that is
not in maintenance answers `ok` and fails that step, so the release never
migrates under live writers. Clearing the marker and restarting the service is
the only switch back to the API.

Use workflow concurrency `queue` so releases never overlap or drop newer commits.
Disable per-service CI/CD bypasses: disable direct Git CI and pin both services
to published image tags, not `latest`. For a manual **Northflank UI/API** run,
override `RELEASE_SHA`, `API_IMAGE`, `IDENTITY_IMAGE`, `IDENTITY_SERVICE_ID`, and
`IDENTITY_DATABASE_ADDON_ID` with reviewed values. The identity IDs are prepared
Northflank IDs supplied automatically by the gated workflow and needed explicitly
only for this manual run; [`northflank/release.json`](northflank/release.json)
owns the argument list.
GitHub's manual dispatch instead requests the current `main` commit and its
published images. Releases stay sequential: one at a time.

`.github/workflows/northflank-release.yml` triggers on the `Tests` workflow for
the exact `main` push. The workflow waits for the pinned
backend-northflank and Better Auth image manifests, then requests the workflow
with those image references. The release job has
read-only repository access; its webhook secret can only request workflow runs.
The dispatch job does not hold a Northflank API credential. A separate
read-only verification job then uses the repository secret
`NORTHFLANK_API_TOKEN` (**Project > Workflows > Runs > Read**) to confirm the
exact `main-<12-char-sha>` run, concluded success, a successful prepare-migration
reset, a successful migrate dispatch, successful `wait-migration-1` through
`wait-migration-10` steps,
plus a successful await-migration verdict (await-migration exit 0, meaning
migrate.sh exited 0 and wrote ok), and public readiness
exactly `ok`. The token value never enters
Git. This verification is implemented and contract-tested; live Northflank
verification still requires that repository secret and an actual release run.

The ReadWriteOnce volume stays attached to its one API service. Northflank
terminates the old pod before starting another pod with that volume. The
maintenance process serves only `/tmp/waypoint-maintenance`, never `/data`.
The API and scheduler are absent. Its `/readyz` body says `maintenance`, not
`ok`. The workflow deploys the target image, requires that same `maintenance`
body from inside the container, dispatches `/app/migrate.sh` detached as
UID/GID `10001`, and awaits the verdict through the `await-migration` step.
Northflank caps an execute action at 15 seconds and has no timeout field for
it, and Northflank template nodes accept no retry settings, so the workflow
holds the release with a fixed chain of short synchronous steps instead of
retries. The workflow clears the way with a synchronous `prepare-migration` step
first: it refuses to start while `/data/waypoint-migration.status`
shows a migration still running under a live non-zombie PID (liveness reads the
state field in `/proc/<pid>/stat`, so an unreaped zombie counts as dead),
otherwise it removes that status file and any `*.tmp.*` leftovers next to it and
verifies the removal. The workflow awaits this step, so any status the later wait
steps see was written by this run and never by a previous release. The `migrate`
step then dispatches the body instead of awaiting it (`dispatchOnly: true`): it
refuses to start while the status shows a migration still running under a live
non-zombie PID, otherwise it truncates and secures `/data/waypoint-migration.log`
(mode 0600) and starts `/app/migrate.sh` fully detached with `setsid` (falling
back to `nohup`), failing closed when the log or its mode
cannot be established. A launch failure cannot be caught in the dispatch step
itself, so it surfaces as a missing or failed status that the wait chain and
await-migration reject. The detached inner wrapper is the only status writer: it
writes `running <pid> <epoch>` first, runs the body into the log, then atomically
replaces the status with `ok <epoch>` on exit 0 or `failed <exitcode> <epoch>`
otherwise, failing its own exit when a write fails. Then `wait-migration-1`
through `wait-migration-10` each poll that status for about 12 seconds, well
under the wall: each exits zero as soon as it sees `ok` or when its window ends
with `running` or a missing status, and exits nonzero at once on `failed`
(printing the exit code and the log tail). The final `await-migration` verdict
step polls the same way but only accepts `ok`; it exits nonzero on `failed`,
on `running`, or on a missing status. The chain gives a slow conversion about 11
times 12 seconds, roughly a 2.2-minute budget, while a genuinely failed migration
fails the release at the first step that sees `failed`. Budget a new conversion
against that budget on the target compute plan. The no-op verify path on the live
database takes 2 seconds, while the first schedule-recurrence conversion took 13
seconds at `nf-compute-10`. The body publishes only at its end and keeps its
verified backup.

Recover a stranded maintenance window with the one canonical manual path. First
read `/data/waypoint-migration.status` and the tail of
`/data/waypoint-migration.log` to see what the detached body reported. When the
status says `running` with a live non-zombie PID, wait and never start a second
migrate.sh against the same database. Otherwise run the same body synchronously,
which has no wall, and require exit 0:

```bash
northflank exec service --project net-worth --service nwe-api --user 10001 --group 10001 \
  --shell-cmd 'sh -c' --cmd 'test -f "$NET_WORTH_ESTIMATOR_DB" && exec /app/migrate.sh'
```

Then request the release again: prepare-migration resets the status, the
migration takes the no-op path, and the workflow clears maintenance and restarts
the API. Act on the retained backup only after reading the failure line.
Only a zero exit removes `/data/waypoint-maintenance` and restarts the service;
the supervisor then runs `/app/api-boot.sh` to validate the migrated schema
before the server starts. The workflow waits for the API container to be
running; the post-dispatch verification then requires public `/readyz` to answer
exactly `ok` before treating the release as complete. If the service is not running before a release, restart it first
so the marker action has a container to reach. If the API image cannot boot at
all, the manual service-command patch remains the last-resort path, and only
when no migration is running: patch the command to clear the marker, then
restore `python /app/northflank-runtime.py`. Never clear the marker while a
migration is still converting the database.
If the verification step failed because the container answered `ok`, that
target is not in maintenance and may still serve writers. Stop it and ensure a
marker-aware image boots with the marker before running any migration by hand.

Postgres dumps precede identity-image replacement. They do not back up SQLite.
A pending migration must take and verify the financial backup in its shared
body before data edits. Volume snapshots are a separate account capability,
not a prerequisite for SQLite's backup operation.

Reapply reviewed JSON through the Northflank API when definitions change.
Read back the workflow, image pins, single-instance setting, mount, and service
command. Pause the release trigger during a migration window.

## References

- [Northflank migrations](https://northflank.com/docs/v1/application/release/run-migrations)
- [Northflank workflows](https://northflank.com/docs/v1/application/release/configure-workflows)
- [CI/CD override](https://northflank.com/docs/v1/application/release/manage-ci-cd)
- [Volume access](https://northflank.com/docs/v1/application/databases-and-persistence/add-a-volume)
