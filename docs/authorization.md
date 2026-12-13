# User-scoped authorization

Better Auth authenticates users. The Go API embeds Casbin and owns its policy
database. Casbin makes user-resource policy decisions. API handlers and scoped
storage enforce them. The identity provider holds no financial permissions.

## Resources, actions, and roles

A user is the permission boundary. Its model accounts, transactions, recurrence rules,
balance checks, evaluations, presets, pinned results, sync links, and projection
caches stay inside that boundary.

| Principal             | Resource                       | Default capabilities                            |
| --------------------- | ------------------------------ | ----------------------------------------------- |
| Provisioned guest user | Its own `users/<opaque-id>`    | `user:read`, `user:project`                     |
| Verified user         | Its own `users/<opaque-id>`    | `user:read`, `user:project`, `user:write`       |
| Any other combination | Another user                   | Denied                                          |

Guest and signed-in users use the same resource and storage shape. Account
creation records a persistent Casbin role assignment on first verified access.
Normal signup receives member; explicit setup assigns viewer to the guest. Roles bind identities to
permitted actions. The owner relationship limits access to the user's own
resource; it does not grant actions. The global server read-only flag still
overrides write permission.

Actions are `user:read`, `user:project`, and `user:write` under the embedded
Casbin model. Permission resources are `users/*`.
There is no sample resource kind or guest-specific permission matcher.

The resource ID derives from the exact OIDC issuer and immutable subject, not
the display name, username, email, or browser input. A new user starts with
an editable blank private scope with no import or administrator approval step.
The user router activates the empty model on first access. Initialization never
replaces existing financial rows. Existing data stays with its
verified owner. There is no first-login claim of existing data.

The application stores role assignments and action/resource rules in
`NET_WORTH_ESTIMATOR_AUTHZ_DB`. Subjects use the stable issuer/subject actor key,
never mutable usernames. Each decision loads persisted policy without a positive
decision cache. An explicit none assignment
blocks automatic re-enrollment after revocation. Identity verification rejects
inactive users before authorization. Browser fields never supply an owner or role.
Missing or incompatible policy state stops startup without schema repair.

`authzctl --db PATH --issuer ISSUER --guest GUEST --subject SUBJECT --role ROLE`
changes an assignment to member, viewer, or none. Revocation takes effect on the
next request, including across API processes. Already admitted streams can finish.
The policy database belongs to the application and needs its own safe backup.

Sharing, exclusions, and current social-group membership are transactional
authorization rules that stay beside the data they protect across releases.
They do not grant access to another user's full workspace.

## Data isolation

`NET_WORTH_ESTIMATOR_DB` names one shared application database. `users`
records verified issuer/subject identities. Financial `accounts` are separate
model entities inside each user scope.

Every financial table carries `user_id`. Keys, uniqueness rules, foreign keys,
ordering, bulk replacement, sync, and projection caches stay inside that user.
The database owns the connection. A scoped store holds one immutable user ID.
No scope-facing operation has an unscoped fallback.

The guest has an ordinary provider identity and an ordinary `users` row in
that same database. `NET_WORTH_ESTIMATOR_GUEST_SUBJECT` selects that provisioned
identity for anonymous requests. It does not assign permissions. Guest grants
can change through the same Casbin policy mechanism as any user's grants.
Private data never becomes a fallback guest workspace.

All API operations receive the store for the authorized resource. A guessed row
ID in another user's data cannot select another user. Projection state rows
and seeded in-flight runs also include the resource ID. SimpleFIN
credentials stay in each user's own rows. Other users never inherit that integration.

Published guest data is a snapshot, not a live alias of the owner's data.
`./scripts/dev publish-sample --source-user SOURCE --user GUEST` explicitly
publishes reviewed rows into the provisioned guest user. It
removes private projection history, Bridge links, sync timestamps, and the source
filesystem path from the copy. Later private edits do not change the published guest data.
Replacing that data requires another explicit publication.

## Retired social tables

Fresh schemas do not create `friendships`, `splits`, `split_allocations`,
`split_settlements`, or `split_settlement_requests`. Existing volume copies are
inert and untouched; they are not required, not copied, and grant no access.
Migration-ledger and history references remain intact.

## Browser isolation

`GET /v1/auth/session` returns the selected resource ID and capabilities,
plus a nonempty user subject for both guest and signed-in sessions.
`authenticated` describes sign-in state, not a permission class.
Every financial request asserts that ID in `Waypoint-Resource`. The backend
derives the current resource independently and rejects missing or stale assertions
with 409 and problem code `RESOURCE_CHANGED`. The header name stays
`Waypoint-Resource` for browser and CLI compatibility; the value is now a
user resource. The header does not let a caller
select an arbitrary user. Each save retains its original user ID. A resource-change
error stops the save and triggers session discovery, never a retry under a new
user. Ordinary 409 operation conflicts do not trigger session discovery.

Financial responses include the same resource header. The browser namespaces
server queries by resource and clears active model/projection state before a
resource transition. Unsubmitted fields belong to the mounted form, not a
whole-model browser draft. Cross-tab login and logout cannot silently retarget an old tab's write.
API clients retain their verification scope. A new verification creates new
clients, while old clients reject further calls before network access. Evaluation
pins and financial preferences also reset and reload within the verified scope.
The old-client check stops canceled work, including after the same user returns.
The backend alone validates access. Saves do not require a new session lookup.
One browser session hook owns verification, user transitions, and logout.
Rechecks keep the verified workspace mounted while discovery runs. Same-user
rechecks preserve mounted forms and completed projection results without flicker.
User, API address, or permission changes reset active workspace data only
after the new resource is verified, then the workspace swaps to the new owner.
Failed checks keep the verified workspace mounted behind a retry banner instead
of wiping the UI; cached data stays behind the previous user boundary.
Only an explicit denial or a first load
without a verified session takes over the full screen.

## Deployment and migration

The rule is the same in dev and production. Better Auth and a provisioned Casbin
policy database are required. Missing state fails closed at startup.

Retain the exact issuer and subjects. Grant reviewed effective action decisions,
not inferred username ownership. Verify guest, member, second-user, denial,
revocation, and provider-outage cases before release.

See [the shared database guide](shared-database.md) for backup and rollback.
Runtime startup never merges files or guesses an owner.

No source update automatically publishes private data or changes live identity
permissions. Account creation records member on first verified access and viewer
for the provisioned guest; see
[Resources, actions, and roles](#resources-actions-and-roles).

## Scope limits

The first resource boundary is the whole user. Transaction-level sharing
grants explicitly named transactions to explicit audiences without
widening that boundary: a shared read returns one owner-scoped transaction in
the existing transaction shape only, never accounts, balances, models,
secrets, or receipts. A user picker, an IAM management screen, and
cross-user collaboration beyond explicit transaction grants remain out of
scope. New action/resource policies belong in the application Casbin model. New resource
visibility must also pass the API's resource-resolution and
storage-isolation boundary.

Explicit sharing rules:

- Only the source owner may grant, exclude, or revoke their own transactions;
  a group administrator cannot grant for another member.
- Group-audience grants authorize only while both requester and source
  owner hold current membership; removal denies immediately.
- Explicit share and exclusion cannot coexist for one transaction plus one
  audience; a user exclusion denies that person even through group
  grants, a group exclusion denies its current members, and a wildcard
  exclusion denies all current and future audiences.
- Revocation deletes the grant; later reads deny unless another
  independent valid grant survives. There is no positive auth cache.
- Accepted copies are recipient-owned rows: independently editable, never
  rewritten or erased by revocation. Delegated writes to another
  member's original stay deferred.
- Forged owner, transaction, account, and audience IDs fail closed as
  not-found so shared data is not enumerable.

## Group shared transaction feed

The per-group feed (`GET /v1/shared/groups/{groupId}/feed`) shows one
member's authorized transactions in one group, each listed once with the
source member's group display name and every path authorizing the viewer
(group names plus direct share). A transaction belongs in the group feed when
the viewer reaches it through the group (manual group grant or automatic
policy) or through a direct share from one of the group's current
members. Discovery reads the indexed references plus the explicit manual
grants; `CheckSharedTransactionAccess` re-validates membership and policy
version on every candidate with no index shortcut, so leaving or removal
revokes source-original access immediately. Per-user,
group, and wildcard exclusions deny the feed, the detail read, and the
counts alike; pending transactions qualify exactly like posted ones. Date,
member, and movement-direction filters narrow the authorized set for
navigation only and never widen eligibility. Viewer-specific totals (one
count per transaction, the rounded sum of fixed amounts, plus the pending and
calculated-amount rows inside the count but outside the sum) derive from
the same filtered set as the listing, so they always agree. Keyset pages
walk the owner-then-transaction order with an opaque cursor. Saving a copy
reuses the shared-copy accept flow, yielding an independently editable
recipient row; source edits by recipients stay deferred, and
read-only-permission is not a separate representation.
## Linked transactions

A link binds one source-owner transaction to one recipient-owned private copy
through immutable identities stored in `sharing_copies`. The copy stays
an ordinary recipient-owned transaction; the link is its provenance, not a
shared-transaction response DTO (reads still return the existing
transaction shape only).

Identities on one share link:

- Source transaction ID: `sourceOwnerId` plus `sourceTransactionId`.
- Link ID: `link_` plus 64 lowercase hex characters, derived as
  `SHA-256("nwe-sharing-link/v1" || sourceOwnerId || sourceTransactionId ||
  recipientUserId)` with `0x00` separators (`store.SharingLinkID`). One
  link per source-plus-recipient triple: repeat accepts return the
  existing recipient row instead of minting duplicates, so the link ID is
  stable across revocation, re-grant, and retries. The
  `link_` prefix keeps links out of the row-ID registry shared by
  accounts, transactions, rules, and evaluations. A future scheme change must
  use a new namespace.
- Source revision: opaque hex content hash of the source transaction snapshot
  observed at the authorized copy
  (`store.SharingSourceRevision`). Compare revisions for staleness; never
  parse them.
- Recipient owner: `recipientUserId` plus `copyTransactionId`.
- Sharing-grant identifiers: `grantAudienceType`, `grantAudienceId`, and
  `grantReason` naming the concrete surviving grant (direct user grant,
  or the first group grant in group-ID order where both parties hold
  current membership).

`CopySharedTransaction` records the link at accept time and is idempotent per
triple. Copies are always owner-authored with no bank sync key, so
accepting a share never manufactures a duplicate bank transaction.

Dependents (recipient copies, consent audit) should
key on `linkId` for idempotency and reference, compare `sourceRevision`
for staleness, and re-check authorization at read time rather than
caching link state.
## Received-share inbox

The inbox is the one place for transaction shares the viewer received.
Entries derive from the ListSharedTransactions primitive on every list; inbox
rows record receipt and the viewer's own decision and
never authorize. Every preview re-checks current membership, exclusion,
and revocation state, and revoked shares surface as canceled without
transaction content. Sighting rows are not an auth cache: a row only
records that a share was visible at one time so a later loss of
authorization reads as canceled.

The inbox shows the sender's display name only while the recipient can
see it through a shared group. **Received** is when the inbox recorded
the share, shown in the recipient's time zone. A fresh grant that reopens
a declined share resets this time. **Transaction date** is the transaction's
own calendar day, as in the group feed.

Recipient rules:

- Accepting saves one personal editable copy and records acceptance.
  Retries never mint a second copy: an already-recorded acceptance
  returns its item, and a copy saved through the shared-copies path
  first is adopted.
- Declining a directly shared transaction also withdraws the viewer's own
  grant, so they leave the sender's sharing list; there is deliberately
  no notification beyond the updated list. Declining a group-audience
  share keeps the owner's grant and stays viewer-local.
- A recorded acceptance never reverts; acceptance may follow a decline
  while the share stays authorized.
- A fresh grant after a decline re-opens the share as pending;
  standing grants never reset a recorded decline.
- Concurrent accepts converge on one copy: the loser removes its orphan.
  Sequential retries never mint twice.
- Inbox lists all pending shares. The sidebar badge counts them until
  the recipient accepts or declines, or the sender withdraws the share.
  Archived lists accepted, declined, and canceled shares.
- Clearing the viewer's model resets their inbox state; currently shared
  transactions re-sight as new on the next list.

Inbox mutations stay idempotent under retry.

Recipient-copy HTTP contract (recipient scope, existing shapes only):

- `POST /v1/shared/copies` accepts `{owner, transactionId, requestId}` and
  returns the recipient-owned copy as `{"transaction": <transaction>}`. The copy is an
  ordinary owner-authored row (`source: "user"`, never pending or void,
  no bank sync key); repeat accepts return the existing row with its
  edits intact. Recipient edits to the copy never reach the source, and
  there is still no path that edits another member's original (405).

## Social-operation audit and idempotency

Every mutating consent and accept request carries a
client-generated UUID request ID (`requestId` over HTTP on the grant,
exclusion, and copy routes). The store records one outcome row per
(actor, request ID): a retry returns the recorded outcome without
re-executing, a key reused for a different action or target fails with
`ErrSharingConflict` (HTTP 409, no session-discovery code), and failed
attempts never consume the key. A source revision landing mid-accept
fails explicitly and rolls the copy back; concurrent accepts resolve to
the winner's copy. Committed mutations append one `sharing_audit` row
each — consent kinds (`grant`, `revoke`, `exclude`, `unexclude`) with
the request key in the detail payload, `copy-accepted` with the link
and key — carrying
actor, action, target identities, and time only, never transaction
evidence. Retries and heals append none. There is no audit read route.
Model replacement and scope clears drop the keys and user-touching
audit rows the cleared user executed or owns, so a cleared scope
restarts with an empty trace.
## Card-total-only sharing

A member can share only the total spent on one specific credit card with
a group, with no transaction access at all. These grants are a separate
consent from `SharingPolicy`: they never enter the visibility index, never
authorize `CheckSharedTransactionAccess`, and never expose a transaction
row through the feed, detail, inbox, or copy paths.

- Storage is `store.CardTotalShare` rows in `card_total_shares`
  (owner `user_id`, `group_id`, `account_id`, `created_at`, nullable
  `revoked_at`). A partial unique index keeps one active grant per
  owner, group, and account; re-creating an active grant returns it.
  Revocation stamps `revoked_at` and retains the row for audit, with
  `card-total-share-set` and `card-total-share-revoked` audit kinds.
  The owner column is `user_id` so a full `refreshmodel` refresh carries
  the grants like `account_classifications`; a financial-only
  publication excludes them.
- Writes follow the sharing-policy rule: the consenting owner is always
  the authenticated caller, must currently belong to the group, and the
  account must be their own enabled credit card
  (`POST /v1/groups/{groupId}/card-total-shares`). Non-members report
  404; foreign, non-card, or disabled accounts report 400. Revocation is
  `DELETE /v1/groups/{groupId}/card-total-shares/{shareId}`; the owner's
  list for a group is the matching `GET`.
- The recipient read (`GET /v1/shared/card-totals`) returns aggregates
  only, by construction: the response type has no transaction, merchant,
  or per-transaction fields to fill. A grant appears only while it is
  active, both the owner and the caller currently belong to its group
  (live membership, re-checked on every read), and the account still
  exists in the owner's workspace as an enabled credit card; anything
  else is omitted. Items carry `groupId`, `accountId`, `accountName`,
  `total`, `unavailable`, `periodStart`, `through`, plus the source
  member's `ownerUserId` and group display name, following the group
  feed precedent.
- Totals compute server-side from the owner's rows through
  `spending.CardTotalForAccount`, the same helper behind the owner's
  Safe Spending `ByCard` amounts: counted rows sum with outgoing spend
  positive and incoming spend-category refunds negative, structural
  transfers excluded, pending included, void and disabled-non-pending
  excluded, recorded rows only. The window is the per-card Safe Spending
  window — earliest open statement start in the paycheck ledger,
  falling back to the received-period start, through `CashAsOf` — and
  the response carries those dates so a total can be labelled honestly.
  Any contributing row with an unknown amount makes the total `null`
  with `unavailable: true`, never zero.
- There is no start or end date scoping: the window is computed at read
  time, and revocation is the way to stop. Leaving or being removed
  from the group ends visibility immediately on either side.

## Automatic sharing policies

Per-group automatic preferences let each member opt their own
transactions into group visibility without per-transaction grants. Absence of a
preference row means off; administrators cannot set another member's
preference. Enabling requires one or more owner-held accounts; an empty
selection matches nothing. One transaction-date interval governs, with the
start fixed at the setup day by default and an open end; both stay
editable. Pending transactions qualify exactly like posted ones; void and
deleted rows never authorize. Eligibility always derives from the
transaction's current accounts and current transaction date, so owner edits,
bank sync, and late imports reshape visibility without touching the
preference. Every committed preference change bumps its version, and
disabling or narrowing revokes automatic access on commit with no cache.
Manual grants, exclusions, independent copies, and the union-minus-
exclusions composition keep their transaction-sharing behavior alongside the
`automatic-group` reason. Preference reads and the counts-only exposure
preview stay owner-scoped; other members never read the preference rows.

Policy contract for the server authorization path: `store.SharingPolicy`
rows plus `store.PolicyCoversTransaction` stay the single eligibility rule.
`CheckSharedTransactionAccess` alone decides every shared list and detail
read from live rows on each call — current membership both sides,
owner consent (manual grant union automatic policy), exclusions, void
and deleted state, and revocation — with no positive auth cache.
`ListSharedTransactions` discovers automatic candidates from the
write-maintained `sharing_visibility` reference index (one row per
transaction plus group at the current policy version, no payload copied, one
listing per transaction however many accounts, groups, or reasons match),
authorizes each candidate once, and reads it once, so a stale or missing
reference under-shares a list but never over-shares a read. The visibility
table remains because current candidate discovery relies on it; the redundant
secondary `sharing_visibility_group` index is omitted (see the comment
beside `sharingVisibilitySchemaStatements` in
`backend/internal/store/adapters/sqlite/sharing_index.go` for the measured
comparison).
Every write that changes transactions, policies, accounts, memberships, or
consent maintains or fences the index in the same transaction: inserts,
owner edits, bank-sync conversions and late inserts, policy sets and
account-strip narrowing (with version bumps), membership leave and
removal, group deletion, and model replacement; voided rows retain their
reference while the live gate denies them, and deleted rows drop theirs.
Policy, grant, and exclusion mutations append one `sharing_audit` row
with actor, timestamp, and before/after coverage (policies) or the
request key (consent) in the same
transaction; keyed consent retries and heals audit nothing (policy
writes carry no request key and audit every PUT). Operator recovery uses
`RebuildSharingIndex`, which re-derives one owner's slice from live rows
in one transaction for current memberships only and never over-shares. Consumers (feed,
consent UI): list results order by owner then transaction with the existing
transaction shape; keyset pagination over the index belongs to the
consumer, not this path. Placeholder order is load-bearing: `:user_id`
stands textually last (see the comments in
`backend/internal/store/adapters/sqlite/scoped.go` and
`sharing_index.go`).

Embedded Go Casbin evaluates the model and stored policy rows.
Use `authzctl --role none` to revoke
access. Do not treat application-sign-in approval or UI enable flags as an
additional resource-security boundary.

Resource-scoped query keys prevent accidental cross-user data reuse. Browser
storage remains local to the same browser profile, not an encrypted user vault.
People who share a browser profile can inspect that profile's local data.

## Development admin observation branch

`NET_WORTH_ESTIMATOR_ADMIN_SUBJECT` names one verified Better Auth subject allowed
to observe and act on every user resource. Unset (the default) disables the
branch; the boundary then behaves as if the code were absent. Never set the
variable in production without completing the SOP at the end of this section.

The branch exists so a debugging agent can reproduce what the user sees. It is
not a backdoor credential: requests still authenticate through Better Auth
(browser session or device flow) as the dedicated admin account, and every
request carries the usual `Waypoint-Resource: users/<64hex>` header.

Semantics:

- The admin account is an ordinary Better Auth user. The branch needs no extra
  Casbin grant for that account; the backend env var names which verified subject the
  branch applies to.
- When the verified principal matches the configured subject, the boundary
  looks up the target resource in `users` (never provisions it), asks
  embedded Casbin for `user:read`, `user:project`, and `user:write`
  on the target resource as the target's identity, and grants exactly the
  actions the target's own grants allow. A member target yields all three
  actions; a viewer guest target yields read and project only.
- To exclude a target from this branch, persist a none assignment in Casbin.
- The synthesized principal is the target, so every handler serves the
  target's own partition; resource headers, model ownership, and SimpleFIN
  credential attachment all follow the target.
- Every impersonated request logs one structured line:
  `admin impersonated scope` with `request_id`, `method`, `path`,
  `admin_actor` (ActorKey hash of the admin subject) and `target_resource`.
  Rejections log `admin impersonation rejected` with the reason.
- Read-only mode, the resource header check, and per-route action mapping are
  unchanged. The guest path is unchanged.

Tooling for agents, for the two access shapes:

- HTTP as the admin: complete the device flow as the dedicated admin account,
  then call any `/v1` route with `Authorization: Bearer <token>` and the
  target `Waypoint-Resource` header, e.g.
  `curl -s -H "Authorization: Bearer $NWE_ADMIN_TOKEN" -H "Waypoint-Resource: users/<64hex>" "$API/v1/status"`.
- Raw data: the read-only CLIs in `backend/cmd` read a database file directly and work unchanged.

Structured logging (the debugging surface this shares with the branch): the
server emits single-line JSON to stdout via slog. One line per request:
`request_id`, `method`, `path` (no query string), `status`, `dur_ms`, and the
`Waypoint-Resource` response header as `user_resource` when set. Boundary
denials log the reason (`unauthenticated`, `missing_action`,
`resource assertion mismatch`). Boot failures, sync summaries, and unplanned
panics log structured lines as well. Secrets never enter these lines. Browser
unhandled errors arrive at `POST /v1/client-errors` (user:read, so guests can
report) and log `browser error` with `message`, `stack` (bounded), `source`,
`path`, and `request_id`. sendBeacon cannot carry the Waypoint-Resource
header, so that one route is exempt from the resource assertion (it keeps
every other boundary check); the beacon lines therefore carry no
`user_resource`, and identity for a report is not established. Correlation:
the `browser error` line and the request log line for the same beacon share
one `request_id`. Logs live only in the container stdout; keep them out of
files with private data on shared hosts.

Production enablement SOP (do not skip):

1. Decide with the operator; this is a product decision, not a config tweak.
2. Create the dedicated admin account in Better Auth; complete device flow
   as it from a trusted machine; confirm it resolves to the expected verified
   subject (issue a `/v1/status` call with and without the target header).
3. Patch the Northflank service env to set `NET_WORTH_ESTIMATOR_ADMIN_SUBJECT`.
   Northflank env PATCH replaces all variables, so re-supply the complete set
   from the recorded variable list; never paste secrets into shell history.
4. Verify `admin impersonated scope` lines appear on a targeted request and
   that a non-admin caller cannot impersonate (expect `resource assertion
   mismatch` / fall-through behavior). Confirm `/readyz` and a real user
   journey still work.
5. Record removal: to disable, remove the variable and redeploy; delete the
   admin account or revoke its sessions in Better Auth; confirm with a non-admin
   probe.

Literal every-action-on-every-resource semantics (including writes with a
viewer guest target) is not available today. The application Casbin matcher
confines each evaluated identity to its own resource. Any broader model change
needs its own reviewed release and explicit policy conversion with a backup.
Then re-verify guest and
member isolation end to end. The branch above never borrows that guarantee;
it only ever yields what the target itself holds.

Removing the branch entirely: unset `NET_WORTH_ESTIMATOR_ADMIN_SUBJECT`,
redeploy, optionally delete the admin account; the code path is inert without
the variable. No data migration is involved.

Controlling sources:

- [Casbin authorization model](https://casbin.org/docs/model-storage/)
- The embedded model and persisted policy implementation in `backend/internal/authorization/`.
