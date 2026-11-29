---
id: 154
title: Derive ScheduleHistory's transaction subset inside the component
scope: ui-ux
status: implemented
---

## Background

`ScheduleHistory` receives both `transactions` and `allTransactions`. The first is always `scheduleHistoryTransactions(...)` over the second at the production call site. Row selection and transfer-peer resolution can therefore operate on different snapshots, and the caller must know the component's filtering rule.

## Recommended action

Pass `scheduleId` and `allTransactions`, then derive the subset inside `ScheduleHistory`. Keep transfer-peer resolution on the same canonical snapshot.

## Verification

Run `ScheduleHistory.test.tsx` for newest-first ordering, empty history, removal permissions, and transfer display. Run typecheck.

References: `frontend/src/components/activity/ScheduleHistory.tsx:31-47`; `frontend/src/components/activity/TransactionDetail.tsx:612-621,1296-1303`.

Implemented in commit `42fec382`; see [shared verification result](README.md#verification-of-findings-137-164).
