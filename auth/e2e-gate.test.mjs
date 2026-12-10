// Contract tests for the disposable e2e gate. No Docker, no network, no
// credentials: budget, flake policy, teardown checks, and the fixture
// contract stay pinned here so drift fails fast in the unit tier.
import assert from "node:assert/strict";
import test from "node:test";
import { tmpdir } from "node:os";
import { join } from "node:path";
import {
  E2E_DISPOSABLE_MARKER,
  E2E_STEPS,
  planSteps,
  retainedImages,
  teardownChecks,
  validateFixtureContract,
} from "./e2e-lib.mjs";

test("selected steps include their prerequisites and stop at their boundary", () => {
  assert.deepEqual(planSteps(), [...E2E_STEPS]);
  assert.deepEqual(planSteps("fixture"), ["fixture", "teardown"]);
  assert.deepEqual(planSteps("images"), ["fixture", "images", "teardown"]);
  assert.deepEqual(planSteps("stack"), ["fixture", "images", "stack", "teardown"]);
  assert.deepEqual(planSteps("teardown"), ["teardown"]);
  for (const step of ["isolation", "direct-share", "group-feed", "receipts"]) {
    assert.deepEqual(planSteps(step), ["fixture", "images", "stack", "isolation", ...(step === "isolation" ? [] : [step]), "teardown"]);
  }
  for (const step of ["migration", "proxy-headers"]) {
    assert.deepEqual(planSteps(step), ["fixture", "images", "stack", step, "teardown"]);
  }
  assert.throws(() => planSteps("missing"), /unknown step/);
});

test("image reuse accepts only complete immutable disposable image sets", () => {
  const manifest = { runId: "retained-1", disposable: E2E_DISPOSABLE_MARKER,
    api: `sha256:${"a".repeat(64)}`, front: `sha256:${"b".repeat(64)}`, auth: `sha256:${"c".repeat(64)}` };
  assert.deepEqual(retainedImages(manifest, "retained-1"), [manifest.api, manifest.front, manifest.auth]);
  assert.throws(() => retainedImages(manifest, "another-run"), /retained disposable/);
  assert.throws(() => retainedImages(manifest, "../retained-1"), /retained disposable/);
  assert.throws(() => retainedImages({ ...manifest, auth: "mutable:tag" }, "retained-1"), /auth image ID/);
  assert.throws(() => retainedImages({ ...manifest, disposable: false }, "retained-1"), /retained disposable/);
});

test("teardown checks scope every Docker object class to the run id", () => {
  const checks = teardownChecks("testrun-1");
  const names = checks.map((check) => check.name);
  assert.deepEqual(names, ["containers", "volumes", "networks"]);
  for (const check of checks) {
    assert.ok(check.argv.join(" ").includes("testrun-1"), "checks must scope to the run id");
    assert.equal(check.expectEmpty, true, "any survivor must fail the gate");
  }
  const other = teardownChecks("testrun-2");
  assert.ok(!other[0].argv.join(" ").includes("testrun-1"), "run ids must not collide");
});

test("fixture contract rejects shared or production-like state", () => {
  const good = {
    testOnly: true,
    disposable: E2E_DISPOSABLE_MARKER,
    stateDir: join(tmpdir(), "e2e-x/auth"),
    settings: { publicUrl: "http://127.0.0.1:1" },
    subject: "owner-sub",
    guestSubject: "guest-sub",
    username: "e2e-owner",
  };
  assert.deepEqual(validateFixtureContract(good, {
    stateDir: join(tmpdir(), "e2e-x/auth"),
    issuer: "http://127.0.0.1:1",
  }), []);
  assert.ok(validateFixtureContract({ ...good, testOnly: false }).length > 0);
  assert.ok(validateFixtureContract({ ...good, disposable: "other" }).length > 0);
  assert.ok(validateFixtureContract({ ...good, guestSubject: "owner-sub" }).length > 0);
  assert.ok(validateFixtureContract({ ...good, subject: "" }).length > 0);
  assert.ok(validateFixtureContract(null).length > 0);
  assert.ok(
    validateFixtureContract(good, { stateDir: join(tmpdir(), "elsewhere"), issuer: "http://127.0.0.1:1" }).length > 0,
    "state outside the disposable root must fail",
  );
});
