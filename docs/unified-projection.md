# Unified projection architecture

One projection state exists per user. The tables below persist the assembled
result; every other input is a request-local default or a stored row the
projection reads but never rewrites.

## Canonical identity

The canonical state is identified by its frozen window, calendar timezone,
engine version, and evaluation fingerprints. The window freezes from the
requesting fallback start date; the end is start plus horizon years. Run
count and seed are request-local defaults, not canonical identity: the
default run count is 400 and a null seed requests fresh unseeded draws.

A request addresses the canonical state only when its settings match the
built window, timezone, engine version, and evaluation tables. Requests
that change any of them, supply their own model, or carry overrides
bypass stored rows and compute directly.

## Read and refresh rules

Readers serve stored rows only when the state is clean, the published
revision matches the revision, and the request's evaluation tables match
the built tables. Position and balances replay live actual-only history
and never touch projection state.

Any authoritative write advances the revision and sets a coarse dirty
flag. The next canonical request recomputes the full window and publishes
the assembled result atomically: one deterministic payload, projected
events, statistics, and evaluation outputs. There are no partial rebuilds.

## Dirty rules

Row writes that change financial inputs dirty the projection: creates,
updates, deletes, moves, balance-check writes, schedule starts and
endings, claims, accounts, and payment terms. A sync plan dirties only
when it carries a positive balance-check instant or a positive
posted/transaction instant on an upsert or conversion; observation and
void directives alone do not. New empty accounts and empty sync runs do
not dirty.

Evaluation writes, pinned evaluations, presets, account links, and
safe-spending settings do not dirty. No runtime or setup path converts an
older projection shape. The current engine version is `v4`; when the engine
version changes, reinitialization discards all derived projection artifacts
for the state (deterministic rows and events, Monte Carlo statistics, both
evaluation fingerprints, and evaluation outputs) in one transaction and
marks the state dirty. Canonical financial rows are untouched, and the next
canonical read rebuilds. Schema upgrades belong to the operator migration
body only.

## Persistence

The authoritative schema is `backend/internal/store/adapters/sqlite/schema.go`. The projection tables are:

| Table | Role |
| --- | --- |
| `projection_states` | One state per user: revision, published revision, coarse dirty flag, frozen window, engine version, last-built trial count and seed, and evaluation fingerprints. |
| `projection_results` | One assembled deterministic payload per state and revision, including the since-first-sync summary statistic computed at build time so stored reads serve it without replaying. |
| `projection_events` | Projected transaction events per state, revision, date, and sequence. Generated events do not enter the canonical transactions table. |
| `monte_carlo_statistics` | Per-date P10–P90 bands keyed by state, account (empty for portfolio), and date, with the historical flag decided by the sample accumulator. |
| `evaluation_outputs` | One user-scoped row per state, kind, and instance; deterministic and probabilistic payloads are stored as the domain's final wire JSON. |

Current balance, historical rows, and the projection baseline use
actual-only history: the latest applicable balance check plus later
recorded actuals, starting from zero when no balance check applies.
Modeled replay separately retains transaction ledgers, latest-realized
amounts, and annual-cap state. No generated balance checks are persisted.
Timeline rows carry projected balances; current position and balances
replay live history.

## Pipeline

The preprocessor expands recurrence rules into dated occurrences for the
window and classifies each rule through the amount registry. Deterministic
rules use fixed or calculated amounts. Stochastic rules use sampled
variable amounts. The projection engine applies occurrences and
constraints; amount calculation and application are separate phases.
Prepare calculates requested amounts from snapshots without touching
runtime state; Apply resolves them against constraints, applies the
realized amount, and records the outcome.

Monte Carlo stays opt-in per rule and per run. A model with nothing
volatile to sample simulates once and folds that path into every trial,
bit-identical to N identical trials. Seeded runs draw the same sequence;
unseeded runs draw fresh samples and follow the request context for
cancellation.

## Evaluations

Evaluation Reader runs synchronously through the shared evaluation
runtime; no separate worker or simulator registry is needed for shipped
checks. Readers take an evaluation timeline, a view of rows, transaction
events and the effective model, and depend only on that data, not on how
the timeline was built. A definition that declares `NeedsPath`
(financial independence) reads the projection path and Monte Carlo
sample directly. Every shipped evaluation needs a timeline; without
one it emits `projection-unavailable` and stays indeterminate.
Reached-date checks share an accumulator, and binary-outcome checks share
a success-ratio accumulator. The stored payload and freshly computed
payload use the same renderer so reads do not re-encode domain results.

## Read API

The projection read path serves deterministic reads through the projections
handler's `readDeterministic`, assembling them from the assembled stored
payload plus live history. The handler's `readStochastic` serves seeded
canonical stochastic reads from stored statistics plus live history when the
run count and seed match the last build; a seeded request with a different
run count or seed rebuilds and replaces the stored range. Non-canonical
requests — request model, overrides, as-of cut, or different settings —
compute directly. Position and balances replay live actual-only history and
never touch projection state. Route shapes stay unchanged.
