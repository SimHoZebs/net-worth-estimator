# Safe Spending

Safe Spending answers one question per total. The names below are the
registered vocabulary in [TERMS](TERMS.md#i-safe-spending); copy uses them
verbatim.

- The **budget with cash cushion** is the cycle budget funded by the **cycle
  funding paycheck** plus the **cash cushion**. The **income-funded budget**
  is the same cycle funded by that paycheck alone. The cushion rule is fixed:
  the budget with cash cushion equals the income-funded budget plus the cash
  cushion, floored so the budget never drops below the income-funded amount.
- **Short by** is the dated cash guard: the lowest projected cash before a
  scheduled payment. The dated cash timeline surfaces only as Short by; it is
  the only place a shortage appears, never the budgets.
- **Next cycle spending** is what the following paycheck supports: its own
  income plus **Cash carried forward**, the budget with cash cushion carried
  into the next cycle if nothing is spent this cycle.
- **Paid** and **still to pay** split the non-card **bills** through the
  **card payoff day**.

The card reads the saved plan through three ledgers that share one cash
ledger (`backend/internal/safespending/cash_ledger.go`). Each entry carries
the views that see it, so the forecast, the active cycle, the prior offset,
and the following cycle derive their figures by filtering tags instead of
replaying evidence twice. The cycle amounts include future income and are not
all cash today: only the cash cushion joins observed cash to the budget.

## Paycheck funding

The active cycle runs from its reset day through the day before the next
reset; its card spending closes in that window and is paid at the following
card payoff day. The cycle funding paycheck is the actual scheduled paycheck
on or after the cycle's payoff. Bills dated inside the cycle are funded by
that same paycheck (`computeCycleBudget` in
`backend/internal/safespending/cycle.go`). The following cycle is funded by
its own later paycheck (`computeFollowingBudget` in
`backend/internal/safespending/forecast.go`).

Corollary: the monthly savings goal is applied once to the after-goal amount
(`SavingsAllowance` in `cycle.go`). It moves money between the displayed
amounts without changing observed cash or any other total. The funding bar
reads the `cashCushion` field directly, so With cash cushion always equals
the income-funded boundary plus the cushion.

## Future cash timeline

The dated timeline debits every bill once at its date and every statement
reserve at its close, adds scheduled income, and reports the lowest projected
cash as Short by (`computeForecast` in `forecast.go`, `billCashDebit` in
`backend/internal/safespending/obligations.go`). Overdue bills are due
immediately; income on a date arrives before that date's planned payments but
never finances an earlier payment.

Corollaries, each pinned where it is computed:

- Income already represented in a funding ledger never raises the cushion a
  second time; settled cycle paychecks and active-cycle income already in
  cash are removed before earlier deficits apply (`cycle.go`).
- Earlier income can only offset an earlier deficit, and a positive earlier
  flow does not lift the cushion.
- An unpriced event leaves the dependent total unknown instead of inventing
  a zero: a pending bill without a priced hold debits unknown, and unknown
  receipts or unknown cash leave the cushion unknown (`forecast.go`
  checkpoint, `obligations.go` pending branch).

## Recorded activity

The Transactions drawer shows recorded activity for the active spending
cycle, from the cycle start through the cycle end capped at the full
`cashAsOf` UTC day. The server owns the window (`cycleStart`, `cycleEnd`,
`cashAsOf`) and the effective tracked cards, cash accounts, and bills, so the
drawer is a pure row filter (`safeSpendingActivity.ts`). Spending this cycle
combines non-transfer spending from the effective cards and cash accounts,
with refunds kept as credits, income omitted, and pending rows included. Cash
payments this cycle lists outgoing recorded transfers from the effective cash
accounts, each shown once. Scheduled bills and card payoff estimates stay in
the main explanation rather than appearing as activity rows. Rows use the
shared transaction indicators and open the shared transaction detail sheet.

## Dates

The spending cycle starts on the configured reset day and ends the day
before the next reset. Each card closes on its own statement closing day and
the payoff covers the statements that closed for it. The payment period runs
from the day after the previous payoff through the displayed payoff date. The
cycle funding paycheck is the actual scheduled paycheck on or after the
cycle's payoff, and the following cycle is funded by its own later paycheck.
Monthly days that do not exist fall on the last day of the month. All dates
use UTC.

```mermaid
timeline
  title November 17 cut
  section Active cycle
    Oct 20 : cycle starts
    Nov 17 : card A closes
    Nov 19 : card B closes : cycle ends
  section Payoff
    Nov 21 : rent due
    Nov 30 : payoff date : funding paycheck
  section Following cycle
    Nov 20 : next cycle starts
    Dec 19 : next cycle ends
    Dec 30 : next payoff : next paycheck
```

The payment period for the November 17 cut is Oct 31 through Nov 30. The
following cycle Nov 20 through Dec 19 is funded by the Dec 30 paycheck.

## Evidence

One movement counts once. The evidence rules live in [TERMS](TERMS.md)
(transaction, schedule, claim, occurrence, statement) and
[pending-settlement](pending-settlement.md) (pending versus posted,
supersession, provisional dates). Corollaries, each pinned where it is
computed:

- Statements are derived from each card's closing-day cadence plus recorded
  bank evidence, as owned by the cardstatements package, so no billed balance
  close date or due date is recorded by hand.
- A posted settlement that happens inside the current payment window bars
  its exact occurrence even when that occurrence came due earlier, so the
  bar never resurfaces a paid bill; an unlinked older occurrence stays
  outside the forecast (`buildObligations` in `obligations.go`).
- A pending transaction may claim an occurrence without sharing its route;
  only a hold on the same cash movement stands in for the bill in the
  forecast, and the cash baseline independently checks whether it covers
  that hold (`billEvidence`, `billCashDebit`).
- Without an exact happening claim the occurrence stays expected, priced
  and deducted once; a balance observation on its date is not settlement
  evidence either way.
- Recorded facts cannot borrow a later balance observation, and a newer
  unknown fact supersedes earlier amount evidence (`amounts` in
  `obligations.go`).

## Reviewing card payments

In the payment transaction the Suggestions can identify an open statement
once the destination card is known. An exact match to the remaining balance
is strong evidence for the suggestion, not proof or automatic confirmation.
The owner applies the payment in full or in part, and a smaller payment can
still be applied without marking the statement paid in full. A missing
statement does not turn a known card payment into a purchase, and identifying
a payment and applying it to a statement stay separate decisions.

## Settings

The saved settings document carries `cycleStartDay` for the spending reset
defaulting to 20, `cardPayoffDay` for the card payoff day defaulting to 30,
and `savingsTarget` for the monthly savings goal in dollars defaulting to 0.
`cardAccountIds` names the tracked cards, where null tracks every declared
credit card and an empty list tracks none. `cashAccountIds` names the cash
accounts: null falls back to the first enabled cash account and then the
first cash account when no stored id survives, while an explicit empty list
selects no cash account and the card explains it cannot compute without one.
`incomeScheduleIds` names the paycheck schedules that fund the cycles and
`billScheduleIds` names the bill schedules, where an explicit empty list
likewise selects no bills. Stored documents convert through the offline body
in `deploy/migrate.sh` (see `deploy/MIGRATIONS.md`); no settings are created
for a user without a saved document. Deleting a manual account removes it
from the stored card and cash lists in the same transaction while unrelated
settings and the null versus empty card distinction are preserved.

## November 17 example

The worked example lives in `TestSituationNovember17Example` in
`backend/internal/safespending/situations_test.go`, with the funding and
next-cycle separation pinned by `TestNovemberCashFundingAndNextCycleAreSeparate`
in `forecast_test.go`. Read the arithmetic there, not here, so the doc
cannot drift from the pins.
