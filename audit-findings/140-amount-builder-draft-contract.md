---
id: 140
title: Give AmountBuilder one controlled draft contract
scope: ui-ux
status: implemented
---

## Background

`AmountBuilder` has 13 props and owns `templateId`, optionally owns `fields`, computes `amount`, then reports all three through `onTemplateChange`, `onFieldsChange`, and `onAmountChange`. `AddScheduleDialog` mirrors the same template, fields, and amount state and passes them back. This creates two owners for one draft and makes template changes, field edits, and computed amount updates easy to desynchronize.

## Recommended action

Make the draft one controlled value such as `{ templateId, fields }` with one `onChange`. Keep a separate explicit commit callback only for the catalog's "Use this amount" action. Reuse the existing amount-building helpers and preserve `fixedAmount` as display-only.

## Verification

Cover template switching, field edits, schedule validation/submission, custom recipe creation, fixed/custom recipe display, and catalog confirmation. Run the schedule editor tests and typecheck.

References: `frontend/src/components/editors/AmountBuilder.tsx:629-689`; `frontend/src/components/editors/AddScheduleDialog.tsx:70,288`.

Implemented in commit `42fec382`; see [shared verification result](README.md#verification-of-findings-137-164).
