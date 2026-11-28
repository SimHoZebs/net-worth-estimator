---
id: 175
title: Remove the unused account icon fallback component
scope: ui-ux
status: needs-review
---

`AccountIconFallback` renders a styled banknote icon and is the only export from its module. No caller imports or renders it. Delete the module.

Verify no references remain and run the frontend typecheck.

References: `frontend/src/components/activity/AccountIconFallback.tsx:1-9`.
