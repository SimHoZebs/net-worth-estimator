#!/usr/bin/env node
// Generate frontend/src/mocks/safeSpendingSummary.ts from the backend
// November characterization golden so fixture values trace to production
// output instead of hand-picked numbers. Re-run after intentional golden
// changes: `node frontend/scripts/generate-safe-spending-fixture.mjs` from
// the repository root. scripts/safe-spending-fixture.test.mjs fails on drift.
import { readFileSync, writeFileSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

const here = dirname(fileURLToPath(import.meta.url));
const root = join(here, "..", "..");

export const GOLDEN_PATH =
	"backend/internal/safespending/testdata/characterization/novemberForecastFixture.json";
export const GOLDEN_CUT = "close-day";
export const MOCK_PATH = "frontend/src/mocks/safeSpendingSummary.ts";

function literal(value) {
	if (value === null || value === undefined) return "null";
	if (typeof value === "string") return JSON.stringify(value);
	if (typeof value === "number") return String(value);
	if (Array.isArray(value)) return value.length ? JSON.stringify(value) : "[]";
	throw new Error(`unsupported fixture value: ${JSON.stringify(value)}`);
}

function billLiteral(bill) {
	const fields = [
		"id",
		"transactionId",
		"actualDate",
		"scheduleId",
		"accountId",
		"name",
		"date",
		"amount",
		"status",
	];
	const lines = fields.map((field) => `\t\t${field}: ${literal(bill[field])},`);
	return `{\n${lines.join("\n")}\n\t}`;
}

export function renderSafeSpendingSummaryMock(cut) {
	const summary = cut.summary;
	const bills = (summary.bills ?? []).map(billLiteral).join(",\n\t");
	return `import type { SafeSpendingSummary } from "@/api/generated/model/safeSpendingSummary.ts";

// Generated from ${GOLDEN_PATH} cut "${cut.name}" (${cut.date}) by
// frontend/scripts/generate-safe-spending-fixture.mjs. Do not hand-edit the
// defaults: scripts/safe-spending-fixture.test.mjs pins them to the golden cut.
export function summaryFixture(
	overrides: Partial<SafeSpendingSummary> = {},
): SafeSpendingSummary {
	return {
		revision: "synthetic",
		cashAsOf: ${literal(summary.cashAsOf)},
		reasons: ${JSON.stringify(summary.reasons ?? [])},
		cashAvailable: ${literal(summary.cashAvailable)},
		bills: [
	${bills},
		],
		cycleFundingPayday: ${literal(summary.cycleFundingPayday)},
		payoffDate: ${literal(summary.payoffDate)},
		cycleStart: ${literal(summary.cycleStart)},
		cycleEnd: ${literal(summary.cycleEnd)},
		cycleReset: ${literal(summary.cycleReset)},
		daysUntilReset: ${summary.daysUntilReset},
		nextCycleEnd: ${literal(summary.nextCycleEnd)},
		incomeFunded: ${literal(summary.incomeFunded)},
		savingsAllowance: ${literal(summary.savingsAllowance)},
		fundingRoom: ${literal(summary.fundingRoom)},
		forecastCashRoom: ${literal(summary.forecastCashRoom)},
		nextCycleIncome: ${literal(summary.nextCycleIncome)},
		nextCycleDiscretionary: ${literal(summary.nextCycleDiscretionary)},
		paymentPeriodStart: ${literal(summary.paymentPeriodStart)},
		paidByPayday: ${literal(summary.paidByPayday)},
		unpaidByPayday: ${literal(summary.unpaidByPayday)},
		cashCushion: ${literal(summary.cashCushion)},
		effectiveCashAccountIds: ${JSON.stringify(summary.effectiveCashAccountIds ?? [])},
		effectiveCardAccountIds: ${JSON.stringify(summary.effectiveCardAccountIds ?? [])},
		effectiveBillScheduleIds: ${JSON.stringify(summary.effectiveBillScheduleIds ?? [])},
		...overrides,
	};
}
`;
}

function main() {
	const golden = JSON.parse(readFileSync(join(root, GOLDEN_PATH), "utf8"));
	const cut = golden.cuts.find((entry) => entry.name === GOLDEN_CUT);
	if (!cut) throw new Error(`cut ${GOLDEN_CUT} missing from ${GOLDEN_PATH}`);
	writeFileSync(join(root, MOCK_PATH), renderSafeSpendingSummaryMock(cut));
	console.log(`wrote ${MOCK_PATH} from ${GOLDEN_PATH} cut "${GOLDEN_CUT}"`);
}

if (process.argv[1] === fileURLToPath(import.meta.url)) main();
