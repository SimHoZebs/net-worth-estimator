---
id: 151
title: Group PurchaseRow's reorder controls into one optional contract
scope: contracts-types
status: implemented
---

## Background

`PurchaseRow` spreads reorder capability across `onMove`, `canMoveUp`, `canMoveDown`, and `locked`. The first three always travel together from `PurchasePriorityList`; omitting only `onMove` changes the row from reorderable to static. Bounds remain type-valid without `onMove` but are currently inert because the arrows render only inside the `onMove` branch.

## Recommended action

Group them as optional `reorder: { onMove; canMoveUp; canMoveDown; locked? }`. Render reorder controls only when the object exists and derive disabled state from the object plus server read-only state.

## Verification

Add `PurchaseRow.test.tsx` for static rows, first/last bounds, locked rows, and server-read-only purchases. Run purchase-planner tests and typecheck.

References: `frontend/src/pages/purchase-planner/PurchaseRow.tsx:14-29,65-98`; `frontend/src/pages/purchase-planner/PurchasePriorityList.tsx:27-36`.

Implemented in commit `42fec382`; see [shared verification result](README.md#verification-of-findings-137-164).
