---
id: 150
title: Replace ReceiptImageActions' mutation booleans with one mutation state
scope: contracts-types
status: implemented
---

## Background

`ReceiptImageActions` receives `busy`, `replacing`, and `deleting`. `busy` already includes replace and delete pending states, yet all three are passed separately. When `busy` is true but neither specific flag is set, the confirmation label falls through to "Deleting receipt…", mislabeling unrelated work.

## Recommended action

Replace the three booleans with one mutation state such as `"idle" | "replace" | "delete" | "other"`. Derive disabled state and the confirmation label from it. Keep read-only behavior, revision guards, and dialog dismissal unchanged.

## Verification

Add `ReceiptImageActions.test.tsx` for each mutation label, disabled actions, failed operations, and revision forwarding. Run receipt tests and typecheck.

References: `frontend/src/components/receipts/ReceiptImageActions.tsx:16-32,116-141`; `frontend/src/components/receipts/ReceiptReviewDialog.tsx:142-146,252-257`.

Implemented in commit `42fec382`; see [shared verification result](README.md#verification-of-findings-137-164).
