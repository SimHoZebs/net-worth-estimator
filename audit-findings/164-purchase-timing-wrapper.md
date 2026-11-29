---
id: 164
title: Remove PurchaseTiming's one-field wrapper
scope: contracts-types
status: implemented
---

## Background

`PurchaseTiming` contains only `earliestDate`, copied from `purchase.startDate` by the adapter. `PurchaseInspector` reads only that copy. The wrapper adds a second source for a value already present on the purchase.

## Recommended action

Delete `PurchaseTiming` and `PurchaseViewItem.timing`; read `purchase.startDate` directly in the inspector.

## Verification

Run typecheck and a purchase-adapter test asserting the earliest date remains the saved purchase start date. Run purchase inspector tests.

References: `frontend/src/pages/purchase-planner/purchase.types.ts:3-20`; `frontend/src/pages/purchase-planner/purchase.adapter.ts:29-49`; `frontend/src/pages/purchase-planner/PurchaseInspector.tsx:61`.

Implemented in commit `42fec382`; see [shared verification result](README.md#verification-of-findings-137-164).
