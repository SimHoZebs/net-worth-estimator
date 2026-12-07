# Authorization operations

[Identity and access](identity-and-access.md) explains how users and roles work. The application stores roles and policy in the database named by `NET_WORTH_ESTIMATOR_AUTHZ_DB`, separate from Better Auth and the financial database. The API requires provisioned policy state at startup. Back it up alongside [financial and identity state](shared-database.md) and retain the exact issuer and subjects when restoring.

## Change a role

Use `authzctl --db PATH --issuer ISSUER --guest GUEST --subject SUBJECT --role ROLE`. The roles are `member`, `viewer`, and `none`. `none` revokes access and prevents automatic re-enrollment. Policy is checked on the next request; already-admitted streams can finish. Verify guest, member, second-user isolation, revocation, and provider-outage behavior before release.

For a rejected workspace request, check the verified identity, its role, the requested action, and the `Waypoint-Resource` assertion. A stale assertion returns `RESOURCE_CHANGED`; rediscover the session and do not replay the old write under a different resource. Ordinary operation conflicts do not require rediscovery.

## Development admin observation branch

`NET_WORTH_ESTIMATOR_ADMIN_SUBJECT` enables observation for one verified Better Auth subject. Unset disables it. The observer still authenticates and supplies the target's usual `Waypoint-Resource` header. Only existing targets can be selected, and the request has at most the target's own granted actions. A viewer target remains unable to write, `none` excludes a target, and server read-only mode still applies.

For an approved production enablement:

1. Confirm approval with the operator.
2. Create a dedicated Better Auth account, complete the device flow from a trusted machine and verify the subject and resource behavior using `/v1/status` with and without the target resource header.
3. Set `NET_WORTH_ESTIMATOR_ADMIN_SUBJECT` in the Northflank service environment. An environment PATCH replaces every variable; re-supply the complete configured set without pasting secrets into shell history.
4. Verify `admin impersonated scope` in the targeted request's logs. Verify that a non-admin request cannot take the same path, that `/readyz` succeeds and that an ordinary user journey still works.
5. To disable, remove the environment variable and redeploy, then remove the dedicated account or revoke its sessions. Verify the branch is disabled. No data migration is needed.

The impersonation log carries the request ID, method, path, actor hash and target resource. Rejections log `admin impersonation rejected`. Use the request ID to correlate application logs and browser error reports. A browser error beacon does not assert a resource; its logs do not establish user identity.
