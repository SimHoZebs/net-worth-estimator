# Release gates

Nothing ships until every gate below passes on the release commit. Hosted
CI runs the automated tiers on every branch push and every pull request
(`.github/workflows/tests.yml`), so the run for the exact `main` SHA is the
gate of record. A documentation-only change still produces a green run, but
its test jobs are skipped by conditional so branch protection stays
satisfied; the release workflow sees the skipped gate and publishes no
images and requests no deployment for that commit. Mixed changes run every
gate, and manual dispatch always runs every gate. A branch run covers the
pre-landing content only; after a squash or rebase, watch the new `main`
run. It also runs the disposable e2e gate nightly
(`.github/workflows/e2e.yml`). After a green `Tests` push to `main`, the one
release workflow (`.github/workflows/release.yml`) publishes the pinned
images, decides from their digests what the commit needs from Northflank,
requests and verifies that work, and only then deploys the frontend to
Vercel through ordinary job dependencies. Manual dispatch of that workflow
releases the current `main`; its `full` input forces the full Northflank
release for that run.

## 1. Automated test gates

For ordinary changes, run the narrowest relevant local check, then watch
hosted `Tests` for the exact branch and landed commit. Do not repeat a
blanket manual backend checklist. Add a direct disposable-state check only
when a changed boundary lacks automated coverage, and record that gap.

The optional local aggregate is:

```bash
scripts/test --gate
```

Local command coverage and recipes live in [TESTING.md](../TESTING.md#completion-gate).
The local aggregate is not the entire hosted workflow: hosted jobs also
verify the income sidecar, Northflank deployment image, and Python
payment-pattern upgrade. The workflow owns that inventory. Unit checks
need no pre-existing stack, Docker daemon, or external credentials;
package tests may create disposable local listeners.

The frontend browser tier runs the [integration suite](../TESTING.md#integration-suite) specs.
Build `frontend/dist` before `TEST_PRODUCTION=1` because the preview server does
not build it. Extension browser tests still own
isolated servers and temporary databases. They never attach to the dev stack.
Frontend and extension execution recipes remain in the testing guide and
[extension guide](../extension/README.md).

Real-provider identity checks run automatically through the
[disposable E2E gate](e2e-gate.md) with generated credentials. It runs
nightly, on dispatch, and for pull requests carrying the `e2e` label.
Dispatch it for auth, image, migration, and proxy changes. Partial E2E
selections are debugging evidence, not a full release gate.

Cross-feature journeys (QA-03) must pass repeatedly with no flakes
before a release. The surfaces they cover and the commands that run
them live in the
[testing guide](../TESTING.md#cross-feature-journeys).

A green suite with mocked cores is a failing result: anything that
cannot run against the real backend must be listed as uncovered with
its reason, never faked green. The current journey coverage, the
harness stand-ins each journey names, and the uncovered list live in
the QA-03 test files' headers and in section 4 below.

## 2. Data and deployment gates

- A pending database upgrade follows the migration frame in
  [deploy/MIGRATIONS.md](../deploy/MIGRATIONS.md) on Northflank, the only
  production database target, with the frame safety tests in
  `deploy/migrate.test.mjs`.
- Payment-pattern scale-up to hundreds of active overlapping classifications
  on arbitrary histories stays gated on broader CPU/memory/load measurements
  before enabling such workloads.
- Image publishing validates under the deployment portability gate in
  [TESTING.md](../TESTING.md#deployment-portability) against disposable state,
  never the dev stack or production data. The validation commands live in
  [the images guide](../deploy/images.md).
- The Vercel settings stay per its guide
  ([Vercel](../deploy/vercel.md));
  the actual-provider checklist in [the deployment index](../deploy/README.md)
  stays manual. The release workflow runs only after `Tests` succeeds on
  `main`, publishes the pinned images for that commit, and then decides what
  Northflank still needs by comparing the backend-northflank and auth image
  digests with production: the API digest from the newest successful
  `waypoint-release` or `waypoint-deploy` run, and the identity digest only
  from the newest successful `waypoint-release` run (a short deploy never
  ships identity), read through the Northflank read API. A newer failed,
  aborted, or still-open run in either workflow makes the last release
  undetermined. See `scripts/ci-release-decision.mjs`:

  | Release type | When | Northflank work |
  | --- | --- | --- |
  | Frontend only | Both digests equal the last successful production release | None. Vercel deploys. |
  | API | Only the API digest changed and `deploy/pending-migration.sh` is absent | The short `waypoint-deploy` workflow replaces only the API image. |
  | Full | The identity digest changed, a pending migration is present, the last release cannot be determined, the deploy webhook is not configured yet, or the run was dispatched with `full` | The existing `waypoint-release` maintenance workflow. |

  Any doubt about the last release falls back to Full. The Vercel job
  depends on the Northflank job in the same workflow, so the frontend
  deploys only after the Northflank part verified or was not needed, and a
  new frontend never calls an API that is not live yet. A failed Northflank
  request or verification fails the workflow before the Vercel job and
  leaves the previous frontend in production. A documentation-only push
  leaves the whole release workflow idle past its guard job because the
  code gates were skipped. Landing and release are distinct.
  A full Northflank release requires its exact `main-<12-char-sha>` workflow
  run ID, `concluded: true` and `status: success`, a successful
  prepare-migration reset, a successful migrate dispatch, successful
  `wait-migration-<n>` steps for every step present in the run detail,
  contiguous from 1 through the highest numbered step, a successful
  await-migration verdict (await-migration exit 0, meaning migrate.sh
  exited 0 and wrote ok), and public readiness exactly `ok`. A short API deploy
  instead requires its exact run to have concluded successfully with the
  refuse-maintenance-marker and deploy-api-image steps successful and
  public readiness exactly `ok`. The release workflow verifies those facts
  through the Northflank read API and requires the repository secret
  `NORTHFLANK_API_TOKEN` with Project > Workflows > Runs > Read permission;
  the migration backup hash remains an operator record. Record the
  Northflank run ID (`waypoint-release` or `waypoint-deploy`) and the ready
  Vercel deployment ID from the release workflow logs.
  A full release that stops at the migration leaves the API in maintenance
  with the database unchanged. Request the release again (dispatch
  `release.yml` with `full` while `main` still points at the failed commit)
  and record the retried run; the retry procedure and dispatch caveat are
  in
  [the Northflank release window](../deploy/northflank/README.md#release-window-and-recovery).

## 3. Credential-gated and manual gates

These need operator-owned external accounts, devices, or live targets and stay manual.
A release notes each outcome; a skip names its reason.

- Live target identity conversion and offline recovery use
  [the authentication guide](../auth/README.md) and remain operator checks.
- Physical passkeys and phone recovery: the [manual checklist](authentication.md#manual-physical-device-and-recovery-checklist).
- Live bank verification: the SimpleFIN direct checks in
  [TESTING.md](../TESTING.md#simplefin-checks) with a writable owner
  disposable state.
- Real mail OAuth: exercised up to the consent start in automation;
  the Google-side exchange stays manual (see Uncovered below).
- Smoke scripts (`scripts/smoke-backend.sh`,
  `scripts/smoke-compose.sh`) against disposable instances.

## 4. Uncovered by automation (never faked green)

This is the single owner for the shared gaps; the other gate docs link here
instead of restating them.

- Receipt matcher ranking with approve, reject, and hand-linking mail
  receipts to transactions: no such product surface exists yet. Mail
  review (confirm/correct with the original extraction preserved) and
  image-receipt transaction links are journey-tested; the matcher step is
  not, and must not be reported as covered.
- Real Google OAuth token exchange and message fetch: the automation
  seam is the fetch boundary; journeys name the fake fetcher and cover
  everything downstream (scan, triage, extraction evidence, review,
  dedupe, re-sync survival).
- Image extraction adapter: the local mock stands in for OCR; journeys
  say so in their names and cover the real upload, storage, review,
  and link paths around it.
- Transaction-level currency: amounts are bare expressions with no currency
  field. Zero-decimal allocation behavior has no dedicated probe; a
  yen-denominated transaction row is not expressible and stays uncovered.
