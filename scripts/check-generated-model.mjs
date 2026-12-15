#!/usr/bin/env node
// Drift gate for the committed generated API model (audit finding 102).
//
// The generated model under frontend/src/api/generated/model and the
// generated transport client at frontend/src/api/generated/endpoints.ts
// are tracked alongside frontend/openapi.snapshot.json. This check
// regenerates both from the snapshot into a scratch directory (never the
// committed tree) and fails when either differs. A snapshot-only change
// therefore fails the gate here instead of silently landing without its
// generated diff; run `bun --filter ./frontend api:generate` (or
// scripts/refresh-openapi) and commit the regenerated tree to fix it.
//
// The scratch config is derived from frontend/orval.config.ts by rewriting
// only its three path literals (input snapshot, transport target, and
// model output), so the check cannot drift away from the real generation
// config. Scratch lives under frontend/node_modules/.cache (gitignored) and
// is removed on exit.
import { spawnSync } from "node:child_process";
import {
	existsSync,
	mkdirSync,
	readdirSync,
	readFileSync,
	rmSync,
	writeFileSync,
} from "node:fs";
import { dirname, join, relative } from "node:path";
import { fileURLToPath } from "node:url";

const repoRoot = dirname(dirname(fileURLToPath(import.meta.url)));
const frontendDir = join(repoRoot, "frontend");
const committedDir = join(frontendDir, "src/api/generated/model");

const cacheRoot = join(frontendDir, "node_modules/.cache");
const scratchDir = join(
	cacheRoot,
	`orval-drift-${process.pid}-${Math.random().toString(36).slice(2, 8)}`,
);
const scratchModel = join(scratchDir, "model");
const scratchConfig = join(scratchDir, "orval.config.ts");

function listEntries(root) {
	if (!existsSync(root)) return { files: [], symlinks: [] };
	const files = [];
	const symlinks = [];
	const walk = (dir) => {
		for (const entry of readdirSync(dir, { withFileTypes: true })) {
			const full = join(dir, entry.name);
			if (entry.isSymbolicLink()) symlinks.push(relative(root, full));
			else if (entry.isDirectory()) walk(full);
			else if (entry.isFile()) files.push(relative(root, full));
		}
	};
	walk(root);
	return { files: files.sort(), symlinks: symlinks.sort() };
}

try {
	mkdirSync(scratchModel, { recursive: true });

	const sourceConfig = readFileSync(
		join(frontendDir, "orval.config.ts"),
		"utf8",
	);
	const rewrites = [
		[
			'"./openapi.snapshot.json"',
			JSON.stringify(join(frontendDir, "openapi.snapshot.json")),
		],
		[
			'"./src/api/generated/endpoints.ts"',
			JSON.stringify(join(scratchDir, "waypoint-transport.ts")),
		],
		['"./src/api/generated/model"', JSON.stringify(scratchModel)],
	];
	let configText = sourceConfig;
	for (const [from, to] of rewrites) {
		if (!configText.includes(from))
			throw new Error(
				`check-generated-model: orval.config.ts no longer contains ${from}; update the rewrite list in scripts/check-generated-model.mjs.`,
			);
		configText = configText.replaceAll(from, to);
	}
	writeFileSync(scratchConfig, configText);

	const generated = spawnSync(
		"bunx",
		["--no-install", "orval", "--config", scratchConfig],
		{ cwd: frontendDir, stdio: "inherit" },
	);
	if (generated.error) throw generated.error;
	if (generated.status !== 0) {
		console.error(
			"check-generated-model: scratch generation failed; see orval output above.",
		);
		process.exitCode = generated.status ?? 1;
	} else {
		const committedEntries = listEntries(committedDir);
		const committed = [
			...committedEntries.files,
			...committedEntries.symlinks,
		].sort();
		const regenerated = listEntries(scratchModel).files;
		const committedSet = new Set(committed);
		const regeneratedSet = new Set(regenerated);
		const issues = [];
		for (const file of committedEntries.symlinks)
			issues.push(
				`symlink in committed model tree (replace with a regular file): ${file}`,
			);
		for (const file of regenerated)
			if (!committedSet.has(file)) issues.push(`missing committed file: ${file}`);
		for (const file of committed)
			if (!regeneratedSet.has(file))
				issues.push(`stale committed file: ${file}`);
		for (const file of committed.filter((f) => regeneratedSet.has(f))) {
			const expected = readFileSync(join(committedDir, file));
			const actual = readFileSync(join(scratchModel, file));
			if (!expected.equals(actual)) issues.push(`differs: ${file}`);
		}
		const committedTransport = readFileSync(
			join(frontendDir, "src/api/generated/endpoints.ts"),
		);
		const regeneratedTransport = readFileSync(
			join(scratchDir, "waypoint-transport.ts"),
		);
		if (!committedTransport.equals(regeneratedTransport))
			issues.push("differs: src/api/generated/endpoints.ts");
		if (issues.length) {
			console.error(
				"check-generated-model: committed generated model drifts from openapi.snapshot.json:",
			);
			for (const line of issues.slice(0, 50)) console.error(`  ${line}`);
			if (issues.length > 50)
				console.error(`  ... and ${issues.length - 50} more`);
			console.error(
				"Regenerate with `bun --filter ./frontend api:generate` (or scripts/refresh-openapi), delete any stale files listed above (orval does not prune its output directory), and commit frontend/src/api/generated/model and frontend/src/api/generated/endpoints.ts with the snapshot change.",
			);
			process.exitCode = 1;
		} else {
			console.log(
				`check-generated-model: committed model matches the snapshot (${committed.length} files) and endpoints.ts matches the generated transport.`,
			);
		}
	}
} finally {
	rmSync(scratchDir, { recursive: true, force: true });
}
