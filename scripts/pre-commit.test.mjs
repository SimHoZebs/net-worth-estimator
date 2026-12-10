import assert from "node:assert/strict";
import { execFile, spawnSync } from "node:child_process";
import { copyFile, mkdir, mkdtemp, rm, symlink, writeFile } from "node:fs/promises";
import { existsSync } from "node:fs";
import { join } from "node:path";
import { promisify } from "node:util";
import test from "node:test";
import { devTmpRoot, ensureDevTmp } from "./lib/dev-tmp.mjs";

const exec = promisify(execFile);
const repoRoot = new URL("../", import.meta.url).pathname;
const scratchBase = ensureDevTmp().tmpdir;

async function scratchRepo(t) {
  const root = await mkdtemp(join(scratchBase, "nwe-hook-test-"));
  t.after(() => rm(root, { recursive: true, force: true }));
  const hookRepo = join(root, "repo");
  await mkdir(join(hookRepo, "scripts/lib"), { recursive: true });
  await mkdir(join(hookRepo, ".husky"), { recursive: true });
  await mkdir(join(hookRepo, "frontend/src/api/generated"), { recursive: true });
  await mkdir(join(hookRepo, "frontend/src/styles"), { recursive: true });
  await mkdir(join(hookRepo, "backend/internal/domain"), { recursive: true });
  await copyFile(join(repoRoot, "scripts/lib/dev-tmp.sh"), join(hookRepo, "scripts/lib/dev-tmp.sh"));
  await copyFile(join(repoRoot, "scripts/check-install.mjs"), join(hookRepo, "scripts/check-install.mjs"));
  await copyFile(join(repoRoot, ".husky/pre-commit"), join(hookRepo, ".husky/pre-commit"));
  await copyFile(join(repoRoot, "frontend/.oxlintrc.json"), join(hookRepo, "frontend/.oxlintrc.json"));
  await copyFile(join(repoRoot, "frontend/.oxfmtrc.json"), join(hookRepo, "frontend/.oxfmtrc.json"));
  await writeFile(join(hookRepo, "package.json"), '{"name":"nwe-hook-test","private":true,"type":"module","workspaces":[]}\n');
  await writeFile(join(hookRepo, "bun.lock"), "{}\n");
  await symlink(join(repoRoot, "node_modules"), join(hookRepo, "node_modules"), "dir");
  await symlink(join(repoRoot, "frontend/node_modules"), join(hookRepo, "frontend/node_modules"), "dir");
  await writeFile(join(hookRepo, "frontend/src/api/generated/endpoints.ts"), "export const generated = 1;\n");
  await writeFile(join(hookRepo, "frontend/src/routeTree.gen.ts"), "export const routeTree = 1;\n");
  await writeFile(join(hookRepo, "frontend/src/styles/shadcn-preset.css"), "/* preset */\n");
  await writeFile(join(hookRepo, "backend/internal/domain/aliases.go"), "package domain\n");
  const git = (args) => exec("git", args, { cwd: hookRepo });
  await git(["init", "-q"]);
  await git(["config", "user.email", "hook-test@example.invalid"]);
  await git(["config", "user.name", "Hook Test"]);
  await git(["config", "commit.gpgsign", "false"]);
  await git(["config", "core.hooksPath", ".husky"]);
  const runHook = () => {
    const result = spawnSync("sh", [join(hookRepo, ".husky/pre-commit")], {
      cwd: hookRepo,
      encoding: "utf8",
    });
    return result;
  };
  const stage = async (...files) => {
    await git(["add", "--", ...files]);
  };
  return { hookRepo, git, runHook, stage };
}

const installed = existsSync(join(repoRoot, "frontend/node_modules/.bin/oxlint"));

test("pre-commit skips lint and format for a generated-only staged set but still gofmt-checks Go", { skip: !installed && "frontend dependencies are not installed" }, async (t) => {
  const { hookRepo, git, stage } = await scratchRepo(t);
  await writeFile(join(hookRepo, "frontend/src/api/generated/endpoints.ts"), "export const generated = 2;\n");
  await writeFile(join(hookRepo, "frontend/src/routeTree.gen.ts"), "export const routeTree = 2;\n");
  await stage(
    "frontend/src/api/generated/endpoints.ts",
    "frontend/src/routeTree.gen.ts",
    "backend/internal/domain/aliases.go",
  );
  const result = await exec("git", ["commit", "-q", "-m", "generated plus go"], { cwd: hookRepo })
    .then(() => ({ status: 0, stdout: "", stderr: "" }), (error) => error);
  const output = `${result.stdout ?? ""}${result.stderr ?? ""}`;
  assert.equal(result.status, 0, output);
  // The commit succeeded without --no-verify; capture the hook output by
  // re-running it against the same staged shape in a fresh index is not
  // possible after commit, so assert via a second staged generated change.
  await writeFile(join(hookRepo, "frontend/src/api/generated/endpoints.ts"), "export const generated = 3;\n");
  await stage("frontend/src/api/generated/endpoints.ts");
  const rerun = spawnSync("sh", [join(hookRepo, ".husky/pre-commit")], { cwd: hookRepo, encoding: "utf8" });
  assert.equal(rerun.status, 0, rerun.stderr);
  assert.match(rerun.stdout, /no staged frontend files, skipping frontend checks/);
  await git(["reset", "-q", "--hard", "HEAD"]);
});

test("pre-commit still gofmt-checks staged Go files beside generated files", { skip: !installed && "frontend dependencies are not installed" }, async (t) => {
  const { hookRepo, runHook, stage } = await scratchRepo(t);
  await writeFile(join(hookRepo, "frontend/src/api/generated/endpoints.ts"), "export const generated = 2;\n");
  await writeFile(join(hookRepo, "backend/internal/domain/aliases.go"), "package domain\n\nvar unformatted=1\n");
  await stage("frontend/src/api/generated/endpoints.ts", "backend/internal/domain/aliases.go");
  const result = runHook();
  assert.notEqual(result.status, 0);
  assert.match(result.stderr, /gofmt issues/);
  assert.match(result.stderr, /aliases\.go/);
});

test("pre-commit still lint- and format-checks a mixed staged set", { skip: !installed && "frontend dependencies are not installed" }, async (t) => {
  const { hookRepo, runHook, stage, git } = await scratchRepo(t);
  const normal = join(hookRepo, "frontend/src/normal.ts");
  await writeFile(join(hookRepo, "frontend/src/api/generated/endpoints.ts"), "export const generated = 2;\n");

  // Format gate: generated files are skipped, the normal file is not.
  await writeFile(normal, "export const normal=1;\n");
  await stage("frontend/src/api/generated/endpoints.ts", "frontend/src/normal.ts");
  let result = runHook();
  assert.notEqual(result.status, 0);
  assert.match(`${result.stdout}${result.stderr}`, /format/i);
  await git(["reset", "-q"]);
  await rm(normal, { force: true });

  // Lint gate: a debugger statement is formatted fine but fails oxlint.
  await writeFile(normal, "debugger;\n");
  await stage("frontend/src/api/generated/endpoints.ts", "frontend/src/normal.ts");
  result = runHook();
  assert.notEqual(result.status, 0);
  await git(["reset", "-q"]);
});
