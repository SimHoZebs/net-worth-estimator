# Spending review

The spending review lays out recorded spending for one anchored period so
the figures can be compared side by side. It records facts only: there is
no need, choice, or waste level, and no copy judges the spending. The
names used here are the registered vocabulary in
[TERMS](TERMS.md#j-spending-review); the mechanisms live here.

## Endpoint and anchor

`GET /v1/spending-review` is a user-scoped read. It takes one optional
query parameter, `anchor`, a `YYYY-MM-DD` date that defaults to the Safe
Spending cash cut (`cashAsOf`), which selects the current period. An
invalid anchor is rejected with 422.

The anchored period is a **paycheck period** when effective income
schedules are configured: the period containing the anchor, bounded by the
surrounding paycheck dates. Otherwise it is the **calendar month**
containing the anchor. An anchor before the first paycheck has no
paycheck period, so the calendar month containing the anchor applies. An
income schedule with an invalid start date is skipped when periods are
expanded, and if no valid income schedule remains the calendar month
applies. When no next paycheck follows the anchored period, the period
ends at the 12-month horizon from `cashAsOf`, mirroring the received
period end in the Safe Spending ledger; an anchor beyond that horizon
keeps the expansion bound instead, so the period never ends before it
starts. The response carries
`periodKind`, `periodStart`, the inclusive `periodEnd`, and `through`,
the inclusive day rows are actually counted through. Rows are never
counted after `cashAsOf`, so a current period stops at the cash cut even
though the period itself runs to the day before the next paycheck.

## Selection

One backend package, `backend/internal/spending`, owns the selection rule
for both the review and the Safe Spending Details activity. It follows
the former frontend Details filter, with the amount resolution and
grouped-display differences recorded below:

- Account sets are the effective cash and tracked card sets from the Safe
  Spending summary. Only rows touching those accounts can count.
- Cash rows run from the period start. Card rows in the current received
  paycheck period run from each card's earliest open statement start in
  the summary ledger, falling back to the period start, through
  `cashAsOf`. In every other period a card row runs from its period start.
  The open-statement start can precede the paycheck period start, so the
  current period's card rows are the Details rows.
- Disabled rows count only when pending. Pending rows are included, void
  rows are excluded, and schedule occurrences never count because only
  recorded transactions are input.
- Transfers are structural: a declared source and destination account
  pair, or a leg of a confirmed transfer link. Structural transfers never
  count as spending. The outgoing cash leg is listed as a cash payment in
  the activity instead, once per transfer edge.
- Payments to people count as spending because inclusion is
  direction-driven: any outgoing row without a structural route counts,
  except an income-category row, whatever its category group. A payment
  whose category is `TRANSFER_OUT_PAYMENTS_TO_PEOPLE` therefore counts in
  the `TRANSFER_OUT` group like any other outgoing spending row, while an
  own-account move is excluded by its route or link before its category
  is ever considered.
- Refunds net as credits. An incoming row counts only when its category
  group is a spending group, and then its amount subtracts.
- Income-category rows never count, and an incoming row with no spend
  category never counts.
- Grouped display accounts are not remapped server-side. The old frontend
  adapter mapped row endpoints onto display account ids when a grouped
  display existed. The server selects on the underlying accounts named
  by the effective sets, so a component row counts on its own account.

Amounts arrive resolved through the Safe Spending evidence cut, returned
from the same single pass as the summary built beside the review, with a
static-descriptor fallback for rows the cut did not record. Details
therefore prices calculated amounts the summary can resolve, such as an
expression over literal inputs, where the former frontend filter read
only literal amounts and showed Unavailable. An amount the evidence
cannot resolve, such as a provider-backed amount, keeps its row but makes
every total that depends on it unknown (null), never zero.

## Aggregation

Per group and per category the response reports a total, a count, an
average, a typical value, and the transaction IDs behind the figures for
drill-down, in newest-first activity order. Counts and totals follow
receipt item allocations where a confirmed receipt splits a transaction;
[Receipt item allocations](#receipt-item-allocations) states those count
semantics. Groups appear only when they
hold counting rows in the anchored period, in `CategoryKeys` order, and
the group total includes its categories and its **needs a category** rows.
Those rows hold a group key that has leaves, whatever source stored it:
the group is known and no leaf category applies yet, so the group reports
their amount, count, and IDs separately and no category row claims them.
In practice only inferred assignments hold a group key, as a provisional
hint, but the bucket does not depend on that provenance.

Rows with no valid category form the **Uncategorized** row, which is
always present and reads zero when nothing is uncategorized. The review
total and count cover every counting row: all groups plus Uncategorized.

Top merchants group the counting rows by
`domain.NormalizedMerchantKey` of the transaction name, with the most
frequent raw name as the exemplar (ties go to the earliest name). A name
with no merchant key is omitted from merchants but stays in the category
totals. Merchants sort by total descending, unknown totals last.

Recurring charges are counting rows claimed by an enabled schedule. They
are an overlapping listing with the schedule name beside each row, and
they are never added to the totals. A claimed card autopay never lists
here: the autopay itself is a structural transfer from a cash account to
the card, so it appears as a cash payment in the activity instead, and
the purchases it pays for are already-counted spending rows under their
own categories.

## Receipt item allocations

A confirmed receipt can split one transaction across categories. Only a
receipt in confirmed current state allocates: a confirmed slot is present,
no differing draft holds newer unsaved work, and the receipt fingerprint
still matches the transaction as it stands. That is the same rule the
receipt list label and the receipt view staleness derive in
[receipt evidence](receipts.md#http-and-storage-contract); the spending
package reuses it through `receipts.CurrentConfirmed` rather than
re-deriving it. Drafts and extraction results never allocate. When more
than one receipt on the transaction is in confirmed current state, or the
transaction amount is unknown, the transaction stays one allocation at
its own category.

Tax, tip, and discount (tax plus tip minus discount, nil counting zero)
prorate across all items with a known total, in integer cents by largest
remainder with ties going to the earlier item. An item with a category key
and a known total allocates its total plus its prorated share. An item
with no category allocates the same way to the transaction's own category,
and an item with a null total carries no amount of its own. An item whose
category the selection never counts as spending (`INCOME` or a
`TRANSFER_IN`/`TRANSFER_OUT` leaf) falls back to the transaction's own
category the same way, so a receipt item never moves money out of
spending; `TRANSFER_OUT_PAYMENTS_TO_PEOPLE` is the one transfer key that
counts as spending, so such an item allocates to itself. The remainder
(the transaction amount minus the allocated items) also takes the
transaction's own category, so a tip added after the receipt or a small
settlement drift lands there rather than being guessed into an item
category. If the allocated items would exceed the transaction amount, or
a prorated item amount would go negative, the whole transaction stays one
allocation. Allocations merge per category before they count.

Aggregation then follows the allocations:

- A transaction counts once in each category it allocates to, even when
  several items share that category, and once in each group it allocates
  to. The review count and total stay distinct transactions, so the
  category counts can sum past the review count.
- Totals sum allocated amounts, refunds keeping their negative sign from
  the selection above, and each category's drill-down lists the
  transaction once beside every other category it touches. Typical uses
  the same allocation-based period totals.
- Merchants, recurring charges, and the Details activity stay whole
  transactions: they list the transaction once at its full amount.
- When a transaction's allocation to a category differs from its full
  transaction amount, that category entry carries a partial allocation
  (`allocations`, and `needsCategoryAllocations` beside the
  needs-a-category figures) naming the transaction and its signed
  allocated amount. The Spending tab shows that portion in the drill row
  with the category row's sign convention, as `$9.00 of $60.00` for
  spending and `−$10.00 of −$60.00` for a refund. Fully allocated
  transactions carry no entry.

## Typical

**Typical** is the median of the preceding periods' totals for the same
group, category, or Uncategorized row. At most six preceding periods are
used, a period with no counting rows contributes $0, and fewer than three
preceding periods leaves the typical null. Any unknown preceding total
also leaves it null, because an unknown total is not a zero. An even
number of periods averages the two middle totals, rounded to cents.

Paycheck periods come from expanding the effective income schedules
backward from the anchored period, so their lengths match reality,
including an irregular cadence. A period before the first paycheck does
not exist, which is how the count of preceding periods falls below three.
Calendar months step back one month at a time and ordinarily have six
preceding periods. Either way, a preceding period that starts after
`cashAsOf` is absent rather than a known $0, so a far-future anchor can
fall below three preceding periods and read null.

## Activity and Safe Spending Details

The response `activity` field carries the server-selected recorded
activity for the received period: the spending rows and cash payment
rows Safe Spending Details renders, with the total, the per-card totals,
the cash payments total, and the combined count. It uses the summary
window (`periodStart` through `cashAsOf`, with per-card open statement
starts) and does not move with the anchor, so one field serves Details
while the anchored aggregates serve the review.

This placement is the smallest contract change that keeps one owner: the
Safe Spending summary response is unchanged, and Details reads its rows
from the spending review instead of re-deriving them. The frontend
selection in `safeSpendingActivity.ts` is deleted; that module keeps
presentation only, joining each served row to its saved record for the
shared transaction rows and applying the caller's display order, as
recorded in [Safe Spending](safe-spending.md#recorded-activity). Rows
arrive newest first; a client that needs the opposite order sorts by
`sortDate` locally.

## Spending tab

The Safe Spending sheet's **Spending** tab sits between Details and
Configure and shows the received period, the default anchor. One review
read serves both Details and Spending, keyed like the summary by model
revision, settings, and the transaction category fingerprint, so saving a
category in the shared detail sheet refetches the review once and the row
moves to its new category. Receipt writes invalidate the review read
explicitly, because a confirmed receipt changes the allocations without
changing any part of that key.

Groups render as sections in the frontend spending-first display order
(`transactionCategoryGroupDisplayOrder`), so transit, gas, and ride shares
sit side by side under Getting around. Every label comes from the frontend
label map; served keys stay permanent identifiers. A category row shows
its total, its count with average (`14 × $23.00 avg`), and `usually
$210.00` when a typical value exists. A null typical renders no comparison
text, which is the common case until three preceding periods exist. An
unknown total or average reads `Unavailable`, never $0. A group with
needs-a-category rows carries a **Needs a category** row, and counting
transactions with no valid category carry the **Uncategorized** row, each
only when they hold rows.

Tapping a row expands the shared transaction rows with their shared
indicators, in the sheet's shared display order. A transaction allocated
only in part to the tapped category shows that portion against its full
amount (`$9.00 of $60.00`); every other drill row shows its full amount.
Each transaction opens
the shared detail sheet, where the category picker refines the category.
Top merchants (the first five in the server's total order) drill down the
same way. Recurring charges list beside each row's schedule name and date
and open the same detail sheet; they overlap the totals and are never
added to them. No copy judges the spending, and no score or good/bad
color carries meaning.

## Boundaries

- The endpoint is read-only. It writes nothing and changes no model,
  category, or schedule state.
- A group or category with no counting rows in the anchored period is
  omitted rather than reported as zero. Its typical value would still
  compare against the periods that hold it.
- Preceding periods use plain period bounds for card rows, while the
  current received period uses the open-statement window. A card row dated
  before the current period start but inside the open statement therefore
  counts in both the current period and its own preceding period. The
  typical value is a comparison baseline, not a partition of history.
