# Unified projection architecture

This document describes the current projection storage and read path. A dedicated 2026-11-29 benchmark compared assembled reads with full recomputation at 100, 1,000, and 10,000 transactions on an i3-10100 with a real SQLite database. Warm assembled reads were 1.2x faster at 100 transactions and 2.3–2.8x faster at 1,000–10,000 transactions. A small write then rebuilding the whole window cost the same as cold full computation (about 115 ms versus 112 ms at 10,000 transactions), so yearly slices and suffix persistence saved no measurable write time. The decision was to keep the persisted assembled result and remove the slice machinery. There is no slice partition, suffix rebuild, or prefix adoption in the current design.

Rendered visuals live in `docs/diagrams/` as Mermaid sources and generated SVGs. Only diagrams that match this document are kept.

## Runtime defaults and engine version

- Source enum is `user`, `banksync`, and `projected`. `user` and `banksync` are facts; `projected` identifies engine output. Provider identity lives in sync keys and checkpoint provider columns, never in the source value.
- The runtime projection engine version is `v2`. New states are created with `v2`; the SQLite column default remains `v1` for operator compatibility and is not the runtime version.
- Calendar timezone defaults to `UTC`. The default stochastic run count is 400. A frozen seed marks a deliberately configured range and is never replaced by default synchronization.
- One projection state exists per user. The projection window is frozen from the requesting fallback start date; the end is start plus horizon years. Trial count, frozen seed, and evaluation fingerprints are canonical. Requests that change them bypass stored rows and compute directly.
- Current balance, historical rows, and the projection baseline use actual-only history: the latest applicable checkpoint plus later recorded actuals, starting from zero when no checkpoint applies. Modeled replay separately retains transaction ledgers, latest-realized amounts, and annual-cap state.
- No generated checkpoints are persisted. Timeline rows carry projected balances; current position and balances replay live history.

## Persistence

The authoritative schema is `backend/internal/store/adapters/sqlite/schema.go`. The projection tables are:

| Table | Role |
| --- | --- |
| `projection_states` | One state per user: revision, published revision, coarse dirty flag, frozen window, engine version, trial count, seed, and evaluation fingerprints. |
| `projection_results` | One assembled deterministic payload per state and revision. |
| `projection_events` | Projected transaction events per state, revision, date, and sequence. Generated events do not enter the canonical transactions table. |
| `monte_carlo_statistics` | Per-date P10–P90 bands keyed by state, account (empty for portfolio), and date. |
| `evaluation_outputs` | One user-scoped row per state, kind, and instance; deterministic and probabilistic payloads are stored as the domain's final wire JSON. |

Every authoritative write increments the projection revision and sets the coarse dirty flag. There is no dirty date and no per-slice built revision. The next canonical request recomputes the whole window and publishes the assembled result atomically. Readers serve stored rows only when the state is clean, the published revision matches, and the request's evaluation tables match the built tables. A concurrent identical build is shared per user.

Evaluation and pinned-evaluation writes do not dirty the projection. New empty accounts and empty sync runs do not dirty either. A sync plan dirties only when it carries a positive checkpoint instant or a positive posted/transaction instant on an upsert or conversion; observation and void directives alone do not. No runtime or setup path converts an older projection shape. An incompatible database is reset during a stopped-API maintenance window under [the reset SOP](../deploy/MIGRATIONS.md); no offline conversion body exists.

## Pipeline

The preprocessor expands recurrence rules into dated occurrences for the window and classifies each rule through the amount registry. Deterministic rules use fixed or calculated amounts. Stochastic rules use sampled variable amounts. The projection engine applies occurrences and constraints; amount calculation and application are separate phases. Prepare calculates requested amounts from snapshots without touching runtime state; Apply resolves them against constraints, applies the realized amount, and records the outcome.

Monte Carlo stays opt-in per rule and per run. A model with nothing volatile to sample simulates once and folds that path into every trial, bit-identical to N identical trials. Seeded runs draw the same sequence; unseeded runs draw fresh samples and follow the request context for cancellation.

## Evaluations

Evaluation Reader runs synchronously through the shared evaluation runtime; no separate worker or simulator registry is needed for shipped checks. Reader and simulator share one timeline type, and projection-derived versus historical timelines are carried as data. Every shipped evaluation needs a timeline; without one it emits `projection-unavailable` and stays indeterminate. Reached-date checks share an accumulator, and binary-outcome checks share a success-ratio accumulator. The stored payload and freshly computed payload use the same renderer so reads do not re-encode domain results.

What-if uses isolated inputs against a copy of the pipeline. It never mutates stored rows. Promote applies the set as row writes; discard drops the copy.

## Read API

`ProjectionReader` serves deterministic reads from the assembled stored payload plus live history. It serves seeded canonical stochastic reads from stored statistics plus live history. Non-canonical requests — request model, overrides, as-of cut, different settings, run count, or seed — compute directly. Position and balances replay live actual-only history and never touch projection state. Route shapes stay unchanged.

The `Projection-Source` header is `computed` or `shared`. It describes execution origin, not success, and does not indicate whether rows came from storage.
