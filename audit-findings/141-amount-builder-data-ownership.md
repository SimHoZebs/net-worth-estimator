---
id: 141
title: Move AmountBuilder workspace queries into AmountBuilder
scope: frontend-state
status: implemented
---

## Background

`AmountBuilder` receives `accounts`, `transactions`, `schedules`, and `templates` as four data props. Production callers fetch the same workspace resources and map them into builder-only options. `AmountCatalog` and `AddScheduleDialog` therefore own queries whose only consumer is the builder, while the builder cannot preserve template-specific loading and filtering behavior by itself.

## Recommended action

Move the workspace queries and template-specific option filtering into `AmountBuilder`. Parents that independently need schedules or templates for validation may keep their own subscriptions, but stop manufacturing builder-only props.

## Verification

Exercise all builder call sites, account-percent, investment-growth, owed-balance, schedule-reference, and transaction-reference templates. Confirm loading and empty-catalog behavior, option filtering, and query counts. Run the amount/schedule tests and typecheck.

References: `frontend/src/components/editors/AmountBuilder.tsx:629-657`; `frontend/src/components/editors/AmountCatalog.tsx:151,380`; `frontend/src/components/editors/AddScheduleDialog.tsx:69`.

Implemented in commit `42fec382`; see [shared verification result](README.md#verification-of-findings-137-164).
