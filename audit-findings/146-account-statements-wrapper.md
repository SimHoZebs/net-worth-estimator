---
id: 146
title: Fold AccountStatements into CardStatementsList
scope: frontend-state
status: implemented
---

## Background

`AccountStatements` is a one-prop wrapper that calls `useCardStatements`, maps rows, derives `pending | error | ready`, and forwards all three values to `CardStatementsList`. It is the only production caller. The list is explicitly presentational, so the wrapper adds a fetch-and-forward layer without reuse.

## Recommended action

Move `useCardStatements(accountId)` and `toDerivedCardStatement` into `CardStatementsList`, accept `accountId`, and delete `AccountStatements`. Keep pending, error/retry, ready-empty, and ready-rows as distinct internal branches.

## Verification

Run `CardStatementsList.test.tsx` and `AccountDetailPage.test.tsx`, including statements-tab loading, retry, empty, and populated states. Confirm loading cannot render as "No recorded statements."

References: `frontend/src/components/activity/AccountStatements.tsx:9-21`; `frontend/src/components/activity/CardStatementsList.tsx:22-52`; `frontend/src/pages/accounts/AccountDetailPage.tsx:349-352`.

Implemented in commit `42fec382`; see [shared verification result](README.md#verification-of-findings-137-164).
