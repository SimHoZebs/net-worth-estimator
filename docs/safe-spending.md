# Safe Spending

Safe Spending answers one question per total. The names used here are the
registered vocabulary in [TERMS](TERMS.md#i-safe-spending); copy uses them
verbatim. The names and their served fields live there; the mechanisms live
here.

The card reads the saved plan through one ledger per paycheck period. Each
paycheck carries its statements, direct bills, goal, and left, so the
timeline, the cash check, and every period derive their figures from the
same evidence without replaying it twice. Period amounts include future
income and are not all cash today: only the cash check reads observed cash.
Left and spare cash are independent and are never added together, and an
unknown input leaves the dependent total unknown instead of inventing a
zero.

## Card display

The card shows only paychecks paying at least one **open** card cycle. Each
shown paycheck is a section headed "<Mon D> paycheck" with its **Left for
card spending** row (From income and After savings goal), its in-period
**Bills paid** and **Bills scheduled** groups, and its open card cycles.
Closed and scheduled cycles are not shown. Each open row shows the card's
account icon and name, captioned with its cycle dates
("<start> – <close>"); rows sort by `close` ascending, tie-broken by
effective card order. No per-cycle amounts, paycheck repetition, status
markers, or indentation are shown, and no per-paycheck totals beyond the
**Left for card spending** row are added on Safe Spending. Shown paychecks
keep ledger order, with no contiguity padding. Dropping a paycheck from the
card changes no amount: its unpaid bills dated before the next paycheck
still count in **Due before …**. If no paycheck pays an open card cycle,
the card shows **Spare cash** and no paycheck sections. A link to Planned
purchases appears when any shown paycheck has purchase draws.

Under the **Left for card spending** caption each paycheck shows signed
numbers side by side: **From income** and **After savings goal** on the
card, with **With cash** as a third column on Planned purchases only.
After savings goal takes the warning tone when it is negative while
From income is zero or more, so spending only eats into the savings goal,
and the danger tone once From income is below zero, so the goal never reads
as a hard spending limit. Any other negative value keeps the danger tone
with a minus sign; an unknown value reads "Unavailable" in its slot, except
that the Left columns name a card whose statement closing day is unknown
instead. A warning note on the card lists each known reason a shown value
is unknown, once, ordered from the most fundamental cause (cash, closing
day, income, bills, statements) so no cause is masked by another.

Per paycheck, bills split into **Bills paid** (`paid` or `pending`) and
**Bills scheduled** (`unpaid` or `unknown`). On Safe Spending only itemized
bill rows are shown per paycheck, with no separate bills totals added. Bill
rows are shown only for bills dated before the first day of the month after
the cash cut; bills dated later are hidden, but their amounts remain in
that paycheck's **Left for card spending** and in the **Bills paid** /
**Bills scheduled** totals on the Planned purchases paycheck section. A
missing or unparseable cash cut hides no itemized rows.

The spare cash block is shown at the same time as the paycheck sections.
It names its Spare cash source **From the … paycheck** and captions itself
with one text line holding `Cash`, `Today's paycheck` when one lands today,
and **Due before …** with its amount; there is no bar on the card, and card
statements stay out of the block. **Short by** appears only when the dated
timeline low is below zero and either spare cash is unknown or the low
falls below spare cash, reading "Drops to −$X before a later payment" when
spare cash is known and "Short by $X before a scheduled payment" when it is
unknown; a shortage appears only in spare cash and this note, never in the
paycheck amounts.

## Paycheck funding

A **paycheck** is a scheduled occurrence of a selected income schedule,
using the recorded amount once it is claimed. The ledger starts with the
latest paycheck on or before the cash cut, marked received, and runs
through the 12-month income horizon. When no received paycheck exists in
evidence it starts at the first upcoming one instead; the bills window
still starts at the cash cut then, so a bill due before that paycheck stays
in the bills, the cash check, and the timeline.

Each card statement is paid by the latest paycheck on or before its payoff
date, which is the configured **card payoff day** after its close. A closed
statement carries the balance at its close derived from balance checks (see
[Credit card statements](TERMS.md#h-credit-card-statements)); when that
price is unknown the statement amount is unknown, never a ledger-base
estimate. The open statement carries recorded spending so far. A scheduled
statement carries charges so far plus scheduled charges. Payments never
reduce a paycheck's `statements[].amount`; each statement also exposes
`outstanding`, the remainder still owed after payments, which is what the
cash check and timeline debit. When two closes share one payoff day (for
example closing the 28th with payoff the 30th in a short month), the
paycheck counts that payoff once, merged by kind so left agrees with the
cash check and timeline total across the shared payoff: a closed latest
close counts its cumulative billed balance alone, while an open or
scheduled latest close carries only its own period's charges, so the
duplicate closes' amounts aggregate. A later statement starts at the
scheduled card charges dated inside it: occurrences of enabled schedules
whose source account is a tracked card, dated after the cash cut and inside
that statement window, resolved through the existing amount context. The
open statement's own scheduled charges dated after the cash cut count the
same way. An unresolvable amount leaves the dependent left unknown instead
of inventing a zero.

Direct bills are the occurrences of the selected cash bill schedules dated
inside each period, with the paid, pending, and unpaid status they have
today. Only the received period's own occurrences count, plus linked
evidence: a posted settlement inside the window bars its occurrence, and an
exact posted or pending claim keeps its row. A scheduled repayment owned by
exactly one tracked card is already represented by the card section, so it
never counts as a direct bill.

A card credit follows the application rule in
[TERMS](TERMS.md#h-credit-card-statements): the billed amount at close
stays fixed while only the outstanding remainder falls, which is what the
cash check and timeline debit here.

Corollary: the monthly savings goal lives on the financial profile
(`monthlySavingsGoal`, see [financial-profile](financial-profile.md)). For
each calendar month, every paycheck dated in the month carries an equal
share of that month's goal (`savingsGoal` on each paycheck), computed in
cents across all selected income schedules; remainder cents go to the
month's earliest paychecks so the month's shares sum to the goal exactly.
The count covers the full calendar month from the schedule expansion, so a
month the ledger window truncates at the anchor (the latest received
paycheck) or the horizon end still splits by its true paycheck count. It
moves money between the displayed amounts without changing observed cash
or any other total.

Left is the paycheck minus its statements' billed amounts, bills, savings
goal share, and planned purchases, in cents, for every published paycheck:
left = amount − statements − bills − goal share − purchasesTotal. A closed
statement counts its billed balance at close whether or not it has been
paid; paying a card does not raise left. (`outstanding`, not `amount`,
drives cash.) Planned purchases are draws on the paycheck ledger (see
[purchase-queue](purchase-queue.md)): each published paycheck carries
`purchases` (`{ purchaseId, amount, kind }`, `kind` `buy` or `set-aside`)
and `purchasesTotal`, and left subtracts them. The top-level
`plannedPurchases` lists every queued purchase in queue order with its
placement (`placed`, `saving`, `unplaced`, `excluded`), `buyDate`,
`paycheckDate`, `savedByHorizon`, and `reason`. A planned-purchase draw
never moves observed cash; it shifts left and the dated timeline. A
paycheck, statement, or bill whose amount is unknown leaves the dependent
left null with a reason, never a zero. A statement whose payoff predates
the ledger has no funding paycheck and stays out of the published
paychecks, though the cash check still covers its payoff when it falls due
before the next paycheck. For every published paycheck, every statement
whose payoff maps to it is in scope: the scope reaches back to the earliest
close whose payoff is on or after the ledger start, so no published left
omits a statement that funds it. The served paychecks run from the latest
received paycheck (or the first upcoming one when none has been received)
through the horizon, even when the anchor carries no live statement feeding
it. Spare, due, the timeline, and the bills stay anchored to that same
period, and unlinked occurrences before it stay out of the cash forecast.

## Cash check

**Cash** (`cash.available`) starts from each selected account's latest
balance check at or before the cut. When that check reports an available
balance and the account's display basis is not posted, the available figure
is the snapshot; otherwise the posted balance is. Recorded movements after
the check — posted and pending alike — replay on top once, and a movement
the check already covers does not replay. If a selected account has no
check, or a later movement's amount or routing is unknown, cash is unknown.

Spare cash is that cash now, plus a ledger paycheck dated exactly today
that is not already in cash, minus the unpaid and pending-uncovered direct
bills dated before the next paycheck, overdue included, minus the card
payoffs dated before the next paycheck that are not yet paid. Placed
purchases debit cash in that window exactly like bills: a placed cash
purchase dated before the next paycheck, and a card purchase whose payoff
falls before it, reduce `dueBeforeNextPaycheck` and spare; set-asides are
not cash movements. A paycheck dated exactly today counts as arriving
today, the way the dated timeline credits it: income arriving today joins
cash before today's payments. A paycheck already settled or held by an
exact claim is already in cash and is not counted again. A paycheck dated
before today with no recorded deposit is not added. The due window is
strictly before the next paycheck date; anything dated on the paycheck
date is excluded. The cash check is independent of left: a paycheck can
show room while cash is short, and the two are never added together.

With exactly one paycheck in the ledger there is no next paycheck, so
**Due before …** and Spare cash stay unknown even when cash itself is
known; the one paycheck's left still prices.

## Future cash timeline

The dated timeline debits every bill once at its date and every priced
statement at its payoff date, adds scheduled income, and reports the lowest
projected cash as Short by (`forecastCashRoom`). Overdue bills are due
immediately; income on a date arrives before that date's planned payments
but never finances an earlier payment. The timeline includes the scheduled
card charges inside future statements at their payoff. Each published
paycheck also carries its own window low as With cash (`cashLow`): the
first published paycheck's window starts at the cash cut using the cash
available now, and every later paycheck's window starts on its paycheck
date once that day's income has landed, so its low is the minimum after
each dated checkpoint inside the window and never the pre-paycheck carried
balance; a later window with no dated checkpoint has constant cash and
keeps the carried balance. The minimum of the known lows is the reported
guard when every period is known. An unpriced event leaves the dependent
total unknown instead of inventing a zero, so a pending bill without a
priced hold debits unknown and unknown receipts or unknown cash leave
spare unknown. A claimed occurrence funds its paycheck once at its recorded
actual, and a claimed payday drops out of the future-only cash timeline
because its money is already in cash.

## Details

The Safe Spending card's **Details** link opens the side sheet's **Details**
tab; **Spending** and **Configure** remain separate tabs. The transaction
count stays on the Details tab. Unknown amounts in the breakdown read
"Unavailable" in their slots (the Left columns name a card whose closing
day is unknown), and a warning note at the top of the tab lists each known
reason a shown value is unknown, once, ordered from cash through closing
day, income, bills, and statements.

The **Spare cash breakdown** lists **Cash** (`cash.available`), **Today's
paycheck** when present (`cash.paycheckToday`), a **Due before …** subtotal
(`cash.dueBeforeNextPaycheck`, labeled **Due before <Mon D>** or **Due
before next paycheck**, "Unavailable" when null), one indented row per
counted contribution in `cash.dueItems`, then **Spare cash** (`cash.spare`).
Above that list it draws a segmented bar splitting cash now into **Due
before …** and **Spare cash**, captioned `Cash` and `Today's paycheck` when
present. The bar draws only when
`cash.available`, `cash.dueBeforeNextPaycheck`, and `cash.spare` are known
and the due and spare amounts are nonnegative; otherwise only the list
shows. Due item labels read `<Mon D> <name>`. `cash.dueItems` is never null
and lists every counted contribution in date order; contributions whose
known amount is exactly zero in cents are omitted. Each item carries `kind`
(`bill`, `statement`, `purchase`), `date`, `amount` (null when unknown),
`billId?`, `name?` (bill name), `cardAccountId?`, `purchaseId?`. A bill row
names the bill; a statement row reads `<card name> statement`; a purchase
row uses the purchase's display name. Invariant: when
`cash.dueBeforeNextPaycheck` is known, the items' amounts sum to it exactly
in cents; when it is unknown, every contribution found is still listed,
with null `amount` for the unknown ones.

The **Per-paycheck breakdown** renders one `PaycheckSection` per shown
paycheck: the paycheck's card statements, **Bills paid**, **Bills
scheduled**, savings goal, planned purchases, **Left for card spending**,
**From income**, **After savings goal**, **With cash**, with `cardOrder`
from `effectiveCardAccountIds` and itemized bills filtered like the card;
nothing navigates. Statement bar segments name the card and its cycle
dates as `<card name> · <start> – <close>`, with `paid` appended for a fully
paid closed statement.

The server serves the shown set as `shownPaychecks`: the dates of a
contiguous range of the paycheck ledger. Let **Default** be the first
paycheck not yet received, or the last published one when all are received.
Let **ReceivedWithBills** be the latest received paycheck when any bill row
on it is dated before the first day of the month after the cash cut. The
range starts at the earliest of the first paycheck paying an open
statement, **Default**, and **ReceivedWithBills**; it ends at the later of
the last paycheck paying an open statement, **Default**, and
**ReceivedWithBills**. Later paychecks are omitted. A paycheck without an
open cycle still renders here when inside the range. With no open cycle on
any paycheck the range is **Default** plus **ReceivedWithBills** when
present; closed and scheduled statements do not extend the range. The
month-end cutoff stays a display choice for itemized bill rows on the card
and in each section.

## Recorded activity

The Details drawer shows recorded activity for the server-owned received
period, served as the `activity` field of `GET /v1/spending-review` (see
[Spending review](spending-review.md#activity-and-safe-spending-details)).
Cash rows run from `periodStart` through the full `cashAsOf` UTC day; card
spending runs from each tracked card's open statement start, falling back
to `periodStart`, through `cashAsOf`. The server owns the window
(`periodStart`, `nextPaycheck`, and `cashAsOf`) and the effective tracked
cards, cash accounts, and bills. Details renders those served rows
directly. Row amounts resolve through the same Safe Spending evidence cut
as the summary; an amount the evidence cannot resolve stays unknown. The
**Spending** tab reads the same review response's anchored aggregates; see
[Spending review](spending-review.md#spending-tab). The sheet caption runs
from `periodStart` to the exclusive `nextPaycheck` date, or to `cashAsOf`
when no next paycheck is published. Spending this period combines
non-transfer spending from the effective cards and cash accounts, with
refunds kept as credits, income omitted, and pending rows included. Cash
payments this period lists outgoing recorded transfers from the effective
cash accounts, each shown once. Scheduled bills and card payoff estimates
stay in the main explanation rather than appearing as activity rows. Rows
use the shared transaction indicators and open the shared transaction
detail sheet.

## Dates

Each paycheck period runs from its paycheck date through the day before the
next paycheck. Each card closes on its own statement closing day, when
known, and the payoff covers the statements whose payoff date maps to one
paycheck. The first ledger period starts with the latest received paycheck,
or with the first upcoming paycheck when none has been received; in that
case the period's bills window starts at the cash cut while the published
paychecks start at that upcoming paycheck. Monthly days that do not exist
fall on the last day of the month. All dates use UTC.

## Evidence

One movement counts once. The evidence rules live in [TERMS](TERMS.md)
(transaction, schedule, claim, occurrence, statement) and
[pending-settlement](pending-settlement.md) (pending versus posted,
supersession, provisional dates). Statements are derived from each card's
closing-day cadence plus recorded bank evidence, so no billed balance,
close date, or due date is recorded by hand; a closed statement's amount
is its balance-check-derived balance at close, and it is unknown without
an observation in range.

A tracked card whose statement closing day is unknown produces no
statements and cannot prove which paychecks it funds: every dependent
paycheck `left` is null with a `card-closing-day-unknown` reason naming
the card, the cash check stays conservative with spare unknown and nothing
dropped as zero, and a card purchase on that card is unplaced with reason
`unknown`, never placed with invented funding.

A posted settlement inside the first ledger period bars its exact
occurrence even when that occurrence came due earlier, so a paid bill never
resurfaces in the served bills, while an unlinked older occurrence stays
outside the forecast because a missing link says nothing about whether the
bill was paid. A pending transaction may claim an occurrence without
sharing its route; only a hold on the same cash movement stands in for the
bill in the forecast, and the cash baseline independently checks whether
it covers that hold. Without an exact happening claim the occurrence stays
expected, priced, and deducted once, and a balance observation on its date
is not settlement evidence either way. Recorded facts cannot borrow a
later balance observation, and a newer unknown fact supersedes earlier
amount evidence.

## Reviewing card payments

In the payment transaction the Suggestions can identify an open statement
once the destination card is known. An exact match to the remaining balance
is strong evidence for the suggestion, not proof or automatic confirmation.
The owner applies the payment in full or in part, and a smaller payment can
still be applied without marking the statement paid in full. A missing
statement does not turn a known card payment into a purchase, and
identifying a payment and applying it to a statement stay separate
decisions.

## Settings

The saved settings document carries `cardPayoffDay` for the card payoff day
defaulting to 30. The monthly savings goal is not a setting; it lives on the
financial profile (see [financial-profile](financial-profile.md)).
`cardAccountIds` names the tracked cards, where null tracks every declared
credit card and an empty list tracks none. A tracked card with an unknown
statement closing day stays tracked; it contributes no statements and
leaves dependent `left` null with a `card-closing-day-unknown` reason
naming the card rather than being dropped as zero. `cashAccountIds` names
the cash accounts: null falls back to the first enabled cash account and
then the first cash account when no stored id survives, while an explicit
empty list selects no cash account and the card explains it cannot compute
without one. `incomeScheduleIds` names the paycheck schedules that fund the
ledger: null resolves to automatic — every enabled schedule with no source
account whose destinations include a selected cash account — while an
explicit list (including an empty list, which selects no income) is
authoritative. `billScheduleIds` names the bill schedules with the same
null-means-automatic shape, where an explicit empty list likewise selects
no bills.

Automatic follows new cards and accounts. When Configure toggles return to
exactly the automatic set, the stored selection becomes automatic again,
so a later new card or account joins the plan without notice. The served
`effectiveCardAccountIds`, `effectiveCashAccountIds`,
`effectiveIncomeScheduleIds`, and `effectiveBillScheduleIds` report the ids
the server actually used, and the served `candidateCardAccountIds`,
`candidateCashAccountIds`, `candidateIncomeScheduleIds`, and
`candidateBillScheduleIds` list every eligible id the Configure toggles
offer: every enabled declared credit card for cards, and the non-debt
accounts the effective cash selection draws from for cash. An unsaved
settings document resolves to null income. Current documents are written
in the current shape, and no settings are created for a user without a
saved document. Deleting a manual account removes it from the stored card
and cash lists in the same transaction while unrelated settings and the
null versus empty card distinction are preserved.

## November 17 example

The worked example lives in `TestSituationNovember17Example` in
`backend/internal/safespending/situations_test.go`. Read the arithmetic
there, not here, so the doc cannot drift from the pins. In brief, the
received paycheck is the first served paycheck even though no live
statement feeds it, while its period still drives the bills, the cash check,
and the dated timeline. The next paycheck funds both card statements
together with the in-period housing bill, and rent falling in the received
period counts in the cash due before that next paycheck.
