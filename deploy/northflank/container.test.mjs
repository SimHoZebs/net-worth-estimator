import assert from "node:assert/strict";
import { execFile } from "node:child_process";
import { randomUUID } from "node:crypto";
import { readFile } from "node:fs/promises";
import { promisify } from "node:util";
import test from "node:test";

const exec = promisify(execFile);
const image = process.env.NORTHFLANK_TEST_IMAGE;
const docker = async (...args) => (await exec("docker", args, { timeout: 120000 })).stdout.trim();
const release = JSON.parse(await readFile(new URL("./release.json", import.meta.url), "utf8"));
const steps = release.spec.spec.steps;
const verifyCommand = steps.find((step) => step.ref === "verify-maintenance").spec.spec.data.command;
const resetCommand = steps.find((step) => step.ref === "migrate").spec.spec.data.command;

test("Northflank release gates the financial reset and preserves identity provisioning", () => {
  assert.deepEqual(steps.map((step) => step.ref), [
    "await-api-writers", "stop-api-writers", "stage-images-and-backup", "deploy-identity-image",
    "await-api-container", "verify-maintenance", "migrate", "clear-maintenance", "start-api",
  ]);
  const reset = steps.find((step) => step.ref === "migrate").spec.spec;
  assert.equal(reset.type, "execute");
  assert.equal(reset.condition, "running");
  assert.equal(reset.data.serviceId, "nwe-api");
  assert.equal(reset.data.options.dispatchOnly, false);
  assert.equal(reset.data.user, "10001");
  assert.equal(reset.data.group, "10001");
  assert.equal(resetCommand, "/bin/sh -c 'set -eu; rm -f \"$NET_WORTH_ESTIMATOR_DB\" \"$NET_WORTH_ESTIMATOR_DB-wal\" \"$NET_WORTH_ESTIMATOR_DB-shm\"; exec /app/setupdb --db \"$NET_WORTH_ESTIMATOR_DB\"'");
  const stagedSteps = steps.find((step) => step.ref === "stage-images-and-backup").spec.steps;
  assert.ok(stagedSteps.some((step) => step.ref === "identity-backup" && step.kind === "AddonBackup"));
  assert.ok(steps.some((step) => step.ref === "deploy-identity-image" && step.kind === "Release"));
});

test("Northflank release definition is manual, queued, and pinned", async () => {
  const definition = JSON.parse(await readFile(new URL("./release.json", import.meta.url), "utf8"));
  assert.deepEqual(definition.arguments, {
    RELEASE_SHA: "", API_IMAGE: "", IDENTITY_IMAGE: "", IDENTITY_SERVICE_ID: "", IDENTITY_DATABASE_ADDON_ID: "",
  });
  assert.equal(definition.options.concurrencyPolicy, "queue");
  assert.equal(definition.options.autorun, false);
  assert.equal(definition.spec.spec.type, "sequential");
  assert.equal(definition.triggers[0].kind, "webhook");
  assert.equal(definition.triggers[0].spec.token, "INJECT_PRIVATE_WEBHOOK_TOKEN");
  assert.ok(definition.spec.spec.steps.every((step) => step.kind !== "RunTemplate" || step.spec.templateType !== "template"));
  const stageParallel = definition.spec.spec.steps.find((step) => step.ref === "stage-images-and-backup");
  assert.equal(stageParallel.kind, "Workflow");
  assert.equal(stageParallel.spec.type, "parallel");
  assert.deepEqual(stageParallel.spec.steps.map((step) => step.ref), ["identity-backup", "deploy-maintenance-image"]);
  const source = JSON.stringify(definition);
  assert.match(source, /\$\{args\.API_IMAGE\}/);
  assert.match(source, /\$\{args\.IDENTITY_IMAGE\}/);
  assert.match(source, /\$\{args\.IDENTITY_SERVICE_ID\}/);
});

async function waitForReady(name, expected, deadlineMs = 90000) {
  const deadline = Date.now() + deadlineMs;
  while (Date.now() < deadline) {
    try {
      assert.equal(await docker("exec", name, "busybox", "wget", "-qO-", "http://127.0.0.1:10000/readyz"), expected);
      return;
    } catch {
      const state = JSON.parse(await docker("inspect", name))[0].State;
      const logs = state.Running ? "" : await exec("docker", ["logs", name]);
      assert.ok(state.Running, `Container stopped: ${logs.stdout}\n${logs.stderr}`);
      await new Promise((resolve) => setTimeout(resolve, 500));
    }
  }
  assert.fail(`Container did not report ${expected}: ${await docker("logs", name)}`);
}

async function waitForProvider(name, deadlineMs = 60000) {
  const deadline = Date.now() + deadlineMs;
  while (Date.now() < deadline) {
    try {
      assert.equal(JSON.parse(await docker("exec", name, "busybox", "wget", "-qO-", "http://127.0.0.1:8766/health")).ok, true);
      return;
    } catch {
      const state = JSON.parse(await docker("inspect", name))[0].State;
      const logs = state.Running ? "" : await exec("docker", ["logs", name]);
      assert.ok(state.Running, `Container stopped before ML was ready: ${logs.stdout}\n${logs.stderr}`);
      await new Promise((resolve) => setTimeout(resolve, 500));
    }
  }
  assert.fail(`ML provider did not become ready: ${await docker("logs", name)}`);
}

test("Northflank target persists learning and keeps the API independent of ML within Sandbox limits", { skip: !image, timeout: 240000 }, async (t) => {
  const name = `nwe-northflank-${randomUUID()}`;
  const volume = `${name}-data`;
  t.after(async () => {
    await docker("rm", "--force", name).catch(() => {});
    await docker("volume", "rm", volume).catch(() => {});
  });
  const config = JSON.parse(await docker("image", "inspect", image))[0].Config;
  assert.equal(config.User, "app:app");
  assert.deepEqual(config.Cmd, ["python", "/app/northflank-runtime.py"]);
  assert.doesNotMatch(config.Healthcheck.Test[1], /8766/);
  const boot = `
set -eu
mkdir -p /tmp/provider/.well-known
printf '%s' '{"issuer":"http://127.0.0.1:18000","authorization_endpoint":"http://127.0.0.1:18000/authorize","token_endpoint":"http://127.0.0.1:18000/token","jwks_uri":"http://127.0.0.1:18000/jwks","introspection_endpoint":"http://127.0.0.1:18000/introspect","backchannel_logout_supported":true}' > /tmp/provider/.well-known/openid-configuration
busybox-extras httpd -p 18000 -h /tmp/provider
if [ ! -f "$NET_WORTH_ESTIMATOR_AUTHZ_DB" ]; then
  /app/authzctl --setup --db "$NET_WORTH_ESTIMATOR_AUTHZ_DB" --issuer "$NET_WORTH_ESTIMATOR_AUTH_ISSUER" --guest "$NET_WORTH_ESTIMATOR_GUEST_SUBJECT"
fi
exec python /app/northflank-runtime.py
`;
  await docker("run", "--detach", "--network", "none", "--memory", "256m", "--memory-swap", "256m", "--cpus", "0.1",
    "--name", name, "--mount", `type=volume,source=${volume},target=/data`,
    "--env", "PORT=10000",
    "--env", "NET_WORTH_ESTIMATOR_AUTH_ISSUER=http://127.0.0.1:18000",
    "--env", "NET_WORTH_ESTIMATOR_AUTH_CLIENT_ID=fixture",
    "--env", "NET_WORTH_ESTIMATOR_AUTH_CLIENT_SECRET=fixture-secret",
    "--env", "NET_WORTH_ESTIMATOR_PUBLIC_URL=http://localhost:8080",
    "--env", "NET_WORTH_ESTIMATOR_GUEST_SUBJECT=disposable-guest",
    "--env", "NET_WORTH_ESTIMATOR_AUTHZ_DB=/data/authorization.db",
    "--env", "NET_WORTH_ESTIMATOR_PROXY_SECRET=0123456789abcdef0123456789abcdef",
    image, "/bin/sh", "-c", boot);

  await waitForReady(name, "ok");
  // API readiness no longer waits for the optional provider, so wait for the
  // provider before exercising durable learning.
  await waitForProvider(name);
  // The gate must fail closed when the container is not in maintenance.
  await assert.rejects(docker("exec", name, "/bin/sh", "-c", verifyCommand));
  const feedback = `
import copy,json,urllib.request
def post(path,payload):
    req=urllib.request.Request('http://127.0.0.1:8766/'+path,data=json.dumps(payload).encode(),headers={'Content-Type':'application/json'})
    return json.load(urllib.request.urlopen(req,timeout=10))
request={'id':'immutable-request','kind':'income','patternId':'owner-account-pattern','question':{'label':'income','supportSignals':['payroll-descriptor'],'candidateSignals':[],'excludeSignals':[],'suggestWithoutSignal':True},'pattern':{'merchant':'acme','cadence':'biweekly','currency':'USD','typicalAmount':'2000.00','annualizedEstimate':'52000.00','occurrenceCount':3,'cadenceDays':14,'amountVariation':0,'intervalVariation':0,'recencyDays':0,'direction':'inflow','signals':['payroll-descriptor']},'samples':[]}
before=post('state',{'owner':'fixture'})
batch={'owner':'fixture','after':'','cursor':'001','feedback':[{'eventId':'001','runId':'reviewed-run','action':'confirm','request':request}]}
post('feedback',batch)
post('feedback',batch)
after=post('state',{'owner':'fixture'})
assert after['cursor']=='001' and after['revision']!=before['revision']
assert post('evaluate',{'requests':[request]})['judgments'][0]['status']=='ready'
# Hundreds of semantic hypotheses share this same process and learner. Exercise
# bounded evaluations plus durable training without allocating a model per type.
variants=[]
for i in range(300):
    variant=copy.deepcopy(request)
    variant['id']=f'request-{i}'
    variant['kind']=f'classification-{i}'
    variants.append(variant)
for start in range(0,300,100):
    decisions=post('evaluate',{'requests':variants[start:start+100]})['judgments']
    assert len(decisions)==100 and all(d['decision']=='supported' for d in decisions)
for start,end in [(0,200),(200,300)]:
    events=[{'eventId':f'{i+1:04d}','runId':'scale-run','action':'confirm','request':variants[i]} for i in range(start,end)]
    post('feedback',{'owner':'scale-owner','after':f'{start:04d}' if start else '', 'cursor':f'{end:04d}', 'feedback':events})
after=post('state',{'owner':'fixture'})
print(after['revision'])
`;
  const revision = await docker("exec", name, "python", "-c", feedback);
  const receipts = await docker("exec", name, "sqlite3", "/data/ml.sqlite3", "SELECT COUNT(*) FROM events;");
  assert.equal(receipts, "301");
  const peak = Number(await docker("exec", name, "cat", "/sys/fs/cgroup/memory.peak"));
  t.diagnostic(`Combined deployment peak including test clients: ${(peak / 1024 / 1024).toFixed(1)} MiB at 0.1 vCPU`);
  assert.ok(peak < 256 * 1024 * 1024);
  // ML is optional after startup: its exit must not terminate the API or
  // make API readiness depend on the provider.
  await docker("exec", name, "python", "-c", "import os,signal; from pathlib import Path; [(os.kill(int(p.name),signal.SIGKILL)) for p in Path('/proc').iterdir() if p.name.isdigit() and p.joinpath('cmdline').exists() and b'/app/ml/server.py' in p.joinpath('cmdline').read_bytes() and int(p.name)!=os.getpid()]");
  await waitForReady(name, "ok");
  assert.equal(JSON.parse(await docker("inspect", name))[0].State.Running, true);
  assert.equal(JSON.parse(await docker("inspect", name))[0].State.OOMKilled, false);
  await assert.rejects(docker("exec", name, "busybox", "wget", "-qO-", "http://127.0.0.1:8766/health"));
  await docker("restart", name);
  await waitForReady(name, "ok");
  assert.equal(await docker("exec", name, "sqlite3", "/data/ml.sqlite3", "SELECT 'payments-v2:b32768:h0.75:l0.25:' || generation || ':' || revision FROM model;"), revision);
  assert.equal(await docker("exec", name, "sqlite3", "/data/ml.sqlite3", "SELECT cursor FROM checkpoints WHERE owner='fixture';"), "001");
  await docker("stop", "--time", "12", name);
  assert.equal(JSON.parse(await docker("inspect", name))[0].State.ExitCode, 0);
});

test("Northflank maintenance marker answers readiness without starting ML or API writers", { skip: !image, timeout: 120000 }, async (t) => {
  const name = `nwe-northflank-maintenance-${randomUUID()}`;
  const volume = `${name}-data`;
  t.after(async () => {
    await docker("rm", "--force", name).catch(() => {});
    await docker("volume", "rm", volume).catch(() => {});
  });
  await docker("volume", "create", volume);
  await docker("run", "--rm", "--user", "10001:10001",
    "--mount", `type=volume,source=${volume},target=/data`,
    image, "/bin/sh", "-c", "touch /data/waypoint-maintenance");
  const boot = `
set -eu
mkdir -p /tmp/provider/.well-known
printf '%s' '{"issuer":"http://127.0.0.1:18000","authorization_endpoint":"http://127.0.0.1:18000/authorize","token_endpoint":"http://127.0.0.1:18000/token","jwks_uri":"http://127.0.0.1:18000/jwks","introspection_endpoint":"http://127.0.0.1:18000/introspect","backchannel_logout_supported":true}' > /tmp/provider/.well-known/openid-configuration
busybox-extras httpd -p 18000 -h /tmp/provider
if [ ! -f "$NET_WORTH_ESTIMATOR_AUTHZ_DB" ]; then
  /app/authzctl --setup --db "$NET_WORTH_ESTIMATOR_AUTHZ_DB" --issuer "$NET_WORTH_ESTIMATOR_AUTH_ISSUER" --guest "$NET_WORTH_ESTIMATOR_GUEST_SUBJECT"
fi
exec python /app/northflank-runtime.py
`;
  await docker("run", "--detach", "--network", "none",
    "--name", name, "--mount", `type=volume,source=${volume},target=/data`,
    "--env", "PORT=10000",
    "--env", "NET_WORTH_ESTIMATOR_AUTH_ISSUER=http://127.0.0.1:18000",
    "--env", "NET_WORTH_ESTIMATOR_AUTH_CLIENT_ID=fixture",
    "--env", "NET_WORTH_ESTIMATOR_AUTH_CLIENT_SECRET=fixture-secret",
    "--env", "NET_WORTH_ESTIMATOR_PUBLIC_URL=http://localhost:8080",
    "--env", "NET_WORTH_ESTIMATOR_GUEST_SUBJECT=disposable-guest",
    "--env", "NET_WORTH_ESTIMATOR_AUTHZ_DB=/data/authorization.db",
    "--env", "NET_WORTH_ESTIMATOR_PROXY_SECRET=0123456789abcdef0123456789abcdef",
    image, "/bin/sh", "-c", boot);

  await waitForReady(name, "maintenance", 60000);
  await docker("exec", name, "/bin/sh", "-c", verifyCommand);
  await assert.rejects(docker("exec", name, "busybox", "wget", "-qO-", "http://127.0.0.1:8766/health"));
  await docker("exec", name, "rm", "-f", "/data/waypoint-maintenance");
  await docker("restart", name);
  await waitForReady(name, "ok");
});
