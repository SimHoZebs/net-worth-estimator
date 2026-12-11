# AGENTS.md - Net Worth Estimator

## Communication style

- Do not state file name or line number unless it's absolutely necessary to communicate the idea.
- Use established terminologies in the project instead of inventing a synonym.
- Prefer to use full sentences with minimal punctuations that breaks it.
- Use markdown to structure large responses.
- Use @simhozebs/pele-cli to generate PNG of mermaid diagrams to paste in chat for visual communication.

## Feature implementation

- Lead every feature plan with reuse of existing logic and components and describe how each one fits or must evolve.
- Judge reuse against maintainability, DRY, and single responsibility and prefer the design that keeps those properties strongest.
- Offer creation of something new only as a second option with a clear justification for why it is preferable to reuse.

## Latest state only

- This is pre-production software. Keep only the current model, schema, API, configuration, and browser-storage formats.
- Delete application legacy aliases, migration fallbacks, retired modes, and tests dedicated to legacy acceptance, rejection, or migration.
- Financial data must survive schema migrations. Database upgrades belong in separate one-time operator scripts that convert a verified candidate copy and publish it only after postconditions pass. Never reset a live financial database as an upgrade path, and never put conversion logic in runtime, setup, or normal import paths.
- Keep current-state validation and tests. Test one-time scripts for conversion correctness and data safety.
- Retire one-time scripts through `deploy/MIGRATIONS.md` only after production verifies the upgrade.

## Parallel work

- Before you begin new work, ensure you are working on the latest commit of origin/main. This does not apply if your work is explicitly regarding existing work in your tree.
- Run parallel dev work in an isolated slot (`scripts/dev setup --slot NAME`, `scripts/dev ps-all`). Before starting an ad hoc preview or source server, run `scripts/dev check --port N` for every port it will bind. Never stop the canonical stack or steal its ports to free your own.
- Several agents may share one worktree and one branch under a single orchestrator that owns the branch.
- Cut a feature branch for your work. Auto-ship without waiting for the user only when the entire branch diff is a minor change: documentation (the paths `scripts/ci-code-gate.mjs` classifies as documentation), CI (`.github/workflows/**` and `scripts/ci-*`), or a text fix (a plain text file such as `.txt`, or a source edit that changes only user-facing string literals and touches no logic, structure, or behavior). For anything else, stop at a green `Tests` run and wait for explicit user approval before landing; do not land, squash, or delete the branch. When auto-shipping: fetch, squash with semantic text, push fast-forward. If the push loses a race, refetch and retry. Never rebase pushed commits, never force-push, never amend commits you do not own.
- Fill gaps without asking. When you notice a gap, such as a missing check or alert, broken or flaky tooling, stale docs, an unhandled failure mode, or a follow-up the owner already approved, fix it in the same session: branch, implement, review, verify, and land once the `Tests` run is green, then report what you did. This overrides the approval wait above for gap fixes. Product decisions, such as new user-facing behavior or changing what a category means, still go to the owner, and the release and data-safety rules still apply.
- Land to main by rebasing your private commits onto the tip and fast-forwarding main (rebase-merge, linear history, no merge bubbles); delete the landed branch after. If main moved, refetch and rebase again. This never force-pushes: the rebase touches only your own commits and main moves fast-forward.
- Do not merge `origin/main` into feature branches mid-task. Use `git fetch origin` for status; rebase private commits only while unpushed.
- Do not merge feature into feature. Push race orders landings only for independent changes that each have a green `Tests` run against `origin/main` alone, or the same failure that reproduces on `origin/main`.
- Keep atomic changes atomic: one branch, one worktree for that branch. If DB plus auth plus frontend plus migration must land together to stay green, do not split them across parallel branches. Work in that one worktree, parallel only under a single orchestrator as above. A branch that breaks build or tests must not land, even with a dependency note. Dependent work waits for the base to land, then rebases private commits while unpushed.
- Ship is claim-by-push, not assignment: resolve mechanical conflicts yourself, re-verify, restore foreign files byte-identical. Escalate to the user only for product decisions.
- Prune only your own worktree and branch after ship lands. Never touch another session's scope.
- Before any merge, confirm no worktree is mid-rebase or mid-merge.
- Run the narrowest local checks before you commit, and commit only your own scope. Keep each complete semantic chunk in one commit, including fixes found during that feature's development or review. Split only independent changes.
- Record the OpenCode chat session ID in the commit message body so later sessions can trace the change to its authoring conversation.
- A change is independent only if it functions as intended in production as-is, even if all later work stops indefinitely.

## Delegation

- When given a task, delegate the implementation work to one or more backgrounded subagents and function mainly as orchestrator and auditor.
- Give every subagent an implementation brief with the intended behavior, relevant paths and reusable components, constraints and non-goals, acceptance criteria, verification steps, and edit/commit/push boundaries. Do not delegate by simply forwarding the user's request.
- Split independent workstreams across parallel backgrounded subagents under a single orchestrator that owns the branch.
- Implementation subagents must complete their assigned work directly and must not summon additional subagents. Only the orchestrator may split or delegate workstreams.
- Retain final ownership of audit verification and shipment and remain the final entity that ships the change.

## Start and verify

- Set an expiry of at most 6 hours for any command, job, automation, or process whose runtime cannot be predicted.
- Development, test, and agent scratch files never go in `/tmp`, which is RAM-backed on the dev machine, unless `TMPDIR` already names an explicit non-`/tmp` directory (CI, an operator choice), which is respected. Repo scripts set `TMPDIR` and `GOTMPDIR` to the on-disk dev temp root (`${XDG_CACHE_HOME:-$HOME/.cache}/net-worth-estimator/tmp`) through `scripts/lib/dev-tmp.sh`; direct bun, node, or go runs rely on the ambient env unless you source that helper (`. scripts/lib/dev-tmp.sh`) or export `TMPDIR` and `GOTMPDIR` to the dev temp root first.
- Run the narrowest local check for what you touched and fix from the hosted run. Do not run every suite locally before each push.
- Every branch push triggers the `Tests` workflow. Watch the run for your exact commit before landing. Mixed changes run every gate, and manual dispatch always runs every gate. A documentation-only push is classified by `scripts/ci-code-gate.mjs`; see [release gates](docs/release-gates.md) for what that classification does to the run and to downstream releases. `scripts/ci-changed-paths.sh` resolves the first-push, PR, and force-push ranges, and `scripts/ci-code-gate.test.mjs` plus `scripts/ci-changed-paths.test.mjs` cover them:

```bash
git push -u origin HEAD
scripts/watch-tests
```

- `scripts/watch-tests` resolves the run once and is the single waiter. Do not run extra `gh run list` or `gh run view` polls alongside it. Repeated list and view calls trigger a secondary GitHub Actions limit with `403`. On `403` or `429`, stop polling for 120 seconds, then retry a single check. Never tight loop list calls.
- Read the failing job log first with `gh run view RUN_ID --log-failed`. Download the failure artifact when the log prints only a tail: `gh run download RUN_ID -n gate-artifacts` or `gh run download RUN_ID --pattern 'integration-artifacts-shard-*'`.
- Push fixes to the same branch. The workflow reruns for the new commit. Reuse the same feedback loop until it is green. A cancelled watch means a newer push replaced the run; resolve the new SHA instead of debugging the cancelled one.
- Land only when the branch run is green and the landing is allowed: a minor change under the auto-ship rule, or explicit user approval for anything else. The one exception is a failure that reproduces on the exact current `origin/main` SHA: link that failing run in the landing message and file the fix before or with the landing. A release still requires every gate to pass on the release commit.
- After the landing push, run `scripts/watch-tests` again for the new `main` SHA. Squash or rebase mints a different commit from the one you tested. If the landed run is red for a new reason, fix it immediately.
- The shipping session owns its release health. After landing code, run `scripts/watch-release` as a background command with a 6-hour timeout. It waits for the `release.yml` run, then checks production every 5 minutes without a model. It exits zero once the deployment is healthy at the landed SHA, or nonzero with the report after two consecutive incidents, and the session wakes on exit to fix forward with the `deployment-watchdog` skill. The machine cron runs the same check for releases no session watches and posts incidents into the `nwe deployment incidents` OpenCode session without starting a model.
- Use the completed deployment jobs as the release record. Record the `waypoint-release` or `waypoint-deploy` run ID (none for a frontend-only release) and the ready Vercel deployment ID from the job logs. Report skipped or disabled deployments as not requested. See [release gates](docs/release-gates.md) for the release contract.
- Query production directly only to diagnose a failure or missing verification, record the hash of a migration backup produced by the release, or verify live behavior specific to the change. Inspect a failed stage and retry the same reviewed target before declaring the release complete.
- Dispatch `End-to-end tests` for changes to auth, images, migrations, or the proxy. Otherwise, it runs nightly, on dispatch, and on pull requests carrying the `e2e` label.
- For frontend interaction changes, capture and share one WebM recording per affected workflow. For static visual changes, screenshots are sufficient. Pace recordings at one interaction every three seconds.

## Landing visualization (viz/)

- `viz/` holds the backlog landing map (`nwe-landing-map.html`, Mermaid diagrams) and `viz/captures/` (screenshots and WebM recordings). Gitignored; never commit.
- Serve from `viz/`: `python3 -m http.server 8123 --bind 127.0.0.1` (LAN: `--bind 0.0.0.0`). Map at `/nwe-landing-map.html`, captures at `/captures/<area>/<file>`.
- Capture against TESTING.md browser harnesses on isolated ports. Place media under `viz/captures/<area>/` with descriptive names. Embed screenshots and link `.webm` recordings in chat; use a PNG preview if inline video is unavailable.
- Keep worktrees out of `/tmp`. Use the standard worktree dir; relocate with remove plus re-add at the same ref when a move must cross devices.

## Deployment

Deployment facts and procedures live in the repository, not here. Start at [deploy/README.md](deploy/README.md) before you touch production, a release definition, or a database schema. Add new deployment knowledge to the document that owns it.
