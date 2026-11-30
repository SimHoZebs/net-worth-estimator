# API on Render or another container host

The same image works on any host that meets the runtime contract. On Render:

| Setting | Value |
| --- | --- |
| Dockerfile | `backend/Dockerfile` |
| Build context | Repository root |
| Compute | Paid always-on service, one instance |
| Persistent disk | `/data` |
| Health-check path | `/readyz` |
| Normal Docker Command | Leave empty to use `/app/server` |

Set `HOST=0.0.0.0`, the provider's `PORT`, and
`NET_WORTH_ESTIMATOR_DB=/data/net-worth-estimator.db`. Supply Better Auth settings
from [the authentication guide](../docs/authentication.md). Set
`NET_WORTH_ESTIMATOR_PUBLIC_URL` to the frontend origin, not the API hostname.
For Vercel, also set the shared `NET_WORTH_ESTIMATOR_PROXY_SECRET`. Keep identity
and database credentials only on their owning service. Better Auth needs browser and API access.

The image runs as UID/GID `10001`. Its data mount must support that identity.
If permissions differ, ask the platform administrator to prepare disk ownership.
Do not run the API as root. A non-root shell and private SSH directory support
provider maintenance access.

### Explicit disk maintenance on Render

Render disks are unavailable during builds, pre-deploy commands, and one-off
jobs. Each disk belongs to one running instance. Disk-backed deployments have
downtime. Do not put SQLite setup in a pre-deploy command.

For initial setup or a financial database reset, deploy an explicit maintenance
process instead of the API. Use this temporary Docker Command:

```sh
/bin/sh -c 'mkdir -p /tmp/maintenance; printf "maintenance\n" > /tmp/maintenance/readyz; exec busybox-extras httpd -f -p "$PORT" -h /tmp/maintenance'
```

This process serves only the maintenance directory and health-check file. It
runs no API, sessions, or scheduler. Use the service's normal non-ephemeral
Shell/SSH session, which has the attached disk. For a fresh database, execute:

```sh
/app/setupdb --db "$NET_WORTH_ESTIMATOR_DB"
```

For a fresh installation, choose a unique reserved guest subject, such as
`guest-<random UUID>`, without a provider account. Set the same value in
`NET_WORTH_ESTIMATOR_GUEST_SUBJECT` for API startup and authorization setup.
Before guest-data publication, provision the destination row with that subject
and the configured identity issuer. Existing installations retain their exact
issuer and guest subject with Better Auth as the only provider and no import path.
Otherwise, the first authorized access creates its empty workspace through the
same path as other users. Persisted Casbin viewer permissions limit guest access.
Repeat setup preserves existing database and user rows:

```sh
/app/setupdb --db "$NET_WORTH_ESTIMATOR_DB" --issuer "$ISSUER" --subject "$NET_WORTH_ESTIMATOR_GUEST_SUBJECT"
```

Hosts configured to use `/app/api-boot.sh` run schema setup only before
the server. That wrapper never provisions guest or other user workspaces.
Better Auth setup creates schema and the first-party OAuth client, never users.
The configured anonymous guest subject identifies its workspace. Explicit Casbin
setup creates its viewer assignment in `NET_WORTH_ESTIMATOR_AUTHZ_DB`.

The financial database is disposable. An incompatible schema is reset rather
than upgraded, so all financial workspaces and application sessions in that file
are discarded. Better Auth users and the separate Casbin policy database stay
intact; existing users receive a blank workspace on first authorized access.
A financial backup is optional. If one is needed, stop writers and use SQLite's
backup API before resetting.

From the attached-disk Shell/SSH session, run:

```sh
/bin/sh -c 'rm -f "$NET_WORTH_ESTIMATOR_DB" "$NET_WORTH_ESTIMATOR_DB-wal" "$NET_WORTH_ESTIMATOR_DB-shm"'
/app/setupdb --db "$NET_WORTH_ESTIMATOR_DB"
```

`setupdb` creates the current schema after the file is removed. Keep the API
stopped until both commands exit zero. Ephemeral shells and pre-deploy jobs do
not share the disk. See [the reset SOP](MIGRATIONS.md) and
[the shared database contract](../docs/shared-database.md).

After validation, clear the temporary Docker Command and redeploy. Normal API
startup never provisions storage. Require `/readyz` to answer `ok`, then verify
Better Auth login, a blank financial workspace, and write persistence across a
restart.

See [the deployment index](README.md) for the shared runtime and reverse-proxy contracts.

## Provider references

- [Render Docker command overrides](https://render.com/docs/docker)
- [Render persistent-disk restrictions](https://render.com/docs/disks)
- [Render maintenance shell access](https://render.com/docs/ssh)
