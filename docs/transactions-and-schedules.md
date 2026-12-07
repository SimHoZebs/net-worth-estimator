# Transactions and schedules

Alex expects $900 in rent on May 1. Alex saves a **schedule**, a rule for when a movement is expected and how much it should be. The rule generates a dated **occurrence** on May 1 and then on the first of each following month. On May 2 the bank reports a $900 withdrawal. That **transaction** records a particular movement with its own dates, amount, and accounts.

Alex can link the withdrawal to the May 1 occurrence with an **occurrence claim**. The withdrawal keeps its May 2 date; the claim suppresses the May 1 estimate. A claim must point to a date the schedule actually generates, and only one transaction can claim that schedule and date. The app can also claim a bank row when its route, merchant or name, date and amount produce a single eligible match.

![The recorded May 2 rent payment claims the May 1 scheduled occurrence. Only the May 2 payment counts.](diagrams/transactions-and-schedules.svg)

## What moves and when

A movement from outside the model into checking is an inflow. A movement out of checking to a merchant is an outflow. A transfer from checking to savings changes both balances but does not create new wealth. If the bank reports the withdrawal and deposit separately, a confirmed match lets the app treat them as the two sides of one transfer. A [category](categories.md) labels spending; the source and destinations determine how balances move.

The **occurred date** describes when the transaction happened. The **posted date** describes when the bank booked it. A card authorization can be pending with no posted date. Bank sync initially excludes such a hold from balances. Claiming a pending hold can enable it without inventing a posted date; [settlement](bank-sync.md) later fills in the bank's posted facts. If the hold disappears without posting, its claim no longer suppresses the planned movement.

An enabled schedule participates in the plan; disabling it keeps its definition but stops its projected movements. A schedule can also end on a chosen date. Neither action deletes transactions that already happened.

## How a schedule gets its amount

| Amount rule | Example |
| --- | --- |
| Fixed amount | Rent requests $900 every month. |
| Calculated amount | A savings transfer requests 10% of the latest realized paycheck. The referenced amount must already be available when the transfer is calculated; matching dates alone do not establish that order. |
| Claimed average | A utility bill uses its fallback before enough usable claims exist, then estimates from recorded payments. Its robust average discounts unusual spikes so one exceptional bill does not become the ordinary forecast. |

The amount requested is separate from the amount that can move. For example, a transfer that requests $100 from an account whose floor leaves only $70 available can move $70. The [projection](projection.md) records the difference.

| Behavior | Code |
| --- | --- |
| Movement, recurrence and application | `backend/internal/domain/transactions.go`, `backend/internal/domain/recurrence.go`, `backend/internal/domain/execution.go` |
| Claims and amount rules | `backend/internal/domain/auto_claim.go`, `backend/internal/domain/claimed_average.go`, `backend/internal/domain/amount_specs.go` |
| Row editing and settlement | `backend/internal/api/model/transactions.go`, `backend/internal/api/model/schedules.go`, `backend/internal/api/model/settle.go` |
