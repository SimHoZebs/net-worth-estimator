---
id: 137
title: Move account detail data fetching into the detail view
scope: frontend-state
status: implemented
---

## Background

`AccountDetailPage` resolves one `accountId`, subscribes to saved accounts, transactions, start date, and read-only scope, then passes seven props to `AccountDetailView`. The view is not presentational: it owns account editing, schedule queries, forecast requests, and all three tabs. The route wrapper therefore fetches data solely to forward it, while the component that uses it cannot render or test without the same prop bag.

## Recommended action

Make `AccountDetailView` accept `accountId`, `onClose`, and `onEdit`, and let it call `useSavedAccounts`, `useSavedTransactions`, `useSavedStartDate`, and `useUserReadOnly`. Move loading and not-found handling into the view, or keep a thin route wrapper that only supplies routing callbacks. Preserve the keyed remount when the account ID changes so edit and tab state reset.

## Verification

Extend `AccountDetailPage.test.tsx` for cold routes, missing and archived IDs, account-to-account navigation with a dirty draft, all tabs, lazy forecast requests, deletion, and read-only workspaces. Confirm the view creates the saved-row observers and the route wrapper does not duplicate them.

References: `frontend/src/pages/accounts/AccountDetailPage.tsx:74-90,461-504`; `frontend/src/routes/accounts/$accountId.tsx:8-10`.

Implemented in commit `42fec382`; see [shared verification result](README.md#verification-of-findings-137-164).
