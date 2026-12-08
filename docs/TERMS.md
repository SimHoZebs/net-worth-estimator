# Terminology

One name per concept. This file is normative: when another document or a string in the interface disagrees, this file wins. `PRODUCT_INTENT.md` §4 defines the concepts; the names live only here.

Use these names in product copy and documentation. Code and API contracts use `FinancialModel` for the complete financial model and `model` for its value. The engine stores **transactions** and **schedules**; the physical tables keep their established storage names.

## A. Transaction

A recorded movement of money into, out of, or between accounts.

Use **transaction** for a recorded movement. The saved model's "Transactions" tab holds schedules and transactions you edit. An account's activity view holds the entries the engine computed from those records.

- A standing instruction is a **schedule**; a dated single movement is **one-time**.
- A record supplied by a source is a **deposit** or **withdrawal**.
- A transaction recorded as an occurrence of a schedule fulfills the occurrence the schedule guessed; the occurrence happened when the transaction happened.
- The link is a **claim**: the transaction claims that occurrence. A schedule never points at a transaction. A claim names the guessed occurrence date, never the transaction's own day; recorded rows display and sort by their own day.
- Claiming a pending bank hold keeps it pending and only enables it so it participates; the normal same-key settlement fills the real posted date.
- Starting a schedule from a transaction creates a separate schedule and claims the transaction's date as its first occurrence. The transaction stays recorded and unchanged.
- Ending a schedule with a transaction records the one-time movement that happened and removes the schedule.

## B. Balance check

A recorded account total that authoritatively resets that account at its
exact observation time. Several checks per account per day survive. A later
check replaces the earlier total at its own instant; arrival order does not
change chronology.

Use **balance check**. Its date column is **balance**; its tab is "Balance checks".
**Observed total** is the latest balance check balance at the requested cut.
**Current balance** is that observed total plus later recorded actual
transactions. Unclaimed scheduled guesses do not change current balance.
Source identifies provenance and idempotency, not balance mathematics.
Recorded-history application order is owned in
[Applying Recorded History and Checkpoints](../TECHNICAL_OVERVIEW.md#7-applying-recorded-history-and-checkpoints).

- Only an owner-disabled row shows **Excluded from account**. A
  pending or void bank row is recorded bank evidence. Settled bank rows
  participate like manual actuals once imported. Enabled alone decides
  execution: sync translation stores pending and void rows disabled, so
  they never move balances until settlement converts them enabled.
- A bank hold that vanished without a posted charge shows **Did not post**; a live
  hold shows **Pending**.

## C. Projection and range

Two computations over the same saved model. The **projection** is the single calculated path. The **range** is a percentile band across sampled scenarios.

- **Scenario** names one sampled assumption set, as in "80% of 400 scenarios".

## D. Changes

Base edits save immediately and invalidate affected calculations. Components request a new projection only when they need its result.

- The saved result in a comparison is the **saved model**.

## E. Evaluation

A named question asked of a projection, with a stored configuration and a result.

Use **evaluation**. The three roles below are distinct and stay distinct:

- **verdict** — the summary block on the outlook
- **constraint** — the binding limit that stopped a transaction
- **shortfall** — the gap between what a transaction requested and what funded it

Use **Funding gaps** for the default transaction-funding evaluation and its outlook summary. Use **Funding gap** for one inspector item and **No projected funding gaps** for a clear result. Keep custom evaluation names. `transactionFulfillment` remains the engine's storage and API identifier; the stored default name "Transaction fulfillment" displays as "Funding gaps" without a data rewrite.

`EvaluationTypeOrder` in `backend/internal/types/model.go` fixes the display order of the evaluation tables: financial independence, net-worth threshold, account balance, Funding gaps, cycle fulfillment. `EvaluationRegistry` in `backend/internal/domain/evaluation_runtime.go` owns the registered definitions; cycle fulfillment is shipped (`cycleFulfillmentDefinition` in `backend/internal/domain/evaluation_cycle.go`).

## F. Income evidence

**Analysis** is a versioned inference over saved evidence. It produces findings
with reasons and uncertainty. Analysis runs independently of account sync and
does not change the saved financial model. BNPL detection is an Analysis. Income
evidence is the result of `payments` Analysis.

An inference from recorded recurring external inflows, such as an annualized estimate of net pay. The highest annualized candidate is the main consistent inflow when currencies are comparable, ranked without asking the user to state it. It never changes planned income and does not establish bank provenance. A replaceable judgment provider may refine the assessment; it may be automated or human-operated. Explicit feedback is audited independently of whether the provider learns from it. Hide and restore are never labels.

Use **income evidence**. Its parts stay distinct: **deposit** (the record), **cadence** (the observed pattern), **estimate** (the annualized figure), **provenance** (where it came from).

## G. Financial model and user scope

The **financial model** is the collection of accounts, transactions, balance checks, schedules, payment terms, planned purchases, and evaluations. The **saved model** is its saved state, used for calculation and import/export.

The **user** owns those records. **Account** means a financial account.

The financial model is the combined input for calculation and import/export. It does not make account maintenance or recorded activity part of the simulation lifecycle. Forecast outcomes and evidence Analysis each have their own lifecycle.

A **guest** is a provisioned user with limited assigned permissions. Guest access uses the same user resource and data tables as other users.

Base forms save changes directly. Failed submissions retain their fields in the form for retry.

## H. Credit card statements

A **credit card** is an account kind that contributes to debts, not available
cash. The account kind does not establish which purchases have been imported.

A **statement** is derived for each close in a card's history from its
**statement closing day** and recorded bank evidence. The statement closing
day is a credit-card-only account property, an integer day 1..31 (day 31 means
the last day of a shorter month); it may be **unknown**, in which case no
statement is derived for that card and no close date is fabricated. Only a
credit card may carry a statement closing day; a non-card account always has
none. The **statement balance**
is the balance at the close derived from the nearest bank observation and the
recorded activity between them. Posted activity after the latest observation
at or before the close is applied forward through the close, and posted
activity between the close and the earliest observation after the close is
removed in reverse. The open cycle is an estimate until it closes. A close is
unknown only without any observation or with an unresolved movement in
between, never zero and never a guess from a closing day or a current balance.
Payment terms supply the **due date**; a card without terms has no known due
date.

A closing day carries **provenance**: **owner** when the owner set or
cleared the day, **detected** when closing-day detection filled an unknown
day, and none when the day was never set. The server sets provenance on
every account write and never accepts it from a client. An owner clear
leaves the day empty with owner provenance, which blocks later auto-fill;
changing a card to another kind clears the day and its provenance. Only a
credit card may carry provenance, and detected provenance requires a day.

A **card payment** is a movement to a credit card. A payment from a cash or
investment account, a bank payment with no source account, a merchant refund,
and a transfer from another card are all **card credits**. Every card credit to
a tracked card is applied to the oldest unpaid statement first, the way the
card issuer applies it; any excess carries forward to the next statement and
never back. A transfer between two tracked cards keeps its charge leg on the
source card and its payment leg on the destination card. A split credit with
more than one destination has no per-card share and leaves the outstanding
remainder of every statement on that card unknown; billed amounts at close
stay known. A pending credit is not confirmed and keeps the conservative
gate. A statement's **billed amount** at close does not change when a later
credit posts; only its **outstanding remainder**, which Safe Spending uses for
the cash check, falls. **Apply payment**
records which statement a posted card payment covers. The **remaining statement
balance** is the billed amount less payments applied to it, so an unapplied
credit leaves it unchanged. A statement is
**paid in full** when that amount reaches zero. A suggestion alone does not
apply the payment.

## I. Safe spending

The Safe Spending card answers one question per total. Use one name per
concept in copy and documentation. The summary fields in parentheses are the
calculation authority; the quoted labels are the exact interface strings.

- A **paycheck** is a scheduled occurrence of a selected income schedule,
  using the recorded amount once it is claimed.
- A **paycheck period** runs from its paycheck through the day before the
  next paycheck (`date` through `periodEnd`).
- A **paycheck ledger** is the ordered list of paycheck periods from the
  latest received paycheck through the income horizon (`paychecks`).
  A received paycheck is one dated on or before the cash cut.
- **Left for card spending** = `paycheck amount − card statements it pays −
  in-period direct bills − savings goal − planned purchases`, in cents
  (`left`, `purchasesTotal`; each statement's billed amount at close, or
  charges so far plus scheduled charges; payments never reduce it;
  `statements[].amount`, `statements[].outstanding` for the remainder
  still owed used by the cash check and timeline). It is signed and null
  when any input is unknown. Only paychecks with a live statement feeding
  them are published; a received paycheck that no live statement feeds is
  omitted. Displayed as "Left for card spending". On the Safe Spending
  card each paycheck's value under this label is **From income**, not the
  served `left`: served `left` plus `savingsGoal`, in integer cents. It
  shows room before the savings goal rather than a hard spending limit; a
  negative value keeps the danger tone when From income is below zero; an
  unknown value reads "Unavailable".
- **Open card cycles** are currently accumulating card statements. On the
  Safe Spending card, every shown paycheck is a section whose heading is
  "<Mon D> paycheck", followed by **Left for card spending**, the
  **Savings goal** status when the paycheck has a goal, open card cycles,
  and bills. Closed and scheduled cycles are not rendered. Each
  open-cycle row shows the card's account icon and name, captioned with
  its cycle dates (`<start> – <close>`). Rows sort by `close` ascending,
  tie-broken by effective card order; no per-cycle amount, paycheck name,
  status marker, or indentation is added. The card shows only paychecks
  paying at least one open card cycle, in ledger order; paychecks without
  an open cycle are dropped entirely — including the latest received
  paycheck kept for its bills and the next paycheck when it has no open
  cycle — with no contiguity padding. Dropping a paycheck from the card changes no amount: its unpaid bills dated before the next paycheck still count in **Due before …**, and the Details tab still shows it when it falls inside the Details range. If no paycheck
  pays an open card cycle, the card shows **Spare cash** and no paycheck
  sections. On this card per paycheck, **Left for card spending** shows
  **From income** and **Savings goal** shows which part of **G** is kept;
  **From income**, **After savings goal** and **With cash** show as
  separate labels on Planned purchases paycheck sections.
- **From income** is the paycheck minus the card statements it pays, the
  direct bills in its period and the planned purchases, which is left plus
  the savings goal back. It shows whether the paycheck alone covered its
  statements and bills. It is signed and null when left is unknown.
  Displayed as "From income" on Planned purchases; on Safe Spending it is
  the value under **Left for card spending**.
- **Savings goal** on Safe Spending reports which part of the per-paycheck
  savings goal **G** > 0 remains protected when served `left` dips into
  the goal; it does not make ordinary goal-setting into overspending. Let
  **K** = **G** + served `left`, in cents:
  - served `left` ≥ 0 → `$G kept`, normal tone;
  - −**G** ≤ served `left` < 0 → `$K of $G kept`, warning tone;
  - served `left` < −**G** (From income < 0) → "Missed", danger tone;
  - served `left` unknown → "Unavailable".

  No row is shown when **G** = 0. Displayed as "Savings goal".

- **After savings goal** is the served `left`: From income minus the
  per-paycheck savings goal. It is signed and null when any input is
  unknown. Displayed as "After savings goal" on Planned purchases.
- **With cash** is the lowest projected cash balance within that paycheck's
  period (`cashLow`), on the same dated timeline that reports the overall
  guard. The first published paycheck's window starts at the cash cut using
  the cash available now, so a dip between the cut and an upcoming first
  paycheck counts in that paycheck's With cash; every later paycheck's window
  starts on its paycheck date once that day's income has landed, so its low
  is the minimum after each dated checkpoint inside the window and never
  the pre-paycheck carried balance, and a window with no dated checkpoint
  keeps the carried balance. Savings goals never
  enter it, and set-asides never enter it; only the placed-purchase debits
  count. It is signed and null when cash is unknown or any event in the
  window is unpriced. Displayed as "With cash".
  A negative value keeps the danger tone with a minus sign; zero and
  positive values keep the normal tone; an unknown value reads "Unavailable".
- **Spare cash** is cash now, plus a ledger paycheck dated exactly today that
  is not already in cash, minus the direct bills and card payoffs dated
  before the next paycheck (`cash.spare`). Placed purchases count in the
  amount due (`cash.dueBeforeNextPaycheck`): a placed cash purchase dated
  before the next paycheck, and a card purchase whose payoff falls before it;
  set-asides are not cash movements. It is signed and never added to
  left. Displayed as "Spare cash".
- **From the … paycheck** names the reserve source on the Spare cash block:
  spare cash is funded from the latest received paycheck (`received: true`,
  the last such entry in `paychecks`). Displayed as "From the <date>
  paycheck" with the paycheck date in `<time>`. Omitted when no paycheck
  has been received; the paycheck's own bills are listed under **Bills
  paid** and **Bills scheduled** on that paycheck when it is shown in
  Details, never its card statements. Dropping a paycheck from the card changes no amount; its unpaid bills dated before the next paycheck still count in **Due before …**.
- **Due before …** is the cash-pool segment for money due
  before the next paycheck (`cash.dueBeforeNextPaycheck`); with **Spare
  cash** it splits cash now in a segmented bar. Displayed as "Due before <Mon D>"
  ("Due before next paycheck" when the date is unknown). The bar shows only
  when cash now, due and spare are all known and nonnegative; otherwise the
  text caption remains. The window is strictly before the paycheck date;
  anything dated on paycheck date is excluded. **Cash** and **Today's paycheck**
  (`cash.available`, `cash.paycheckToday`) are kept on the caption.
- **Cash** is spendable cash now (`cash.available`). Displayed as "Cash".
- **Today's paycheck** is a ledger paycheck dated exactly today that is not
  already in cash (`cash.paycheckToday`). Displayed as "Today's paycheck".
- A **savings goal per paycheck** is the monthly savings target applied once
  to each paycheck (`savingsGoal` on each paycheck, `savingsTarget` in
  settings). Displayed as "Savings goal per paycheck".
- **Details** is the Safe Spending side-sheet tab (renamed from
  Transactions) holding the **Spare cash breakdown**, the **Per-paycheck
  breakdown**, and recorded activity; **Configure** is the other tab. The
  card's **Details** link opens it. The transaction count stays on the tab.
- **Spare cash breakdown** lists **Cash**, **Today's paycheck** when
  present, **Due before …** (`cash.dueBeforeNextPaycheck`, displayed as
  "Due before <Mon D>" or "Due before next paycheck"; `Unavailable` when
  null), one indented row per `cash.dueItems` contribution in date order,
  then **Spare cash**. Due rows read `<Mon D> <name>`; a `bill` uses the
  bill name, a `statement` reads `<card name> statement`, a `purchase` uses
  the purchase's display name. `cash.dueItems` (never null) items carry
  `kind` (`bill`, `statement`, `purchase`), `date`, `amount` (null when
  unknown), `billId?`, `name?` (bill name), `cardAccountId?`, `close?`
  (statement close), `purchaseId?`. Contributions whose known amount is
  exactly zero in cents are omitted. When `cash.dueBeforeNextPaycheck`
  is known, item amounts sum to it exactly in cents; when it is unknown,
  items still list what was found, with null `amount` for the unknown ones.
- **Per-paycheck breakdown** renders one `PaycheckSection` per shown paycheck
  (`shownPaychecks`); statement segments name the card and cycle dates
  ("<card name> · <start> – <close>", e.g. "Card D · Nov 28 – Dec 27"),
  keeping `paid` on a fully paid closed statement. `PaycheckSection`
  applies the naming generally, including Planned purchases. No navigation
  is added. The Details set is wider than the card's shown-paycheck set:
  `shownPaychecks` returns a contiguous range of `paychecks`. Let
  **Default** be the first paycheck not yet received, or the last
  published paycheck when all are received. Let **ReceivedWithBills** be
  the latest received paycheck when any bill row on it is shown under the
  itemized-row cutoff. The range starts at the earliest of the first
  paycheck paying an open statement, **Default**, and **ReceivedWithBills**;
  it ends at the later of the last paycheck paying an open statement,
  **Default**, and **ReceivedWithBills**; later paychecks are omitted. A
  paycheck without an open cycle still renders here when inside the range,
  including a received paycheck kept for its bills. Dropping a paycheck from the card changes no amount; its unpaid bills dated before the next paycheck still count in **Due before …**. With no open cycle on any paycheck the range is **Default** plus **ReceivedWithBills** when present; closed and scheduled statements do not
  extend the range.
- **Spending on open statements** is the drawer card rows from each card's
  open statement start. Displayed as "Spending on open statements".
- **Cash payments this period** is the drawer cash rows from `periodStart`.
  Displayed as "Cash payments this period".
- A **cash account** is a selected non-debt account whose balance evidence
  counts as spendable cash. Displayed as "Cash accounts".
- A **bill** is a scheduled payment the card tracks, shown per paycheck as
  **Bills paid** and **Bills scheduled**.
- **Bills paid** are the in-period direct bills already paid or held, with
  status paid or pending (`billsPaid` on each paycheck). **Bills scheduled**
  are the unpaid remainder (`billsScheduled`); itemized scheduled rows have
  status `unpaid` or `unknown`, itemized paid rows have status `paid` or
  `pending`. When known they sum to the period's bills in cents. Each
  paycheck carries its bill rows (`bills` on each paycheck); per shown
  paycheck the card lists them under those two labels. Bill rows are shown
  only for bills dated before the first day of the month after the cash
  cut; bills dated later are hidden, but their amounts remain in that
  paycheck's **Left for card spending**, and in the **Bills paid** /
  **Bills scheduled** totals on the Planned purchases paycheck section.
  On Safe Spending only itemized bill rows are shown per paycheck; no
  separate **Bills paid** / **Bills scheduled** totals are added. A
  missing or unparseable cash cut hides no itemized rows. Displayed as
  "Bills paid" and "Bills scheduled".
- **Short by** is the dated cash guard (`forecastCashRoom`): the lowest
  projected cash before a scheduled payment. Displayed as "Short by" on a
  negative Spare cash headline and, when spare cash is unknown, as "Short by
  $X before a scheduled payment". When spare cash is known and the timeline
  low is lower and negative, it is displayed as "Drops to −$X before a later
  payment".
- A **card payoff day** is the configured day of month whose close the card
  payoff covers. Displayed as "card payoff day".

## Verbs

| Action                   | Use                                    |
| ------------------------ | -------------------------------------- |
| compute the single path  | project (code, docs), calculate (copy) |
| compute the sampled band | calculate (copy)                       |
| send edits to the server | save                                   |
| read the model           | load (copy), read (code)               |
| load a model into SQLite | import                                 |
| sync a bank              | sync                                   |
| report model problems    | validate (code), fix (copy)            |

## Keeping the names

The interface is the surface these names appear on. Regression coverage for
interface names follows [TESTING.md](../TESTING.md#integration-suite).
