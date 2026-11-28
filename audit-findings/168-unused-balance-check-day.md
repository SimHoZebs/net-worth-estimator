---
id: 168
title: Remove the unused balance-check day helper
scope: frontend-domain
status: implemented
---

`checkpointDay` wraps the existing epoch-to-ISO-date conversion. It has no callers; the balance-check selection code already performs the same conversion directly. Delete `checkpointDay`.

Verify no references remain and run the frontend typecheck and `checkpoints.test.ts`.

References: `frontend/src/api/checkpoints.ts:48,74-76`.

Implemented in commit `86a40a68`; see [shared verification result](README.md#verification-of-findings-165-181).
