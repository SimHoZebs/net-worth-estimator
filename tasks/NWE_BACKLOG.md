# Net Worth Estimator — Task Backlog

**Updated:** 2026-11-29

This is the current planning index, not a live Notion sync or an implementation
status report. Authorization decisions follow [the authorization contract](../docs/authorization.md).
Completed, superseded, and rejected records are not retained here.

## Work packages

### Branding

- [BRD-01 — Research and select replacement product name](./BRD-01.md) (Backlog; awaiting a user naming and domain decision)
  - [Replacement product name research and recommendation](./BRD-01-candidates.md)
- [BRD-02 — Apply approved product identity across the application](./BRD-02.md) (Backlog; blocked by BRD-01)

### Integrations

- [INT-04 — Match email receipt evidence to existing transactions](./INT-04.md) (Backlog)

### Safe Spending

- [PAY-01 — Anchor Safe Spending on the paycheck ledger](./PAY-01.md) (Backlog; after the Safe Spending audit stack lands)
- [PAY-02 — Plan purchases against the paycheck ledger](./PAY-02.md) (Backlog; blocked by PAY-01)

### Quality & delivery

- [QA-02 — Add multi-user security and concurrency test coverage](./QA-02.md) (Backlog)

### Architecture validation

- [Financial independence branch simulation](./financial-independence-branch-simulation.md) (Backlog)

## To groom

- [BNPL analysis assertion flakes in shard 1/4](./to-groom/bnpl-analysis-flake.md)
- [Streamed Deterministic Projections](./to-groom/deterministic-projection-streaming.md)
- [API documentation: distinguish model entries, recipes, pins, and links](./to-groom/documentation-api-resource-contracts.md)
- [Product documentation: use the glossary's display names](./to-groom/documentation-terminology-ownership.md)
- [Financial independence: replace callbacks with a direct loop](./to-groom/financial-independence-monthly-loop.md)
- [Interest inference from recurring interest transactions](./to-groom/interest-rate-inference.md)
- [Loans debt-form visible-account assertion fails in shard 2/4](./to-groom/loans-debt-form-visible-account.md)
- [Model imports: decode the complete document before preview](./to-groom/model-import-boundary.md)
- [SimpleFIN: merge the Sync and Trigger implementations](./to-groom/simplefin-sync-guards.md)
