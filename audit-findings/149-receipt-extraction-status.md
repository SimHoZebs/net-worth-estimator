---
id: 149
title: Replace ReceiptExtractionAction's status booleans with one status
scope: contracts-types
status: implemented
---

## Background

`ReceiptExtractionAction` receives `available`, `pending`, and `complete` as independent booleans. They can contradict each other, and the component resolves the contradiction through render precedence. `disabled` is a separate dirty/other-mutation gate and should remain separate.

## Recommended action

Replace the three booleans with `status: "unavailable" | "ready" | "extracting" | "complete"`. Derive icon, label, `aria-busy`, and disabled state from that status plus `disabled`.

## Verification

Add `ReceiptExtractionAction.test.tsx` for all four statuses and the still-valid combination of `status: "unavailable"` with `disabled: true`. Use typecheck to confirm the old contradictory boolean contract is gone.

References: `frontend/src/components/receipts/ReceiptExtractionAction.tsx:4-48`; `frontend/src/components/receipts/ReceiptReviewDialog.tsx:279-289`.

Implemented in commit `42fec382`; see [shared verification result](README.md#verification-of-findings-137-164).
