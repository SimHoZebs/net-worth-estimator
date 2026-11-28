# Safe Spending

Safe Spending is an evidence-only near-term read. It answers one narrow
question: from the cash recorded at the evidence cut, what can be spent before
dated commitments in the near-term window are covered? It never forecasts
income, invents a payday, or turns a checking balance into an allowance.

## Evidence cut and window

The cut is now. The summary uses the current plan and settings and does not
accept a recorded-history application parameter. Dates are UTC calendar dates.

The near-term window runs from the evidence day through the day before the same
day next month. Bills dated inside that window are the commitments the cash
read can price. A bill outside the window is not silently treated as paid, and
its absence from the window is not proof that it was settled.

Saved settings need the [offline migration](../deploy/MIGRATIONS.md) before an
older document is read. The migration fills missing settings and carries the
retired reserve into the savings goal only where that goal is missing or zero.
An authored nonzero goal is preserved. No settings are created for a user
without a saved document.

## One obligation, one payment

A schedule occurrence is paid only when a posted transaction claims that exact
occurrence by the evidence cut. A claimed payment uses the actual posted amount
and does not deduct a second payment from cash. A pending authorization is not
proof of payment. A confirmed balance hold offsets only the part of the bill it
covers, and a pending claim on a different payment route does not clear the
bill.

An unlinked hold that matches an outstanding bill's route, amount, and date
window is flagged as a possible overlap. It does not change payment status
without reconciliation.

Card repayments are statement evidence, not cash bills. A posted repayment
reduces that statement's unpaid amount; the bank movement is not a second
expense. A split transfer that cannot be allocated to one tracked card stays in
the bill list so its deduction is not lost.

## Cash evidence

Cash observations and confirmed movements are bounded by the evidence cut. Do
not subtract a posted payment again when the starting observation has already
captured it. Where a hold or a balance cannot establish what has been covered,
leave the dependent value unknown and show the independently known amounts.

Each selected cash account uses its effective display basis at that
checkpoint. An explicit posted preference takes the applied posted figure. The
configured or default available preference takes the bank-reported available
figure when the checkpoint carries one; with no available field, posted is the
only real figure and is the basis. The figure not chosen stays on the baseline
row as observed evidence so the two can be reconciled. Outgoing holds are
embedded in the starting cash only through a reported available figure. On the
posted basis a reliable outgoing hold is counted once by the dated bill debit,
and the numeric cash total is neither nulled nor debited again.

Deleting a manual account removes it from the selected card and spending-account
lists in the same transaction as the account cascade. Deleted transactions and
schedules are removed from the transaction and income-schedule lists too.
Unrelated settings and the distinction between “all cards” (`null`) and “no
cards” (`[]`) are preserved.

## Spending room

`safeToSpend` is recorded cash minus the near-term commitments the evidence can
price, floored at zero. A component the evidence cannot price stays unknown; it
is never converted to a verified zero or a positive figure. Known cash totals
and checkpoints survive such gaps.

The summary deliberately omits payday, cycle, pacing, forecast, and next-cycle
fields. They remain in the wire contract as absent values so older clients do
not break, but they are not evidence and must not be presented as known facts.

## Recorded activity

The Transactions drawer shows recorded activity for the near-term window,
capped at the evidence day. Its caption shows the server-owned window. Spending
figures are recorded activity only: non-transfer spending from selected tracked
cards and cash accounts, including pending rows, with refunds as credits, and
income, transfers, void rows, deliberately excluded rows, and scheduled
obligations omitted. A calculated amount keeps the affected total unknown
instead of turning it into zero.

Rows use the shared transaction indicators and open the shared transaction
detail sheet. Closing that detail returns to the drawer, and Escape closes one
sheet at a time.

## Reviewing card payments

Statements are derived from each card's closing day and bank evidence, so no
billed balance, close date, or due date is recorded by hand. In the payment
transaction, Suggestions can identify an open statement once the destination
card is known. An exact match to the remaining balance is strong evidence for
the suggestion, not proof or automatic confirmation. A smaller payment can
still be applied to the statement without marking it paid in full.

A missing statement does not turn a known card payment into a purchase. The
payment still reduces checking cash, and the card's purchases still account for
the spending. Identifying a payment and applying it to a statement are separate
decisions.
