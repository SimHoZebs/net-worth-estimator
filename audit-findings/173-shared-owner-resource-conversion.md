---
id: 173
title: Share the owner resource conversion
scope: contracts-types
status: implemented
---

Inbox actions and Shared Feed use the same conversion from stored owner IDs such as `user:abc123` to API resource names such as `users/abc123`. Each API module defines the same `ownerResource` function. Shared Feed also uses its copy for the member filter.

Keep one conversion in shared identity code and import it directly at the three call sites. Keep one unit test for the conversion.

Run `inboxApi.test.ts` and `sharedFeedApi.test.ts`. Confirm the requests still send `users/abc123` in the `owner` body field and the Shared Feed member filter uses the same resource name.

References: `frontend/src/pages/inboxApi.ts:29-34,69-78`; `frontend/src/pages/groups/sharedFeedApi.ts:65-68,114-123`; `frontend/src/pages/groups/SharedFeed.tsx:109`.

Implemented in commit `86a40a68`; see [shared verification result](README.md#verification-of-findings-165-181).
