# GHCR container images

The publish job in `.github/workflows/release.yml` publishes each tested
`main` commit on GitHub Actions, after the `Tests` workflow succeeds. A
documentation-only push leaves the code gates skipped, so no
`sha-<full commit>` tag is created for that commit. It builds a Linux AMD64
image only when that component changed since the last published image;
otherwise it retags the previous immutable digest. Every component still
receives a `sha-<full commit>` tag and OCI source/revision labels. A retagged
image keeps the original build's revision label while its tag records the
release commit. The publish job uses its short-lived `GITHUB_TOKEN`, not a
personal token. Every action is pinned to a commit. No deployment
credentials enter the build. Because reuse retags the same digest, a
frontend-only commit's backend-northflank and auth tags already carry the
production digests: the release decision compares those digests, not the
tags, to skip Northflank for such commits.

| Image | Runtime |
| --- | --- |
| `ghcr.io/simhozebs/net-worth-estimator-backend` | Provider-agnostic Go API and maintenance binaries |
| `ghcr.io/simhozebs/net-worth-estimator-backend-northflank` | Northflank image with the Python ML sidecar and supervisor |
| `ghcr.io/simhozebs/net-worth-estimator-frontend` | Nginx frontend and same-origin proxy |
| `ghcr.io/simhozebs/net-worth-estimator-auth` | Better Auth on Bun with explicit provisioning/import tools |

The auth image builds from `auth/better-auth/Dockerfile`. Its normal command never
creates or repairs identity schema. Builds can pull base images from Docker Hub. Home deployments
pull the completed GHCR images instead of building from source.

New GHCR packages start private. Set these four packages to public once in
GitHub package settings before anonymous hosts pull them. Do not use an expiring
workflow token as a production registry credential. Production pins resolved
image digests, and only advances after the complete publishing workflow succeeds.
Keep the previous digest references for rollback. Databases and runtime secrets
remain on the existing hosts. In the same release workflow, Northflank
deploys the pinned backend-northflank and Better Auth images when the
decision needs them (and is skipped entirely when both digests still match
production); Vercel then deploys the frontend from the gated `Tests` result.

Validate the publisher with `actionlint .github/workflows/release.yml`,
`node --test deploy/images.test.mjs`, and
`node --test scripts/ci-code-gate.test.mjs`. The first successful Actions run
verifies the actual registry upload. Verify anonymous manifest access before cutover.

See [the deployment index](README.md) for the shared runtime and reverse-proxy contracts.
