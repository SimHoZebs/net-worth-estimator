---
id: 176
title: Remove the unused account metadata helper
scope: frontend-state
status: needs-review
---

The account editor writes updates through `accountUpdateBody`. The same module still exports `preservedAccountMeta`, which reads saved fields or supplies defaults, but has no callers.

Delete `preservedAccountMeta` and its date import. Keep `accountUpdateBody`, which preserves unchanged account limits and color when building the update.

Verify no references remain, run the frontend typecheck, and run `AccountDetailPage.test.tsx`.

References: `frontend/src/components/editors/accountFields.ts:1-23,37-82`; `frontend/src/components/activity/useAccountEdit.ts:14`.
