# Planned purchase queue

Planned purchases are standalone canonical rows in `plannedPurchases`, separate
from transactions and recurrence rules. They use their own CRUD API, the shared ID
namespace, and the direct row-save workflow. Priority is nonnegative. Lower
numbers come first. Model order breaks ties.

## Authoring

Open **Planned purchases** from the navigation menu. Add a name, fixed positive cost, funding
account, and earliest purchase date. Use the arrow buttons to change priority.
Forms save each edit directly. Removals and priority changes persist immediately.
Failed saves retain form fields for retry. A multi-row priority change can persist
partially, so the queue reloads authoritative state after each attempt.

A purchase has a funding account, fixed positive cost, and earliest date. It has
no transaction timestamps, amount resolver, recurrence, or occurrence claim.
Amounts cannot reference purchase IDs. This prevents
established payments from depending on optional purchases.

### Funding mode

A purchase is bought from one paycheck or saved over time.

- **Buy from one paycheck** (default; `setAsidePerPaycheck` null). The buy date
  `d` is on or after `max(earliestDate, cashAsOf)`. The first eligible candidate
  whose effects fit is placed (see below).
- **Save over time** (`setAsidePerPaycheck` `S`, finite, `0 < S <= cost`). Each
  paycheck sets aside `min(S, remaining cost)`, reducing its left, starting with
  the first ledger paycheck dated on or after `max(earliestDate, cashAsOf)`.
  A paycheck that cannot spare the full set-aside contributes nothing (no
  partial set-aside); `set-aside-too-large` applies only when no paycheck can
  spare S. The dated timeline must stay at or above 0 separately. When
  set-asides cover the cost, the buy date is that paycheck's date. `S` is
  "per paycheck";
  set-asides are the only thing that carries forward.

### Browser capture

The [purchase-capture extension](../extension/README.md) signs in as an external
device client. It saves a reviewed name, fixed USD cost, funding account and
earliest date through `POST /v1/planned-purchases`, the same API as the app.
`setAsidePerPaycheck` is optional on create. Funding choices and queue priority
come from the financial-model read. Source details remain local to the extension.

## API

- `GET /v1/planned-purchases` reads the queue and model revision.
- `POST /v1/planned-purchases` creates a purchase. Omitted priority appends it.
- `PATCH /v1/planned-purchases/{id}` replaces purchase values (full replace). Omitted `priority` preserves it; an omitted `setAsidePerPaycheck` clears it to null (buy from one paycheck), as does explicit `null`.
- `DELETE /v1/planned-purchases/{id}` removes a purchase.
- `POST /v1/planned-purchases/reorder` moves `{ id, beforeId }`. Empty `beforeId` appends.

Create and update return `value/issues/saved/revision`. Delete and reorder
return the revision. All writes use the normal validation, resource guard,
permissions and read-only protection. Duplicate IDs return `409`.

`types.PlannedPurchase` carries `setAsidePerPaycheck *float64`
(`json:"setAsidePerPaycheck"`, nullable): null, or finite with `0 < S <= cost`.
The field persists in the nullable `set_aside_per_paycheck REAL` column in
`planned_purchases`, round-trips through import/export and the canonical JSON,
and is optional on create (including the browser extension's POST).

### Preview

`POST /v1/safe-spending-summary/preview` with body
`{ purchase: <PlannedPurchase body with optional id> }` returns the full Safe
Spending summary computed as if that purchase were saved. It replaces the row
with the same id, or is appended at the end of the queue when the id is new or
absent. Same auth, guards and permissions as the Safe Spending summary read. It
is read-only and never writes.

## Paycheck placement

The Safe Spending summary applies the queue to the paycheck ledger. See
[safe-spending](safe-spending.md).

**Queue.** Enabled purchases with a visible funding account, in priority order
with model order breaking ties, placed greedily. A purchase that cannot be
placed blocks the rest of the queue: later ones are unplaced with reason
**Blocked by a higher priority purchase**. The ledger is computed with all
accepted draws applied. Disabled purchases are `excluded`.

**Buy from one paycheck** (default; `setAsidePerPaycheck` null). The buy date
`d` is on or after `max(earliestDate, cashAsOf)`.

- **Tracked card funding:** the purchase joins the statement whose window
  contains `d` and draws its cost from the paycheck that pays that statement.
  Try candidate dates in order: `max(earliestDate, cashAsOf)`, then the first
  day of each later statement window for that card. Accept the first where that
  paycheck's left stays at or above 0 after the draw, and the dated cash timeline
  never goes below 0 with the cost added to that statement's payoff.
- **Effective cash account funding:** the cost debits cash on `d` and draws from
  the paycheck period containing `d`. Candidate dates are
  `max(earliestDate, cashAsOf)`, then each later paycheck date. Accept the first
  where that period's left stays at or above 0 and the timeline stays at or
  above 0 from `d` onward.
- **Any other funding account** (an untracked card, a non-selected cash account,
  or a non-cash account): the purchase is unplaced with reason **Funding account
  isn't in Safe Spending**. That does not block the queue; it is simply outside
  this read.

**Unknown inputs.** If a candidate paycheck's left or the timeline is unknown,
the purchase is unplaced with reason **Unavailable** (and it blocks the queue).
Unknown never becomes zero. A card purchase on a tracked card whose statement
closing day is unknown is unplaced with reason `unknown`, never placed with
invented funding; no statement window is fabricated for that card.

**Past the ledger horizon.** Unplaced with reason **Doesn't fit in the next 12
months**. No invented date.

**Cash already short.** When no candidate is accepted and at least one failed
only because the dated cash timeline is already below 0 before adding the
purchase (base plus already accepted draws), the reason is **Cash is already
short before a scheduled payment** (`cash-short`), not `beyond-ledger`. It
blocks the queue.

**Save over time** (`setAsidePerPaycheck` `S > 0`, `S <= cost`). Starting with
the first ledger paycheck dated on or after `max(earliestDate, cashAsOf)`, each
paycheck sets aside `min(S, remaining cost)`, which reduces its left. A
paycheck that cannot spare the full set-aside contributes nothing (no partial
set-aside); the plan continues with later paychecks. Only when no paycheck
from the start through the horizon can spare S is the purchase unplaced with
reason **Set-aside is larger than a paycheck can spare** (`set-aside-too-large`,
blocking). When the set-asides cover the cost, the buy date is that paycheck's
date. The purchase then debits cash on that date (cash funding) or joins that
date's statement (card funding) for the timeline only. Left is not charged
again, because the set-asides already paid for it. The timeline must stay at or
above 0. If coverage is not reached within the ledger, the purchase is unplaced
with reason **Doesn't fit in the next 12 months**, and the summary reports the
amount saved by the horizon (`savedByHorizon`).

### Contract

On each `paychecks[]` entry, `purchases: [{ purchaseId, amount, kind }]` where
`kind` is `"buy"` or `"set-aside"`, and `purchasesTotal`. `left` includes the
purchase draws:

```
left = amount - statements - bills - goal - purchasesTotal
```

At the top level, `plannedPurchases` in queue order:
`{ purchaseId, status, buyDate, paycheckDate, savedByHorizon, reason }` where
`status` is `"placed"` (buy from one paycheck), `"saving"` (save over time,
covered), `"unplaced"`, or `"excluded"` (disabled); `buyDate *string`;
`paycheckDate *string` (the paycheck charged, or the covering paycheck for
save over time); `savedByHorizon *float64`; `reason *string` (null unless
unplaced). `funding-account-outside-safe-spending`, `unknown`, `blocked`,
`beyond-ledger`, `set-aside-too-large`, `cash-short` are the reason codes. `cash-short` = no candidate accepted and at least one failed only because the dated timeline was already below 0 without the purchase.

Not placed means no invented date. Unknown never becomes zero.

## Persistence

`planned_purchases` stores standalone rows under their owning user. Its funding
account foreign key uses that same user scope. The nullable
`set_aside_per_paycheck REAL` column carries the per-paycheck set-aside. Import,
clear, private refresh, and approved guest publication include these rows.
Canonical JSON exports preserve purchases. Planned purchases remain model data
but play no part in projection.

Version upgrades use a separate one-time operator script. Follow
[deploy/MIGRATIONS.md](../deploy/MIGRATIONS.md). The shared
`deploy/migrate.sh` body adds `set_aside_per_paycheck` additively and deletes
stored `evaluations` rows with type `plannedPurchases` (pinned rows cascade).
Neither the server nor `setupdb` invokes conversion. See the
[planned purchases upgrade script](../backend/scripts/one-time/planned-purchases/README.md).

## Retired projection evaluation

The `plannedPurchases` projection evaluation is retired. There is no
`plannedPurchases` entry in the evaluation registry, no `plannedPurchases`
evaluation table, no `PurchaseSchedule` result, and no code path in the
projection engine references planned purchases. `domain.HasFundingGapFrom`
remains for established-payment funding-gap assessment. Planned purchases do
not alter baseline balances, transactions, totals, scenario bands, or
financial-independence results.
