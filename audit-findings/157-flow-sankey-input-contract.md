---
id: 157
title: Pass FlowSankey its SankeyFlowInput directly
scope: contracts-types
status: implemented
---

## Background

`FlowSankey` receives `nodes` and `lanes` separately. Both always come from the same `SankeyFlowInput` in `FlowsPage`, so the type permits mismatched node/lane sets and makes the caller repeat the input contract.

## Recommended action

Accept `input: SankeyFlowInput` and destructure `nodes` and `lanes` inside `FlowSankey`.

## Verification

Run `FlowsPage.test.tsx` for diagram selection, keyboard navigation, labels, and table fallback. Run typecheck.

References: `frontend/src/pages/flows/FlowSankey.tsx:123-141`; `frontend/src/domain/flowDiagram.ts:130-133`; `frontend/src/pages/flows/FlowsPage.tsx:307-316`.

Implemented in commit `42fec382`; see [shared verification result](README.md#verification-of-findings-137-164).
