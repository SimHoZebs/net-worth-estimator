---
id: 180
title: Use shared analysis finding labels directly
scope: frontend-domain
status: implemented
---

`findingStateLabel` owns the wording for analysis findings. `paymentStatus` and `reviewChipLabel` each bind a single display style and pass the finding through unchanged. Each has one production caller, and the `paymentStatus` name is also used for income findings in tests.

Call `findingStateLabel` directly with `"status"` in Pattern Review and `"chip"` in `reviewChips`. Delete the two wrappers and point the wording assertions at the shared function.

Run `paymentFindings.test.ts`, `incomeFindings.test.ts`, and `patternReview.test.ts`. Confirm the displayed labels are unchanged.

References: `frontend/src/domain/paymentFindings.ts:106-108`; `frontend/src/domain/patternReview.ts:161-168`; `frontend/src/domain/incomeFindings.test.ts:6`; `frontend/src/components/analysis/PatternReview.tsx:90`.

Implemented in commit `86a40a68`; see [shared verification result](README.md#verification-of-findings-165-181).
