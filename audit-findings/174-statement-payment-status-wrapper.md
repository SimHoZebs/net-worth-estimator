---
id: 174
title: Use named totals directly for statement payment status
scope: contracts-types
status: implemented
---

The statement-payment suggestion calls `statementStatusFromTotals(allocated, remaining)`, which forwards those totals as named fields to `knownStatementStatus`. The suggestion is the only production caller; the positional arguments make two numbers easier to swap.

Call `knownStatementStatus({ remaining: read.remaining, allocated: read.allocated })` directly and delete the wrapper. Move the existing three status assertions to the production suggestion or shared status function.

Run `statementPaymentAdapter.test.ts` and confirm the open, partially paid, and paid-in-full cases still pass.

References: `frontend/src/domain/statementPaymentAdapter.ts:56-61,89-92`; `frontend/src/domain/statementPaymentAdapter.test.ts:59-61`; `frontend/src/domain/statementPayment.ts:28-39`.

Implemented in commit `86a40a68`; see [shared verification result](README.md#verification-of-findings-165-181).
