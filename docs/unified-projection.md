# Unified Projection Architecture

This document owns the current architecture. It maps the six diagram blocks to code and lists the defaults that govern projection storage and reads.

Rendered visuals live in `docs/diagrams/` (`.mmd` sources plus Pele-generated `.svg`):

- `architecture-overview` maps the six blocks end to end.
- `data-ingestion` is the provider plus transaction ERD.
- `unified-data-model` is the full domain ERD.
- `recurrence-workflow` is the rule classification flow.
- `incremental-slices` is the state plus slice plus output ERD.
- `slice-lifecycle` is the dirty, rebuild, and publish flow.
- `evaluation-plugins` is the reader plus simulator flow.
- `unified-read-api` is the ProjectionReader decision flow.

## Runtime defaults and engine version

- Source enum is `user`, `banksync`, `projected`. Lowercase. Single spelling. `user` plus `banksync` are facts. `projected` is engine output. Provider identity lives in sync keys plus the checkpoint provider column, never in the source value.
- The default range uses 400 scenarios. The first saved range publication freezes the request's seed and the configured scenario count. Older state with an unused 1,000-scenario default can adopt 400 when the browser first requests it. Saved ranges with a frozen seed retain their configured count. `TECHNICAL_OVERVIEW.md` points here for the default.
- Calendar timezone default is `UTC`. The runtime projection engine version is `v2`. This document owns the timezone and runtime engine-version values.
- The SQLite `projection_states.engine_version` column still defaults to `v1`. That storage fallback is not the runtime version: Go creates states with `v2` explicitly. When a saved state carries an older version such as `v1`, the builder reinitializes it to `v2`, increments the revision, and marks the projection start dirty. Slices built under the old version no longer match the current revision, so the reader rebuilds them before serving saved results.
- One `default` projection state exists per user. Projection start freezes on first build from the requesting fallback date. Horizon end is start plus horizon years. Trial count and frozen seed are canonical: requests with different settings, run counts, or seeds bypass the stored rows and compute directly.
- Slices partition the canonical window into calendar years. Slice identity is stable: state plus start date.
- Revision increments on each dirty write. Built rows carry the revision they were built at. Slices are valid when their built revision equals the state revision. The dirty date scopes the rewrite: prefix slices adopt onto the new revision, suffix slices rebuild.
- Actual rows carry null `projection_slice_id`. Projected rows carry non null `projection_slice_id` plus the public event as JSON.
- Current balance, historical projection rows, and the projection balance baseline use actual-only history: the latest applicable checkpoint plus later recorded actuals, starting from zero when no checkpoint applies. Modeled replay separately retains transaction ledgers, latest-realized amounts, and annual-cap state.
- All seven evaluations persist in one user-scoped `evaluation_outputs` table per state and kind. The deterministic and probabilistic payload columns hold the domain's final wire JSON verbatim, so a read serves the bytes the evaluator emitted without a typed round trip. Empty evaluation tables need no rows. Existing databases with seven retired typed tables are converted by the shared candidate-copy body in `deploy/migrate.sh`; the standalone primitive in `deploy/one-time/evaluation-outputs` remains available for explicit stopped-API recovery, and the server never converts on setup or import.
- Trial checkpoints never persist. Only baseline checkpoints plus per-date net worth statistics persist. History bands are applied live; statistics cover projected dates only.
- Evaluation and pinned-evaluation writes do not dirty the projection. The reader serves their outputs from stored rows plus live tables. New empty accounts skip dirty marking.
- Sync plans dirty from their earliest checkpoint or directive date inside the store, so direct `ApplySyncPlan` callers invalidate exactly like the ingest orchestrator.
- Every projection request computes the full window directly on a miss. Compute is full-window; persistence is suffix-only. A kernel resume that simulates only the suffix can land later without changing the read contract.
- Unseeded stochastic requests always compute fresh draws. Only seeded canonical requests use stored statistics.

## 1. Data Ingestion

The provider and transaction ERD is in [`diagrams/data-ingestion.mmd`](diagrams/data-ingestion.mmd).

Providers are SimpleFIN plus CSV plus Bank plus Manual Entry. Plaid plus MX stay out of scope. The store owns the single dirty mark in ApplySyncPlan; the ingest orchestrator inherits invalidation through it identically for every provider. The orchestrator owns fetch plus provision plus apply plus last-sync stamping. Each adapter translates its native feed to checkpoints plus bank directives. Manual Entry writes rows directly. Gmail receipt discovery stays as is and does not enter this path.

## 2. Unified Data Model

The full domain ERD is in [`diagrams/unified-data-model.mmd`](diagrams/unified-data-model.mmd).

Notes:

- TRANSACTION uses source plus destination keys. One null means inflow or outflow. Both present means transfer.
- Source decides fact versus output. Lifecycle state decides pending versus void versus settled.
- CHECKPOINT rows are facts and authoritatively SET their account balance at the exact observed instant. Current balance adds only later recorded actuals. Source remains provenance and idempotency metadata. No generated checkpoints persist: timeline rows already carry projected balances, and position plus balances apply live history.
- MONTE_CARLO_STATISTIC stores portfolio net worth bands per date with an empty account id. Per-account bands arrive when the sampler tracks them. Percentile columns are p10, p25, p50, p75, and p90.
- Generated TRANSACTION rows live in transactions with source `projected` and the public event as JSON. Every model, sync, and analysis read filters them out by null slice. Row writes never set a slice.
- Evaluations, payment terms, planned purchases, and presets persist in their own tables and enter the build as usual. Evaluation outputs persist per state and kind in the single `evaluation_outputs` table with verbatim wire JSON payloads.

## 3. Shared Projection Pipeline

The rule classification flow is in [`diagrams/recurrence-workflow.mmd`](diagrams/recurrence-workflow.mmd).

Recurrence Preprocessor owns schedule and sampling decisions: it expands rules into dated occurrences for the window and classifies each rule through the amount registry. Deterministic rules use fixed or calculated amounts. Stochastic rules use sampled variable amounts. The Baseline Projection Engine runs the deterministic path; both Monte Carlo paths run trials with the frozen seed. All paths write TRANSACTION rows with source `projected`. No generated checkpoints persist: timeline rows carry projected balances, and position plus balances apply live history. Unified Projection Reader serves all three.

Amount calculation and simulation are separate phases inside the engine. Prepare calculates one requested amount per occurrence from snapshots without touching runtime state. Apply resolves that request against constraints, applies the realized amount, and records the outcome. Impossible states (missing accounts, overdrafts, headroom and cap limits, investment losses, historical actuals) are handled entirely in Apply through the shared Resolve functions. The Monte Carlo Runner stays opt-in per rule and per run: a model with nothing volatile to sample simulates once and folds that path into every trial, bit-identical to N identical trials.

History has two explicit outputs from the same chronological engine. Actual-only replay supplies current balance, historical rows, and projection starting balances. Modeled replay supplies latest-realized and annual-cap ledgers only. Historical rows therefore converge to `Summary.CurrentNetWorth`; future simulation continues from that baseline and keeps normal schedule expansion.

## 4. Incremental Slices with Single Date

The state, slice, and output ERD is in [`diagrams/incremental-slices.mmd`](diagrams/incremental-slices.mmd). The dirty, rebuild, and publish flow is in [`diagrams/slice-lifecycle.mmd`](diagrams/slice-lifecycle.mmd).

Rules:

- Each write sets Unix `dirty_from` and bumps revision. Zero means clean. Creates use the new row's instant, checkpoints use their instant, sync plans use their earliest date. Updates, deletes, moves, conversions, claims, accounts, and payment terms dirty from projection start: no read precedes the mark, so an early date is never missed.
- Evaluation writes, pins, presets, links, and safe-spending settings do not dirty. New empty accounts and empty sync runs do not dirty either.
- Find first invalid slice means the first slice with `to_at` at or after `dirty_from`.
- Recompute suffix means delete suffix rows, rewrite the suffix manifest, persist the suffix, adopt the prefix, refresh evaluation outputs, and publish. Prefix inputs are identical by definition of the dirty date, so adoption is exact.
- Readers serve only when the state is clean, slices cover the window at the current revision, evaluation tables match the built tables, and stored outputs are current.
- Reads use `published_revision` only. Concurrent identical builds share one in-flight build per user.
- Runtime and setup never convert an incompatible database. Unsupported shapes require an explicit operator upgrade or a fresh setup; no legacy alias reads old storage.

## 5. Evaluation Plugins

Evaluation Reader runs synchronously through the shared evaluation runtime (no worker). One ordered slice of concrete definitions holds every shipped check; a definition's `Simulator` flag alone grants simulation permission. Deterministic readers see a source-agnostic `EvaluationTimeline` (`Rows`, `TransactionEvents`, `EffectiveModel`, `StartDate`, `EndDate`): projected (`TimelineProjected`) or historical (`TimelineHistorical`) is carried as data, not branching logic. Every shipped evaluation requires that timeline; without one it emits `projection-unavailable` and stays indeterminate. Reached-date checks share one accumulator, and the two binary-outcome checks share one success-ratio accumulator. The shared result renderer keeps stored and computed responses bit-for-bit identical. Evaluation Simulator runs branch simulations on demand. What-if uses Isolated what-if inputs against a copy of the pipeline. What-if never mutates stored rows. Promote applies the set as row writes. Discard drops the copy.

## 6. Unified Read API

ProjectionReader serves deterministic reads from stored rows plus live history. It serves seeded canonical stochastic reads from stored statistics plus live history. Non-canonical requests (request model, overrides, as-of cut, different settings, run count, or seed) compute directly through the existing kernels. Position plus balances keep their live actual-only history application and never touch slices; their default current cut is today's UTC date. Historical timeline rows and projection current summary share the actual-only baseline, while modeled transaction ledgers preserve cap and provider state. Route shapes stay unchanged; the reader owns every projection response behind them.
