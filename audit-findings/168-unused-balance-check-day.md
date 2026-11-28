---
id: 168
title: Remove the unused balance-check day helper
scope: frontend-domain
status: needs-review
---

`checkpointDay` wraps the existing epoch-to-ISO-date conversion. It has no callers; the balance-check selection code already performs the same conversion directly. Delete `checkpointDay`.

Verify no references remain and run the frontend typecheck and `checkpoints.test.ts`.

References: `frontend/src/api/checkpoints.ts:48,74-76`.
