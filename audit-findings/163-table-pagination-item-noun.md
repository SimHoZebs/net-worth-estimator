---
id: 163
title: Remove TablePagination's unused itemNoun prop
scope: ui-ux
status: implemented
---

## Background

`TablePagination` exposes `itemNoun` for visible range text, but no production caller overrides it. Previous/next accessible names are already transaction-specific, so the prop suggests a generic component contract that does not exist.

## Recommended action

Remove `itemNoun` and keep the component explicitly transaction-specific. Preserve visible range text and accessible button names.

## Verification

Cover zero, one, and multiple pages, boundary buttons, and screen-reader names. Run pagination tests and typecheck.

References: `frontend/src/components/TablePagination.tsx:8-22,41-64`.

Implemented in commit `42fec382`; see [shared verification result](README.md#verification-of-findings-137-164).
