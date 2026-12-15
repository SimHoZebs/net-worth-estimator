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

- Only an owner-disabled settled transaction shows **Excluded from account**,
  and its menu toggle reads "Exclude from account" / "Include in account".
  A disabled schedule shows **Excluded from projections**, and its toggle
  reads "Exclude from projections" / "Include in projections". A pending
  or void bank row is recorded bank evidence with its own label, never an
  exclusion. Settled bank rows participate like manual actuals once
  imported.
- Participation has named rules. **Execution**: enabled alone
  decides whether a recorded row moves current and projected balances,
  and sync stores pending and void rows disabled. **Evidence**: Safe
  Spending and card statements count a row that is enabled or pending
  and not void. **Confirmed payment**: a statement payment counts only
  when it is enabled, not pending, and not void, so a pending credit is
  not confirmed. **Settled only** also names the analysis rule: bank-evidence
  rows count for income, BNPL, closing-day, transfer, and stream detection
  only when neither pending nor void, and the analysis snapshot carries no
  enabled or claim state, so a claimed pending hold forms no pattern until
  it settles. The same settled side gates posted-basis checkpoint coverage
  and posted statement evidence inside Safe Spending, receipt attachment,
  and the requirement that a settled row carry a posted time. **Sharing
  feed**: a row is eligible for sharing-policy coverage whenever it is not
  void, so pending and owner-disabled rows qualify like settled ones.
  **Unclaimed pending hold**: sync repricing selects pending, non-void rows
  carrying no occurrence claim. Funding-gap
  recorded entries and the claimed-average
  baseline follow execution for claimed rows, so a claimed pending hold
  that already executed counts there as well. The six-state application
  is the participation matrix in
  [pending settlement](pending-settlement.md#participation-matrix).
- A bank hold that vanished without a posted charge shows **Did not post**; a live
  hold shows **Pending**.

## C. Projection and range

Two computations over the same saved model. The **projection** is the single calculated path. The **range** is a percentile band across sampled scenarios.

- **Scenario** names one sampled assumption set, as in "80% of 400 scenarios".
- **Net worth change since first sync** is the net worth now minus the net worth recorded at the first bank-sync checkpoint instant: the earliest exact observation time among balance checks whose source is a bank sync, applied through the same recorded-history application as the current position, so no timeline row needs to exist on that day. Its **baseline** is that recorded net worth. The change is shown with a fraction: the change divided by the absolute baseline, absent when the baseline is zero. Displayed as "+$X (+Y%) since first sync · <date of the first sync instant>". Served fields `changeSinceFirstSync` on the current position and `summary.changeSinceFirstSync` on the projection; the statistic is absent when no bank-sync checkpoint exists at or before the cut. Mechanism: the current position in [Applying Recorded History and Checkpoints](../TECHNICAL_OVERVIEW.md#7-applying-recorded-history-and-checkpoints).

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

`EvaluationRegistry` in `backend/internal/domain/evaluation_runtime.go` owns the registered definitions; cycle fulfillment is shipped (`cycleFulfillmentDefinition` in `backend/internal/domain/evaluation_cycle.go`).

## F. Income evidence

**Analysis** is a versioned inference over saved evidence. It produces findings
with reasons and uncertainty. Analysis runs independently of account sync and
does not change the saved financial model. BNPL detection is an Analysis. Income
evidence is the result of `payments` Analysis.

An inference from recorded recurring external inflows, such as an annualized estimate of net pay. The highest annualized candidate is the main consistent inflow when currencies are comparable, ranked without asking the user to state it. It never changes planned income and does not establish bank provenance. A replaceable judgment provider may refine the assessment; it may be automated or human-operated. Explicit feedback is audited independently of whether the provider learns from it. Hide and restore are never labels.

Use **income evidence**. Its parts stay distinct: **deposit** (the record), **cadence** (the observed pattern), **estimate** (the annualized figure), **provenance** (where it came from).

**Likely income** is the income evidence served read-only on the financial profile: the highest annualized candidate with established repetition, marked the main consistent inflow, with its annualized estimate, currency, merchant, and cadence. It is income evidence, never planned income, and it never changes planned income. When no candidate carries established repetition or ranking is withheld because candidate currencies differ or are missing, likely income is absent and the profile names why.

## G. Financial model and user scope

The **financial model** is the collection of accounts, transactions, balance checks, schedules, payment terms, planned purchases, and evaluations. The **saved model** is its saved state, used for calculation and import/export.

The **user** owns those records. **Account** means a financial account.

The financial model is the combined input for calculation and import/export. It does not make account maintenance or recorded activity part of the simulation lifecycle. Forecast outcomes and evidence Analysis each have their own lifecycle.

A **guest** is a provisioned user with limited assigned permissions. Guest access uses the same user resource and data tables as other users.

The **financial profile** is the per-user record beside the model: the user's current city, **monthly savings goal**, optional stated annual income, and onboarding stamp. It is distinct from the identity profile, which holds only the display name. The monthly savings goal is the goal in dollars for each calendar month, split across that month's paychecks (see Safe spending). The profile describes the person, so replacing or clearing the financial model leaves it untouched. A user with no stored profile reads as city absent, goal zero, stated income absent, and no onboarding stamp.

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
stay known. A statement's **billed amount** at close does not change when a later
credit posts; only its **outstanding remainder**, which Safe Spending uses for
the cash check, falls. **Apply payment**
records which statement a posted card payment covers. The **remaining statement
balance** is the billed amount less payments applied to it, so an unapplied
credit leaves it unchanged. A statement is
**paid in full** when that amount reaches zero. A suggestion alone does not
apply the payment.

## I. Safe spending

The Safe Spending card answers one question per total. Use one name per
concept in copy and documentation. The names are normative here; the
mechanisms live in [Safe Spending](safe-spending.md). Served fields are the
calculation authority; the quoted labels are the exact interface strings.

- A **paycheck** is a scheduled occurrence of a selected income schedule, using the recorded amount once it is claimed. Mechanism: [Paycheck funding](safe-spending.md#paycheck-funding).
- A **paycheck period** runs from its paycheck through the day before the next paycheck. Served field `date`. Mechanism: [Dates](safe-spending.md#dates).
- A **paycheck ledger** is the ordered list of paycheck periods from the latest received paycheck, or the first upcoming one when none has been received, through the income horizon; a received paycheck is dated on or before the cash cut. Served field `paychecks`. Mechanism: [Paycheck funding](safe-spending.md#paycheck-funding).
- **Left for card spending** is the room a paycheck leaves for card spending after the statements it pays, in-period bills, savings goal, and planned purchases, in cents; it is signed and null when any input is unknown. Displayed as "Left for card spending". Served fields `left`, `purchasesTotal`, `statements[].amount`, `statements[].outstanding`. Mechanism: [Paycheck funding](safe-spending.md#paycheck-funding).
- **Open card cycles** are currently accumulating card statements. Mechanism: [Card display](safe-spending.md#card-display).
- **From income** is left plus the savings goal back: the room a paycheck alone leaves. It is signed and null when left is unknown. Displayed as "From income". Mechanism: [Paycheck funding](safe-spending.md#paycheck-funding).
- **After savings goal** is the served `left`, after the paycheck's savings goal share. It is signed and null when any input is unknown. Displayed as "After savings goal". Mechanism: [Paycheck funding](safe-spending.md#paycheck-funding).
- **With cash** is the lowest projected cash balance within a paycheck's period, on the same dated timeline that reports the overall guard; it is signed and null when cash is unknown or any event in the window is unpriced. Displayed as "With cash". Served field `cashLow`. Mechanism: [Future cash timeline](safe-spending.md#future-cash-timeline).
- **Spare cash** is spendable cash now after amounts due before the next paycheck; it is signed and never added to left. Displayed as "Spare cash". Served field `cash.spare`. Mechanism: [Cash check](safe-spending.md#cash-check).
- **From the … paycheck** names the Spare cash source on the Spare cash block: the latest received paycheck funds spare cash, omitted when none has been received. Displayed as "From the <date> paycheck". Served fields `received`, `paychecks`. Mechanism: [Cash check](safe-spending.md#cash-check).
- **Due before …** is money due before the next paycheck. Displayed as "Due before <Mon D>" ("Due before next paycheck" when the date is unknown). Served fields `cash.dueBeforeNextPaycheck`, `cash.available`, `cash.paycheckToday`. Mechanism: [Cash check](safe-spending.md#cash-check).
- **Cash** is spendable cash now. Displayed as "Cash". Served field `cash.available`. Mechanism: [Cash check](safe-spending.md#cash-check).
- **Today's paycheck** is a ledger paycheck dated exactly today that is not already in cash. Displayed as "Today's paycheck". Served field `cash.paycheckToday`. Mechanism: [Cash check](safe-spending.md#cash-check).
- The **monthly savings goal** is the financial profile's goal for one calendar month, split equally across the paychecks dated in that month. Served field `monthlySavingsGoal` on the profile. Mechanism: [Paycheck funding](safe-spending.md#paycheck-funding).
- A paycheck's **savings goal share** is that paycheck's slice of its month's monthly savings goal, computed in cents with remainder cents going to the month's earliest paychecks so the month's shares sum to the goal exactly. Displayed as "Savings goal". Served field `savingsGoal`. Mechanism: [Paycheck funding](safe-spending.md#paycheck-funding).
- **Details** is the Safe Spending side-sheet tab holding the **Spare cash breakdown**, the **Per-paycheck breakdown**, and recorded activity; **Spending** and **Configure** are the other two tabs. Displayed as "Details", "Spending", and "Configure". Mechanism: [Details](safe-spending.md#details).
- **Spare cash breakdown** lists cash now, amounts due before the next paycheck, and spare cash, with one row per counted contribution. Served fields `cash.available`, `cash.paycheckToday`, `cash.dueBeforeNextPaycheck`, `cash.dueItems`, `cash.spare`; due items carry `kind`, `date`, `amount`, `billId?`, `name?`, `cardAccountId?`, `purchaseId?`. Mechanism: [Details](safe-spending.md#details).
- **Per-paycheck breakdown** renders one `PaycheckSection` per shown paycheck, wider than the card's shown set. Served fields `shownPaychecks` (the shown paycheck dates, in ledger order), `paychecks`. Mechanism: [Details](safe-spending.md#details).
- **Spending on open statements** is the drawer card rows from each card's open statement start. Displayed as "Spending on open statements". Mechanism: [Recorded activity](safe-spending.md#recorded-activity).
- **Cash payments this period** is the drawer cash rows from `periodStart`. Displayed as "Cash payments this period". Mechanism: [Recorded activity](safe-spending.md#recorded-activity).
- A **cash account** is a selected non-debt account whose balance evidence counts as spendable cash. Displayed as "Cash accounts". Mechanism: [Settings](safe-spending.md#settings).
- A **bill** is a scheduled payment the card tracks, shown per paycheck as **Bills paid** and **Bills scheduled**. Mechanism: [Paycheck funding](safe-spending.md#paycheck-funding).
- **Bills paid** are the in-period direct bills already paid or held; **Bills scheduled** are the unpaid remainder. Displayed as "Bills paid" and "Bills scheduled". Served fields `billsPaid`, `billsScheduled`, `bills`. Mechanism: [Card display](safe-spending.md#card-display).
- **Short by** is the dated cash guard: the lowest projected cash before a scheduled payment. Displayed as "Short by", "Short by $X before a scheduled payment", or "Drops to −$X before a later payment". Served field `forecastCashRoom`. Mechanism: [Future cash timeline](safe-spending.md#future-cash-timeline).
- A **card payoff day** is the configured day of month whose close the card payoff covers. Displayed as "card payoff day". Served field `cardPayoffDay`. Mechanism: [Settings](safe-spending.md#settings).

## J. Spending review

The spending review lays out recorded spending for one anchored period. Use one name per concept in copy and documentation. The names are normative here; the mechanisms live in [Spending review](spending-review.md). Served fields are the calculation authority.

- A **spending review** is the anchored-period breakdown of recorded spending by category group and category, with merchants and recurring charges beside it. Served field `GET /v1/spending-review`. Mechanism: [Endpoint and anchor](spending-review.md#endpoint-and-anchor).
- A **period anchor** is the date selecting the reviewed period, defaulting to the cash cut. Served field `anchor`. Mechanism: [Endpoint and anchor](spending-review.md#endpoint-and-anchor).
- An **anchored period** is the paycheck period or calendar month containing the anchor. Served fields `periodKind`, `periodStart`, `periodEnd`, `through`. Mechanism: [Endpoint and anchor](spending-review.md#endpoint-and-anchor).
- **Typical** is the median of the preceding periods' totals for one group, category, or the Uncategorized row, null below three preceding periods. Served fields `typical`. Mechanism: [Typical](spending-review.md#typical).
- **Needs a category** marks counting rows whose category is a group key with leaves: the group is known and no leaf applies yet. Served fields `needsCategoryTotal`, `needsCategoryCount`, `needsCategoryTransactionIds`. Mechanism: [Aggregation](spending-review.md#aggregation).
- **Uncategorized** is the row for counting transactions with no valid category assignment. Served field `uncategorized`. Mechanism: [Aggregation](spending-review.md#aggregation).
- **Payments to people** are spending in the `TRANSFER_OUT` group. Category key `TRANSFER_OUT_PAYMENTS_TO_PEOPLE`. Mechanism: [Selection](spending-review.md#selection).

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
