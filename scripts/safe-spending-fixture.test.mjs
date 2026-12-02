// The frontend Safe Spending mock must trace to the backend November golden.
// This check lives outside the frontend tree because the Vercel build
// excludes backend/, so the frontend type check cannot import the golden.
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { dirname, join } from "node:path";
import { test } from "node:test";
import { fileURLToPath } from "node:url";
import {
	GOLDEN_CUT,
	GOLDEN_PATH,
	MOCK_PATH,
	renderSafeSpendingSummaryMock,
} from "../frontend/scripts/generate-safe-spending-fixture.mjs";

const root = join(dirname(fileURLToPath(import.meta.url)), "..");

// The committed mock is formatted by oxfmt; compare content, not layout.
// String literals stay verbatim so a change inside a value is never folded.
function normalize(source) {
	return source
		.split(/("(?:[^"\\]|\\.)*")/)
		.map((part, index) =>
			index % 2 === 1
				? part
				: part
						.replace(/\/\/[^\n]*/g, "")
						.replace(/\s+/g, "")
						.replace(/,([}\]])/g, "$1"),
		)
		.join("")
		.replace(/,([}\]])/g, "$1");
}

test("the Safe Spending mock matches the November golden cut", () => {
	const golden = JSON.parse(readFileSync(join(root, GOLDEN_PATH), "utf8"));
	const cut = golden.cuts.find((entry) => entry.name === GOLDEN_CUT);
	assert.ok(cut, `cut ${GOLDEN_CUT} missing from ${GOLDEN_PATH}`);
	assert.equal(
		normalize(readFileSync(join(root, MOCK_PATH), "utf8")),
		normalize(renderSafeSpendingSummaryMock(cut)),
		"frontend/src/mocks/safeSpendingSummary.ts drifted from the golden; rerun frontend/scripts/generate-safe-spending-fixture.mjs",
	);
});
