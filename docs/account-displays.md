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
selected account owns a display relationship. Deleting a loan removes both components, their balance checks, managed schedules, and every dependent financial row atomically. Deleting either component deletes the whole visible loan. A bridge link or bank-owned checkpoint or transaction on any component blocks the entire deletion.

## Existing databases

Current databases already carry `account_displays`. Runtime and normal setup
never convert existing accounts or infer loan relationships. An incompatible
financial database is reset during a stopped-API maintenance window, which
discards its financial rows. Follow [the reset SOP](../deploy/MIGRATIONS.md) and
recreate or import current data afterwards.

There is no offline loan-link converter. Use the current loan form for each new
principal-plus-interest relationship. Future debt products can extend the
explicit role mapping and their own setup compiler. Capitalization can use a
transfer from principal to interest under a separate product contract.
Ordinary accounts carry a stored 1:1 passthrough display row written at creation;
grouped displays work as before.
