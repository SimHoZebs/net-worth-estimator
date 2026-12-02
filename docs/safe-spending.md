# Safe Spending

Safe Spending answers two questions about the saved plan. How much
additional spending can it support, and which payments still need coverage.
The Outlook card shows the cycle budget funded by the cycle funding paycheck,
the next cycle spending, and the bills and payments bar. The dated cash
timeline guards those figures and appears only as the note Short by X before
a scheduled payment. The cycle amounts include future income and are not all
available as cash today.

## Dates

The spending cycle starts on the configured reset day and ends the day before
the next reset. Each card closes on its own statement closing day and the
payoff covers the statements that closed for it. The payment period runs from
the day after the previous payoff through the displayed payoff date. The
cycle funding payday is the actual scheduled paycheck on or after the cycle's
payoff, and the following cycle is funded by its own later paycheck. Monthly
days that do not exist fall on the last day of the month. All dates use UTC.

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

One movement counts once. Pending authorizations count like posted
settlements for cash, and when a pending row and its posted winner claim the
same occurrence the posted winner supersedes the pending claim. An occurrence
is settled only when a transaction claims that exact occurrence by the
evidence cut, using the actual recorded amount, and a pending claim stays
visible as pending rather than paid. Unknown stays unknown and never becomes
zero, while known totals and checkpoints survive. Statements are derived from
each card's closing day plus recorded bank evidence, as owned by the
cardstatements package, so no billed balance close date or due date is
recorded by hand. See docs/TERMS.md for the shared language of transaction
schedule claim occurrence and statement.

## Cash cushion

Observed cash joins the budget only through the cash cushion. The backend
floors that contribution at zero after removing counted receipts and adding
earlier period deficits, then reports it as the summary cashCushion field.
The funding bar reads that field directly, so With cash cushion equals
Without cash cushion plus the server cushion and is never less than Without
cash cushion. Real shortages still appear only in the dated cash timing
check. Income already represented in a funding ledger never raises the
cushion a second time. Earlier income can only offset an earlier deficit and
a positive earlier flow does not lift the cushion. Unknown receipts or
unknown cash leave the cushion unknown, and the combined room with it,
instead of inventing a zero. The monthly savings goal is applied once to the
after goal amount and moves money between the displayed amounts without
changing observed cash or any other total.

## Transactions drawer

The Transactions drawer shows recorded activity for the active spending
cycle, from the cycle start through the cycle end capped at the full cashAsOf
UTC day. Spending this cycle combines non transfer spending from selected
tracked cards and selected cash accounts, with refunds kept as credits and
income omitted and pending rows included. Cash payments this cycle lists
outgoing recorded transfers from selected cash accounts, each shown once.
Scheduled bills and card payoff estimates stay in the main explanation rather
than appearing as activity rows. Rows use the shared transaction indicators
and open the shared transaction detail sheet.

## Reviewing card payments

In the payment transaction the Suggestions can identify an open statement
once the destination card is known. An exact match to the remaining balance
is strong evidence for the suggestion, not proof or automatic confirmation.
The owner applies the payment in full or in part, and a smaller payment can
still be applied without marking the statement paid in full. A missing
statement does not turn a known card payment into a purchase, and identifying
a payment and applying it to a statement stay separate decisions.

## Settings

The saved settings document carries cycleStartDay for the spending reset
defaulting to 20, cardPayoffDay for the card payoff day defaulting to 30, and
savingsTarget for the monthly savings goal in dollars defaulting to 0.
cardAccountIds names the tracked cards, where null tracks every declared credit
card and an empty list tracks none. cashAccountIds names the cash
accounts: null falls back to the first enabled cash account and then the
first cash account when no stored id survives, while an explicit empty list
selects no cash account and the card explains it cannot compute without one.
incomeScheduleIds
names the paycheck schedules that fund the cycles and billScheduleIds names
the bill schedules, where an explicit empty list likewise selects no bills. Existing saved settings need the offline body in
deploy/migrate.sh before the updated API reads them. That body fills the
missing days and goal and carries the retired reserve into the savings goal
where the saved goal is missing or zero, while an authored nonzero goal is
preserved, then renames the retired wire keys to the Go names. No settings are created for a user without a saved document.
Deleting a manual account removes it from the stored card and cash lists in
the same transaction while unrelated settings and the null versus empty card
distinction are preserved.

## November 17 example

At the Nov 17 cut the active cycle is Oct 20 through Nov 19 and it is funded
by the Nov 30 paycheck. The $7,449.65 paycheck less the $2,890.56 card payoff
leaves $4,559.09 Without cash cushion, or $4,059.09 After a $500 savings
goal. The $2,890.56 payoff is the $275.55 closed card A statement plus the
$2,615.01 estimated card B statement. Observed cash of $392 adds a $392.00
cushion for $4,951.09 of combined room, which is not all cash today. The
dated timeline still reserves the $91.08 rent due Nov 21 before the payday,
so the lowest projected cash is $300.92. The following cycle Nov 20 through
Dec 19 is funded by the Dec 30 paycheck. The same $7,449.65 less the $91.08
and $3,963.57 bills dated in that cycle adds $3,395.00. With no additional
spending the $4,951.09 carries forward once, for $8,346.09 of projected
capacity. These are conditional figures, not a substitute for checking the
dated payments. TestSituationNovember17Example in
backend/internal/safespending/situations_test.go and
TestNovemberCashFundingAndNextCycleAreSeparate in forecast_test.go pin this
arithmetic.
