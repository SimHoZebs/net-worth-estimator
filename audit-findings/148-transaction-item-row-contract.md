---
id: 148
title: Make TransactionItemRow's mode explicit and group divider props
scope: contracts-types
status: implemented
---

## Background

`TransactionItemRow` has 15 props. `actionLabel` and `onSelect` are documented as required for interactive rows but remain independently optional, while `readOnly` silently ignores them. `divider` and `dividerLabel` are one visual unit split across two props. The type therefore permits static rows with handlers and interactive rows without an accessible action.

## Recommended action

Use a discriminated union: static rows require `readOnly: true` and forbid interaction props; interactive rows require `actionLabel` and `onSelect`, with optional `selectDisabled`. Replace `divider` plus `dividerLabel` with `divider?: { tone: "warning" | "danger"; label?: string }`.

## Verification

Run `TransactionRow.test.tsx`, `CardStatementsList.test.tsx`, and `TransactionsPanel.test.tsx`. Cover both divider tones, labeled/unlabeled dividers, shortfall rows, static rows, disabled projected rows, and screen-reader names.

References: `frontend/src/components/activity/TransactionItem.tsx:30-67,126-149`; `frontend/src/components/activity/TransactionRow.tsx:21-62,112`.

Implemented in commit `42fec382`; see [shared verification result](README.md#verification-of-findings-137-164).
