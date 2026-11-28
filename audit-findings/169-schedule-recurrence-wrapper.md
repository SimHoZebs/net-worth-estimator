---
id: 169
title: Use the shared schedule recurrence wording directly
scope: frontend-domain
status: implemented
---

Account details, Recurring Patterns, and Recurring Rules call `recurrenceLabel`, which forwards the same two inputs to `recurrenceSentence`. The schedule editor already calls `recurrenceSentence` directly.

Delete `recurrenceLabel` and have the three callers use `recurrenceSentence` so all four callers point to the wording implementation.

Run the frontend typecheck and `recurrence.test.ts`. Compare the displayed recurrence wording in the affected lists before and after.

References: `frontend/src/domain/recurringPatterns.ts:154-159`; `frontend/src/components/editors/AddScheduleDialog.tsx:260`; `frontend/src/pages/accounts/AccountSections.tsx:199`; `frontend/src/components/analysis/RecurringPatterns.tsx:338`; `frontend/src/components/activity/RecurringRules.tsx:139`.

Implemented in commit `86a40a68`; see [shared verification result](README.md#verification-of-findings-165-181).
