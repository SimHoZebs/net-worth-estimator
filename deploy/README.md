# Host-portable deployment

The frontend and API can use different providers. They share one public browser origin through a reverse proxy, and neither application contains provider addresses. SQLite and Better Auth remain separate stateful dependencies. Database-engine and identity-provider migrations are outside this contract.

Schema upgrades run through the migration frame in `MIGRATIONS.md`. The full Northflank release (`waypoint-release`) invokes the target image's `/app/migrate.sh` with the API stopped; it is not part of server startup. Stop all API writers and take a verified backup before any migration. A commit carrying `deploy/pending-migration.sh` always takes that full release. A commit that changes only the API image, with no pending migration, takes the short `waypoint-deploy` path instead: it replaces the API image with no maintenance window and no migration. See [the release gates](../docs/release-gates.md) for how the release workflow chooses between frontend-only, API, and full per commit.

`backend/Dockerfile` has a default Go-only target plus an explicit `northflank` target that adds the Python ML sidecar and its supervisor. `deploy/` owns the host adapters and runtime hooks that wrap either image, including the boot wrapper, the migration body, and the release definitions.

## Runtime contract

| Component | Contract |
| --- | --- |
| Frontend | Static `frontend/dist` assets, built with Node.js 24 or newer |
| API | `backend/Dockerfile` with repository-root context, or the Go server binary; the `northflank` target adds the Python ML sidecar and supervisor |
| Browser API | `/v1/*` on the frontend's HTTPS origin, including `/v1/auth/*` |
| Process | One always-on API instance, with outbound access to Better Auth and enabled integrations |
| Listener | `HOST=0.0.0.0`, configurable `PORT` (default `8787`) |
| Storage | Existing compatible SQLite file on durable, writable local storage at `/data` |
| Database | `NET_WORTH_ESTIMATOR_DB` on `/data`; the image default is `/data/net-worth-estimator.db` |
| Schema | Explicit `setupdb` with the API stopped for the default image; hosts using `/app/api-boot.sh` run `setupdb` before `/app/server` |
| Boot | Default `/app/server`; Northflank `python /app/northflank-runtime.py`, which serves `/readyz` as `maintenance` while `/data/waypoint-maintenance` exists at boot, otherwise runs `/app/api-boot.sh` first and starts optional ML afterwards (`ML_DISABLE=1` omits ML) |
| Policy database | `NET_WORTH_ESTIMATOR_AUTHZ_DB` on durable storage, provisioned once with `authzctl --setup` |
| Liveness | `GET /healthz` reports process availability |
| Readiness | `GET /readyz` checks the database connection with a two-second deadline; while the Northflank maintenance marker was present at boot, it answers `maintenance` without touching the database |
| Probes | No session, proxy secret, or user header required; no private data returned |
| Shutdown | Deliver `SIGTERM`; allow at least 15 seconds for HTTP shutdown |
| Public exposure | Only behind suitable access control |
| Origin policy | Exact origins in `NET_WORTH_ESTIMATOR_ALLOWED_ORIGINS` |
| Authentication | Better Auth on Bun, OIDC, durable sessions, and Go Casbin |
| Write policy | Optional `NET_WORTH_ESTIMATOR_READ_ONLY=1` |

Startup validates schema compatibility and OIDC discovery before it listens. Readiness does not continuously test Better Auth; identity outages fail closed on authenticated requests when verification is due. The scheduler, sync exclusion, token-refresh coordination, and active seeded simulations use process memory, so multiple replicas and scale-to-zero are outside this contract. Process replacement loses unfinished simulations; completed results, financial data, and application sessions persist in SQLite.

Stop the stack with `docker compose down`; use `docker compose down -v` only when you intend to delete the SQLite volume.

## Database setup

Provision the database once, before the API starts. `setupdb` creates the schema on a fresh database and validates it on an existing one. It never adds missing tables to an existing database and never provisions user workspaces beyond the explicit issuer and subject flags.

```bash
docker compose build backend
docker compose run --rm --no-deps --entrypoint /app/setupdb backend \
  --db /data/net-worth-estimator.db
docker compose up -d
```

Without Compose, run the same step from the repository root:

```bash
CGO_ENABLED=0 go -C backend run ./cmd/setupdb --db /private/application.db
CGO_ENABLED=0 go -C backend run ./cmd/setupdb \
  --db /private/application.db --issuer "$ISSUER" --subject "$GUEST_SUBJECT"
```

The policy database is separate. Provision it once before the first API start, from the API image or its maintenance shell. This command creates fresh policy state only; an existing policy database needs the reviewed upgrade path instead.

```bash
/app/authzctl --setup --db "$NET_WORTH_ESTIMATOR_AUTHZ_DB" \
  --issuer "$NET_WORTH_ESTIMATOR_AUTH_ISSUER" \
  --guest "$NET_WORTH_ESTIMATOR_GUEST_SUBJECT"
```

See [authorization](../docs/authorization.md) for the policy model and later role assignments.

`/app/server` never creates a missing application database and never adds missing required tables or repairs the required schema. Startup stops with an operator error when required tables are missing. Hosts configured to run `/app/api-boot.sh` provision or validate the shared application database before the server starts; that wrapper does not create the policy database or provision users. Complete any pending migration before the new API starts.

## Backups

Treat the whole application database as a credential store. It holds provider tokens and financial data for every user, so a full backup stays private and never serves as published guest data. Never copy a live database file alone; use the SQLite backup API and verify the backup before relying on it. The commands and verification steps are in [the migration guide](MIGRATIONS.md#recovery).

Before new writes, restoring a verified backup returns the exact pre-upgrade state. After new writes, a rollback requires reconciliation or an accepted loss of those writes.

## Reverse proxy

Route `/v1/*` to the API without changing the browser's origin. Preserve paths, queries, bodies, `Origin`, cookies, `Set-Cookie`, and API response headers. Keep API responses private and uncached.

1. **Host-preserving proxy:** preserve browser `Host` and `Origin`, forward the public HTTPS scheme, and leave `NET_WORTH_ESTIMATOR_PROXY_SECRET` unset. Existing Nginx and Compose deployments use this mode.
2. **Authenticated proxy:** set the same private `NET_WORTH_ESTIMATOR_PROXY_SECRET` on the proxy and API, then replace these headers at the proxy after client input:

   | Header | Value |
   | --- | --- |
   | `Waypoint-Proxy-Secret` | The shared secret |
   | `Waypoint-Public-Origin` | The exact configured public origin |

Use 32 to 256 URL-safe characters for the secret, generated with `openssl rand -hex 32`. Never put it in `VITE_*`, a client bundle, a committed file, a URL, or a log. The API compares digests in constant time, accepts only application origins and provider aliases from identity configuration, and fails closed on unknown origins, duplicate headers, or incorrect secrets. The proxy must enforce its configured public hostname before assigning that origin and must preserve browser `Origin`. Direct API requests fail with 403 in authenticated-proxy mode, except the two infrastructure probes. Use the frontend URL for CLI requests and the provider's signed back-channel logout callback. The API accepts one secret; coordinate proxy and API secret rotation.

### Streaming

Deliver stochastic POST responses incrementally. Preserve `text/event-stream`, disable buffering and caching, and permit long response bodies. The API flushes an initial response and sends heartbeats every 15 seconds. Vercel's external proxy permits 120 seconds before the first byte and between subsequent data, an inactivity limit rather than a total duration. A proxy cut during a seeded stochastic run detaches the client without an error event; repeat the same request to attach or read the saved result.

## Frontend mounts

One frontend build serves at an origin root or under a path mount. The mount is a build-time router basepath, not a runtime setting: `FRONTEND_BASEPATH` in Compose (passed as `VITE_APP_BASEPATH` to the frontend build; set `VITE_APP_BASEPATH` directly for non-Compose and Vercel builds). Vite `base` stays `/`, so assets remain root-absolute and the existing SPA fallbacks (nginx `try_files`, the Vercel catch-all) serve deep links without server changes. `/v1/*` paths and auth callbacks do not move with the mount.

| Mount | Build-time variable | Public origin |
| --- | --- | --- |
| App subdomain, e.g. `https://app.example.com/transactions` | `FRONTEND_BASEPATH=/` (default) | `NET_WORTH_ESTIMATOR_PUBLIC_URL` and `APP_PUBLIC_URL` (Better Auth callbacks) name the app origin; `BACKEND_URL` is the internal API the frontend proxies `/v1` to |
| Self-hosted on its own domain | `FRONTEND_BASEPATH=/` (default) | Same origin variables, naming that domain |
| Shared domain, e.g. `https://example.com/app/transactions` | `FRONTEND_BASEPATH=/app` (`VITE_APP_BASEPATH=/app`) | Same origin variables, naming the shared domain; the app lives under `/app` and `/v1` stays at the origin root. Pair with `NET_WORTH_ESTIMATOR_FRONTEND_PATH=/app` on the backend (below) |

Under a shared-domain mount the proxy must forward the frontend's root-absolute assets to the frontend as well as its pages: `/app/*` for pages, plus `/assets/*` and `/favicon.svg` at the origin root. The landing page cannot own those paths; the frontend is the default handler for them. Deep links under `/app/*` still resolve through the existing SPA fallback.

Pair the mounts: `FRONTEND_BASEPATH=/app` for the frontend build must be accompanied by `NET_WORTH_ESTIMATOR_FRONTEND_PATH=/app` on the backend, so the Gmail OAuth return lands at the mount root (`https://example.com/app?gmail=connected`) instead of the origin root. Both default to root/empty for subdomain and own-domain mounts. Auth callbacks stay at the origin root (`/v1/auth/callback`) in every topology.

Rebuild the frontend to change mounts. The two root mounts differ only in the origin variables, not in the build.

## Deployment guides

- [Vercel frontend](vercel.md) — project settings, env vars, preview isolation, gated production deploy in the unified release workflow.
- [Northflank Sandbox](northflank/README.md) — pinned images, release and deploy webhooks, ML sidecar supervisor, maintenance window.
- [GHCR container images](images.md) — published images, digest pins, publisher checks.
- [Database migrations](MIGRATIONS.md) — the `/app/migrate.sh` frame and the optional pending-migration contract.
- [Deployment watchdog](../.opencode/skills/deployment-watchdog/SKILL.md) — fix a failed release, the failure classes, and the boundaries.
- [Release gates](../docs/release-gates.md) — the ship/no-ship checklist, the manual operator checks, and the known coverage gaps.

## Switch hosts

1. Keep stable custom application and identity hostnames where possible.
2. Prepare destination runtime settings and durable storage.
3. If storage must move, stop all API writers and take a SQLite-safe backup.
4. Restore and validate the complete application database on the destination.
5. Preserve identity state, issuer, subjects, signing keys, and client settings.
6. Update the proxy upstream and route the stable application hostname.
7. Verify login, private access, writes, streaming, and restart persistence.

Never use independent writable database copies as a cutover strategy. After destination writes, rollback requires reconciliation or an accepted loss of those writes. Browser drafts and cookies belong to their origin; an origin change can require sign-in and draft export.

## Verification

```sh
node --test deploy/vercel.test.mjs scripts/smoke-compose.test.mjs
docker build -f backend/Dockerfile -t waypoint-deployment-test .
DEPLOYMENT_TEST_IMAGE=waypoint-deployment-test node --test deploy/container.test.mjs
docker build -f backend/Dockerfile --target northflank -t waypoint-northflank-test .
NORTHFLANK_TEST_IMAGE=waypoint-northflank-test node --test deploy/northflank/container.test.mjs
FRONTEND_URL=https://app.example.com sh scripts/smoke-compose.sh
```

The image test uses disposable state without external networking and checks a non-default port, readiness, non-root command override, explicit setup, schema-only boot, and proxy bypass rejection. The smoke script checks public proxy access, readiness, origin rejection, guest-scope resolution, and final SSE completion. Also verify real Better Auth login and logout, user isolation, private writes, passkeys, signed logout delivery, incremental streaming, and restarts with disposable users. Never use production financial data as a fixture. The published `source_path` value `sample` is a content-only label; it implies no permissions.
