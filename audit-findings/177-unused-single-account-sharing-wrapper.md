---
id: 177
title: Remove the unused single-account sharing wrapper
scope: backend-api-persist
status: implemented
---

Account deletion removes every deleted account from sharing policies in one operation. `stripSharingPolicyAccount` builds a one-account set for that same operation, but no code calls it.

Delete the singular wrapper. Run `TestSharingPolicyAccountDeletionStrips` in the SQLite adapter package and confirm account deletion still removes sharing policy entries and updates the policy version.

References: `backend/internal/store/adapters/sqlite/sharing_policy.go:453-461`; `backend/internal/store/adapters/sqlite/account_delete.go:582`.

Implemented in commit `86a40a68`; see [shared verification result](README.md#verification-of-findings-165-181).
