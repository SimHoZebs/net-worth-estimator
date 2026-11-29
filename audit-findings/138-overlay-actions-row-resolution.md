---
id: 138
title: Split overlay navigation actions from saved-row resolution
scope: frontend-state
status: implemented
---

## Background

`useWorkspaceOverlays` always subscribes to saved accounts, transactions, schedules, and evaluations because it resolves deep-link targets. `ServerApp` needs that resolution for the dialog host, but `EvaluationsPage`, `AccountSections`, `AccountDetailPage`, and action-only parts of `Outlook` call the same hook only to open or close overlays. Each action-only call creates the full set of saved-row observers and schedule mappings.

## Recommended action

Extract a row-free `useWorkspaceOverlayActions` from the existing router/search/navigation logic. Keep `useWorkspaceOverlays` for the overlay host and any page that truly needs resolved target state. Reuse `useOverlayNavigation`, `safeSpendingDetailSearch`, `editorSearch`, and the existing return-target helpers rather than duplicating URL behavior.

## Verification

Run `overlay.test.ts`, `router.test.ts`, and page interaction tests for cold editor deep links, new-row editors, evidence return navigation, safe-spending stacked editors, invalid links, and unknown IDs. Confirm action-only pages create no saved-row observers while resolved targets still wait for required rows.

References: `frontend/src/workspace/useWorkspaceOverlays.ts:27-58,70-108`; `frontend/src/app/ServerApp.tsx:34,112-115`; `frontend/src/pages/EvaluationsPage.tsx:29-35`; `frontend/src/pages/accounts/AccountSections.tsx:59-61`; `frontend/src/pages/accounts/AccountDetailPage.tsx:463,503`.

Implemented in commit `42fec382`; see [shared verification result](README.md#verification-of-findings-137-164).
