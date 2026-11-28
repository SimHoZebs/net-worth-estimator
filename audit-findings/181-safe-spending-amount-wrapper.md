---
id: 181
title: Format Safe Spending rule amounts directly
scope: ui-ux
status: implemented
---

The Safe Spending configuration panel passes income and bill amounts through `formatRuleDetail`. Both callers create a one-field object, and the helper immediately takes the amount out and calls `exactMoney`.

Call `exactMoney` with the amount directly at both sites. Delete `formatRuleDetail` and its formatting import from the toggle component.

Run the frontend typecheck. Compare the displayed amounts for an income source and an included bill before and after the change.

References: `frontend/src/pages/outlook/safe-spending/TogglePill.tsx:4-12`; `frontend/src/pages/outlook/safe-spending/SafeSpendingConfigurePanel.tsx:184,224`.

Implemented in commit `86a40a68`; see [shared verification result](README.md#verification-of-findings-165-181).
