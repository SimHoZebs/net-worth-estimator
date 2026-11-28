---
id: 179
title: Remove the unused SimpleFIN date helper
scope: backend-api-persist
status: implemented
---

`Transaction.PostedDay` chooses between the SimpleFIN transaction dates and falls back to the supplied clock. It has no callers; the live mapping reads the timestamp fields directly.

Delete `Transaction.PostedDay`. Run `go test ./internal/simplefin/...` from `backend` and confirm the date fields used by the transaction mapping remain unchanged.

References: `backend/internal/simplefin/protocol.go:128-140`.

Implemented in commit `86a40a68`; see [shared verification result](README.md#verification-of-findings-165-181).
