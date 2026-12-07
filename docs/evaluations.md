# Evaluations

Alex wants to know when savings will reach $5,000. A [projection](projection.md) gives Alex daily balances under the current plan. An **evaluation** asks a specific question of that result. Alex selects the savings account and the target once; the answer can then change when a paycheck or bill changes the plan.

| Question | Example |
| --- | --- |
| Net worth threshold | When does the value of Alex's assets minus debts first reach $100,000? |
| Account balance | When does savings reach $5,000? If the selected account is a grouped loan, the test uses its principal and interest together. |
| Transaction fulfillment | Can the movement Alex selected be funded as requested within the projection? |
| Cycle fulfillment | Will spending from the selected accounts stay within $800 for the cycle starting on the chosen day of the month? The result can include recorded spending in that cycle and simulated spending for the remainder. |
| Financial independence | When can Alex stop relying on employment income and meet the configured spending target for the required number of years? The settings describe which investment and income sources remain available and what may happen to principal. |

## How an answer is calculated

Most questions use the projection's completed balances and payment events. For example, the savings question looks for the first crossing of a target balance. Financial independence needs the simulation's state on a candidate date so it can test withdrawals and continuing income from that date under the configured plan. Finished balance rows alone do not say how that alternative would play out.

![A savings goal reads daily balances. Financial independence tests the plan from a candidate date. Both produce a server verdict.](diagrams/evaluations.svg)

Each question kind registers one definition that connects settings validation, calculation, result format and verdict. The same definition is used when the server calculates directly and when it builds saved results. Definitions that refer to accounts also describe those references, so deleting or replacing an account can be handled consistently. For example, a check whose selected account no longer exists can report a diagnostic instead of evaluating a different account.

## What appears on screen

The server supplies the verdict. **Satisfied** means the result met the configured test, and **Not satisfied** means it did not. **Warning** calls attention to a problem with an input or result; **Indeterminate** means there is no answer, for example when the projection is unavailable. Some questions use outcomes across sampled paths when a range is available. The browser displays the returned verdict instead of independently deciding success from a rounded figure.

Pausing an evaluation keeps its settings without running the question. Pinning chooses which evaluations to show on Outlook. It does not change the question or the simulation.

| Behavior | Code |
| --- | --- |
| Definition registration, settings and verdicts | `backend/internal/domain/project.go`, `backend/internal/domain/evaluation_runtime.go`, `backend/internal/domain/evaluation_config.go` |
| Re-running from a candidate date | `backend/internal/domain/evaluation_fi.go` |
| Editing and pinning | `backend/internal/api/model/evaluations.go`, `backend/internal/api/model/pinned.go`, `frontend/src/pages/EvaluationsPage.tsx` |
