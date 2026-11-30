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

Current-schema marker records are global. Model metadata, sync state, settings,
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

The financial database is disposable. A schema change resets it with every API
writer stopped, then `setupdb` creates the current schema. Existing financial
rows are not converted. Better Auth and Casbin state stay separate and unchanged;
existing users receive a blank workspace on first authorized access. Follow
[the reset SOP](../deploy/MIGRATIONS.md). A verified financial backup is optional.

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
`split_settlement_requests` tables are neither created nor required.

Use the same private environment file and volume for setup and the API. Komodo
runs this setup as the stack `post_deploy` step on every deploy. That step
provisions a fresh database or validates a current one. A financial schema reset
is a separate stopped-API maintenance operation. Keep data conversion out of the
server entrypoint and automatic startup dependencies. Fresh or current schema
provisioning may run through `/app/api-boot.sh`, as
[the reset SOP](../deploy/MIGRATIONS.md) describes. Outside Komodo, run reset and
setup explicitly. Dev setup and the isolated fixture harness also provision
explicitly.

New user signup still inserts user and default-preset rows. It does not
create database files or change schema.

## Backups and reset recovery

A financial backup is optional because the database is disposable. When a backup
is needed, stop every API writer and use SQLite's backup API or `sqlite3 .backup`.
Verify `PRAGMA integrity_check` and `PRAGMA foreign_key_check` on the backup and
record its hash with the release SHA and run ID. Never copy a live database file
alone.

A reset removes the configured financial database and its WAL/SHM sidecars, then
`setupdb` creates the current schema. If reset or setup fails, keep the API stopped
or in maintenance and retry the same reviewed target. A failure before reset
leaves the old file in place; a later failure can leave it absent or freshly
provisioned.

Restoring a financial backup is an explicit recovery decision, not an automatic
rollback. Verify the restored file and restart only after readiness and login
checks pass. After new writes, restoration requires reconciliation or an accepted
loss of those writes. Identity state remains in Better Auth and Casbin throughout.

## Backups and financial replacement

Treat the whole application database as a credential store. It contains provider
tokens and financial data for every user. A full backup is private and must
never serve as published guest data or a frontend asset.

A financial replacement selects one explicit user. It preserves all other users
and all identity state. Sample publication creates an approved snapshot, not a
live alias. It removes private upstream identities, links, sync times, source
paths, schema-marker history, and projection history from the published content.

SimpleFIN credentials stay in each user's own rows.
Other users never inherit those credentials. The global
read-only switch still blocks editor writes.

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

The destination private user must already exist. Use a separate current-schema
source snapshot and stop the application before this operation:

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
Direct command users must take that backup themselves.

The API container includes `setupdb` and `refreshmodel` under `/app`.
Run operator tools in a separate stopped-stack maintenance container with the
same non-root user and explicit private volume mounts. Do not use an active
server container for a database reset or user replacement.

Production schema changes reset the disposable financial database under
[the reset SOP](../deploy/MIGRATIONS.md), then run `setupdb`. The server and setup
never convert old rows. The SOP requires stopped writers, current-schema setup,
and readiness plus login/persistence verification.
