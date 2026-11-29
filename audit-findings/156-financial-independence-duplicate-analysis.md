---
id: 156
title: Derive FinancialIndependenceModal's analysis from its evaluation item
scope: contracts-types
status: implemented
---

## Background

`FinancialIndependenceModal` receives the full `OtherEvaluation` and the same nested non-null `financialIndependence` analysis as separate props. The title and identity come from `item`, while candidates, diagnostics, and configuration come from `analysis`, so mismatched names, IDs, and analyses are type-valid.

## Recommended action

Narrow the item contract to an `OtherEvaluation` with non-null `financialIndependence`, pass only `item`, and derive `analysis` internally.

## Verification

Add a modal test proving title, configuration target, overview, evidence, and diagnostics all use the same nested analysis. Run evaluation tests and typecheck.

References: `frontend/src/pages/evaluations/FinancialIndependenceModal.tsx:26-39`; `frontend/src/pages/evaluations/FinancialIndependenceCard.tsx:211-217`.

Implemented in commit `42fec382`; see [shared verification result](README.md#verification-of-findings-137-164).
