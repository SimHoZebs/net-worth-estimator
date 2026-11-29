---
id: 162
title: Replace FilterSelect's parallel label props with options
scope: contracts-types
status: implemented
---

## Background

`FilterSelect` exposes both `labels` and `optionLabels`, which answer the same question. Its three call sites use one or the other, and rendering falls through from record lookup to callback to raw value. The API permits conflicting label sources.

## Recommended action

Use `options: readonly { value: string; label: string }[]` and remove both label props. Build live recorded/projected counts at the call site.

## Verification

Cover all filters, count changes, selected-value display, empty options, and keyboard selection. Run transaction filter tests and typecheck.

References: `frontend/src/components/activity/TransactionFilters.tsx:43-78,131-144`.

Implemented in commit `42fec382`; see [shared verification result](README.md#verification-of-findings-137-164).
