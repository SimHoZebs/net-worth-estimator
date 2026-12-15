# Shared application database

## Boundary

`NET_WORTH_ESTIMATOR_DB` names one application SQLite database. It contains all
users, including the provisioned guest, and application sessions and grants.
Better Auth remains the external identity provider with separate SQLite or PostgreSQL state.
Application-owned Casbin policies live in a separate private SQLite database.

An application user owns a data scope, with or without an interactive sign-in. It differs from a financial account
in the model's `accounts` table. `users` records immutable OIDC identities;
the store row ID is the user scope itself. The owner key derives from the
exact verified issuer and subject, not a username or email.

Each financial table carries a non-null `user_id`. Composite keys allow the same
entity IDs and preset names in different users. Composite foreign keys prevent
relational references across users. JSON references validate against the scoped
financial model. The guest uses the same identity and table structure.

Deployment owns database creation and schema setup. The running server only opens
an existing, compatible database. A financial store holds
one immutable user ID. The authenticated router resolves access before it creates
that scope. An empty or missing scope never selects a default private user.

Schema migration records are global. Model metadata, sync state, settings,
ordering, presets, identity registries, and projection caches are user-scoped.
Application sessions, provider grants, and logout retry records remain global
identity tables. Financial clear, refresh, and guest publication
never replace those identity tables.

## Initial deployment and schema setup

Start from the deployment runbook for host and database setup and the auth runbook for identity and guest provisioning. This section covers what setup validates and what it never does.

`setupdb` creates the private parent directory, database, and complete financial
and identity schema for a fresh database. Existing databases must already have
the complete current schema. Repeat setup validates that schema and preserves
stored rows. It can tighten file permissions, but it never adds missing tables,
columns, indexes, or triggers to an existing database.

Schema and data upgrades require a separately reviewed offline operation. Stop the
API and create a verified backup before an upgrade. Setup and runtime validate
the required objects of the current schema.
A pending upgrade runs through the [migration frame](../deploy/MIGRATIONS.md)
as an optional pending migration beside `deploy/migrate.sh` on a verified
candidate copy. The [migration guide](../deploy/MIGRATIONS.md) owns whether a
pending migration exists in the current tree.
For other unsupported shapes, restore a verified current-schema backup or prepare
an operator upgrade specific to the source. No replacement converter is supplied.

Provider group membership assigns permissions separately at account creation.
Schema setup does not grant access. User workspace flags are in the auth runbook.

The API never creates a missing directory or database and never repairs
schema. Setup validates every required current table, column, index, and
trigger (`backend/internal/store/adapters/sqlite/schema.go:
validateSchemaObjects`), and stops with an operator error when one is missing.
Category, Gmail, email-receipt, and incremental-analysis objects are required;
ordinary runtime reads never create or refresh them. Rejected existing
databases retain their bytes and permissions. The runtime connection uses
SQLite `mode=rw`, which cannot create a missing database. Normal SQLite
WAL/SHM journaling remains part of database operation.

Fresh setup creates only current tables and indexes. Retired inert
`friendships`, `splits`, `split_allocations`, `split_settlements`, and
`split_settlement_requests` tables are neither created nor required, and
existing volume copies are left untouched. Migration-ledger and history rows
are preserved.

Use the same private environment file and volume for setup and the API. Setup
provisions a fresh database or validates a current one. It does not perform
version upgrades. Complete any pending migration before the new API
starts. Keep version upgrades and data conversion out of the server entrypoint
and any automatic startup dependency. Fresh or current schema provisioning may
run through `/app/api-boot.sh`, as [the migration guide](../deploy/MIGRATIONS.md)
describes. Northflank is the only production database target; run setup and any
pending conversion explicitly there.
Dev setup and the isolated fixture harness also provision explicitly.

New user signup still inserts user and default-preset rows. It does not
create database files or change schema.

## Backups, rollback, and recovery

Every schema upgrade runs under the [migration guide](../deploy/MIGRATIONS.md):
stop all API writers, take a new private backup set with the SQLite backup
API, verify `PRAGMA integrity_check` and `PRAGMA foreign_key_check` on the
backup, and record the backup hash with the source/target SHAs and run ID in
the release checklist. Never overwrite a backup set on retry, and never copy a
live database file alone.

The guide owns the exact backup and integrity-check commands.

Downgrade recovery restores the verified backup, never a reverse migration.
With all API writers still stopped, verify the backup, publish it over the
database with the backup API, and verify the restored file. The guide owns the
restore commands and their verification order.

Then confirm the restored users and financial rows match the recorded backup
hash (`sha256sum` against the backup set's `sha256sum.txt`), restore the
previous images, and restart the API only after the
readiness and login checks pass.

Before new writes, this restore returns the exact pre-upgrade state. After new
writes, a rollback requires reconciliation or an accepted loss of those writes.
Do not silently restore an older backup over current user data. Infrastructure
rollback alone cannot undo data changes.

## Backups and financial replacement

Treat the whole application database as a credential store. It contains provider
tokens and financial data for every user. A full backup is private and must
never serve as published guest data or a frontend asset.

A financial replacement selects one explicit user. It preserves all other users
and all identity state. Sample publication creates an approved snapshot, not a
live alias. It removes private upstream identities, links, sync times, source
paths, migration history, and projection history from the published content.

SimpleFIN credentials stay in each user's own rows.
Other users never inherit those credentials. The global
read-only switch still blocks editor writes.

A first sync auto-provisions one model account per unknown bridge account.
The new account's kind is inferred conservatively from the bridge account
name, institution, the bridge's own type hint, and the first observed
balance sign (`accountkind.InferAccountKind`; cash, investment, debt, or
credit card — never property; ambiguity stays cash, today's default).
Provisioning applies only to new accounts: an existing account's kind is
never changed by sync, and user edits stay authoritative. Each provisioning
decision is appended to `account_classifications` in the same transaction
(decided kind, signal codes, rule version, sync-batch grouping, outcome
`active`) and the account carries kind provenance `system`. Provisioning
classification and owner corrections are defined in
[analyses](analyses.md#provisioning-classification-and-notices).

## Verification

```bash
backend/scripts/verify.sh ./internal/store
backend/scripts/verify.sh ./internal/identity
backend/scripts/verify.sh ./internal/api/...
backend/scripts/verify.sh
node --test dev/*.test.mjs
bun --filter @waypoint/auth test
```

Use identical entity IDs, preset names, sync identities, and projection inputs
in two users. Exercise imports, clears, deletes, reorders, sync, and projection cache
invalidation. Every result must remain within the selected user.

The current deployment keeps one API instance and one SQLite writer.

## Offline user replacement

The destination private user must already exist. Use a separate migrated source
snapshot and stop the application before this operation:

```bash
CGO_ENABLED=0 go -C backend run ./cmd/refreshmodel \
  --db /private/application.db \
  --source /private/approved-snapshot.db \
  --source-user "$SOURCE_USER" --user "$TARGET_USER"
```

Use the normal guest `--user` destination with `--financial-only` for approved
guest publication. The flag removes private attachments and sync state from
the copy; it does not change the destination's permissions. Replacement
discards derived projection caches. It preserves destination ownership and
every application identity record. Dev wrappers create a recovery backup first.
A full refresh copies the owner's `card_total_shares` consent rows (the
table is user-scoped like `account_classifications`); a financial-only
publication excludes them with the other private history, so a published
guest copy carries no card-total sharing grants.
Direct command users must take that backup themselves.

The API container includes `setupdb` and `refreshmodel` under `/app`.
Run operator tools in a separate stopped-stack maintenance container with the
same non-root user and explicit private volume mounts. Do not use an active
server container for migration or user replacement.

A pending schema upgrade belongs in the optional pending migration beside
`deploy/migrate.sh`, not in `setupdb` or server startup. Production uses the
[migration guide](../deploy/MIGRATIONS.md).
The guide requires a verified backup, an offline rehearsal, explicit postconditions,
and a rollback plan.
