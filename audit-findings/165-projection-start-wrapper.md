---
id: 165
title: Use today's date directly for projection starts
scope: frontend-state
status: implemented
---

## Background

The flow graph and remote projection both pass saved balance checks, schedules, and transactions to `projectionStartDateFromRows`. The helper ignores these rows and returns today's date. Its name and the arguments suggest that historical entries determine the start.

## Recommended action

Replace both calls with the existing `todayIso()` helper. Delete `projectionStartDateFromRows` and the argument objects it never uses. Keep the saved start date derivation used for account activity.

## Verification

Run the frontend typecheck, `useFlowGraph.test.ts`, and `remoteHooks.test.ts`. With a fixed clock and older saved entries, confirm that both requests still use today's date as their default start.

References: `frontend/src/state/projectionSource.ts:126-139`; `frontend/src/state/useFlowGraph.ts:161-165`; `frontend/src/state/useRemoteProjection.ts:626-630`.

Implemented in commit `86a40a68`; see [shared verification result](README.md#verification-of-findings-165-181).
