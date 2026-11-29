---
id: 153
title: Remove ReceiptPanel's duplicate transactionId
scope: contracts-types
status: implemented
---

## Background

`ReceiptPanel` receives both `transactionId` and `transaction`. Its only caller passes the same value twice. Receipt queries and mutations use `transactionId`, while eligibility checks use `transaction`, so the API permits operations against a different transaction from the one being displayed.

## Recommended action

Remove `transactionId` and use `transaction.id` for `useReceipts` and `useReceiptActions`.

## Verification

Add a receipt-panel test proving upload, review, replace, and delete all use the supplied transaction's ID. Run typecheck and receipt tests.

References: `frontend/src/components/receipts/ReceiptPanel.tsx:24-36`; `frontend/src/components/activity/TransactionDetail.tsx:1324-1328`.

Implemented in commit `42fec382`; see [shared verification result](README.md#verification-of-findings-137-164).
