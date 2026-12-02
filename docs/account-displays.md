# Visible accounts and loans

An ordinary account displays one model account. A principal-plus-interest
loan displays one saved relationship owned by its principal account. The
principal account ID is also the visible account ID. No extra balance enters
net worth. Membership is explicit and never inferred from names.

The loan form creates two debt accounts, two opening balance checks, an
interest charge schedule, and an interest-first payment schedule in one
transaction. Interest uses principal only. The annual rate is divided by the
interest charge frequency through the existing occurrence-rate provider.
This is periodic simple interest, not lender-specific daily accrual or
capitalization. The form states the charge frequency explicitly.

Create a debt through **Add account → Account type → Debt**.
The principal, interest, and payment fields appear in that same account dialog.
Convert an existing account the same way through **Edit account → Account type → Debt**;
saving adopts its balance as principal with zero accrued interest.

Loan edits, including converted accounts, preserve account and schedule IDs and existing observations.
Only an explicit balance edit records a new pair of observations, except that
conversion always records the adopted pair so a prior cash-positive balance
cannot survive as the debt balance. Components
retain separate observation timestamps. A combined recorded total appears
only when both observations share the same instant. Modeled balances can
always be summed at the same projection cut.

Payment destination selection expands the visible account to interest, then
principal at the write boundary. The calculation engine still uses raw
account IDs. Account-balance goal checks use the combined balance when the
selected account owns a display relationship. Deleting a loan removes both components, their balance checks, managed schedules, and every dependent financial row atomically. Deleting either component deletes the whole visible loan. A bridge link or bank-owned balance check or transaction on any component blocks the entire deletion.

## Existing databases

Stop every API writer and run the shared target-image migration. Its verified
candidate-copy body provisions `account_displays`, writes a stored 1:1
passthrough display row for every account that lacks visible coverage, leaves
grouped loan displays untouched, and publishes only a verified candidate:

```sh
NET_WORTH_ESTIMATOR_DB=/data/waypoint.db /app/migrate.sh
```

Runtime and normal setup never convert existing accounts or infer relationships.

To link an existing loan pair, first run the shared migration, stop every API
writer, and retain a verified backup. Then use the unique loan-link tool with a reviewed
JSON file with `userId`, `principalId`, `interestId`,
`interestScheduleId`, `paymentScheduleId`, and `name`. Pass its path through
`--link` to `backend/scripts/one-time/account-displays/upgrade.py`. It preserves all account and rule
IDs, amounts, and history. Do not use the same backup destination twice.
The link tool rejects calculated payments, custom interest formulas, volatility,
annual caps, end dates, and mismatched inclusion. Those rules cannot round-trip
through this loan form. Fixed payments use decimal literals in whole cents,
without a leading plus sign. Name-only edits retain the exact supported descriptors.
Payments must use an existing non-debt funding account owned by the same user.
Run separately for each user relationship. Verify the result through the
ordinary account view after deployment.

Future debt products can extend the explicit role mapping and their own
setup compiler. Capitalization can use a transfer from principal to interest
under a separate product contract. Ordinary accounts carry a stored 1:1
passthrough display row written at creation; grouped displays work as before.
Existing databases gain their passthrough rows through the shared
`/app/migrate.sh` candidate-copy migration rather than at runtime.
