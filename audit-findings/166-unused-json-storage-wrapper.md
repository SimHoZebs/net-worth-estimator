---
id: 166
title: Remove the unused JSON storage wrapper
scope: frontend-state
status: needs-review
---

`appJsonStorage` only binds the existing application storage to Zustand's `createJSONStorage`. No caller imports it. Delete the wrapper and the import used exclusively by it.

Verify no references remain and run the frontend typecheck and `persistedPrefs.test.ts`.

References: `frontend/src/state/persisted.ts:1,59-61`.
