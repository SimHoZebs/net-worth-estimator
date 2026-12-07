# Projection

Alex has $750 in checking, expects $900 in rent on May 1, and expects a paycheck on May 3. The projection simulates the plan date by date. It can show whether rent can move in full on May 1, even if the balance looks healthy after payday. Outlook shows the resulting balance path and the movements behind it.

## Start from recorded money

A **balance check** records an observed balance at a particular instant. To establish the starting balance, the app takes the latest applicable check and applies subsequent recorded movements up to the starting cut. An April 30 check that already reflects an April 29 withdrawal prevents that withdrawal from reducing the balance again. If a check is missing, replay starts at zero. The app can compute the current position this way without running a future projection.

The projection also prepares the history needed by future rules. A rule that transfers 10% of the latest paycheck needs the paycheck amount as well as the opening balances. The simulated movements do not become recorded transactions and do not create balance checks.

## Apply planned movements

A [schedule](transactions-and-schedules.md) creates dated occurrences. A recorded transaction claiming one of those dates takes the place of that expected occurrence. On each date, the engine calculates what the remaining movements request, then applies them in order against account constraints. If rent requests $900 and checking has $750 with a balance floor of $0, the payment event records both the $900 request and the $750 that moved. The projection records daily account balances and net worth as well as those payment events. Money is reported to cents, with half-cent ties rounded away from zero at the output boundary.

![A $900 rent request from $750 checking with a $0 floor moves $750, falls $150 short, and leaves checking at $0.](diagrams/projection.svg)

## Show uncertainty without changing the plan

When configured amounts vary, the app repeats the simulation with different draws. This is the **Monte Carlo range**. For example, different investment returns can give Alex different December balances. The displayed 10th-to-90th percentile band contains the middle portion of the simulated results at a given date; it is conditional on the saved assumptions. A fixed seed repeats the same draws. When nothing can vary, the same path supplies every trial.

## Reuse a saved result

The app keeps one saved projection state per user for the normal Outlook window. A clean result with the matching window, time zone, engine version and evaluation inputs can be reused. A range request also checks the run settings before reusing saved statistics; an unseeded run can request fresh draws. A request with its own model or temporary changes computes separately.

When Alex changes the rent schedule, the old result is marked out of date. The next matching read rebuilds the full window and publishes its balances, events, statistics, and [evaluation answers](evaluations.md) together. A change to evaluation settings can invalidate the evaluation fingerprint even when no financial row changed. A different engine version discards the old derived result so the next read uses the new calculation; the account and transaction records remain intact.

| Behavior | Code |
| --- | --- |
| History, preparation and simulation | `backend/internal/domain/position.go`, `backend/internal/domain/prepare.go`, `backend/internal/domain/simulate.go` |
| Saved result and read paths | `backend/internal/api/projections` |
| Sampling and cent rounding | `backend/internal/domain/stochastic.go`, `backend/internal/money` |
