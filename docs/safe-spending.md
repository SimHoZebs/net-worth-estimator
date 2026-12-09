# Safe Spending

Safe Spending answers one question per total. The names below are the
registered vocabulary in [TERMS](TERMS.md#i-safe-spending); copy uses them
verbatim.

- The **paycheck ledger** is the ordered list of paycheck periods from the
  latest received paycheck, or the first upcoming one when none has been
  received, through the income horizon. Each **paycheck
  period** runs from its paycheck through the day before the next paycheck.
- **Left for card spending** is the paycheck minus the card statements it
  pays, the in-period direct bills, the savings goal and planned purchases.
  The served `left` is what remains after the savings goal. Under the
  **Left for card spending** caption each paycheck shows signed numbers
  side by side. **From income** is the paycheck minus its statements, bills
  and planned purchases, which is left plus the savings goal back, in
  integer cents: the room before the savings goal. **After savings goal**
  is the served left. **With cash**, the lowest projected cash within that
  paycheck's period, is a third column on Planned purchases only; the Safe
  Spending card shows the first two. On the card, After savings goal takes
  the warning tone when it is negative while From income is zero or more
  (spending only eats into the savings goal), and the danger tone once From
  income is below zero, so the goal never reads as a hard spending limit.
  Any other negative value keeps the danger tone with a minus sign; an
  unknown value reads "Unavailable".
- **Spare cash** is cash now minus the direct bills and card payoffs dated
  before the next paycheck. It is separate from left and is never added to
  it. On the card the Spare cash block names the reserve source **From the
  … paycheck** (the latest received paycheck; omitted when none has been
  received) and captions it with one text line: `Cash`, `Today's
  paycheck` when one lands today, and **Due before …** with its amount.
  There is no bar on the card; **Details** draws it inside the **Spare cash
  breakdown** (see below). Card statements stay out of this block.
  The **Due before …** window is strictly before the paycheck date;
  anything dated on paycheck date is excluded.
- **Short by** is the dated cash guard: the lowest projected cash before a
  scheduled payment. The card shows it only when that low is below zero and
  either spare cash is unknown or the low falls below spare cash. With spare
  cash known it reads "Drops to −$X before a later payment"; with spare cash
  unknown it reads "Short by $X before a scheduled payment". A shortage
  appears only in spare cash and this note, never in the paycheck amounts.
- The card shows only paychecks paying at least one **open** card cycle.
  Each shown paycheck is a section headed "<Mon D> paycheck" with its
  **Left for card spending** row (From income and After savings goal),
  its in-period **Bills paid** and **Bills scheduled** groups, and its
  open card cycles. Closed and scheduled cycles are not shown. Each open
  row shows the card's account icon and name, captioned with its cycle
  dates ("<start> – <close>"); rows sort by `close` ascending,
  tie-broken by effective card order. No per-cycle amounts, paycheck
  repetition, status markers or indentation are shown. No per-paycheck
  totals beyond the **Left for card spending** row are added on Safe
  Spending. Shown paychecks keep ledger order; paychecks without
  an open cycle are dropped from the card entirely — including the latest
  received paycheck kept for its bills and the next paycheck when it has
  no open cycle — with no contiguity padding. Dropping a paycheck from the card changes no amount: its unpaid bills dated before the next paycheck still count in **Due before …**, and the Details tab still shows it when it falls inside the Details range. If no
  paycheck pays an open card cycle, the card shows **Spare cash** and no
  paycheck sections. A link to Planned purchases appears when any shown
  paycheck has purchase draws.
  Per paycheck, bills split into **Bills paid** (`paid` or `pending`) and
  **Bills scheduled** (`unpaid` or `unknown`); bills inside a paycheck
  are not separately grouped by paycheck. Bill rows are shown only for
  bills dated before the first day of the month after the cash cut; bills
  dated later are hidden, but their amounts remain in that paycheck's
  **Left for card spending**, and in the **Bills paid** / **Bills
  scheduled** totals on the Planned purchases paycheck section. A missing
  or unparseable cash cut hides no itemized rows. The Spare cash block
  above is shown at the same time.

The card reads the saved plan through one ledger per paycheck period. Each
paycheck carries its statements, direct bills, goal and left, so the
timeline, the cash check and every period derive their figures from the same
evidence without replaying it twice. The period amounts include future income
and are not all cash today: only the cash check reads observed cash.

## Paycheck funding

A **paycheck** is a scheduled occurrence of a selected income schedule, using
the recorded amount once it is claimed. The ledger starts with the latest
paycheck on or before the cash cut, marked received, and runs through the
12-month income horizon. When no received paycheck exists in evidence it
starts at the first upcoming one instead; the bills window still starts at
the cash cut then, so a bill due before that paycheck stays in the bills,
the cash check and the timeline.

Each card statement is paid by the latest paycheck on or before its payoff
date, which is the configured **card payoff day** after its close. A closed
statement carries its billed balance at close. The open statement carries
recorded spending so far. A scheduled statement carries charges so far plus
scheduled charges. Payments never reduce a paycheck's `statements[].amount`;
each statement also exposes `outstanding`, the remainder still owed after
payments, which is what the cash check and timeline debit. A later statement starts at the scheduled card charges dated
inside it: occurrences of enabled schedules whose source account is a tracked
card, dated after the cash cut and inside that statement window, resolved
through the existing amount context. The open statement's own scheduled
charges dated after the cash cut count the same way. An unresolvable amount
leaves the dependent left unknown instead of inventing a zero.

Direct bills are the occurrences of the selected cash bill schedules dated
inside each period, with the paid, pending and unpaid status they have
today. Only the received period's own occurrences count, plus linked
evidence: a posted settlement inside the window bars its occurrence, and an
exact posted or pending claim keeps its row. A scheduled
repayment owned by exactly one tracked card is already represented by the
card section, so it never counts as a direct bill.

A card credit is applied to the oldest unpaid statement first, whether it is a
payment from a cash account, a bank payment with no source account, or a
merchant refund. Any excess carries forward to the next statement and never
back. A statement's billed amount at close does not change when a later credit
posts; only its outstanding remainder falls. A credit in an open period with
no older unpaid statement reduces what that open period owes. A transfer
between two tracked cards keeps its charge and payment legs, a split credit
with more than one destination leaves the outstanding remainder of every
statement on that card unknown while billed amounts stay known, and a
pending credit keeps the conservative gate.

Corollary: the monthly savings goal applies once per paycheck (`savingsGoal`
on each paycheck, `savingsTarget` in settings). It moves money between the
displayed amounts without changing observed cash or any other total.

Left is the paycheck minus its statements' billed amounts, bills and savings
goal, in cents, for every published paycheck. A closed statement counts its
billed balance at close whether or not it has been paid; paying a card does
not raise left. (`outstanding`, not `amount`, drives cash.) Planned purchases are draws on the paycheck
ledger (see [purchase-queue](purchase-queue.md)): each published paycheck
carries `purchases` (`{ purchaseId, amount, kind }`, `kind` `buy` or
`set-aside`) and `purchasesTotal`, and left subtracts them:
left = amount − statements − bills − goal − purchasesTotal. The top-level
`plannedPurchases` lists every queued purchase in queue order with its
placement (`placed`, `saving`, `unplaced`, `excluded`), `buyDate`,
`paycheckDate`, `savedByHorizon` and `reason`. A planned-purchase draw never
moves observed cash; it shifts left and the dated timeline. A paycheck, statement or bill whose amount is
unknown leaves the dependent left null with a reason, never a zero. A
statement whose payoff predates the ledger has no funding paycheck and stays
out of the published paychecks, though the cash check still covers its payoff
when it falls due before the next paycheck. For every published paycheck,
every statement whose payoff maps to it is in scope: the scope reaches back
to the earliest close whose payoff is on or after the ledger start, so no
published left omits a statement that funds it. Every paycheck in the
expansion is published — every upcoming paycheck, and every received paycheck
in the 12-month history window, even a settled one with no live statement
feeding it — so Previous steps back through settled periods. Publishing
history never moves cash; spare, due, the timeline, and served bills stay
anchored to the latest received period, and unlinked history stays out of the
cash forecast.

## Cash check

Spare cash is spendable cash now, plus a ledger paycheck dated exactly today
that is not already in cash, minus the unpaid and pending-uncovered direct
bills dated before the next paycheck, overdue included, minus the card payoffs
dated before the next paycheck that are not yet paid. Placed purchases debit
cash in that window exactly like bills: a placed cash purchase dated before
the next paycheck, and a card purchase whose payoff falls before it, reduce
`dueBeforeNextPaycheck` and spare; set-asides are not cash movements. A paycheck dated exactly
today counts as arriving today, the way the dated timeline credits it: income
arriving today joins cash before today's payments. A paycheck already settled
or held by an exact claim is already in cash and is not counted again. A
paycheck dated before today with no recorded deposit is not added. The cash
check is independent of left: a paycheck can show room while cash is short,
and the two are never added together.

## Future cash timeline

The dated timeline debits every bill once at its date and every priced
statement at its payoff date, adds scheduled income, and reports the lowest
projected cash as Short by (`forecastCashRoom` in
`backend/internal/safespending/forecast.go`, `billCashDebit` in
`backend/internal/safespending/obligations.go`). Overdue bills are due
immediately; income on a date arrives before that date's planned payments but
never finances an earlier payment. The timeline includes the scheduled card
charges inside future statements at their payoff. Each published paycheck
also carries its own window low as With cash (`cashLow`): the first
published paycheck's window starts at the cash cut using the cash available
now, and every later paycheck's window starts on its paycheck date once that
day's income has landed, so its low is the minimum after each dated
checkpoint inside the window and never the pre-paycheck carried balance; a
later window with no dated checkpoint has constant cash and keeps the
carried balance. The minimum of the known lows is the reported guard when
every period is known.

Corollaries, each pinned where it is computed:

- An unpriced event leaves the dependent total unknown instead of inventing
  a zero: a pending bill without a priced hold debits unknown, and unknown
  receipts or unknown cash leave the spare unknown.
- A claimed occurrence funds its paycheck once at its recorded actual, and a
  claimed payday drops out of the future-only cash timeline because its money
  is already in cash.

## Details

The Safe Spending card's **Details** link opens the side sheet's **Details**
tab; **Configure** remains a separate tab. The transaction count stays on
the Details tab.

The **Spare cash breakdown** lists **Cash** (`cash.available`), **Today's
paycheck** when present (`cash.paycheckToday`), a **Due before …** subtotal
(`cash.dueBeforeNextPaycheck`, labeled **Due before <Mon D>** or **Due
before next paycheck**, `Unavailable` when null), one indented row per
counted contribution in `cash.dueItems`, then **Spare cash** (`cash.spare`).
Above that list it draws a segmented bar splitting cash now into **Due
before …** (orange, stripes) and **Spare cash** (plum, dots), captioned
`Cash` and `Today's paycheck` when present. The bar draws only when
`cash.available`, `cash.dueBeforeNextPaycheck` and `cash.spare` are known
and the due and spare amounts are nonnegative; otherwise only the list
shows. Due item labels read `<Mon D> <name>`. `cash.dueItems` is never null and
lists every counted contribution in date order; contributions whose known
amount is exactly zero in cents are omitted. Each item carries `kind`
(`bill`, `statement`, `purchase`), `date`, `amount` (null when unknown),
`billId?`, `name?` (bill name), `cardAccountId?`, `close?` (statement
close), `purchaseId?`. A bill row names the bill; a statement row reads
`<card name> statement`; a purchase row uses the purchase's display name.
Invariant: when `cash.dueBeforeNextPaycheck` is known, the items'
amounts sum to it exactly in cents; when it is unknown, every contribution
found is still listed, with null `amount` for the unknown ones.

The **Per-paycheck breakdown** renders one `PaycheckSection` per shown
paycheck (`shownPaychecks` in `cardCycles.ts`): the paycheck's card
statements, **Bills paid**, **Bills scheduled**, savings goal, planned
purchases, **Left for card spending**, **From income**, **After savings
goal**, **With cash**, with `cardOrder` from `effectiveCardAccountIds` and
itemized bills filtered like the card; nothing navigates. Statement bar
segments name the card and its cycle dates, e.g. `Card D · Nov 28 – Dec
27`, with `paid` appended for a fully paid closed statement; `PaycheckSection`
applies this naming on Safe Spending, Planned purchases, and elsewhere.

The Details set is wider than the card's. `shownPaychecks` returns a
contiguous range of the paycheck ledger. Let **Default** be the first
paycheck not yet received, or the last published one when all are
received. Let **ReceivedWithBills** be the latest received paycheck when
any bill row on it is shown under the itemized-row cutoff. The range
starts at the earliest of the first paycheck paying an open statement,
**Default**, and **ReceivedWithBills**; it ends at the later of the last
paycheck paying an open statement, **Default**, and **ReceivedWithBills**.
Later paychecks are omitted. A paycheck without an open cycle still
renders here when inside the range — including a received paycheck kept
for its bills and **Default**. Dropping a paycheck from the card changes no amount; its unpaid bills dated before the next paycheck still count in **Due before …**. With no open cycle on any paycheck the range is **Default** plus **ReceivedWithBills** when present; closed and scheduled statements do not extend the range.

## Recorded activity

The Details drawer shows recorded activity for the first ledger period,
from that paycheck's date through its period end capped at the full
`cashAsOf` UTC day. The server owns the window (the first entry of
`paychecks` with its `date` and `periodEnd`, plus `cashAsOf`) and the
effective tracked cards, cash accounts, and bills, so the drawer is a pure
row filter (`safeSpendingActivity.ts`). Spending this period combines
non-transfer spending from the effective cards and cash accounts, with
refunds kept as credits, income omitted, and pending rows included. Cash
payments this period lists outgoing recorded transfers from the effective
cash accounts, each shown once. Scheduled bills and card payoff estimates
stay in the main explanation rather than appearing as activity rows. Rows use
the shared transaction indicators and open the shared transaction detail
sheet.

## Dates

Each paycheck period runs from its paycheck date through the day before the
next paycheck. Each card closes on its own statement closing day, when known,
and the
payoff covers the statements whose payoff date maps to one paycheck. The
first ledger period starts with the latest received paycheck, or with the
first upcoming paycheck when none has been received; in that case the
period's bills window starts at the cash cut while the published paychecks
start at that upcoming paycheck. Monthly days that do not
exist fall on the last day of the month. All dates use UTC.

```mermaid
timeline
  title November 17 cut
  section Received period
    Oct 30 : paycheck received
    Nov 17 : card A closes
    Nov 19 : card B closes
    Nov 21 : rent due
  section Next paycheck
    Nov 30 : payoff date : paycheck
    Dec 01 : housing due
  section Following period
    Nov 30 : period starts
    Dec 29 : period ends
    Dec 30 : next paycheck
```

The received period for the November 17 cut is Oct 30 through Nov 29. The
Nov 17 and Nov 19 closes both pay off Nov 30, so the Nov 30 paycheck funds
them together with the Dec 1 housing bill.

## Evidence

One movement counts once. The evidence rules live in [TERMS](TERMS.md)
(transaction, schedule, claim, occurrence, statement) and
[pending-settlement](pending-settlement.md) (pending versus posted,
supersession, provisional dates). Corollaries, each pinned where it is
computed:

- Statements are derived from each card's closing-day cadence plus recorded
  bank evidence, as owned by the cardstatements package, so no billed balance
  close date or due date is recorded by hand. A tracked card whose statement
  closing day is unknown produces no statements and cannot prove which
  paychecks it funds: every dependent paycheck `left` is null with a
  `card-closing-day-unknown` reason naming the card, the cash check stays
  conservative (spare is unknown, never a silent zero, and nothing is dropped
  as zero), and a card purchase on that card is unplaced with reason
  `unknown`, never placed with invented funding.
- A posted settlement that happens inside the first ledger period bars its
  exact occurrence even when that occurrence came due earlier, so a paid
  bill never resurfaces in the served bills. An unlinked older occurrence
  stays outside the forecast: a missing link says nothing about whether
  the bill was paid.
- A pending transaction may claim an occurrence without sharing its route;
  only a hold on the same cash movement stands in for the bill in the
  forecast, and the cash baseline independently checks whether it covers
  that hold.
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

The saved settings document carries `cardPayoffDay` for the card payoff day
defaulting to 30 and `savingsTarget` for the per-paycheck savings goal in
dollars defaulting to 0. `cardAccountIds` names the tracked cards, where null
tracks every declared credit card and an empty list tracks none. A tracked
card with an unknown statement closing day stays tracked; it contributes no
statements and leaves dependent `left` null with a `card-closing-day-unknown`
reason naming the card rather than being dropped as zero.
`cashAccountIds` names the cash accounts: null falls back to the first
enabled cash account and then the first cash account when no stored id
survives, while an explicit empty list selects no cash account and the card
explains it cannot compute without one. `incomeScheduleIds` names the
paycheck schedules that fund the ledger: null resolves to automatic —
every enabled schedule with no source account whose destinations include a
selected cash account — while an explicit list (including an empty list,
which selects no income) is authoritative. `billScheduleIds` names the bill
schedules with the same null-means-automatic shape, where an explicit empty
list likewise selects no bills. The served `effectiveIncomeScheduleIds`
and `effectiveBillScheduleIds` report the schedule ids the server actually
used. An unsaved settings document resolves to null income. Stored
documents convert through the offline body in `deploy/migrate.sh` (see
`deploy/MIGRATIONS.md`); no settings are created for a user without a saved
document. Deleting a manual account removes it from the stored card and cash
lists in the same transaction while unrelated settings and the null versus
empty card distinction are preserved.

## November 17 example

The worked example lives in `TestSituationNovember17Example` in
`backend/internal/safespending/situations_test.go`. Read the arithmetic
there, not here, so the doc cannot drift from the pins. In brief: the Oct 30
received paycheck is published for browsing even though it has no live
statement feeding it — its only in-scope statement is the settled Oct 19
close — while its period still drives the bills, the cash check and the
dated timeline. The Nov 30 paycheck of $7,449.65 carries the $275.55
card-a and $2,615.01 card-b statements plus the $3,963.57 housing bill,
leaving $95.52 after the $500 goal. The card shows that paycheck's Left for
card spending as From income $595.52 beside After savings goal $95.52. The $91.08 rent falls inside the received
period. Cash of $392 covers the $91.08 due before the Nov 30 paycheck,
leaving $300.92 spare, and the dated timeline bottoms at the same $300.92.
