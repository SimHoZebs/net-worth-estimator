import assert from "node:assert/strict";
import test from "node:test";

import { assess, needsAgent, report } from "./incident.mjs";

const TIP = "987e006855014eee50ae9e3424a26d530104d5e5";
const PARENT = "8".repeat(40);
const SHORT = TIP.slice(0, 12);

// Older than the boot grace, so readiness counts as evidence.
const CONCLUDED = "2026-11-10T22:53:38.180Z";
const AFTER_GRACE = Date.parse(CONCLUDED) + 10 * 60 * 1000;

const releaseRun = (overrides = {}) => ({
  id: "run-1",
  name: `main-${SHORT}`,
  status: "success",
  concluded: true,
  startedAt: CONCLUDED,
  concludedAt: CONCLUDED,
  ...overrides,
});

const failedDetail = {
  spec: { spec: { steps: [
    { ref: "identity-backup", response: { status: "success" } },
    { ref: "migrate", response: { status: "failure", error: { code: 404, message: "No running container found" } } },
    { ref: "await-migration", response: {} },
    { ref: "start-api", response: {} },
  ] } },
};

const awaitFailedDetail = {
  spec: { spec: { steps: [
    { ref: "migrate", response: { status: "success" } },
    { ref: "await-migration", response: { status: "failure", error: { message: "migration failed with exit 3" } } },
    { ref: "start-api", response: {} },
  ] } },
};

const healthyLearnerProbe = `{"ok": true}learner_probe_exit=0`;
const downLearnerProbe = "learner_probe_exit=1";

const healthyLearnerLogs = [
  "2026-12-10T18:13:31.407Z nwe-api-7df964878f-244sm -- 2026-12-10T18:13:30.290111266Z stdout F northflank runtime: installed learner seed from /app/ml/seed.sqlite3",
].join("\n");

const downLearnerLogs = [
  "2026-12-10T18:10:04.105Z nwe-api-7974c894c5-gmq89 -- 2026-12-10T18:10:04.102795267Z stdout F northflank runtime: ML provider exited with status 1; API continues",
  "2026-12-10T18:09:56.516Z nwe-api-7974c894c5-gmq89 -- 2026-12-10T18:09:56.299443171Z stdout F northflank runtime: live learner has recorded feedback; keeping it",
].join("\n");

const incompatibleLearnerErrors = [
  "2026-12-10T18:10:04.105Z nwe-api-7974c894c5-gmq89 -- 2026-12-10T18:10:03.800519702Z stderr F ValueError: incompatible learner state (expected buckets=32768 format=v3); configure a fresh ML_MODEL_PATH database before startup and archive the old DB; no runtime migration or silent reset is performed",
  "2026-12-10T18:10:04.039Z nwe-api-7974c894c5-gmq89 -- 2026-12-10T18:10:03.79979409Z stderr F Traceback (most recent call last):",
].join("\n");

// Newest first: the recovered boot's seed line sits above the older exit.
const recoveredLearnerLogs = [
  "2026-12-10T19:00:00.000Z nwe-api-new -- 2026-12-10T19:00:00.000Z stdout F northflank runtime: installed learner seed from /app/ml/seed.sqlite3",
  "2026-12-10T18:10:04.105Z nwe-api-old -- 2026-12-10T18:10:04.102795267Z stdout F northflank runtime: ML provider exited with status 1; API continues",
  "2026-12-10T18:09:56.516Z nwe-api-old -- 2026-12-10T18:09:56.299443171Z stdout F northflank runtime: live learner has recorded feedback; keeping it",
].join("\n");

const maintenanceLearnerLogs = [
  "2026-12-10T19:05:00.000Z nwe-api-maint -- 2026-12-10T19:05:00.000Z stdout F northflank runtime: maintenance marker present; serving maintenance",
  "2026-12-10T18:10:04.105Z nwe-api-old -- 2026-12-10T18:10:04.102795267Z stdout F northflank runtime: ML provider exited with status 1; API continues",
  "2026-12-10T18:09:56.516Z nwe-api-old -- 2026-12-10T18:09:56.299443171Z stdout F northflank runtime: live learner has recorded feedback; keeping it",
].join("\n");

// Newest first: exception line, frame line, then the traceback header.
const runtimeLearnerErrors = [
  '2026-12-10T19:10:04.105Z nwe-api-pod -- 2026-12-10T19:10:04.100000000Z stderr F RuntimeError: learner store unavailable',
  '2026-12-10T19:10:04.105Z nwe-api-pod -- 2026-12-10T19:10:04.090000000Z stderr F   File "/app/ml/model.py", line 288, in __init__',
  "2026-12-10T19:10:04.105Z nwe-api-pod -- 2026-12-10T19:10:04.080000000Z stderr F Traceback (most recent call last):",
].join("\n");

const fakeRun = ({
  runs = [],
  deployRuns = [],
  detail = failedDetail,
  frontend = [],
  parentFrontend = [],
  grandparentFrontend = [],
  grandparentJobs = null,
  grandparentSha = "7".repeat(40),
  extraAncestors = {},
  commitParents = {},
  releaseJobs = null,
  parentJobs = null,
  parentSha = PARENT,
  learnerProbe = healthyLearnerProbe,
  learnerProbeError = null,
  learnerLogs = healthyLearnerLogs,
  learnerLogsError = null,
  learnerErrors = incompatibleLearnerErrors,
  learnerErrorsError = null,
} = {}) => (command, args) => {
  if (command === "git") return `${TIP}\trefs/heads/main\n`;
  if (command === "northflank" && args[0] === "list") {
    const workflowAt = args.indexOf("--workflow");
    return JSON.stringify({ runs: args[workflowAt + 1] === "waypoint-deploy" ? deployRuns : runs });
  }
  if (command === "northflank" && args[0] === "exec") {
    if (learnerProbeError) throw learnerProbeError;
    return learnerProbe;
  }
  if (command === "northflank" && args[0] === "get" && args[1] === "service") {
    if (args.includes("--regexIncludes")) {
      if (learnerErrorsError) throw learnerErrorsError;
      return learnerErrors;
    }
    if (learnerLogsError) throw learnerLogsError;
    return learnerLogs;
  }
  if (command === "northflank" && args[0] === "get") return JSON.stringify(detail);
  if (command === "gh" && args[0] === "api") {
    const queried = args[1].split("/commits/").at(-1);
    const parent = commitParents[queried] ?? (queried === parentSha ? grandparentSha : parentSha);
    return `${parent}\n`;
  }
  if (command === "gh" && args[1] === "view") {
    const extraJobs = Object.values(extraAncestors)
      .flatMap((ancestor) => Object.entries(ancestor.jobsByRun ?? {}))
      .find(([runId]) => runId === args[2])?.[1];
    const inGrandparent = grandparentFrontend.some((candidate) => String(candidate.databaseId) === args[2]);
    const inParent = parentFrontend.some((candidate) => String(candidate.databaseId) === args[2]);
    const entry = [...frontend, ...parentFrontend, ...grandparentFrontend].find((candidate) => String(candidate.databaseId) === args[2]);
    const fallback = [
      { name: "Publish image (backend)", conclusion: entry?.conclusion === "failure" ? "success" : entry?.conclusion ?? "success" },
      { name: "Deploy frontend to Vercel", conclusion: entry?.conclusion ?? "success" },
    ];
    const jobs = extraJobs ?? (inGrandparent ? grandparentJobs ?? fallback : inParent ? parentJobs ?? fallback : releaseJobs ?? fallback);
    return JSON.stringify({ jobs });
  }
  if (command === "gh") {
    const commitAt = args.indexOf("--commit");
    const commit = args[commitAt + 1];
    const runsForCommit = commit === TIP ? frontend
      : extraAncestors[commit]?.runs ?? (commit === parentSha ? parentFrontend
      : commit === grandparentSha ? grandparentFrontend
      : []);
    return JSON.stringify(runsForCommit);
  }
  throw new Error(`unexpected command: ${command} ${args.join(" ")}`);
};

const healthyRead = async () => "ok";

test("a green release with ok readiness is not an incident", async () => {
  const result = await assess({
    run: fakeRun({ runs: [releaseRun()] }),
    read: healthyRead,
    now: () => AFTER_GRACE,
  });
  assert.equal(result.problems.length, 0);
  assert.equal(result.blind.length, 0);
  assert.equal(needsAgent(result), false);
  assert.match(report(result), /Healthy\./);
  assert.match(report(result), /DEPLOYMENT HEALTHY/);
});

test("a failed release reports the failing step and its error", async () => {
  const result = await assess({
    run: fakeRun({ runs: [releaseRun({ status: "failure" })] }),
    read: healthyRead,
    now: () => AFTER_GRACE,
  });
  assert.equal(result.problems.length, 1);
  assert.equal(result.problems[0].area, "release");
  assert.match(result.problems[0].detail, /step migrate reported failure \(dispatch did not hand off\): No running container found/);
  assert.equal(needsAgent(result), true);
  assert.match(report(result), /DEPLOYMENT INCIDENT/);
});

test("a wait-step failure names the failed migration", async () => {
  const waitFailed = {
    spec: { spec: { steps: [
      { ref: "prepare-migration", response: { status: "success" } },
      { ref: "migrate", response: { status: "success" } },
      { ref: "wait-migration-3", response: { status: "failure", error: { message: "migration failed with exit 3" } } },
      { ref: "await-migration", response: {} },
      { ref: "start-api", response: {} },
    ] } },
  };
  const result = await assess({
    run: fakeRun({ runs: [releaseRun({ status: "failure" })], detail: waitFailed }),
    read: healthyRead,
    now: () => AFTER_GRACE,
  });
  assert.equal(result.problems.length, 1);
  assert.match(result.problems[0].detail, /step wait-migration-3 reported failure \(migration failed\): migration failed with exit 3/);
  assert.equal(needsAgent(result), true);
});

test("an await-migration failure names the budget verdict", async () => {
  const result = await assess({
    run: fakeRun({ runs: [releaseRun({ status: "failure" })], detail: awaitFailedDetail }),
    read: healthyRead,
    now: () => AFTER_GRACE,
  });
  assert.equal(result.problems.length, 1);
  assert.match(result.problems[0].detail, /step await-migration reported failure \(failed or did not finish within the budget\): migration failed with exit 3/);
  assert.equal(needsAgent(result), true);
});

test("a prepare-migration failure names the stuck migration or reset problem", async () => {
  const prepareFailed = {
    spec: { spec: { steps: [
      { ref: "prepare-migration", response: { status: "failure", error: { message: "migration already running as pid 42" } } },
      { ref: "migrate", response: {} },
      { ref: "await-migration", response: {} },
      { ref: "start-api", response: {} },
    ] } },
  };
  const result = await assess({
    run: fakeRun({ runs: [releaseRun({ status: "failure" })], detail: prepareFailed }),
    read: healthyRead,
    now: () => AFTER_GRACE,
  });
  assert.equal(result.problems.length, 1);
  assert.match(result.problems[0].detail, /step prepare-migration reported failure \(a migration is still running or status could not be reset\): migration already running as pid 42/);
  assert.equal(needsAgent(result), true);
});

test("a release for an older commit is ignored, because a newer tip supersedes it", async () => {
  const stale = releaseRun({ name: "main-199fb167a6d4", status: "failure" });
  const result = await assess({
    run: fakeRun({ runs: [stale] }),
    read: healthyRead,
    now: () => AFTER_GRACE,
  });
  assert.equal(result.problems.length, 0);
  assert.match(result.notes.join("\n"), new RegExp(`no waypoint-release or waypoint-deploy run for main-${SHORT} yet`));
  assert.equal(needsAgent(result), false);
});

test("readiness is not evidence while an earlier tip's release is still in flight", async () => {
  const prior = releaseRun({
    name: "main-199fb167a6d4",
    status: "async_wait",
    concluded: false,
    concludedAt: null,
    startedAt: "2026-11-11T02:35:00.000Z",
    createdAt: "2026-11-11T02:34:58.000Z",
  });
  const result = await assess({
    run: fakeRun({ runs: [prior] }),
    read: async () => "maintenance",
    now: () => Date.parse(prior.startedAt) + 2 * 60 * 1000,
  });
  assert.equal(result.problems.length, 0);
  assert.match(result.notes.join("\n"), new RegExp(`no waypoint-release or waypoint-deploy run for main-${SHORT} yet`));
  assert.match(result.notes.join("\n"), /release window is open/);
  assert.equal(needsAgent(result), false);
});

test("readiness waits for the boot grace of an earlier tip's release", async () => {
  const prior = releaseRun({
    name: "main-199fb167a6d4",
    concludedAt: "2026-11-11T02:30:53.587Z",
  });
  const result = await assess({
    run: fakeRun({ runs: [prior] }),
    read: async () => "no healthy upstream",
    now: () => Date.parse(prior.concludedAt) + 30_000,
  });
  assert.equal(result.problems.length, 0);
  assert.match(result.notes.join("\n"), /release window is open/);
  assert.equal(needsAgent(result), false);
});

test("an earlier tip's release past the stuck threshold is still an incident", async () => {
  const prior = releaseRun({
    name: "main-199fb167a6d4",
    status: "waiting",
    concluded: false,
    concludedAt: null,
  });
  const result = await assess({
    run: fakeRun({ runs: [prior] }),
    read: async () => "maintenance",
    now: () => Date.parse(CONCLUDED) + 45 * 60 * 1000,
  });
  assert.equal(result.problems.length, 2);
  assert.match(result.problems[0].summary, /main-199fb167a6d4 never concluded/);
  assert.equal(result.problems[1].area, "readiness");
  assert.equal(needsAgent(result), true);
});

test("an older stuck release is reported even when a younger run is queued", async () => {
  const stuck = releaseRun({
    id: "run-old",
    name: "main-199fb167a6d4",
    status: "waiting",
    concluded: false,
    concludedAt: null,
    startedAt: "2026-11-11T01:00:00.000Z",
    createdAt: "2026-11-11T01:00:00.000Z",
  });
  const queued = releaseRun({
    id: "run-new",
    status: "waiting",
    concluded: false,
    concludedAt: null,
    startedAt: "2026-11-11T02:59:00.000Z",
    createdAt: "2026-11-11T02:59:00.000Z",
  });
  const result = await assess({
    run: fakeRun({ runs: [queued, stuck] }),
    read: async () => "maintenance",
    now: () => Date.parse("2026-11-11T03:00:00.000Z"),
  });
  assert.equal(result.problems[0].area, "release");
  assert.match(result.problems[0].summary, /main-199fb167a6d4 never concluded/);
  assert.equal(result.problems[1].area, "readiness");
  assert.equal(needsAgent(result), true);
});

test("a failed earlier release does not get the boot grace", async () => {
  const prior = releaseRun({ name: "main-199fb167a6d4", status: "failure" });
  const result = await assess({
    run: fakeRun({ runs: [prior] }),
    read: async () => "maintenance",
    now: () => Date.parse(prior.concludedAt) + 30_000,
  });
  assert.equal(result.problems.length, 1);
  assert.equal(result.problems[0].area, "readiness");
  assert.equal(needsAgent(result), true);
});

test("readiness counts after an earlier tip's release closes past the grace", async () => {
  const prior = releaseRun({ name: "main-199fb167a6d4" });
  const result = await assess({
    run: fakeRun({ runs: [prior] }),
    read: async () => "maintenance",
    now: () => Date.parse(prior.concludedAt) + 10 * 60 * 1000,
  });
  assert.equal(result.problems.length, 1);
  assert.equal(result.problems[0].area, "readiness");
  assert.equal(needsAgent(result), true);
});

test("a concluded run without start timestamps does not hide the boot grace", async () => {
  const recent = releaseRun({
    id: "run-recent",
    name: "main-199fb167a6d4",
    concludedAt: "2026-11-11T02:30:53.587Z",
  });
  const undated = releaseRun({
    id: "run-undated",
    name: "main-199fb167a6d5",
    startedAt: null,
    createdAt: null,
    concludedAt: "2026-11-11T01:00:00.000Z",
  });
  const result = await assess({
    run: fakeRun({ runs: [undated, recent] }),
    read: async () => "maintenance",
    now: () => Date.parse(recent.concludedAt) + 30_000,
  });
  assert.equal(result.problems.length, 0);
  assert.match(result.notes.join("\n"), /release window is open/);
  assert.equal(needsAgent(result), false);
});

test("the boot grace follows the most recently concluded run", async () => {
  const older = releaseRun({
    id: "run-older",
    name: "main-199fb167a6d4",
    concludedAt: "2026-11-11T01:00:00.000Z",
  });
  const newer = releaseRun({
    id: "run-newer",
    name: "main-199fb167a6d5",
    concludedAt: "2026-11-11T02:30:53.587Z",
  });
  const result = await assess({
    run: fakeRun({ runs: [older, newer] }),
    read: async () => "maintenance",
    now: () => Date.parse(newer.concludedAt) + 30_000,
  });
  assert.equal(result.problems.length, 0);
  assert.match(result.notes.join("\n"), /release window is open/);
  assert.equal(needsAgent(result), false);
});

test("readiness answering maintenance after the window closes is an incident", async () => {
  const result = await assess({
    run: fakeRun({ runs: [releaseRun()] }),
    read: async () => "maintenance",
    now: () => AFTER_GRACE,
  });
  assert.equal(result.problems.length, 1);
  assert.equal(result.problems[0].area, "readiness");
  assert.match(result.problems[0].summary, /maintenance/);
  assert.equal(needsAgent(result), true);
});

test("readiness is not evidence while the release window is open", async () => {
  const result = await assess({
    run: fakeRun({ runs: [releaseRun({ status: "async_wait", concluded: false, concludedAt: null })] }),
    read: async () => "no healthy upstream",
    now: () => AFTER_GRACE,
  });
  assert.equal(result.problems.length, 0);
  assert.match(result.notes.join("\n"), /still running/);
  assert.match(result.notes.join("\n"), /release window is open/);
  assert.equal(needsAgent(result), false);
});

test("readiness is not evidence during the boot grace after a release closes", async () => {
  const concludedAt = "2026-11-11T02:30:53.587Z";
  const result = await assess({
    run: fakeRun({ runs: [releaseRun({ concludedAt })] }),
    read: async () => "no healthy upstream",
    now: () => Date.parse(concludedAt) + 30_000,
  });
  assert.equal(result.problems.length, 0);
  assert.match(result.notes.join("\n"), /release window is open/);
  assert.equal(needsAgent(result), false);
});

test("a release that never concludes becomes an incident past the stuck threshold", async () => {
  const result = await assess({
    run: fakeRun({ runs: [releaseRun({ status: "waiting", concluded: false, concludedAt: null })] }),
    read: async () => "maintenance",
    now: () => Date.parse(CONCLUDED) + 45 * 60 * 1000,
  });
  assert.equal(result.problems.length, 2);
  assert.equal(result.problems[0].area, "release");
  assert.match(result.problems[0].summary, /never concluded/);
  assert.equal(result.problems[1].area, "readiness");
  assert.equal(needsAgent(result), true);
});

test("an in-flight release with no timestamp is not reported as stuck", async () => {
  const result = await assess({
    run: fakeRun({ runs: [releaseRun({ status: "waiting", concluded: false, concludedAt: null, startedAt: null })] }),
    read: async () => "maintenance",
    now: () => Date.parse(CONCLUDED) + 365 * 24 * 60 * 60 * 1000,
  });
  assert.equal(result.problems.length, 0);
  assert.match(result.notes.join("\n"), /still running/);
  assert.equal(needsAgent(result), false);
});

test("a failed frontend deploy is an incident", async () => {
  const result = await assess({
    run: fakeRun({ runs: [releaseRun()], frontend: [{ databaseId: 42, conclusion: "failure", status: "completed" }] }),
    read: healthyRead,
    now: () => AFTER_GRACE,
  });
  assert.equal(result.problems.length, 1);
  assert.equal(result.problems[0].area, "frontend");
  assert.match(result.problems[0].detail, /run 42/);
  assert.equal(needsAgent(result), true);
});

test("a frontend rerun supersedes an earlier failure for the same tip", async () => {
  const result = await assess({
    run: fakeRun({
      runs: [releaseRun()],
      frontend: [
        { databaseId: 43, conclusion: "success", status: "completed" },
        { databaseId: 42, conclusion: "failure", status: "completed" },
      ],
    }),
    read: healthyRead,
    now: () => AFTER_GRACE,
  });
  assert.equal(result.problems.length, 0);
  assert.equal(needsAgent(result), false);
});

test("a skipped rerun does not hide an earlier frontend failure", async () => {
  const result = await assess({
    run: fakeRun({
      runs: [releaseRun()],
      frontend: [
        { databaseId: 44, conclusion: "skipped", status: "completed" },
        { databaseId: 42, conclusion: "failure", status: "completed" },
      ],
    }),
    read: healthyRead,
    now: () => AFTER_GRACE,
  });
  assert.equal(result.problems.length, 1);
  assert.equal(result.problems[0].area, "frontend");
  assert.match(result.problems[0].detail, /run 42/);
  assert.equal(needsAgent(result), true);
});

test("a frontend-only commit settles with no Northflank run in either workflow", async () => {
  const result = await assess({
    run: fakeRun({
      runs: [],
      deployRuns: [],
      frontend: [{ databaseId: 7, conclusion: "success", status: "completed" }],
    }),
    read: healthyRead,
    now: () => AFTER_GRACE,
  });
  assert.equal(result.problems.length, 0);
  assert.equal(result.blind.length, 0);
  assert.doesNotMatch(result.notes.join("\n"), /no .* run for/);
  // The release-session watcher settles only with no Notes section, so a
  // legitimate frontend-only release must leave none behind.
  assert.doesNotMatch(report(result), /^Notes:$/m);
  assert.equal(needsAgent(result), false);
});

test("a successful release run does not settle while a newer run for the tip is in progress", async () => {
  const result = await assess({
    run: fakeRun({
      runs: [],
      deployRuns: [],
      frontend: [
        { databaseId: 8, conclusion: null, status: "in_progress" },
        { databaseId: 7, conclusion: "success", status: "completed" },
      ],
    }),
    read: healthyRead,
    now: () => AFTER_GRACE,
  });
  assert.equal(result.problems.length, 0);
  assert.match(result.notes.join("\n"), new RegExp(`no waypoint-release or waypoint-deploy run for main-${SHORT} yet`));
  assert.match(report(result), /^Notes:$/m);
  assert.equal(needsAgent(result), false);
});

const docsOnlyJobs = [
  { name: "Code change guard", conclusion: "success" },
  { name: "Publish image (backend)", conclusion: "skipped" },
  { name: "Deploy frontend to Vercel", conclusion: "skipped" },
];

test("a docs-only tip after a cancelled code parent does not settle silently", async () => {
  const result = await assess({
    run: fakeRun({
      runs: [],
      deployRuns: [],
      frontend: [{ databaseId: 11, conclusion: "success", status: "completed" }],
      releaseJobs: docsOnlyJobs,
      parentFrontend: [{ databaseId: 10, conclusion: "cancelled", status: "completed" }],
      parentJobs: [
        { name: "Code change guard", conclusion: "success" },
        { name: "Publish image (auth)", conclusion: "cancelled" },
        { name: "Deploy frontend to Vercel", conclusion: "skipped" },
      ],
    }),
    read: healthyRead,
    now: () => AFTER_GRACE,
  });
  assert.equal(result.problems.length, 0);
  assert.match(result.notes.join("\n"), /parent/);
  assert.match(result.notes.join("\n"), /cancelled/);
  assert.match(report(result), /^Notes:$/m);
  assert.equal(needsAgent(result), false);
});

test("a docs-only tip after a successful parent release settles", async () => {
  const result = await assess({
    run: fakeRun({
      runs: [],
      deployRuns: [],
      frontend: [{ databaseId: 11, conclusion: "success", status: "completed" }],
      releaseJobs: docsOnlyJobs,
      parentFrontend: [{ databaseId: 10, conclusion: "success", status: "completed" }],
    }),
    read: healthyRead,
    now: () => AFTER_GRACE,
  });
  assert.equal(result.problems.length, 0);
  assert.equal(result.blind.length, 0);
  assert.doesNotMatch(result.notes.join("\n"), /parent/);
  assert.doesNotMatch(report(result), /^Notes:$/m);
  assert.equal(needsAgent(result), false);
});

test("cancelled code, then docs, then docs: the grandparent outcome keeps the tip unsettled", async () => {
  // B (grandparent) carried code and was cancelled; D1 (parent) is a docs
  // commit whose vacuous success must not settle D2 (the tip).
  const result = await assess({
    run: fakeRun({
      runs: [],
      deployRuns: [],
      frontend: [{ databaseId: 31, conclusion: "success", status: "completed" }],
      releaseJobs: docsOnlyJobs,
      parentFrontend: [{ databaseId: 21, conclusion: "success", status: "completed" }],
      parentJobs: docsOnlyJobs,
      grandparentFrontend: [{ databaseId: 20, conclusion: "cancelled", status: "completed" }],
      grandparentJobs: [
        { name: "Code change guard", conclusion: "success" },
        { name: "Publish image (auth)", conclusion: "cancelled" },
        { name: "Deploy frontend to Vercel", conclusion: "skipped" },
      ],
    }),
    read: healthyRead,
    now: () => AFTER_GRACE,
  });
  assert.equal(result.problems.length, 0);
  assert.match(result.notes.join("\n"), /parent/);
  assert.match(result.notes.join("\n"), /cancelled while carrying code/);
  assert.match(report(result), /^Notes:$/m);
  assert.equal(needsAgent(result), false);
});

test("a docs-only tip does not settle while a newer parent run is pending", async () => {
  const result = await assess({
    run: fakeRun({
      runs: [],
      deployRuns: [],
      frontend: [{ databaseId: 31, conclusion: "success", status: "completed" }],
      releaseJobs: docsOnlyJobs,
      parentFrontend: [
        { databaseId: 22, conclusion: null, status: "in_progress" },
        { databaseId: 21, conclusion: "success", status: "completed" },
      ],
      parentJobs: [
        { name: "Publish image (backend)", conclusion: "success" },
        { name: "Deploy frontend to Vercel", conclusion: "success" },
      ],
    }),
    read: healthyRead,
    now: () => AFTER_GRACE,
  });
  assert.equal(result.problems.length, 0);
  assert.match(result.notes.join("\n"), /pending/);
  assert.match(report(result), /^Notes:$/m);
  assert.equal(needsAgent(result), false);
});

test("a docs-only tip does not settle through more than ten vacuous ancestors", async () => {
  const chainShas = ["2", "3", "4", "5", "6", "7", "9", "a", "b", "c"].map((char) => char.repeat(40));
  const commitParents = { [TIP]: chainShas[0] };
  const extraAncestors = {};
  chainShas.forEach((sha, index) => {
    const runId = String(100 + index);
    commitParents[sha] = chainShas[index + 1] ?? "1".repeat(40);
    extraAncestors[sha] = {
      runs: [{ databaseId: Number(runId), conclusion: "success", status: "completed" }],
      jobsByRun: { [runId]: docsOnlyJobs },
    };
  });
  const result = await assess({
    run: fakeRun({
      runs: [],
      deployRuns: [],
      frontend: [{ databaseId: 31, conclusion: "success", status: "completed" }],
      releaseJobs: docsOnlyJobs,
      extraAncestors,
      commitParents,
    }),
    read: healthyRead,
    now: () => AFTER_GRACE,
  });
  assert.equal(result.problems.length, 0);
  assert.match(result.notes.join("\n"), /within 10/);
  assert.match(report(result), /^Notes:$/m);
  assert.equal(needsAgent(result), false);
});

test("a missing Northflank run is only a short-lived note while the pipeline has not settled", async () => {
  const result = await assess({
    run: fakeRun({ runs: [], deployRuns: [] }),
    read: healthyRead,
    now: () => AFTER_GRACE,
  });
  assert.equal(result.problems.length, 0);
  assert.match(result.notes.join("\n"), new RegExp(`no waypoint-release or waypoint-deploy run for main-${SHORT} yet`));
  assert.equal(needsAgent(result), false);
});

test("a failed waypoint-deploy run is reported with its failing step", async () => {
  const deployFailed = {
    spec: { spec: { steps: [
      { ref: "refuse-maintenance-marker", response: { status: "success" } },
      { ref: "deploy-api-image", response: { status: "failure", error: { message: "image pull failed" } } },
    ] } },
  };
  const result = await assess({
    run: fakeRun({ deployRuns: [releaseRun({ status: "failure" })], detail: deployFailed }),
    read: healthyRead,
    now: () => AFTER_GRACE,
  });
  assert.equal(result.problems.length, 1);
  assert.equal(result.problems[0].area, "release");
  assert.match(result.problems[0].detail, /waypoint-deploy/);
  assert.match(result.problems[0].detail, /step deploy-api-image reported failure \(API image did not deploy\): image pull failed/);
  assert.equal(needsAgent(result), true);
});

test("a newer successful deploy supersedes an older failed full release for the tip", async () => {
  const result = await assess({
    run: fakeRun({
      runs: [releaseRun({ id: "full-old", status: "failure", createdAt: "2026-11-10T22:00:00.000Z" })],
      deployRuns: [releaseRun({ id: "deploy-new", createdAt: "2026-11-10T23:00:00.000Z" })],
    }),
    read: healthyRead,
    now: () => AFTER_GRACE,
  });
  assert.equal(result.problems.length, 0);
  assert.equal(needsAgent(result), false);
});

test("a release workflow failure before any Northflank run is an incident naming the failed job", async () => {
  const result = await assess({
    run: fakeRun({
      runs: [],
      deployRuns: [],
      frontend: [{ databaseId: 9, conclusion: "failure", status: "completed" }],
      releaseJobs: [{ name: "Publish image (auth)", conclusion: "failure" }],
    }),
    read: healthyRead,
    now: () => AFTER_GRACE,
  });
  assert.equal(result.problems.length, 1);
  assert.equal(result.problems[0].area, "release");
  assert.match(result.problems[0].summary, /release workflow/);
  assert.match(result.problems[0].detail, /run 9; failed jobs: Publish image \(auth\)/);
  assert.equal(needsAgent(result), true);
});

test("a broken watchdog wakes an agent instead of failing silently", async () => {
  const blind = () => {
    throw new Error("command not found");
  };
  const result = await assess({
    run: blind,
    read: async () => {
      throw new Error("fetch failed");
    },
    now: () => AFTER_GRACE,
  });
  assert.equal(result.problems.length, 0);
  assert.equal(result.blind.length, 3);
  assert.equal(result.confirmed, 0);
  assert.equal(needsAgent(result), true);
  assert.match(report(result), /Checks that could not run/);
});

test("blind release checks are not an incident while readiness is confirmed ok", async () => {
  const result = await assess({
    run: (command) => {
      if (command === "git") return `${TIP}\trefs/heads/main\n`;
      throw new Error("expired token");
    },
    read: healthyRead,
    now: () => AFTER_GRACE,
  });
  assert.equal(result.problems.length, 0);
  // Both Northflank workflow lists fail, plus the frontend check and the
  // learner check; readiness alone confirms.
  assert.equal(result.blind.length, 4);
  assert.equal(result.confirmed, 1);
  assert.equal(needsAgent(result), false);
});

test("a learner provider answering its health probe is not an incident", async () => {
  const result = await assess({
    run: fakeRun({ runs: [releaseRun()] }),
    read: healthyRead,
    now: () => AFTER_GRACE,
  });
  assert.equal(result.problems.length, 0);
  assert.equal(result.blind.length, 0);
  assert.equal(result.confirmed, 4);
  assert.equal(needsAgent(result), false);
  assert.match(report(result), /Healthy\./);
});

test("a learner that exited after its boot line is an incident with the provider error", async () => {
  const result = await assess({
    run: fakeRun({
      runs: [releaseRun()],
      learnerProbe: downLearnerProbe,
      learnerLogs: downLearnerLogs,
    }),
    read: healthyRead,
    now: () => AFTER_GRACE,
  });
  assert.equal(result.problems.length, 1);
  assert.equal(result.problems[0].area, "learner");
  assert.match(result.problems[0].summary, /ML learner provider is not answering/);
  assert.match(result.problems[0].detail, /ML provider exited with status 1/);
  assert.match(result.problems[0].detail, /ValueError: incompatible learner state \(expected buckets=32768 format=v3\)/);
  assert.match(result.problems[0].detail, /Traceback \(most recent call last\)/);
  assert.match(result.problems[0].detail, /docs\/categories\.md/);
  assert.equal(needsAgent(result), true);
  assert.match(report(result), /\[learner\]/);
  assert.match(report(result), /DEPLOYMENT INCIDENT/);
});

test("runtime logs show a provider exit after boot when the exec probe cannot run", async () => {
  const result = await assess({
    run: fakeRun({
      runs: [releaseRun()],
      learnerProbeError: new Error("exec refused"),
      learnerLogs: downLearnerLogs,
    }),
    read: healthyRead,
    now: () => AFTER_GRACE,
  });
  assert.equal(result.problems.length, 1);
  assert.equal(result.problems[0].area, "learner");
  assert.match(result.problems[0].summary, /ML learner provider exited after boot/);
  assert.match(result.problems[0].detail, /ML provider exited with status 1/);
  assert.match(result.problems[0].detail, /ValueError: incompatible learner state/);
  assert.equal(needsAgent(result), true);
});

test("runtime logs showing a started provider count when the exec probe cannot run", async () => {
  const result = await assess({
    run: fakeRun({
      runs: [releaseRun()],
      learnerProbeError: new Error("exec refused"),
    }),
    read: healthyRead,
    now: () => AFTER_GRACE,
  });
  assert.equal(result.problems.length, 0);
  assert.equal(result.blind.length, 0);
  assert.equal(result.confirmed, 4);
  // Unlike a deliberate disable, this healthy-by-logs result stays in Notes:
  // exec could not prove the provider, so the watcher must not settle on it.
  assert.match(result.notes.join("\n"), /learner exec probe unavailable/);
  assert.match(report(result), /^Notes:$/m);
  assert.equal(needsAgent(result), false);
});

test("logs unavailable and exec unavailable leave the learner check under Checks that could not run", async () => {
  const result = await assess({
    run: fakeRun({
      runs: [releaseRun()],
      learnerProbeError: new Error("exec unavailable"),
      learnerLogsError: new Error("logs unavailable"),
    }),
    read: healthyRead,
    now: () => AFTER_GRACE,
  });
  assert.equal(result.problems.length, 0);
  assert.equal(result.blind.length, 1);
  assert.match(result.blind[0], /learner: exec probe unavailable: exec unavailable; runtime logs unavailable: logs unavailable/);
  assert.equal(result.confirmed, 3);
  assert.equal(needsAgent(result), false);
  assert.match(report(result), /Checks that could not run/);
  assert.match(report(result), /learner:/);
});

test("logs unavailable do not hide a learner that the probe shows is down", async () => {
  const result = await assess({
    run: fakeRun({
      runs: [releaseRun()],
      learnerProbe: downLearnerProbe,
      learnerLogsError: new Error("logs unavailable"),
      learnerErrorsError: new Error("error logs unavailable"),
    }),
    read: healthyRead,
    now: () => AFTER_GRACE,
  });
  assert.equal(result.problems.length, 1);
  assert.equal(result.problems[0].area, "learner");
  assert.match(result.problems[0].detail, /runtime logs unavailable: logs unavailable/);
  assert.match(result.problems[0].detail, /provider error logs unavailable: error logs unavailable/);
  assert.equal(needsAgent(result), true);
});

test("a deliberately disabled learner is folded into the verdict line, not Notes", async () => {
  const result = await assess({
    run: fakeRun({ runs: [releaseRun()], learnerProbe: "learner_disabled\n" }),
    read: healthyRead,
    now: () => AFTER_GRACE,
  });
  assert.equal(result.problems.length, 0);
  assert.equal(result.blind.length, 0);
  assert.equal(result.learnerDisabled, true);
  assert.doesNotMatch(result.notes.join("\n"), /ML_DISABLE=1/);
  assert.equal(needsAgent(result), false);
  // The release-session watcher settles only with no Notes or
  // Checks-that-could-not-run section, so a deliberate disable must not
  // leave either behind.
  assert.doesNotMatch(report(result), /^Notes:$/m);
  assert.doesNotMatch(report(result), /^Checks that could not run:$/m);
  assert.match(
    report(result),
    new RegExp(`^DEPLOYMENT HEALTHY at ${TIP} \\(learner disabled by ML_DISABLE=1`),
  );
  assert.match(report(result), /Healthy\./);
});

test("the learner is not evaluated while the release window is open", async () => {
  const result = await assess({
    run: fakeRun({
      runs: [releaseRun({ status: "async_wait", concluded: false, concludedAt: null })],
      learnerProbe: downLearnerProbe,
      learnerLogs: downLearnerLogs,
    }),
    read: async () => "no healthy upstream",
    now: () => AFTER_GRACE,
  });
  assert.equal(result.problems.length, 0);
  assert.match(result.notes.join("\n"), /learner not evaluated: the release window is open/);
  assert.equal(needsAgent(result), false);
});

test("a newer seed line supersedes an older provider exit in the runtime logs", async () => {
  const result = await assess({
    run: fakeRun({
      runs: [releaseRun()],
      learnerProbeError: new Error("exec refused"),
      learnerLogs: recoveredLearnerLogs,
    }),
    read: healthyRead,
    now: () => AFTER_GRACE,
  });
  assert.equal(result.problems.length, 0);
  assert.equal(result.blind.length, 0);
  assert.equal(result.confirmed, 4);
  assert.match(result.notes.join("\n"), /newest runtime boot log shows the provider started/);
  assert.equal(needsAgent(result), false);
});

test("a down health probe overrides a stale logs-up verdict", async () => {
  const result = await assess({
    run: fakeRun({
      runs: [releaseRun()],
      learnerProbe: downLearnerProbe,
      learnerLogs: healthyLearnerLogs,
    }),
    read: healthyRead,
    now: () => AFTER_GRACE,
  });
  assert.equal(result.problems.length, 1);
  assert.equal(result.problems[0].area, "learner");
  assert.match(result.problems[0].summary, /ML learner provider is not answering/);
  assert.match(result.problems[0].detail, /health probe on 127\.0\.0\.1:8766 failed \(exit 1\)/);
  assert.match(result.problems[0].detail, /latest boot log: northflank runtime: installed learner seed/);
  assert.equal(needsAgent(result), true);
});

test("a busybox-missing probe exit is inconclusive and the runtime logs decide", async () => {
  const result = await assess({
    run: fakeRun({
      runs: [releaseRun()],
      learnerProbe: "sh: 1: busybox: not found\nlearner_probe_exit=127\n",
    }),
    read: healthyRead,
    now: () => AFTER_GRACE,
  });
  assert.equal(result.problems.length, 0);
  assert.equal(result.blind.length, 0);
  assert.equal(result.confirmed, 4);
  assert.match(result.notes.join("\n"), /learner exec probe unavailable/);
  assert.equal(needsAgent(result), false);
});

test("readiness answering maintenance suppresses the learner problem", async () => {
  const result = await assess({
    run: fakeRun({
      runs: [releaseRun()],
      learnerProbe: downLearnerProbe,
      learnerLogs: downLearnerLogs,
    }),
    read: async () => "maintenance",
    now: () => AFTER_GRACE,
  });
  assert.equal(result.problems.length, 1);
  assert.equal(result.problems[0].area, "readiness");
  assert.equal(result.problems.some((problem) => problem.area === "learner"), false);
  assert.match(result.notes.join("\n"), /learner not evaluated: readiness answered maintenance/);
  assert.equal(needsAgent(result), true);
});

test("a newest maintenance boot suppresses the learner problem", async () => {
  const result = await assess({
    run: fakeRun({
      runs: [releaseRun()],
      learnerProbe: downLearnerProbe,
      learnerLogs: maintenanceLearnerLogs,
    }),
    read: healthyRead,
    now: () => AFTER_GRACE,
  });
  assert.equal(result.problems.length, 0);
  assert.equal(result.problems.some((problem) => problem.area === "learner"), false);
  assert.equal(result.blind.length, 0);
  assert.match(
    result.notes.join("\n"),
    /learner not evaluated: the newest runtime boot is the maintenance container/,
  );
  assert.equal(needsAgent(result), false);
});

test("a non-ValueError crash reports the stderr lines after the traceback header", async () => {
  const result = await assess({
    run: fakeRun({
      runs: [releaseRun()],
      learnerProbe: downLearnerProbe,
      learnerLogs: downLearnerLogs,
      learnerErrors: runtimeLearnerErrors,
    }),
    read: healthyRead,
    now: () => AFTER_GRACE,
  });
  assert.equal(result.problems.length, 1);
  assert.equal(result.problems[0].area, "learner");
  assert.match(result.problems[0].detail, /last provider error: RuntimeError: learner store unavailable/);
  assert.match(result.problems[0].detail, /File "\/app\/ml\/model\.py", line 288, in __init__/);
  assert.match(result.problems[0].detail, /Traceback \(most recent call last\)/);
  assert.equal(needsAgent(result), true);
});
