#!/usr/bin/env node
// Report a deployment incident for the net-worth-estimator release pipeline.
//
// Exit 0 when the deployment needs an agent, 1 when healthy. The inverted
// convention is deliberate: a caller treats exit 0 as "wake someone".
// Everything that prevents a check from running is reported so a broken
// watchdog wakes an agent instead of failing silently.
//
// An incident is one of:
//   - the Northflank release (full or short API deploy) for the current
//     main tip failed
//   - a Northflank release is still open past the stuck threshold
//   - the unified release workflow for the current main tip failed before
//     or during the frontend deploy (a frontend-only commit has no
//     Northflank run at all and settles once that workflow succeeds)
//   - readiness does not answer "ok" once the release window has closed
//   - the ML learner provider is not answering on loopback
//
// Readiness does not cover the learner: the Northflank runtime logs an ML
// provider exit and keeps serving the API, so /readyz can answer "ok" while
// categorization runs keyword-only. The learner check therefore probes the
// provider health endpoint inside the service container without writing
// anything, reads the runtime logs for the newest boot line when the probe
// cannot run, and fetches the provider's last error lines once the learner
// is known to be down.
//
// Readiness is not evidence while a release is running. The workflow swaps the
// API for a maintenance container on purpose, so the endpoint answers
// "maintenance" or the ingress answers "no healthy upstream" for the length of
// the window and for a short boot after it closes. A release that has not
// started yet is also not an incident: the pipeline queues one per push, so a
// missing run means "not yet", not "failed". A release that stays open past the
// stuck threshold is the incident, and readiness is read again so the report
// carries the production state.

import { execFileSync } from "node:child_process";
import { pathToFileURL } from "node:url";

const DEFAULT_PROJECT = "net-worth";
const DEFAULT_API_SERVICE = "nwe-api";
const DEFAULT_RELEASE_WORKFLOW = "waypoint-release";
const DEFAULT_DEPLOY_WORKFLOW = "waypoint-deploy";
const DEFAULT_FRONTEND_WORKFLOW = "release.yml";
const FRONTEND_JOB_NAME = "Deploy frontend to Vercel";
/** How many ancestors a vacuous docs-only success may be walked through. */
const MAX_ANCESTOR_DEPTH = 10;
const DEFAULT_READINESS_URL = "https://http--nwe-api--bc5m9smksgps.code.run/readyz";
const MAIN_REF = "refs/heads/main";
/** A release that just closed can still be booting the API. */
const BOOT_GRACE_MS = 3 * 60 * 1000;
/** A release that never concludes is itself the incident. */
const STUCK_AFTER_MS = 30 * 60 * 1000;
/** Keep the whole check bounded so a caller can rely on it returning promptly. */
const CHECK_BUDGET_MS = 20_000;
const CALL_TIMEOUT_MS = 8_000;
/**
 * Read-only learner probe run inside the API container. BusyBox wget is the
 * HTTP client the image carries, and the marker keeps the probe exit visible
 * even though the surrounding shell succeeds. ML_DISABLE=1 is the deliberate
 * deterministic-only mode, so it is folded into the verdict line instead of
 * probed. The probe
 * never reads process command lines, which carry injected secrets.
 */
const LEARNER_PROBE_COMMAND =
  'if [ "$ML_DISABLE" = "1" ]; then echo learner_disabled; ' +
  'else busybox wget -q -O - http://127.0.0.1:8766/health; echo learner_probe_exit=$?; fi';
const LEARNER_LOG_WINDOW_SECONDS = "604800";
const LEARNER_RUNTIME_LOG_LIMIT = "20";
const LEARNER_ERROR_LOG_LIMIT = "20";
/**
 * Server-side filter for provider stderr context: the traceback header, its
 * frame lines, and the exception line that ends it. Matching the exception
 * shape instead of one error type keeps a non-ValueError crash reportable.
 * It cannot be a plain stderr filter, because the ML server logs every
 * request to stderr and would push an older crash out of the line limit.
 */
const LEARNER_ERROR_LOG_REGEX = 'Traceback|Error:|Exception:|File "|incompatible learner state';

const cli = (command, args, options = {}) =>
  execFileSync(command, args, {
    encoding: "utf8",
    stdio: ["ignore", "pipe", "pipe"],
    timeout: options.timeout ?? CALL_TIMEOUT_MS,
  });

const readReadiness = async (url, options = {}) => {
  const response = await fetch(url, {
    signal: AbortSignal.timeout(options.timeout ?? CALL_TIMEOUT_MS),
  });
  return (await response.text()).trim();
};

const stepHint = (ref) =>
  ref === "migrate" ? " (dispatch did not hand off)"
  : ref === "prepare-migration" ? " (a migration is still running or status could not be reset)"
  : ref === "await-migration" ? " (failed or did not finish within the budget)"
  : /^wait-migration-\d+$/.test(ref ?? "") ? " (migration failed)"
  : ref === "deploy-maintenance-image" ? " (API image did not deploy; the maintenance marker may be stranded)"
  : ref === "deploy-api-image" ? " (API image did not deploy)"
  : ref === "refuse-maintenance-marker" ? " (a stranded maintenance window was refused; recover it through the full release, never by clearing the marker for a short deploy)"
  : "";

const collectSteps = (steps, out = []) => {
  for (const step of steps ?? []) {
    out.push(step);
    collectSteps(step.spec?.steps, out);
    collectSteps(step.spec?.spec?.steps, out);
  }
  return out;
};

const failedStep = (run) => {
  for (const step of collectSteps(run?.spec?.spec?.steps ?? [])) {
    const response = step.response ?? {};
    if (response.status && response.status !== "success" && response.status !== "skipped") {
      return { ref: step.ref, status: response.status, error: response.error ?? null, hint: stepHint(step.ref) };
    }
  }
  return null;
};

const parseLearnerProbe = (output) => {
  if (output.includes("learner_disabled")) return { state: "disabled" };
  const exit = /learner_probe_exit=(\d+)/.exec(output)?.[1];
  const probeExit = exit === undefined ? undefined : Number(exit);
  if (/"ok":\s*true/.test(output) && probeExit !== 1) return { state: "up", exit: probeExit };
  // 126 and 127 mean the probe itself could not run inside the container.
  // That is inconclusive evidence, so the runtime logs decide instead.
  if (probeExit === 126 || probeExit === 127) return { state: "inconclusive", exit: probeExit };
  if (probeExit !== undefined) return { state: "down", exit: probeExit };
  return { state: "inconclusive" };
};

const clipLogMessage = (message) =>
  message.length > 280 ? `${message.slice(0, 277)}...` : message;

// Northflank returns the newest log line first. Sorting by the leading
// timestamp keeps that order when it arrives and steadies undated fixtures.
const logMessagesNewestFirst = (output, extract) =>
  output
    .split(/\r?\n/)
    .map((line, order) => ({
      message: extract(line),
      time: Date.parse(line.trim().split(/\s+/)[0] ?? ""),
      order,
    }))
    .filter((entry) => entry.message)
    .sort(
      (left, right) =>
        (Number.isFinite(right.time) ? right.time : -Infinity) -
          (Number.isFinite(left.time) ? left.time : -Infinity) || left.order - right.order,
    )
    .map((entry) => entry.message);

const learnerRuntimeVerdict = (output) => {
  const messages = logMessagesNewestFirst(output, (line) => {
    const marker = "northflank runtime: ";
    const at = line.indexOf(marker);
    return at >= 0 ? line.slice(at + marker.length).trim() : "";
  });
  for (const message of messages) {
    if (message.includes("maintenance marker present")) return { state: "maintenance", message };
    if (message.includes("ML provider exited") || message.includes("ML provider unavailable")) {
      return { state: "down", message };
    }
    if (/installed learner seed|keeping it|keeping live|refusing to overwrite/.test(message)) {
      return { state: "up", message };
    }
  }
  return { state: "inconclusive", message: null };
};

const learnerErrorMessages = (output) => {
  const messages = logMessagesNewestFirst(output, (line) => {
    const streamed = /\s(stdout|stderr)\s+F\s+(.*)$/.exec(line);
    if (streamed) return streamed[1] === "stderr" ? streamed[2].trim() : "";
    return line.trim();
  });
  const exceptionLike = (message) =>
    /(?:Error|Exception|Interrupt|Exit|Failure|Abort|Timeout):/.test(message) ||
    message.includes("incompatible learner state");
  const unique = (entries) => [...new Set(entries.filter(Boolean))].map(clipLogMessage);
  const tracebackAt = messages.findIndex((message) => message.startsWith("Traceback"));
  if (tracebackAt === -1) {
    return unique([messages.find(exceptionLike)]);
  }
  // Newest first, so the lines after the header chronologically are the
  // entries before it here: the exception line that ends the traceback and
  // the frame lines leading to it. Report those, not the header alone.
  const afterTraceback = messages.slice(0, tracebackAt);
  const failure = afterTraceback.find(exceptionLike) ?? afterTraceback[0];
  const frame = afterTraceback.find((message) => message.startsWith("File "));
  return unique([failure, frame, messages[tracebackAt]]);
};

export async function assess({
  run = cli,
  read = readReadiness,
  now = Date.now,
  project = DEFAULT_PROJECT,
  apiService = DEFAULT_API_SERVICE,
  releaseWorkflow = DEFAULT_RELEASE_WORKFLOW,
  deployWorkflow = DEFAULT_DEPLOY_WORKFLOW,
  frontendWorkflow = DEFAULT_FRONTEND_WORKFLOW,
  readinessUrl = DEFAULT_READINESS_URL,
} = {}) {
  const problems = [];
  const notes = [];
  const blind = [];
  const confirmed = new Set();
  const deadline = now() + CHECK_BUDGET_MS;
  const budget = () => Math.max(1_000, Math.min(CALL_TIMEOUT_MS, deadline - now()));
  const call = (command, args) => run(command, args, { timeout: budget() });
  let tip;
  let short;
  let readinessBody;
  // A deliberately disabled learner is folded into the verdict line by
  // report(), never into Notes, so the release-session watcher can settle.
  let learnerDisabled = false;
  // True while any release run keeps the API in its maintenance container.
  let windowOpen = false;
  // Whether at least one Northflank workflow list could be read, and the
  // newest run for the tip across both workflows.
  let releaseListsOk = false;
  let latestNorthflank = null;
  // True once the unified release workflow for the tip succeeded carrying
  // code, or succeeded docs-only with a verified parent outcome. A commit
  // with no Northflank run in either workflow then needed none
  // (frontend-only, or documentation-only), so it must settle instead of
  // carrying a permanent "no run yet" note.
  let pipelineSettledWithoutNorthflank = false;
  // Why a successful tip run did not settle the commit (kept in Notes so
  // the watcher stays unsettled with the reason visible, never silently).
  let settlementNote = null;

  try {
    const refs = call("git", ["ls-remote", "origin", MAIN_REF]);
    tip = refs.trim().split(/\s+/)[0];
    if (!/^[a-f0-9]{40}$/.test(tip ?? "")) throw new Error(`unexpected main ref: ${refs.trim()}`);
    short = tip.slice(0, 12);
  } catch (error) {
    blind.push(`main tip: ${error.message}`);
  }

  if (tip) {
    // Both Northflank workflows can serve the tip: the full release and the
    // short API deploy. A commit neither workflow has a run for may need
    // none at all (frontend-only); the GitHub check below decides whether
    // that absence is settled or merely "not yet".
    const runs = [];
    for (const workflowId of [releaseWorkflow, deployWorkflow]) {
      try {
        const listed = JSON.parse(
          call("northflank", [
            "list", "workflow-runs",
            "--project", project,
            "--workflow", workflowId,
            "--output", "json",
          ]),
        );
        releaseListsOk = true;
        for (const entry of listed.runs ?? []) runs.push({ ...entry, workflowId });
      } catch (error) {
        blind.push(`release runs (${workflowId}): ${error.message}`);
      }
    }
    if (releaseListsOk) {
      confirmed.add("release");
      const startedAt = (run) => Date.parse(run.createdAt ?? run.startedAt ?? "") || 0;
      const latest = runs
        .filter((entry) => entry.name === `main-${short}`)
        .sort((left, right) => startedAt(right) - startedAt(left))[0] ?? null;
      latestNorthflank = latest;
      // A missing timestamp means age is unknown. Treat that as still in
      // flight rather than turning an absent field into a decades-old run.
      const age = (run) => {
        const started = Date.parse(run.startedAt ?? run.createdAt ?? "");
        return Number.isFinite(started) ? now() - started : 0;
      };
      // A newer push can wait behind the previous target while that window
      // still serves maintenance, so every open run hides readiness, not
      // only the tip's.
      const open = runs.filter((run) => !run.concluded);
      const stuck = open
        .filter((run) => age(run) > STUCK_AFTER_MS)
        .sort((left, right) => age(right) - age(left))[0];
      if (stuck) {
        problems.push({
          area: "release",
          summary: `Northflank release ${stuck.name} never concluded`,
          detail: `run ${stuck.id} (${stuck.workflowId}) started ${stuck.startedAt ?? stuck.createdAt ?? "at an unknown time"} and is still ${stuck.status}`,
        });
      } else if (open.length > 0) {
        windowOpen = true;
        const active = open.find((run) => run === latest) ?? open[0];
        notes.push(
          `${active.workflowId} ${active.name} is still running (${active.status})` +
            (active === latest ? "" : "; its window holds readiness"),
        );
      }
      if (latest?.concluded && latest.status === "failure") {
        let detail = "";
        try {
          const inspected = JSON.parse(
            call("northflank", [
              "get", "workflow-run",
              "--project", project,
              "--workflow", latest.workflowId,
              "--run", latest.id,
              "--output", "json",
            ]),
          );
          const step = failedStep(inspected);
          if (step) {
            detail = ` step ${step.ref} reported ${step.status}${step.hint}`;
            if (step.error?.message) detail += `: ${step.error.message}`;
          }
        } catch (error) {
          detail = ` step detail unavailable: ${error.message}`;
        }
        problems.push({
          area: "release",
          summary: `Northflank release ${latest.name} failed`,
          detail: `run ${latest.id} (${latest.workflowId}) concluded ${latest.concludedAt}${detail}`,
        });
      }
      if (!stuck && !windowOpen) {
        // A failed run leaves the API down, so only a successful close earns
        // the boot grace before readiness counts.
        const newest = runs
          .filter((run) => run.concluded)
          .sort(
            (left, right) =>
              (Date.parse(right.concludedAt ?? "") || 0) -
              (Date.parse(left.concludedAt ?? "") || 0),
          )[0];
        const concluded = Date.parse(newest?.concludedAt ?? "");
        windowOpen =
          newest?.status !== "failure" &&
          Number.isFinite(concluded) &&
          now() - concluded < BOOT_GRACE_MS;
      }
    }

    // A docs-only tip inherits its ancestors' code, so its vacuous release
    // success proves nothing about them: walk up the commit chain (bounded)
    // to the newest ancestor whose release run carried code. That run must
    // have succeeded with its publish job successful; a cancelled/failed
    // code-carrying run, a newer pending re-dispatch at any level, a
    // vacuous success chain longer than the bound, or any lookup trouble
    // keeps the tip unsettled. A vacuous (docs-only) ancestor success
    // proves nothing by itself, so the walk continues past it.
    const ancestorReleaseOutcome = () => {
      let commit = tip;
      for (let depth = 1; depth <= MAX_ANCESTOR_DEPTH; depth += 1) {
        const ancestor = call("gh", [
          "api", `repos/{owner}/{repo}/commits/${commit}`, "--jq", ".parents[0].sha",
        ]).trim();
        if (!/^[a-f0-9]{40}$/.test(ancestor)) throw new Error(`unexpected ancestor commit at depth ${depth}`);
        const listed = JSON.parse(
          call("gh", [
            "run", "list",
            "--commit", ancestor,
            "--workflow", frontendWorkflow,
            "--limit", "5",
            "--json", "databaseId,conclusion,status",
          ]),
        );
        const index = listed.findIndex(
          (entry) => ["success", "failure", "cancelled"].includes(entry.conclusion),
        );
        const run = index >= 0 ? listed[index] : undefined;
        if (!run) return { ok: false, reason: `parent chain: no completed ancestor release run found at depth ${depth}` };
        const newerPending = listed
          .slice(0, index)
          .some((entry) => entry.status && entry.status !== "completed");
        if (newerPending) {
          return {
            ok: false,
            reason: `parent chain: ancestor release run ${run.databaseId} is superseded by a newer pending run`,
          };
        }
        let jobs;
        try {
          jobs = JSON.parse(
            call("gh", ["run", "view", String(run.databaseId), "--json", "jobs"]),
          ).jobs ?? [];
        } catch {
          return {
            ok: false,
            reason: `parent chain: ancestor release run ${run.databaseId} ${run.conclusion} and its job detail is unavailable`,
          };
        }
        const publishJob = jobs.find((job) => job.name?.startsWith("Publish image"));
        if (run.conclusion === "success") {
          if (publishJob?.conclusion === "success") return { ok: true };
          if (publishJob?.conclusion === "skipped") {
            commit = ancestor;
            continue;
          }
          return {
            ok: false,
            reason: `parent chain: ancestor release run ${run.databaseId} succeeded without a successful publish job (code outcome unknown)`,
          };
        }
        const carriedCode = jobs.some((job) => {
          if (job.name === "Code change guard" || job.name?.endsWith(" / Code change guard")) return false;
          return Boolean(job.conclusion) && job.conclusion !== "skipped";
        });
        if (carriedCode) {
          return {
            ok: false,
            reason: `parent chain: ancestor release run ${run.databaseId} ${run.conclusion} while carrying code`,
          };
        }
        return {
          ok: false,
          reason: `parent chain: ancestor release run ${run.databaseId} ${run.conclusion} with no downstream job outcome (code outcome unknown)`,
        };
      }
      return {
        ok: false,
        reason: `parent chain: no code-carrying successful ancestor release run within ${MAX_ANCESTOR_DEPTH} commits`,
      };
    };

    try {
      const listed = JSON.parse(
        call("gh", [
          "run", "list",
          "--commit", tip,
          "--workflow", frontendWorkflow,
          "--limit", "5",
          "--json", "databaseId,conclusion,status",
        ]),
      );
      confirmed.add("frontend");
      // Newest first. Only a real deploy outcome supersedes an earlier one; a
      // skipped or cancelled run proves nothing either way.
      const latestIndex = listed.findIndex(
        (entry) => entry.conclusion === "success" || entry.conclusion === "failure",
      );
      const latestRun = latestIndex >= 0 ? listed[latestIndex] : undefined;
      // A re-dispatch newer than the successful run supersedes it: while
      // that run is queued or in progress the tip has not settled.
      const newerPending = listed
        .slice(0, Math.max(0, latestIndex))
        .some((entry) => entry.status && entry.status !== "completed");
      if (latestRun?.conclusion === "success" && !newerPending && !latestNorthflank) {
        // The unified workflow succeeded for this tip. With no Northflank
        // run in either workflow, the commit needed none (frontend-only, or
        // documentation-only with a verified parent) and settles here. A
        // successful publish job proves the run carried code for this tip
        // (its tree includes the parent's), so no parent check is needed;
        // a skipped publish job is the vacuous docs-only win, which needs
        // the parent outcome above.
        let jobs = null;
        try {
          jobs = JSON.parse(
            call("gh", ["run", "view", String(latestRun.databaseId), "--json", "jobs"]),
          ).jobs ?? [];
        } catch (error) {
          blind.push(`frontend job detail: ${error.message}`);
        }
        const publishJob = jobs?.find((job) => job.name?.startsWith("Publish image"));
        if (publishJob?.conclusion === "success") {
          pipelineSettledWithoutNorthflank = true;
        } else if (publishJob?.conclusion === "skipped") {
          try {
            const outcome = ancestorReleaseOutcome();
            if (outcome.ok) {
              pipelineSettledWithoutNorthflank = true;
            } else {
              settlementNote = `release settlement not confirmed: ${outcome.reason}`;
            }
          } catch (error) {
            settlementNote = `release settlement not confirmed: parent release outcome unavailable (${error.message})`;
          }
        } else {
          settlementNote = "release settlement not confirmed: publish job outcome unavailable";
        }
      }
      if (latestRun?.conclusion === "failure") {
        let jobs = [];
        try {
          jobs = JSON.parse(
            call("gh", ["run", "view", String(latestRun.databaseId), "--json", "jobs"]),
          ).jobs ?? [];
        } catch (error) {
          blind.push(`frontend job detail: ${error.message}`);
        }
        const frontendJob = jobs.find(
          (job) => job.name === FRONTEND_JOB_NAME || job.name?.endsWith(` / ${FRONTEND_JOB_NAME}`),
        );
        if (frontendJob?.conclusion === "failure") {
          problems.push({
            area: "frontend",
            summary: "frontend deploy failed",
            detail: `run ${latestRun.databaseId} for main-${short}`,
          });
        } else if (!problems.some((problem) => problem.area === "release")) {
          // A Northflank failure is already reported above; anything else
          // that failed the workflow (publish, decision, request) must not
          // pass silently just because no Northflank run exists for it.
          const failedJobs = jobs
            .filter((job) => job.conclusion === "failure")
            .map((job) => job.name)
            .filter(Boolean);
          problems.push({
            area: "release",
            summary: `release workflow for main-${short} failed`,
            detail: `run ${latestRun.databaseId}` + (failedJobs.length > 0 ? `; failed jobs: ${failedJobs.join(", ")}` : ""),
          });
        }
      }
    } catch (error) {
      blind.push(`frontend runs: ${error.message}`);
    }

    if (releaseListsOk && !latestNorthflank && !pipelineSettledWithoutNorthflank) {
      // Short-lived by construction: the release pipeline either produces a
      // Northflank run for this tip or finishes successfully without one,
      // and either outcome replaces this note on the next check.
      notes.push(`no ${releaseWorkflow} or ${deployWorkflow} run for main-${short} yet`);
      if (settlementNote) notes.push(settlementNote);
    }
  }

  // Readiness only means something once the release window has closed.
  if (windowOpen) {
    notes.push("readiness not evaluated: the release window is open");
  } else {
    try {
      const body = await read(readinessUrl, { timeout: budget() });
      readinessBody = body;
      confirmed.add("readiness");
      if (body !== "ok") {
        problems.push({
          area: "readiness",
          summary: `readiness answered ${JSON.stringify(body)}`,
          detail: readinessUrl,
        });
      }
    } catch (error) {
      blind.push(`readiness: ${error.message}`);
    }
  }

  // The learner is checked only once the release window has closed, for the
  // same reason as readiness: inside the window the maintenance container
  // serves instead of the normal runtime, so neither the probe nor the boot
  // logs describe a learner that should be running. The probe is the current
  // evidence, because a boot log line can be days old when the container
  // stays up. The runtime logs are the fallback when exec cannot run and the
  // evidence for the report when the provider is down.
  if (windowOpen) {
    notes.push("learner not evaluated: the release window is open");
  } else if (readinessBody === "maintenance") {
    // Readiness already reports the maintenance container. Probing it for a
    // learner would only double the incident with a misleading [learner] one.
    notes.push("learner not evaluated: readiness answered maintenance");
  } else {
    let probe = null;
    let probeError = null;
    try {
      probe = parseLearnerProbe(
        call("northflank", [
          "exec", "service",
          "--project", project,
          "--service", apiService,
          "--quiet",
          "--shell-cmd", "sh -c",
          "--cmd", LEARNER_PROBE_COMMAND,
        ]),
      );
    } catch (error) {
      probeError = error;
    }

    if (probe?.state === "up") {
      confirmed.add("learner");
    } else if (probe?.state === "disabled") {
      confirmed.add("learner");
      learnerDisabled = true;
    } else {
      let runtimeLogs = null;
      let runtimeError = null;
      try {
        runtimeLogs = call("northflank", [
          "get", "service", "logs",
          "--project", project,
          "--service", apiService,
          "--quiet",
          "--textIncludes", "northflank runtime",
          "--duration", LEARNER_LOG_WINDOW_SECONDS,
          "--lineLimit", LEARNER_RUNTIME_LOG_LIMIT,
        ]);
      } catch (error) {
        runtimeError = error;
      }
      const verdict = runtimeLogs === null
        ? { state: "inconclusive", message: null }
        : learnerRuntimeVerdict(runtimeLogs);
      const down = probe?.state === "down" || verdict.state === "down";

      if (verdict.state === "maintenance") {
        // The newest boot serves maintenance and starts no learner, whatever
        // the probe found in that container. Reporting it as a learner
        // failure would double the maintenance incident with noise.
        notes.push(
          "learner not evaluated: the newest runtime boot is the maintenance container",
        );
      } else if (!down && verdict.state === "up") {
        confirmed.add("learner");
        notes.push(
          "learner exec probe unavailable; the newest runtime boot log shows the provider started",
        );
      } else if (down) {
        confirmed.add("learner");
        let errorMessages = [];
        let errorLogError = null;
        try {
          errorMessages = learnerErrorMessages(
            call("northflank", [
              "get", "service", "logs",
              "--project", project,
              "--service", apiService,
              "--quiet",
              "--regexIncludes", LEARNER_ERROR_LOG_REGEX,
              "--duration", LEARNER_LOG_WINDOW_SECONDS,
              "--lineLimit", LEARNER_ERROR_LOG_LIMIT,
            ]),
          );
        } catch (error) {
          errorLogError = error;
        }
        const detail = [];
        if (probe?.state === "down") {
          detail.push(
            `health probe on 127.0.0.1:8766 failed${probe.exit === undefined ? "" : ` (exit ${probe.exit})`}`,
          );
        }
        if (verdict.state === "down") {
          detail.push(`latest runtime log: northflank runtime: ${clipLogMessage(verdict.message)}`);
        } else if (runtimeError) {
          detail.push(`runtime logs unavailable: ${runtimeError.message}`);
        } else if (verdict.state === "up") {
          detail.push(`latest boot log: northflank runtime: ${clipLogMessage(verdict.message)}`);
        } else if (runtimeLogs !== null) {
          detail.push("no ML provider exit line in the runtime logs");
        }
        if (errorMessages.length > 0) {
          detail.push(`last provider error: ${errorMessages.join(" | ")}`);
        } else if (errorLogError) {
          detail.push(`provider error logs unavailable: ${errorLogError.message}`);
        }
        detail.push(
          "if the error is incompatible learner state, follow the install runbook in docs/categories.md",
        );
        problems.push({
          area: "learner",
          summary: probe?.state === "down"
            ? "ML learner provider is not answering on 127.0.0.1:8766"
            : "ML learner provider exited after boot",
          detail: detail.join("; "),
        });
      } else {
        const probeProblem = probeError
          ? `exec probe unavailable: ${probeError.message}`
          : `exec health probe inconclusive${probe?.exit === undefined ? "" : ` (exit ${probe.exit})`}`;
        const logsProblem = runtimeError
          ? `runtime logs unavailable: ${runtimeError.message}`
          : "no learner boot line in the runtime logs";
        blind.push(`learner: ${probeProblem}; ${logsProblem}`);
      }
    }
  }

  return { tip, problems, notes, blind, confirmed: confirmed.size, learnerDisabled };
}

export function needsAgent({ problems, blind, confirmed }) {
  if (problems.length > 0) return true;
  return blind.length > 0 && confirmed === 0;
}

export function report(result) {
  const { tip, problems, notes, blind, learnerDisabled } = result;
  const verdict = needsAgent(result) ? "DEPLOYMENT INCIDENT" : "DEPLOYMENT HEALTHY";
  // The disabled suffix rides on the verdict line, not in Notes: the
  // release-session watcher stays unsettled while any Notes section exists,
  // and a deliberate ML_DISABLE=1 must be allowed to settle.
  const lines = [
    `${verdict}${tip ? ` at ${tip}` : ""}${learnerDisabled ? " (learner disabled by ML_DISABLE=1; deterministic-only operation)" : ""}`,
  ];
  if (problems.length > 0) {
    lines.push("", "Problems:");
    for (const problem of problems) lines.push(`- [${problem.area}] ${problem.summary}`, `  ${problem.detail}`);
  }
  if (notes.length > 0) {
    lines.push("", "Notes:");
    for (const note of notes) lines.push(`- ${note}`);
  }
  if (blind.length > 0) {
    lines.push("", "Checks that could not run:");
    for (const entry of blind) lines.push(`- ${entry}`);
  }
  if (problems.length === 0 && blind.length === 0) lines.push("", "Healthy.");
  return lines.join("\n");
}

const main = async () => {
  const result = await assess();
  process.stdout.write(`${report(result)}\n`);
  process.exitCode = needsAgent(result) ? 0 : 1;
};

if (process.argv[1] && import.meta.url === pathToFileURL(process.argv[1]).href) {
  await main();
}
