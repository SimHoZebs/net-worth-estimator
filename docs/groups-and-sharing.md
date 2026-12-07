# Groups and sharing

Alex and Sam join a household group to see transactions each chooses to share. Alex can share a $60 grocery purchase with Sam directly or with the group. The recipient can see that transaction, but does not gain access to Alex's account balances, full transaction history, bank connection, or receipt images. Group membership alone does not grant those permissions.

## Choose an audience

Only the transaction owner chooses who can see it. A group administrator manages membership, not another member's transaction permissions. A group share requires both people to remain members. An owner can also set up automatic sharing for selected accounts and dates. For example, Alex could share eligible checking transactions with the household from June 1 onward without including earlier spending. Narrowing the automatic rule takes effect on later reads.

A transaction can reach Sam through more than one route, such as a direct share and a group share. Removing one route leaves the other in effect. An explicit exclusion can block access even when another grant would allow it. Each read rechecks current membership and the owner's choices, so an old feed entry cannot preserve access after it has been withdrawn.

## Read the feed or keep a copy

The shared feed lists transactions Sam is allowed to see in a group context, including direct shares from current group members. Sam can narrow the feed by date, member, or movement direction. Multiple reasons for seeing the same transaction do not make it appear multiple times.

Sam can save a private copy through the feed or [Inbox](inbox.md). The app records a link to the original so it can identify the source and reuse the same copy on repeat acceptance. The link does not synchronize edits: Sam can edit the copy without editing Alex's original, and Alex can withdraw the share without deleting Sam's copy.

![Sam can see Alex's original through a direct share or a group share, and can save an independent copy.](diagrams/groups-and-sharing.svg)

| Behavior | Code |
| --- | --- |
| Groups, transaction access and feed | `backend/internal/groups`, `backend/internal/sharing`, `backend/internal/store/feed.go` |
| Automatic policies and copy links | `backend/internal/store/sharing_policy.go`, `backend/internal/store/sharing_link.go` |
| Group screens | `frontend/src/pages/GroupsPage.tsx`, `frontend/src/pages/groups` |
