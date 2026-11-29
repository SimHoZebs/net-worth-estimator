---
id: 158
title: Keep flow date-window state in one controlled contract
scope: ui-ux
status: implemented
---

## Background

`FlowsPage` stores the date `window` separately from movement/account filters, combines them for `FlowFilters`, then splits a partial update back into two setters. `FlowDateRangePicker` also receives `startDate` and `endDate` separately. One date-range concept is repeatedly split and recombined, obscuring which changes refetch the graph and which only filter client-side.

## Recommended action

Reuse `FlowWindow` for `FlowDateRangePicker` as `{ value, onApply }`. Give `FlowFilters` separate `window`, `filters`, `onWindowChange`, and `onFiltersChange` props so date commits and client-side filters have distinct owners.

## Verification

Run `FlowsPage.test.tsx`. Date changes must refetch and reset selection; account/movement changes must remain client-side and preserve window totals.

References: `frontend/src/pages/flows/FlowsPage.tsx:99-103,196-208`; `frontend/src/pages/flows/FlowFilters.tsx:21-54`; `frontend/src/pages/flows/FlowDateRangePicker.tsx:56-64`; `frontend/src/domain/flowWindow.ts:10-13`.

Implemented in commit `42fec382`; see [shared verification result](README.md#verification-of-findings-137-164).
