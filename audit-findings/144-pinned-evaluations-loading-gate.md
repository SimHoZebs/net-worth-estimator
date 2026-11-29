---
id: 144
title: Remove PinnedEvaluations' redundant saved-row loading gate
scope: frontend-state
status: implemented
---

## Background

`PinnedEvaluations` subscribes to saved accounts, transactions, and start date solely for `if (!accounts || !transactions || !startDate) return null`. Its `useOutlookProjection` dependency already waits for the authoritative projection sources and exposes pending/projection state. The extra hooks add observers and a second loading truth without changing when a valid current projection exists.

## Recommended action

Delete the three saved-row subscriptions and the null gate. Keep the existing `pending`, pinned-ID, and projection checks.

## Verification

Cover cold Outlook load, empty workspace, cached projection, failed projection, and pinned evaluation arrival. The section must stay hidden until a real current projection exists. Run the Outlook/pinned-evaluation tests and typecheck.

References: `frontend/src/pages/outlook/PinnedEvaluations.tsx:19-40`; `frontend/src/pages/outlook/useOutlookProjection.ts:26-48`.

Implemented in commit `42fec382`; see [shared verification result](README.md#verification-of-findings-137-164).
