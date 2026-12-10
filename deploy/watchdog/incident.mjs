#!/usr/bin/env node
// Report a deployment incident for the net-worth-estimator release pipeline.
//
// Exit 0 when the deployment needs an agent, 1 when healthy. The inverted
// convention is deliberate: a caller treats exit 0 as "wake someone".
// Everything that prevents a check from running is reported so a broken
// watchdog wakes an agent instead of failing silently.
//
// An incident is one of:
//   - the Northflank release for the current main tip failed
//   - a Northflank release is still open past the stuck threshold
//   - the frontend deploy for the current main tip failed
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
const DEFAULT_FRONTEND_WORKFLOW = "vercel-release.yml";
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
  : "";

const failedStep = (run) => {
  for (const step of run?.spec?.spec?.steps ?? []) {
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

  try {
    const refs = call("git", ["ls-remote", "origin", MAIN_REF]);
    tip = refs.trim().split(/\s+/)[0];
    if (!/^[a-f0-9]{40}$/.test(tip ?? "")) throw new Error(`unexpected main ref: ${refs.trim()}`);
    short = tip.slice(0, 12);
  } catch (error) {
    blind.push(`main tip: ${error.message}`);
  }

  if (tip) {
    try {
      const listed = JSON.parse(
        call("northflank", [
          "list", "workflow-runs",
          "--project", project,
          "--workflow", releaseWorkflow,
          "--output", "json",
        ]),
      );
      confirmed.add("release");
      const runs = listed.runs ?? [];
      const latest = runs.find((entry) => entry.name === `main-${short}`);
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
          detail: `run ${stuck.id} started ${stuck.startedAt ?? stuck.createdAt ?? "at an unknown time"} and is still ${stuck.status}`,
        });
      } else if (open.length > 0) {
        windowOpen = true;
        const active = open.find((run) => run === latest) ?? open[0];
        notes.push(
          `${releaseWorkflow} ${active.name} is still running (${active.status})` +
            (active === latest ? "" : "; its window holds readiness"),
        );
      }
      if (!latest) {
        notes.push(`no ${releaseWorkflow} run for main-${short} yet`);
      } else if (latest.concluded && latest.status === "failure") {
        let detail = "";
        try {
          const inspected = JSON.parse(
            call("northflank", [
              "get", "workflow-run",
              "--project", project,
              "--workflow", releaseWorkflow,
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
          detail: `run ${latest.id} concluded ${latest.concludedAt}${detail}`,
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
    } catch (error) {
      blind.push(`release runs: ${error.message}`);
    }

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
      const latest = listed.find(
        (entry) => entry.conclusion === "success" || entry.conclusion === "failure",
      );
      if (latest?.conclusion === "failure") {
        problems.push({
          area: "frontend",
          summary: "frontend deploy failed",
          detail: `run ${latest.databaseId} for main-${short}`,
        });
      }
    } catch (error) {
      blind.push(`frontend runs: ${error.message}`);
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
