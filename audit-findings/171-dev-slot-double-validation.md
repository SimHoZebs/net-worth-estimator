---
id: 171
title: Validate the dev slot once before refresh
scope: deploy-build-test
status: implemented
---

`refresh-db` and `publish-sample` both call `checkSlot`, which resolves the slot and discards the result. The shared runner immediately resolves it again before taking the operation lock.

Move the common positional-argument check into the shared runner, resolve the slot next, then run the command-specific checks. Delete `checkSlot`. This preserves the error order when several inputs are invalid.

Run the refresh and publish tests. Verify an invalid slot still fails before taking the lock and has the same precedence over other invalid options.

References: `dev/lib/validate.mjs:13-15`; `dev/refresh-db.mjs:19-22`; `dev/publish-sample.mjs:19-22`; `dev/lib/refresh.mjs:65-74`.

Implemented in commit `86a40a68`; see [shared verification result](README.md#verification-of-findings-165-181).
