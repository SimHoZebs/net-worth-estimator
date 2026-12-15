# Net Worth Estimator Backend

Go API and SQLite persistence for financial records, account maintenance, current position, evidence Analysis, and SimpleFIN protocol v2 synchronization. Deterministic and stochastic projections add future outcomes and configured evaluations. Financial records remain available independently of future simulation. `PRODUCT_INTENT.md` describes the product independently.

## Parts

| Part | Start here |
| --- | --- |
| Backend API and frontend | [deploy](deploy/README.md) |
| Better Auth identity | [auth](auth/README.md) |
| Purchase capture extension | [extension](extension/README.md) |
| ML judgment service | [ml](ml/README.md) |
| Local development | [dev](dev/README.md) |

Deep references for design and policy detail: [technical overview](TECHNICAL_OVERVIEW.md) and [testing](TESTING.md), plus the complete `docs/` index:

- **System and data:** [terminology](docs/TERMS.md), [shared database](docs/shared-database.md), [unified projection](docs/unified-projection.md), [pending settlement](docs/pending-settlement.md)
- **Identity and access:** [authentication](docs/authentication.md), [authorization](docs/authorization.md)
- **Financial features:** [account displays](docs/account-displays.md), [financial profile](docs/financial-profile.md), [purchase queue](docs/purchase-queue.md), [receipts](docs/receipts.md), [safe spending](docs/safe-spending.md), [spending review](docs/spending-review.md)
- **Analysis, classification, and learning:** [analyses](docs/analyses.md), [categories](docs/categories.md), [payment patterns](docs/payment-patterns.md), [rent platform evidence](docs/rent-platform-evidence.md), [eval datasets](docs/eval-datasets.md), [judgment providers](docs/judgment-providers.md), [training harness](docs/training-harness.md)
- **Interface:** [UI/UX principles](docs/UI_UX_PRINCIPLES.md), [ui components](docs/ui-components.md), [business logos](docs/business-logos.md), [error feedback](docs/error-feedback.md)
- **Operations and testing:** [release gates](docs/release-gates.md), [integration edge gates](docs/integration-edge-gates.md), [e2e gate](docs/e2e-gate.md)

## Develop

Run `scripts/dev setup --from /absolute/path/backup.db` once, then the dedicated dev Compose stack:

```bash
docker compose --env-file .env.dev -f docker-compose.dev.yml up -d --build --wait
docker compose --env-file .env.dev -f docker-compose.dev.yml down
```

Use **http://localhost:5178**, or the HTTPS URL printed by setup for tailnet access. Data operations, tailnet setup, and state recovery are in the dev runbook.

## Deploy

The split deployment builds a Go API image and an Nginx frontend image. The frontend proxies `/v1` to the API under one public origin. The runtime and reverse-proxy contracts, provider guides, and migration steps are in the deployment runbook.

Better Auth on Bun authenticates users in dev and production. The Go API verifies OIDC and embeds Casbin for application-owned authorization. Setup is in the auth runbook.

## Persistence

One application SQLite file holds each user's financial data, including the guest's data, and application sessions. Every financial table is user-scoped, and the verified issuer and subject identify its owner. There is no HTTP reset route. The server never reads seed directories and never creates or repairs the schema; database setup is a deployment step handled by `setupdb`. SimpleFIN sync rows are not garbage-collected; keep mappings valid or purge the source rows deliberately with `backend/scripts/purge-simplefin-sync.sql`.

## Testing

Use `./scripts/test` as the single entry point. Layers, gates, and prerequisites are in the testing guide.
