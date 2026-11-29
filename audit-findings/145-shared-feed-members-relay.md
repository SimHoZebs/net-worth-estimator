---
id: 145
title: Let SharedFeed read its own group members
scope: frontend-state
status: implemented
---

## Background

`GroupsPage` fetches group detail for its header and permissions, maps `members` into `{ accountId, displayName }`, and passes that model to `SharedFeed`. `SharedFeed` already owns its feed query and uses the member model only for its filter. The parent therefore manufactures a child-only view model from data the child can read itself.

## Recommended action

Remove the `members` prop and let `SharedFeed` reuse `useGroupDetail(groupId)` for its member filter. `GroupsPage` keeps its own subscription for header and permission rendering.

## Verification

Confirm member labels and filter requests are unchanged, late responses for group A cannot populate group B, and the feed still loads independently of detail rendering. Run the groups/feed tests and typecheck.

References: `frontend/src/pages/GroupsPage.tsx:99-105,320-326`; `frontend/src/pages/groups/SharedFeed.tsx:80-118,195-210`.

Implemented in commit `42fec382`; see [shared verification result](README.md#verification-of-findings-137-164).
