---
id: 139
title: Let evidence targets own their saved-data queries
scope: frontend-state
status: implemented
---

## Background

`EvidenceDialog` fetches accounts, transactions, start date, read-only scope, and the projection, then forwards the saved data to `FailureEvidence` and `SafeSpendingEvidence`. The safe-spending target does not use accounts or transactions, so unrelated query delays can suppress it. The dialog also becomes the single loading gate for two views with different data needs.

## Recommended action

Keep target selection and the shared projection loading/error UI in `EvidenceDialog`. Move saved accounts, transactions, start date, and read-only hooks into the target views. `FailureEvidence` should receive only `projection` and `onClose`; `SafeSpendingEvidence` only `projection` and `onClose`.

## Verification

Open each target with accounts and transactions deliberately delayed. Safe-spending evidence must render independently; failure evidence must preserve its ledger, empty state, retry behavior, and read-only transaction details. Add failure cases for no failure, a valid failure ledger, and a failure with no resolvable account. Run focused evidence tests and typecheck.

References: `frontend/src/components/EvidenceDialog.tsx:20-43,62-80`; `frontend/src/components/evidence/FailureEvidence.tsx:14-30`; `frontend/src/components/evidence/SafeSpendingEvidence.tsx:31-43`.

Implemented in commit `42fec382`; see [shared verification result](README.md#verification-of-findings-137-164).
