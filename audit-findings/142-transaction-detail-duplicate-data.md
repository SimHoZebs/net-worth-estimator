---
id: 142
title: Remove TransactionDetail's duplicate transaction fallback
scope: contracts-types
status: implemented
---

## Background

`TransactionDetail` already calls `useSavedTransactions`, but also accepts an optional `transactions` prop used only while the canonical list loads or in fixtures. Claim targets, schedule history, and related-rule lookups can therefore run on an intentionally incomplete list. `ExistingTransactionDetail` adds a duplicate transaction subscription solely to supply the fallback. `claimScheduleName` is a separate, intentional fallback for stale or read-only linked schedules that are absent from the live list, so it should remain.

## Recommended action

Remove `transactions` and the duplicate subscription from `ExistingTransactionDetail`. Use the canonical saved transaction list for claim targets, schedule history, and related-rule lookups, and explicitly gate dependent controls until it exists. Preserve `claimScheduleName` as the stale linked-schedule label fallback.

## Verification

Open existing-transaction details with a cold cache, then load canonical rows. Check claim targets, schedule history, stale claims, account names, edits, deletion, nested navigation, and read-only behavior. Run `ScheduleHistory.test.tsx`, `TransactionsPanel.test.tsx`, `AccountDetailPage.test.tsx`, and typecheck.

References: `frontend/src/components/activity/TransactionDetail.tsx:529-550,598-621,902`; `frontend/src/components/WorkspaceEditor.tsx:20-47`.

Implemented in commit `42fec382`; see [shared verification result](README.md#verification-of-findings-137-164).
