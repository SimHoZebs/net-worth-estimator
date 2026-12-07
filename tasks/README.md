# Task backlog

History and grooming notes in this directory are non-normative. The current
contracts live in the [component guides](../README.md), `TESTING.md`,
`PRODUCT_INTENT.md`, `deploy/MIGRATIONS.md`, and `deploy/README.md`.

Completed, superseded, and rejected records are removed rather than kept as
migration guidance. The remaining records are listed in `NWE_BACKLOG.md`.
Individual work packages are the `<ID>.md` files in this directory, and
grooming notes live under `to-groom/`. Task descriptions are a dated planning
snapshot, not live Notion sync; check the repository and Notion before starting
work. Respect `Depends on` relationships and open-issue labels.

`BRD-01-candidates.md` records research that awaits a user naming decision.
Keep it until BRD-02 is approved.

Do not start deferred source-transaction edits, a custom event broker, or an
unbenchmarked invalidation rewrite. The cache decision is already recorded in
[the projection design](../docs/projection.md#reuse-a-saved-result).
