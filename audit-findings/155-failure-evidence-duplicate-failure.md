---
id: 155
title: Remove FailureEvidence's duplicate failure prop
scope: contracts-types
status: superseded
---

## Background

`EvidenceDialog` passes both `projection` and `projection.firstFailure` to `FailureEvidence`. The component also reads `projection.firstFailure` for its no-failure state, so the selected failure and the no-failure dialog can disagree if a caller supplies a different value.

## Recommended action

Remove the `failure` prop and read `projection.firstFailure` inside `FailureEvidence`.

## Verification

Add `FailureEvidence.test.tsx` for no failure, a valid failure ledger, and a failure with no resolvable account. Run evidence tests and typecheck.

References: `frontend/src/components/evidence/FailureEvidence.tsx:14-53`; `frontend/src/components/EvidenceDialog.tsx:64-71`.

## Decision

Superseded by finding 139. Moving saved-data ownership into the evidence targets already reduces `FailureEvidence` to `projection` and `onClose`, which removes this duplicate prop. Finding 139 now owns the verification cases.
