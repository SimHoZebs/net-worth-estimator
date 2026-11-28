---
id: 172
title: Remove obsolete evaluation path wrappers
scope: backend-domain
status: implemented
---

Production evaluations use a projection timeline. Eight older entry points still take a projection path, convert it to a timeline, and call the live implementation. Five have no callers. The other three are called only by tests.

Delete `evaluateDisplayAccountBalance`, `diagnoseCycleConfig`, `diagnoseFulfillmentConfig`, `ReconstructBalancesBeforeEvents`, and `EvaluateNetWorthThreshold`. Change the tests for `EvaluateAccountBalance`, `EvaluateCycleFulfillment`, and `EvaluateTransactionFulfillment` to convert their fixture paths with the existing `types.TimelineFromPath` and call the production timeline functions. Delete the three test-only wrappers.

Run `go test ./internal/domain/...` from `backend` and compile the backend packages. Confirm that the tests keep the same fixtures and assertions for account balances, cycle fulfillment, and transaction fulfillment.

References: `backend/internal/domain/account_display_balance.go:7-11`; `backend/internal/domain/evaluation_account_balance.go:37-41`; `backend/internal/domain/evaluation_constraints.go:73-77`; `backend/internal/domain/evaluation_cycle.go:105-109,197-201`; `backend/internal/domain/evaluation_fulfillment.go:38-42,86-90`; `backend/internal/domain/evaluation_threshold.go:158-162`.

Implemented in commit `86a40a68`; see [shared verification result](README.md#verification-of-findings-165-181).
