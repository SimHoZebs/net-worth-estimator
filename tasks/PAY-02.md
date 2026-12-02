# PAY-02 — Plan purchases against the paycheck ledger

**Status:** Backlog (design agreed 2026-12-02)
**Depends on:** [PAY-01](./PAY-01.md)

## Problem

The planned purchase scheduler runs on the long-horizon projection. It accepts
a purchase on the first date where it causes no funding gap through the
horizon, so a $700 purchase that leaves $100 for the rest of the month still
counts as safe. The page lists dates and never shows what remains.

## Model

A planned purchase is a draw on the paycheck ledger from PAY-01.

- **On a card:** it joins that card's statement for its date and reduces the
  left of the paycheck that pays that statement.
- **From cash:** it must pass the cash check alongside the direct bills due
  before the next paycheck. Later, it can draw on a paycheck's left.
- **Funding mode:**
  - **Buy from one paycheck** (default): placed on the first eligible date, on
    or after its earliest date, where the affected paycheck's left stays at or
    above zero and the cash timeline does not go short.
  - **Save over time** (optional): the owner sets an amount per paycheck.
    Set-asides reduce each paycheck's left from the earliest date until the
    cost is covered, and the plan shows when that happens. Set-asides are the
    only thing that carries forward.
- **Queue:** priority order, greedy placement and a blocked item holding the
  queue all stay as they are.
- **Beyond the ledger:** a purchase that does not fit within the ledger horizon
  has no date. The page says so and points to what-if or financial
  independence for long-term affordability.

## Reuse

| Existing piece | Fit |
| --- | --- |
| `plannedPurchases` rows, CRUD API, reorder, the browser extension, import and export | Reused. One added field for the per-paycheck set-aside, plus a one-time operator script if a column is added |
| PAY-01 paycheck ledger and cash check | Placement and display read from it. The ledger runs with the purchase draws applied |
| `PlannedPurchaseEditor`, `PurchaseRow`, `PurchaseInspector` and priority arrows | Reused. The editor gains a live preview and the funding mode |
| Safe Spending `SegmentedBar` paycheck card | Reused as the page's paycheck card, with purchase segments |
| Projection `plannedPurchases` evaluation (`evaluation_purchases.go`, the registry entry, `purchaseEvaluation.ts` and the evaluation table) | Deleted |

## Changes

- **Backend:** the paycheck ledger accepts a purchase queue and returns each
  purchase's paycheck, date or reason, and set-aside progress. A preview
  request applies a draft purchase without saving it.
- **Page:** a list of paycheck cards. Each card has the headline "Left" after
  the purchases it pays and a bar of statements, bills, goal, purchases and
  left, with the purchase rows below. Unplaced purchases go in a final section
  with a reason, such as "Needs $2,300 more. Saving $400 per paycheck reaches
  it Mar 30". Priority stays as a compact reorder list.
- **Editor preview:** "The Dec 30 paycheck would have $100 left" updates as
  the cost, account, earliest date or funding mode change.
- **Safe Spending card:** a "Planned purchases" segment covers draws on the
  paychecks it shows.
- **Bought it:** an action removes a purchase once it is made, so it is not
  counted again next to the real card charge.
- **Docs:** rewrite `docs/purchase-queue.md`, and update
  `docs/safe-spending.md` and `docs/TERMS.md`.

## Non-goals

- Matching a bought purchase to its transaction automatically (possible later).
- Sampled scenarios or long-horizon dates.

## Acceptance

- A purchase that would leave a paycheck's left below zero moves to the next
  paycheck. A purchase that leaves a small positive left is placed, and the
  page shows that amount.
- A cash purchase never makes the cash check or the timeline short.
- Set-asides carry forward exactly, and the plan shows the covering paycheck.
- The Safe Spending card and the purchases page show identical left amounts
  for the same paycheck.
- No code path in the projection engine references planned purchases.

## Verification

`go test` for the safespending and API packages, frontend unit tests for the
planner, the `Tests` workflow, and one WebM recording each for adding a
purchase with its preview and for marking it bought. Dispatch `End-to-end
tests` if the stored row gains a column.
