---
id: 159
title: Remove WorkspaceSidebar's forwarded pending prop
scope: frontend-state
status: implemented
---

## Background

`ServerApp` passes `status.isPending` to `WorkspaceSidebar`, while the sidebar already subscribes to the same status query for `LastSync`. The two-prop sidebar therefore has a second source of pending truth for a query it observes directly.

## Recommended action

Keep the sidebar's query object and use `statusQuery.isPending` directly. Remove `pending`, reducing `WorkspaceSidebar` to one prop. Keep `LastSync` as a controlled display component.

## Verification

Cover initial status skeleton, cached refetch without a skeleton, status failure, and configured/never-synced labels. Run sidebar tests and typecheck.

References: `frontend/src/app/ServerApp.tsx:87-89`; `frontend/src/workspace/WorkspaceSidebar.tsx:71-82,173-178`; `frontend/src/workspace/LastSync.tsx:32-44`.

Implemented in commit `42fec382`; see [shared verification result](README.md#verification-of-findings-137-164).
