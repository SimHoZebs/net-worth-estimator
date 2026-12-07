# Analysis

Alex's bank reports three deposits from the same employer, about two weeks apart. Analysis can suggest that the deposits are a repeating paycheck, show the transactions behind that conclusion, and estimate their usual amount. A **finding** is that saved suggestion with its evidence. Alex can review it before deciding whether to use it in the plan.

## What the app looks for

| Evidence | What it can support |
| --- | --- |
| Deposits marked as payroll, or a series of similar deposits | Income and, once there is enough repetition, a cadence and typical amount. One payroll deposit can support an income finding without proving how often it arrives. |
| Regular payments of similar amounts to the same merchant | A recurring payment, sometimes with a more specific interpretation such as rent, utilities, auto insurance, or a card payment. |
| A withdrawal and an equal deposit on different accounts within a short window | A possible transfer between Alex's accounts. Confirming couples the two recorded sides, so views can count the transfer once. |
| A financing provider and a descriptor naming its installment product, or repeated equal repayments | A possible buy-now-pay-later payment. The evidence does not establish the balance left on the plan. |
| A bank-supplied card type, or a negative posted balance paired with available credit | A credit-card suggestion. A familiar issuer name can support those signals but does not decide alone. |
| Card payments that equal the balance at candidate closing dates, or finance charges posted at close | A suggested statement closing day. A tie leaves it unknown. A strong result can fill an untouched, unknown day on a declared credit card; an explicit user choice or clear takes precedence. |

Rent illustrates why Analysis separates the evidence from the answer. A monthly $1,200 payment through [RentCafe](https://www.rentcafe.com/residentservices/apartmentsforrent/userlogin.aspx) or [ClickPay](https://site.clickpay.com/for-residents/) can be rent, but property portals also collect utilities, deposits, and other charges. [Bilt](https://www.bilt.com/card) can represent rent, a mortgage, or card spending. The app reads the bank's descriptions and the pattern of settled outflows, without contacting the named platform. A platform name alone is insufficient.

## When a finding changes

Bank sync saves the evidence first. The background worker checks for changes to that saved evidence and can look again when transactions are changed or removed. It calculates against a consistent copy of the inputs, then publishes only if those inputs are still current. If a new sync arrives during a run, a result based on the older evidence cannot replace a newer one. Identical repeat feeds do not trigger another run, and a failed analysis can retry without rolling back the successful sync.

A finding is **stale** when relevant evidence changed and it has not been checked again. It is **withdrawn** if the evidence no longer supports it. A **dismissed** finding was hidden by the user. Rechecking a continuing finding preserves its identity and the user's review. Confirming or rejecting saves feedback separately from the bank evidence; hiding or restoring a finding is not a training label.

Some payment findings can ask a **judgment provider**, an optional service that interprets the app's prepared evidence. The supplied machine-learning service can refine a payment classification. The app can still publish its rule-based findings when no provider is configured or the service cannot answer. A provider's response does not edit transactions, set up schedules or override Alex's recorded answer.

## Turn a pattern into a plan

Alex can preview a new biweekly paycheck schedule from the finding, or link the pattern to an existing schedule. Saving records the review and links eligible recorded transactions to the dates they replace, so a paycheck is not counted as both a deposit and a forecast. Previewing leaves the model unchanged. The saved link remembers the merchant identity behind the pattern so later syncs can still match it after Alex renames the schedule.

![Saved bank deposits become a paycheck finding. Alex can save a schedule or record a review without making a schedule.](diagrams/analysis.svg)

| Behavior | Code |
| --- | --- |
| Background runs and payment findings | `backend/internal/analysis/runner.go`, `backend/internal/analysis/payment_patterns.go`, `backend/internal/analysis/payment_classifications.go` |
| Optional judgment and feedback | `backend/internal/judgment`, `ml` |
| Reviewing findings and saving schedules | `backend/internal/api/analyses`, `backend/internal/analysis/pattern_to_new_schedule.go`, `backend/internal/analysis/pattern_to_existing_schedule.go` |
