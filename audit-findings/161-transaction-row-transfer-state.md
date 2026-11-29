---
id: 161
title: Group TransactionRow's transfer display state
scope: ui-ux
status: implemented
---

## Background

`TransactionRow` receives `transferPeer`, `hasTransferLink`, and `transferLinksLoaded` separately. Every production consumer selects all three from the same `TransferListState`, so the props can express impossible combinations such as a loaded peer with stale load state. Four consumers repeat the same lookup wiring.

## Recommended action

Pass one row-specific `transfer` object containing `{ peer, linked, loaded }`, preferably discriminated as loading or ready. Keep `useTransferPeers` batched in the owning list; moving it into every row would rescan the full transaction/account lists.

## Verification

Run `TransactionRow.test.tsx` and `useTransferPeers.test.tsx` for confirmed transfer names, unknown-link fallback, transfer icons, and the rule that business logos appear only after link data loads.

References: `frontend/src/components/activity/TransactionRow.tsx:21-62`; `frontend/src/components/activity/useTransferPeers.ts:10-14`; `frontend/src/components/activity/Transactions.tsx:175-189`.

Implemented in commit `42fec382`; see [shared verification result](README.md#verification-of-findings-137-164).
