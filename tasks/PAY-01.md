# PAY-01 — Anchor Safe Spending on the paycheck ledger

**Status:** Backlog (design agreed 2026-12-02)
**Depends on:** the local Safe Spending audit stack (`audit/fixes`), which
renames the settings wire keys, serves effective selections from the server
and freezes the Safe Spending vocabulary. Rebase this plan's field names onto
that stack once it lands.
**Followed by:** [PAY-02](./PAY-02.md)

## Problem

Safe Spending groups money by a **spending cycle** built from the cycle reset
day. That window is shared by every card. The owner thinks in paychecks
instead:

1. The card statements a paycheck pays, plus the bills paid directly from cash
   during its period, must fit inside that paycheck.
2. The cash on hand must cover every bill paid directly from cash until the
   next paycheck arrives.

The spending cycle also causes the "Next cycle spending" figure, which carries
the whole current room forward as if no more money were spent. Planned
purchases (PAY-02) cannot answer "how much am I leaving myself with" until
both pages share one paycheck-anchored model.

## Model

A **paycheck** is a scheduled occurrence of a selected income schedule, using
the recorded amount once it is claimed. A **paycheck period** runs from that
paycheck through the day before the next paycheck. A **paycheck ledger** is
the ordered list of paycheck periods from the latest received paycheck through
the income horizon, which is 12 months today.

For each paycheck period:

- **Card statements paid**: each tracked card's statements whose payoff
  date maps to this paycheck (decision 1). A closed statement uses
  its billed balance. The open statement uses what has been spent so far.
  Later statements start at the scheduled card charges dated inside them
  (decision 2).
- **Direct bills**: occurrences of the selected cash bill schedules dated
  inside the period, with the paid, pending and unpaid status they have today.
- **Savings goal**: one per paycheck (decision 3).
- **Left**: paycheck − card statements paid − direct bills − savings goal.
  This is how much more the cards feeding this paycheck can take. It is signed:
  a negative left means those statements already overspend the paycheck.

The **cash check** is separate from left and is never added to it. It takes
cash now (the existing cash evidence) and subtracts the direct bills and card
payoffs dated before the next paycheck. The result is spare cash, or "Short by
X before a scheduled payment". The full dated cash timeline is kept and
reports its lowest point as today.

Each card shows which paycheck its open statement feeds. Between two cards'
closing days they can feed different paychecks. For example, card A closes on
Nov 17 and feeds the Dec 30 paycheck, while card B is still open until Nov 19
and feeds the Nov 30 paycheck.

## Reuse

| Existing piece | Fit |
| --- | --- |
| `forecastIncome` paycheck resolution and claim handling | Reused as is. It already resolves 12 months of paychecks with recorded actuals |
| `cardstatements` closes, billed balances and open-statement estimates | Reused. Only the statement → paycheck mapping changes (decision 1) |
| `buildObligations` and bill status | Reused. The window becomes the paycheck period |
| Cash evidence (`cashEvidence`, checkpoints, pending handling) | Reused as is |
| `cashFlow.checkpoint` timeline | Reused for the cash check and the lowest-point timeline |
| `cashLedger` views | Evolves. The cycle, prior and following views are replaced by one view per paycheck period |
| Cash cushion, carryover, `NextCycle*` and `FundingRoom` | Deleted. Left and spare cash replace them |
| Income reconciliation window (`incomeCycleStart`) | Evolves. Anchored on the latest received paycheck instead of the reset day |
| `SegmentedBar`, `BudgetMetric` and `BudgetAmount` in the frontend | Reused to show each paycheck as statements, bills, goal and left |
| Transactions drawer | Evolves. Groups recorded card spending by the paycheck each open statement feeds |

## Changes

- **Backend:** `SafeSpendingSummary` publishes `cash` (now, bills and payoffs
  before the next paycheck, spare or short), `paychecks[]` (date, amount,
  statements by card, direct bills, goal, left and status reasons) and the
  timeline low point. The cycle fields are removed: `cycleReset`, `cycleStart`,
  `cycleEnd`, `daysUntilReset`, `nextCycleEnd`, `incomeFunded`,
  `savingsAllowance`, `cashCushion`, `fundingRoom` and `nextCycle*`.
- **Settings:** `cycleStartDay` is removed from the type, the API, validation
  and Configure. The offline settings body in `deploy/migrate.sh` strips the
  stored field.
- **Frontend:** the Safe Spending card shows the cash check, then the next one
  or two paychecks with their left amount and breakdown bar. Configure loses
  the reset day.
- **Docs:** rewrite `docs/safe-spending.md` around the paycheck ledger with a
  new worked example, and update `docs/TERMS.md`.

## Non-goals

- Planned purchases. They move to the ledger in PAY-02.
- Guessing future everyday spending. Left is defined as what the cards can
  still take, so no estimate is needed.
- Changes to cash evidence, statement derivation or claim rules.

## Decisions

1. **Statement → paycheck mapping.** A statement is paid by the latest
   paycheck on or before its payoff date, because the money has to be there on
   payoff day. Today it is the first paycheck on or after that date, so a
   paycheck that lands a day early funds the next month.
2. **Scheduled charges on cards.** Scheduled card charges inside a future
   statement count as committed card amounts in left before they post.
3. **Savings goal unit.** The goal applies per paycheck and is renamed in
   Configure. This is identical for monthly pay.

## Acceptance

- The worked example in the new doc is pinned by a situation test in the same
  style as `TestSituationNovember17Example`.
- Left equals the paycheck minus its statements, bills and goal exactly, in
  cents, for every paycheck.
- The cash check is never added to left.
- Unknown paycheck, bill or statement amounts leave the dependent left
  unknown with a reason and never become zero.
- Cash evidence, statement and claim tests stay green without edits beyond
  the removed cycle fields.
- Configure has no reset day, and an existing stored document still loads
  after the offline body runs.

## Verification

`go test ./internal/safespending/... ./internal/api/...`, frontend unit tests
for the Safe Spending components, regenerated API types, a screenshot of the
card, and the `Tests` workflow. Changes to the settings document also follow
`deploy/MIGRATIONS.md`.
