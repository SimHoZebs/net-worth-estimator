---
id: 143
title: Replace mirrored account-editor state callbacks with one detail-state contract
scope: ui-ux
status: implemented
---

## Background

`AccountEditor` stores `detailDirty`, `saving`, and `saveDisabled`, while `OrdinaryAccountEditor` and `LoanEditor` independently own and report the same concepts through `onDirtyChange`, `onSavingChange`, and `onSaveDisabledChange`. The two branches already disagree: ordinary accounts disable clean forms, while loan forms report only their lock and loading state. Effects mirror child state into parent state, so footer behavior has two owners.

## Recommended action

Introduce one `AccountDetailEditorProps` contract with one controlled detail-state value and updater. Derive footer disabled state once in `AccountEditor` from identity dirtiness, detail dirtiness, saving/read-only state, and loan-data loading. Remove `dirtyOutside` and the three mirrored callbacks.

## Verification

Add ordinary and loan editor coverage for clean/dirty transitions, save failures, type switching, read-only accounts, delayed schedule loading, external form submission, and discard confirmation. Run `AccountDetailPage.test.tsx` and typecheck.

References: `frontend/src/components/editors/AccountEditor.tsx:38-67,214-248`; `frontend/src/components/editors/OrdinaryAccountEditor.tsx:13-68`; `frontend/src/components/editors/LoanEditor.tsx:50-70,88-171`.

Implemented in commit `42fec382`; see [shared verification result](README.md#verification-of-findings-137-164).
