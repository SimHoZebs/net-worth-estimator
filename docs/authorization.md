# User-scoped authorization

Better Auth authenticates users. The Go API embeds Casbin and owns its policy
database. Casbin makes user-resource policy decisions. API handlers and scoped
storage enforce them. The identity provider holds no financial permissions.

## Resources, actions, and roles

A user is the permission boundary. Its model accounts, transactions, recurrence rules,
checkpoints, evaluations, presets, pinned results, sync links, and projection
projection caches stay inside that boundary.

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

The resource boundary is the whole user. Accounts, transactions, rules,
checkpoints, evaluations, receipts, and projections stay inside one user's
scope; no route serves another user's data. A user picker, an IAM management
screen, and a collaborative advisor or client platform are non-goals. New
action/resource policies belong in the application Casbin model. New resource
visibility must also pass the API's resource-resolution and
storage-isolation boundary.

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
