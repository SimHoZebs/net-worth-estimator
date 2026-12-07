# Identity and access

Alex signs in with a username and password or with an enrolled passkey. The **identity provider**, Better Auth, verifies the credential and confirms who signed in. The application then decides what that identity may do with the financial data. Keeping those decisions separate lets the application remove write access without changing how Alex signs in.

## Sign in and recover access

A passkey is enrolled for the identity provider's hostname. A key enrolled on one hostname cannot simply be used on another. Users can keep a second passkey or a password as a fallback. Signup does not collect a recovery email, so there is no email reset. When recovery requires an operator, the operator restores access to the existing identity rather than creating a new one under the same username.

The application recognizes Alex by the provider and its permanent identifier for Alex. A display name change does not move any financial records. A signed-in browser uses an application session; a device client such as the purchase extension gets a separate grant approved on the identity provider's page. Changing a password revokes existing sessions and application grants.

## Decide what the caller can do

A signed-in user normally has the member role: **read** their data, **project** outcomes from it, and **write** changes. A viewer can read and project without writing. Anonymous visitors use a provisioned guest identity that normally has the viewer role and its own sample model. Publishing a sample makes a separate copy; future edits in the owner's private model do not appear in the guest model.

The application checks both the permission and the owner. If Alex and Sam both have a transaction called “Rent,” Alex's permission to write does not extend to Sam's transaction. Data reads and writes, including bank credentials and saved projections, use the verified user's scope. A [transaction share](groups-and-sharing.md) permits a specific shared read and does not give the recipient access to the owner's workspace.

The server can also be set to read-only. Then a member can still read and project but cannot save an edit. This server-wide setting is separate from a user's role.

![The identity provider confirms who Alex is. On a write, the application checks ownership, write permission and read-only mode.](diagrams/identity-and-access.svg)

| Behavior | Code |
| --- | --- |
| Provider and application identity | `auth/better-auth`, `backend/internal/identity` |
| Roles and resource checks | `backend/internal/authorization` |
| Operator setup and recovery | [Authentication and recovery](authentication.md), [Authorization operations](authorization.md) |
