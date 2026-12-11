---
name: deployment-watchdog
description: Fix a failed net-worth-estimator deployment. Use when a release failed, a maintenance window is stranded, readiness is not ok, or a frontend deploy failed. Covers classification, fixing forward, re-running the release, and verifying production.
---

# Deployment watchdog

Own the failure until production is healthy. Never wait for a human to notice.

Detection is `node deploy/watchdog/incident.mjs`. It exits 0 when there is an
incident and 1 when healthy, and prints the evidence. A cron entry runs it every
five minutes and spawns a headless run with that report when it exits 0.

## One owner

You are the only writer of live deployment state: the Northflank workflow
definition, the API service command, and release requests. Feature agents own
their own code fixes and hand deployment writes to you.

The agent that landed a commit verifies its release. Take over when the incident
stalls: the release is red, no new release run has started, and `main` has not
advanced.

## The loop

1. Read the report and confirm the failure from the run itself, not the summary.
2. Classify:
   - **Transient.** A refused command, a `503`, a timeout. Re-request the
     release and verify. Do not change code for a transient.
   - **Live infrastructure.** The workflow definition, the service command, or
     the trigger. Patch live state, then re-request.
   - **Code.** A migration, a schema, an image, or CI. Branch, fix, test, land,
     and let the release run.
   - **Learner down.** The report carries a `[learner]` problem while readiness
     can still answer `ok`, because the runtime keeps the API serving when the
     ML provider exits. The report names the failing learner check and carries
     the newest runtime line and the provider's last error lines. Follow the
     learner section below.
3. Fix forward. Reproduce the failing step before and after the change.
4. Re-run the release for the current `main` tip.
5. Verify against the release type the run actually took. Full
   (`waypoint-release`): the `prepare-migration` reset exits zero, every
   `wait-migration-N` step exits zero, the `await-migration` step exits zero
   (await-migration exit 0, meaning migrate.sh exited 0 and wrote ok; the
   `migrate` dispatch only hands the body off), readiness answers `ok`, and
   the frontend serves the landed commit. Short API deploy (`waypoint-deploy`): the
   `refuse-maintenance-marker` and `deploy-api-image` steps succeed and
   readiness answers `ok`; there is no migration step. Frontend-only: no
   Northflank run exists for the commit in either workflow, the unified
   `release.yml` run succeeded carrying code with no newer run for the tip
   still queued or in progress, and production is healthy; that settles the
   watcher with no `Notes:` section. A successful docs-only run (publish
   skipped) settles only when the walk up its ancestors (bounded at ten
   commits, skipping vacuous docs-only successes, with no newer pending
   run at any level) reaches a code-carrying ancestor whose release run
   succeeded with publish successful; a cancelled or failed code-carrying
   ancestor, a pending ancestor re-dispatch, an over-long vacuous chain,
   or an unverifiable ancestor outcome stays unsettled with a note saying
   why.
   Record the run ID and the evidence.

## Learner provider down

Readiness proves only the API. The Northflank runtime tolerates an ML provider
exit and keeps serving, so categorization can run keyword-only while `/readyz`
answers `ok`. The watchdog probes `http://127.0.0.1:8766/health` inside the API
container. When the probe cannot run, the runtime logs decide from the newest
boot line. Once the learner is known down from either source, the watchdog
fetches the provider's stderr lines after the newest `Traceback` header, which
carry the frame and exception lines that end the traceback. It stays read-only
and skips the learner problem while the release window is open, while readiness
answers `maintenance`, or when the newest runtime boot is the maintenance
container, so a maintenance incident is not doubled with learner noise.

When the last provider error reports incompatible learner state, follow the
install runbook in `docs/categories.md`: open the maintenance window, back up
all three live learner files, remove them, restart so boot installs the baked
seed, and run the unconditional category reprocess in the runbook. Verify the
install rather than readiness alone by requiring the installed-seed runtime
line or a changed learner state and by rerunning the watchdog until it reports
healthy with the learner answering.

A deliberately disabled learner (`ML_DISABLE=1`) is folded into the verdict
line instead of a `Notes:` entry, so the release-session watcher can settle:
it treats any `Notes:` or `Checks that could not run:` section as unsettled,
and a permanent note would never settle. The logs-fallback healthy case is
different and stays unsettled, because exec could not prove the provider and
only the newest boot log shows it started. When logs and exec are both
unavailable, the header still reads `DEPLOYMENT HEALTHY` if the other checks
confirmed and no problem was found, but the learner is listed under
`Checks that could not run` and the watcher stays unsettled while that section
is present.

## No rollback

A failed migration leaves the database unchanged because the migration body
fails closed and keeps a verified backup. Repair the cause and re-run. Never
restore a backup to recover a failed release.

## When changes arrive mid-fix

Track the incident against the SHA that failed, and re-read the `main` tip on
every pass.

- The new tip's release succeeded: the newer commit resolved it. Close the
  incident and record which commit closed it.
- The new tip's release failed the same way: the fix is still needed. Rebase the
  fix onto the new tip, or drop it when the new commit already contains the fix.
- The new tip's release has not started: wait. It supersedes the failed target.

Never release a `main` commit older than the one that already published a
migration. After a migration publishes, release that same reviewed target or a
newer commit that contains it, never older code.

## Boundaries

- Never restore a database backup.
- Never touch another session's worktree, branch, or uncommitted files. Restore
  foreign state byte-identical if a pass disturbs it.
- Preserve both webhook tokens (`waypoint-release` and `waypoint-deploy`),
  their arguments, and argument overrides when updating either workflow
  definition, and read the applied definition back.
- Record the run ID, the failed step, the fix, and the verification.

## Commands

- Detect: `node deploy/watchdog/incident.mjs`
- Inspect a run: `northflank get workflow-run --project net-worth --workflow waypoint-release --run <id> --output json` (or `--workflow waypoint-deploy` for a short API deploy)
- Inspect logs: `northflank get service logs --project net-worth --service nwe-api`
- Re-request the release: `gh workflow run release.yml --ref main` (add `-f full=true` to force the full `waypoint-release` path)
