---
id: 167
title: Remove the unused reduced-motion hook
scope: frontend-state
status: needs-review
---

`usePrefersReducedMotion` forwards its media query to `useMediaQuery`. No caller uses it, and it is the sole reader of the `viewportQueries.reducedMotion` entry. Delete the hook and that entry.

Verify no references remain and run the frontend typecheck. The existing viewport-width callers still use `useMediaQuery`.

References: `frontend/src/state/useMediaQuery.ts:7,41-43`.
