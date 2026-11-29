---
id: 160
title: Move NetWorthSummary's checkpoint query into NetWorthSummary
scope: frontend-state
status: implemented
---

## Background

`ProjectionChart` calls `useCheckpoints` solely to pass `checkpoints` to `NetWorthSummary`, its only consumer. The summary derives both the "As of" date and first-sync change from that list. The parent owns a query for a child-only value.

## Recommended action

Move `useCheckpoints()` into `NetWorthSummary`, preserving the existing empty-list behavior. The summary then accepts only `projection` and `actions`.

## Verification

Cover checkpoint arrival, cached checkpoint refresh, first-sync change text, and the "As of" date. Run chart/summary tests and typecheck. Request count should remain unchanged because the projection source already observes checkpoints.

References: `frontend/src/components/ProjectionChart.tsx:85-111,198-203`; `frontend/src/components/chart/NetWorthSummary.tsx:18-33`.

Implemented in commit `42fec382`; see [shared verification result](README.md#verification-of-findings-137-164).
