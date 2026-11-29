---
id: 147
title: Make PurchasePlanner loading a discriminated state
scope: contracts-types
status: implemented
---

## Background

`PurchasePlanner` represents loading with `loading?: boolean` while callers pass `items=[]` and `forecastEnd=""`. The type permits impossible states such as ready data with an empty horizon, and the component must infer readiness from sentinel values. Initial saved-row loading and forecast recalculation are different states but share this loose contract.

## Recommended action

Replace `items`, `forecastEnd`, and `loading` with a discriminated prop such as `{ status: "loading" } | { status: "ready"; items; forecastEnd }`. Keep `locked` and actions common, and preserve purchase `outcome.kind === "pending"` for forecast recalculation.

## Verification

Add `PurchasePlanner.test.tsx` for loading, ready-empty, locked actions, and cached rows with pending outcomes. Run the purchase-planner tests and typecheck.

References: `frontend/src/pages/purchase-planner/PurchasePlanner.tsx:27-38,77-106`; `frontend/src/pages/purchase-planner/PlannedPurchasePanel.tsx:58-67,97-106`.

Implemented in commit `42fec382`; see [shared verification result](README.md#verification-of-findings-137-164).
