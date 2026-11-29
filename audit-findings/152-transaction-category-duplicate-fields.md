---
id: 152
title: Derive TransactionCategory's category and source from the canonical row
scope: contracts-types
status: implemented
---

## Background

`TransactionCategory` receives `category` and `source`, but also reads the canonical saved list and prefers it. The props always come from the same saved transaction, so callers can supply stale values that flash before the query resolves or disagree with the canonical row.

## Recommended action

Remove `category` and `source`. Select the saved row by `transactionId` and derive both fields from it, with an explicit loading/disabled state until the row exists.

## Verification

Run `TransactionsPanel.test.tsx` and `AccountDetailPage.test.tsx`. Confirm saved server metadata wins without a fallback-value flash and category edits still update the control.

References: `frontend/src/components/activity/TransactionCategory.tsx:75-94`; `frontend/src/components/activity/TransactionDetailSchedule.tsx:263-268`.

Implemented in commit `42fec382`; see [shared verification result](README.md#verification-of-findings-137-164).
