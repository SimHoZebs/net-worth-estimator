import assert from "node:assert/strict";
import { spawnSync } from "node:child_process";
import { existsSync, mkdtempSync, readdirSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import test from "node:test";

const workflow = readFileSync(new URL("../.github/workflows/release.yml", import.meta.url), "utf8");
// The publish job is the former images workflow folded into release.yml;
// its checks stay scoped to that job because the rest of the file carries
// the Northflank and Vercel credentials.
const publishJob = workflow.slice(workflow.indexOf("\n  publish:"), workflow.indexOf("\n  decide:"));
const dockerfiles = {
  backend: readFileSync(new URL("../backend/Dockerfile", import.meta.url), "utf8"),
  frontend: readFileSync(new URL("../frontend/Dockerfile", import.meta.url), "utf8"),
  "backend-northflank": readFileSync(new URL("../backend/Dockerfile", import.meta.url), "utf8"),
  auth: readFileSync(new URL("../auth/better-auth/Dockerfile", import.meta.url), "utf8"),
};
const auth = dockerfiles.auth;

const imageTargets = {
  backend: "",
  frontend: "",
  "backend-northflank": "northflank",
  auth: "",
};

function reusePaths(component) {
  const match = workflow.match(new RegExp(`${component}\\)[\\s\\S]*?paths=\\(([^)]+)\\)`));
  assert.ok(match, `workflow must list reuse paths for ${component}`);
  return match[1].trim().split(/\s+/);
}

function reuseExclusions() {
  const match = workflow.match(/test_only=\(([\s\S]*?)\n\s*\)/);
  assert.ok(match, "workflow must list test-only reuse exclusions");
  return match[1].trim().split(/\s+/).map((path) => path.replace(/^':\(exclude\)|'$/g, ""));
}

function contextCopySources(dockerfile, target = "") {
  // Join backslash continuations so multiline COPYs are covered.
  const logicalLines = dockerfile.split("\n").reduce((out, raw) => {
    const line = raw.replace(/\s+$/, "");
    if (out.length > 0 && out[out.length - 1].endsWith("\\")) {
      out[out.length - 1] = `${out[out.length - 1].slice(0, -1)} ${line.trim()}`;
    } else {
      out.push(line);
    }
    return out;
  }, []);
  const stages = [];
  for (const line of logicalLines) {
    const trimmed = line.trim();
    if (trimmed.startsWith("FROM ")) {
      const tokens = trimmed.slice(5).split(/\s+/);
      const aliasIndex = tokens.findIndex((token) => token.toUpperCase() === "AS");
      stages.push({
        name: aliasIndex >= 0 ? tokens[aliasIndex + 1] : `stage-${stages.length}`,
        base: tokens[0],
        copies: [],
      });
      continue;
    }
    if (!trimmed.startsWith("COPY ") || stages.length === 0) continue;
    const rest = trimmed.slice(5).trim();
    const tokens = rest.match(/"([^"]+)"|'([^']+)'|\S+/g) ?? [];
    const from = tokens.find((token) => token.startsWith("--from="))?.slice("--from=".length);
    const clean = tokens.filter((token) => !token.startsWith("--"));
    if (clean.length < 2) continue;
    stages.at(-1).copies.push({
      from,
      sources: clean.slice(0, -1).map((source) => source.replace(/^["']|["']$/g, "")),
    });
  }

  const selected = target ? stages.find((stage) => stage.name === target) : stages.at(-1);
  assert.ok(selected, `Dockerfile target must exist: ${target || "default"}`);
  const stagesByName = new Map(stages.map((stage) => [stage.name, stage]));
  const visited = new Set();
  const sources = new Set();
  const visit = (stage) => {
    if (visited.has(stage.name)) return;
    visited.add(stage.name);
    if (stagesByName.has(stage.base)) visit(stagesByName.get(stage.base));
    for (const copy of stage.copies) {
      if (!copy.from) for (const source of copy.sources) sources.add(source);
      else if (stagesByName.has(copy.from)) visit(stagesByName.get(copy.from));
    }
  };
  visit(selected);
  assert.ok(sources.size > 0, "Dockerfile target must have build-context COPY sources");
  return [...sources];
}

function covers(path, roots) {
  return roots.some((root) => {
    if (!root.includes("*")) return path === root || path.startsWith(root.endsWith("/") ? root : `${root}/`);
    const pattern = root
      .replace(/[.+?^${}()|[\]\\]/g, "\\$&")
      .replace(/\*\*\//g, "\u0000")
      .replace(/\*\*$/g, "\u0000")
      .replace(/\*/g, "[^/]*")
      .replace(/\u0000/g, ".*");
    return new RegExp(`^${pattern}$`).test(path);
  });
}

const changesInput = (roots, changed, excluded = []) =>
  changed.some((path) => covers(path, roots) && !covers(path, excluded));

// Workflow-gating literals (Tests workflow_run trigger and its conditions)
// are owned by scripts/ci-code-gate.test.mjs; this test keeps only the
// image-publishing specifics.
test("publishes commit-addressed images with pinned actions and no latest tag", () => {
  assert.ok(publishJob.length > 0, "release workflow must carry the publish job");
  assert.doesNotMatch(publishJob, /pull_request|secrets\.(?!GITHUB_TOKEN)/);
  assert.match(publishJob, /packages: write/);
  assert.match(publishJob, /persist-credentials: false/);
  assert.match(publishJob, /sha-\$\{\{ env\.RELEASE_SHA \}\}/);
  // The release SHA fallback is spelled exactly once, as the workflow env;
  // every checkout, tag, and script step reads that one value.
  assert.equal((workflow.match(/github\.event_name == 'workflow_run' && github\.event\.workflow_run\.head_sha \|\| github\.sha/g) ?? []).length, 1);
  assert.doesNotMatch(publishJob, /:latest\b/);
  for (const [, ref] of publishJob.matchAll(/uses: (\S+)/g)) {
    assert.match(ref, /^[^@\s]+@[a-f0-9]{40}$/);
  }
});

test("build exclusions and Dockerfile inputs invalidate every image while test-only changes reuse", () => {
  const exclusions = reuseExclusions();
  assert.match(workflow, /fetch-depth: 0/);
  assert.match(workflow, /docker buildx imagetools inspect/);
  assert.match(workflow, /git diff --name-only/);
  assert.match(workflow, /docker buildx imagetools create --tag/);
  assert.match(workflow, /steps\.reuse\.outputs\.reuse != 'true'/);

  for (const [component, dockerfile] of Object.entries(dockerfiles)) {
    const paths = reusePaths(component);
    const dockerfilePath =
      component === "backend-northflank"
        ? "backend/Dockerfile"
        : component === "auth"
          ? "auth/better-auth/Dockerfile"
          : `${component}/Dockerfile`;
    assert.ok(
      paths.includes(".dockerignore"),
      `${component} reuse must include the shared build exclusions`,
    );
    assert.ok(covers(dockerfilePath, paths), `${component} reuse must include its Dockerfile`);
    assert.ok(
      changesInput(paths, [".dockerignore"]),
      `${component} must rebuild for .dockerignore`,
    );
    assert.equal(changesInput(paths, ["README.md"]), false, `${component} must reuse for unrelated Markdown`);
    const testOnly = {
      backend: ["backend/internal/domain/model_test.go", "backend/testdata/integration/v1/baseline.json", "backend/internal/simplefin/testdata/settle-cases.json", "backend/cmd/testing/fixtureapi/main.go", "backend/scripts/one-time/category-reprocess/main_test.go", "backend/internal/store/storetest/contract.go", "backend/internal/blobstore/storetest/contract.go", "backend/internal/api/socialtest/socialtest.go", "deploy/migrations.test.mjs"],
      frontend: ["frontend/src/domain/model.test.ts", "frontend/src/components/Editor.test.tsx", "frontend/tests/integration/selectLabels.spec.ts", "frontend/scripts/lint-design-system.test.ts", "frontend/playwright.config.ts"],
      "backend-northflank": ["backend/internal/domain/model_test.go", "backend/internal/store/storetest/contract.go", "backend/internal/blobstore/storetest/contract.go", "backend/internal/api/socialtest/socialtest.go", "deploy/northflank/test_runtime.py", "deploy/northflank/container.test.mjs"],
      auth: ["auth/better-auth/src/server.test.ts", "auth/better-auth/test-support.ts"],
    }[component];
    for (const path of testOnly) assert.equal(changesInput(paths, [path], exclusions), false, `${component} must reuse for test-only ${path}`);

    for (const source of contextCopySources(dockerfile, imageTargets[component])) {
      // A trailing glob (the optional pending migration) may match
      // nothing in the context; its base path must still invalidate reuse
      // so adding, changing, or removing the file rebuilds the image.
      const effective = source.replace(/\*$/, "");
      if (!source.endsWith("*")) {
        assert.ok(
          existsSync(new URL(`../${source}`, import.meta.url)),
          `Dockerfile COPY source must exist: ${source}`,
        );
      }
      assert.ok(
        covers(effective, paths),
        `workflow ${component} reuse paths must include Dockerfile COPY source: ${source} (got ${paths.join(" ")})`,
      );
    }
  }

  for (const component of ["backend", "backend-northflank"]) {
    assert.equal(changesInput(reusePaths(component), ["backend/internal/receipts/adapters/mock/testdata/market.json"], exclusions), true, `${component} must rebuild for runtime go:embed fixture`);
  }
  for (const component of ["frontend", "auth"]) assert.equal(changesInput(reusePaths(component), [".bun-version"], exclusions), true, `${component} must rebuild when Bun changes`);

  // Shared frontend recipes are copied individually so each file invalidates
  // identity reuse without pulling the whole frontend workspace into its inputs.
  const authPaths = reusePaths("auth");
  for (const source of contextCopySources(auth).filter((path) =>
    path.startsWith("frontend/src/components/"),
  )) {
    assert.ok(
      authPaths.includes(source),
      `shared component source must invalidate auth reuse explicitly: ${source}`,
    );
  }
});

test("backend images carry the migration frame and only the optional pending migration", () => {
  for (const component of ["backend", "backend-northflank"]) {
    const paths = reusePaths(component);
    assert.ok(paths.includes("deploy/migrate.sh"), `${component} reuse must include the migration frame`);
    assert.ok(
      paths.includes("deploy/pending-migration.sh"),
      `${component} reuse must include the optional pending migration so adding or removing it rebuilds`,
    );
  }
  const dockerfile = dockerfiles.backend;
  // Both stages glob-copy the optional pending migration beside
  // migrate.sh, so the build succeeds whether or not it exists in
  // context, and reuse paths above rebuild when it appears or changes.
  assert.equal((dockerfile.match(/pending-migration\.sh\*/g) ?? []).length, 2);
  assert.doesNotMatch(dockerfile, /--mount=type=bind,source=deploy/);
  assert.match(dockerfile, /category-reprocess/);
  assert.doesNotMatch(dockerfile, /analysis-schema\.sql|deploy\/one-time|upgrade-transaction-sim-split|upgrade-planned-purchases|simplefin-v2-keys|prune-noop-checkpoints|upgrade-statement-closing-day|retire-provisional-postings|projection-cache-flat|repair-claimed-posted-time/);
});

test("Docker contexts exclude tests while retaining runtime embedded fixtures", () => {
  const directory = mkdtempSync(join(tmpdir(), "waypoint-dockerignore-"));
  try {
    assert.equal(spawnSync("git", ["init", "--quiet", directory], { encoding: "utf8" }).status, 0);
    writeFileSync(join(directory, ".gitignore"), readFileSync(new URL("../.dockerignore", import.meta.url)));
    const included = ["backend/cmd/server/main.go", "backend/internal/receipts/adapters/mock/testdata/market.json", "backend/internal/receipts/adapters/mock/testdata/market.png", "backend/internal/simplefin/profiles.json", "backend/internal/businesslogos/logos/example.svg", "frontend/src/main.tsx"];
    const excluded = ["backend/internal/domain/model_test.go", "backend/testdata/integration/v1/baseline.json", "backend/internal/simplefin/testdata/settle-cases.json", "backend/cmd/testing/fixtureapi/main.go", "backend/scripts/one-time/category-reprocess/main_test.go", "backend/internal/store/storetest/contract.go", "backend/internal/blobstore/storetest/contract.go", "backend/internal/api/socialtest/socialtest.go", "frontend/tests/integration/selectLabels.spec.ts", "frontend/src/domain/model.test.ts", "frontend/scripts/lint-design-system.test.ts", "deploy/migrations.test.mjs", "deploy/northflank/test_runtime.py"];
    const result = spawnSync("git", ["-C", directory, "check-ignore", "--no-index", "--stdin"], { input: [...included, ...excluded].join("\n") + "\n", encoding: "utf8" });
    assert.equal(result.status, 0, result.stderr);
    assert.deepEqual(result.stdout.trim().split("\n"), excluded);
  } finally { rmSync(directory, { recursive: true, force: true }); }
});

test("frontend Docker pins the repository Bun version and checks production sources only", () => {
  const pinned = readFileSync(new URL("../.bun-version", import.meta.url), "utf8").trim();
  assert.match(dockerfiles.frontend, new RegExp(`ARG BUN_VERSION=${pinned.replaceAll(".", "\\.")}`));
  assert.match(dockerfiles.frontend, /FROM oven\/bun:\$\{BUN_VERSION\}-alpine@sha256:[a-f0-9]{64} AS bun/);
  assert.match(dockerfiles.frontend, /COPY --from=bun \/usr\/local\/bin\/bun \/usr\/local\/bin\/bun/);
  assert.match(dockerfiles.frontend, /\(cd frontend && bun check\)/);
  assert.doesNotMatch(dockerfiles.frontend, /bun --filter \.\/frontend typecheck/);
});

test("publishes all four images and a production-only Bun identity runtime", () => {
  const identity = JSON.parse(
    readFileSync(new URL("../auth/better-auth/package.json", import.meta.url), "utf8"),
  );
  const frontend = JSON.parse(
    readFileSync(new URL("../frontend/package.json", import.meta.url), "utf8"),
  );
  assert.equal(
    identity.dependencies["class-variance-authority"],
    frontend.dependencies["class-variance-authority"],
  );
  const bunVersion = readFileSync(new URL("../.bun-version", import.meta.url), "utf8").trim();
  assert.match(auth, new RegExp(`FROM oven/bun:${bunVersion.replaceAll(".", "\\.")}-slim`));
});

test("floating base families keep readable tags pinned to exact digests", () => {
  const ml = readFileSync(new URL("../ml/Dockerfile", import.meta.url), "utf8");
  for (const [label, dockerfile, family] of [
    ["backend/Dockerfile", dockerfiles.backend, "python:3.14-slim"],
    ["ml/Dockerfile", ml, "python:3.14-slim"],
    ["backend/Dockerfile", dockerfiles.backend, "alpine:3.22"],
    ["frontend/Dockerfile", dockerfiles.frontend, "node:24-alpine"],
    ["frontend/Dockerfile", dockerfiles.frontend, "nginx:1.31.10-alpine"],
    ["frontend/Dockerfile", dockerfiles.frontend, "oven/bun:${BUN_VERSION}-alpine"],
    ["auth/better-auth/Dockerfile", dockerfiles.auth, "oven/bun:1.4.5-slim"],
    ["auth/better-auth/Dockerfile", dockerfiles.auth, "oven/bun:1.4.5"],
  ]) {
    const froms = dockerfile.split("\n").filter((line) => line.startsWith(`FROM ${family}`));
    assert.ok(froms.length > 0, `${label} must use ${family}`);
    for (const line of froms) assert.match(line, /@sha256:[a-f0-9]{64}\b/, `${label} ${family} must be digest-pinned`);
  }
});

test("the ML venv recipe stays identical across the backend and ML Dockerfiles", () => {
  const ml = readFileSync(new URL("../ml/Dockerfile", import.meta.url), "utf8");
  const recipe = (dockerfile, label) => {
    const uvPin = dockerfile.match(/COPY --from=ghcr\.io\/astral-sh\/uv:(\S+) \/uv \/uvx \/bin\//);
    assert.ok(uvPin, `${label} must copy the pinned uv binary`);
    const logical = dockerfile.replace(/\\\n\s*/g, " ");
    const run = logical.match(/^RUN --mount=\S+\s+(uv venv [^\n]*)$/m);
    assert.ok(run, `${label} must create the ML venv from frozen requirements`);
    return { pin: uvPin[1], steps: run[1].trim().split(/\s+&&\s+/).map((step) => step.trim()) };
  };
  const backendRecipe = recipe(dockerfiles.backend, "backend/Dockerfile");
  const mlRecipe = recipe(ml, "ml/Dockerfile");
  assert.equal(mlRecipe.pin, backendRecipe.pin, "uv pin diverged between backend/Dockerfile and ml/Dockerfile");
  assert.deepEqual(mlRecipe.steps, backendRecipe.steps, "ML venv steps diverged between backend/Dockerfile and ml/Dockerfile");
});

test("every operator env key read by the server is listed in .env.example", () => {
  const envExample = readFileSync(new URL("../.env.example", import.meta.url), "utf8");
  const readKeys = new Set();
  const walk = (dir) => {
    const base = dir.href.endsWith("/") ? dir : new URL(`${dir.href}/`);
    for (const entry of readdirSync(base, { withFileTypes: true })) {
      const path = new URL(entry.isDirectory() ? `${entry.name}/` : entry.name, base);
      if (entry.isDirectory()) walk(path);
      else if (entry.name.endsWith(".go") && !entry.name.endsWith("_test.go")) {
        const source = readFileSync(path, "utf8");
        for (const match of source.matchAll(/NET_WORTH_ESTIMATOR_[A-Z0-9_]+/g)) readKeys.add(match[0]);
      }
    }
  };
  walk(new URL("../backend/cmd/server/", import.meta.url));
  walk(new URL("../backend/internal/", import.meta.url));
  assert.ok(readKeys.size > 0, "backend must read operator env keys");
  for (const key of [...readKeys].sort()) {
    assert.ok(envExample.includes(`${key}=`), `${key} is read under backend but missing from .env.example`);
  }
  const compose = readFileSync(new URL("../docker-compose.yml", import.meta.url), "utf8");
  // Every operator key documented in .env.example that the server reads
  // must be passed through Compose; an explicit list omits new keys
  // silently, as it once did for four documented settings.
  const documentedKeys = new Set(
    [...envExample.matchAll(/NET_WORTH_ESTIMATOR_[A-Z0-9_]+/g)].map((match) => match[0]),
  );
  for (const key of [...readKeys].filter((key) => documentedKeys.has(key)).sort()) {
    assert.ok(compose.includes(`${key}:`), `${key} must pass through docker-compose.yml to the backend`);
  }
  const authCompose = readFileSync(new URL("../auth/compose.auth.yml", import.meta.url), "utf8");
  assert.ok(envExample.includes("AUTH_BACKCHANNEL_LOGOUT_URL="), "AUTH_BACKCHANNEL_LOGOUT_URL must appear in .env.example");
  assert.ok(authCompose.includes("AUTH_BACKCHANNEL_LOGOUT_URL:"), "AUTH_BACKCHANNEL_LOGOUT_URL must pass through auth/compose.auth.yml to the auth service");
});
