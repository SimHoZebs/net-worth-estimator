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
	if (typeof value === "boolean") return value ? "true" : "false";
	if (Array.isArray(value)) return value.length ? JSON.stringify(value) : "[]";
	throw new Error(`unsupported fixture value: ${JSON.stringify(value)}`);
}

function indent(text, depth) {
	const pad = "\t".repeat(depth);
	return text
		.split("\n")
		.map((line) => (line ? pad + line : line))
		.join("\n");
}

function billLiteral(bill) {
	const fields = [
		"id",
		"transactionId",
		"scheduleId",
		"name",
		"date",
		"amount",
		"status",
	];
	const lines = fields.map((field) => `${field}: ${literal(bill[field])},`);
	return `{\n${indent(lines.join("\n"), 1)}\n}`;
}

function statementLiteral(statement) {
	const fields = [
		"cardAccountId",
		"start",
		"close",
		"amount",
		"kind",
		"outstanding",
	];
	const lines = fields.map(
		(field) => `${field}: ${literal(statement[field])},`,
	);
	return `{\n${indent(lines.join("\n"), 1)}\n}`;
}

function dueItemLiteral(item) {
	const fields = [
		"kind",
		"date",
		"amount",
		"billId",
		"name",
		"cardAccountId",
		"purchaseId",
	];
	const lines = fields
		.filter((field) => item[field] !== undefined)
		.map((field) => `${field}: ${literal(item[field])},`);
	return `{\n${indent(lines.join("\n"), 1)}\n}`;
}

function purchaseDrawLiteral(draw) {
	const fields = ["purchaseId", "amount", "kind"];
	const lines = fields.map((field) => `${field}: ${literal(draw[field])},`);
	return `{${lines.join("")}}`;
}

function paycheckLiteral(paycheck) {
	const statements = (paycheck.statements ?? [])
		.map(statementLiteral)
		.join(",\n");
	const bills = (paycheck.bills ?? []).map(billLiteral).join(",\n");
	return `{
\tdate: ${literal(paycheck.date)},
\tamount: ${literal(paycheck.amount)},
\treceived: ${literal(paycheck.received)},
\tstatements: [
${indent(statements, 2)}
\t],
\tbillsPaid: ${literal(paycheck.billsPaid)},
\tbillsScheduled: ${literal(paycheck.billsScheduled)},
\tbills: [
${indent(bills, 2)}
\t],
\tsavingsGoal: ${literal(paycheck.savingsGoal)},
\tleft: ${literal(paycheck.left)},
\tcashLow: ${literal(paycheck.cashLow)},
\tpurchases: [${(paycheck.purchases ?? []).map(purchaseDrawLiteral).join(",")}],
\tpurchasesTotal: ${literal(paycheck.purchasesTotal ?? 0)},
}`;
}

export function renderSafeSpendingSummaryMock(cut) {
	const summary = cut.summary;
	const cash = summary.cash ?? {};
	const dueItems = (cash.dueItems ?? []).map(dueItemLiteral).join(",\n");
	const paychecks = (summary.paychecks ?? [])
		.map(paycheckLiteral)
		.join(",\n\t");
	return `import type { SafeSpendingSummary } from "@/api/generated/model/safeSpendingSummary.ts";

// Generated from ${GOLDEN_PATH} cut "${cut.name}" (${cut.date}) by
// frontend/scripts/generate-safe-spending-fixture.mjs. Do not hand-edit the
// defaults: scripts/safe-spending-fixture.test.mjs pins them to the golden cut.
export function summaryFixture(
	overrides: Partial<SafeSpendingSummary> = {},
): SafeSpendingSummary {
	return {
		cashAsOf: ${literal(summary.cashAsOf)},
		reasons: ${JSON.stringify(summary.reasons ?? [])},
		cash: {
			available: ${literal(cash.available)},
			paycheckToday: ${literal(cash.paycheckToday)},
			dueBeforeNextPaycheck: ${literal(cash.dueBeforeNextPaycheck)},
			spare: ${literal(cash.spare)},
			dueItems: ${dueItems ? `[\n${indent(dueItems, 1)}\n]` : "[]"},
		},
		paychecks: [
	${paychecks},
		],
		periodStart: ${literal(summary.periodStart)},
		nextPaycheck: ${literal(summary.nextPaycheck)},
		forecastCashRoom: ${literal(summary.forecastCashRoom)},
		effectiveCashAccountIds: ${JSON.stringify(summary.effectiveCashAccountIds ?? [])},
		effectiveCardAccountIds: ${JSON.stringify(summary.effectiveCardAccountIds ?? [])},
		effectiveBillScheduleIds: ${JSON.stringify(summary.effectiveBillScheduleIds ?? [])},
		effectiveIncomeScheduleIds: ${JSON.stringify(summary.effectiveIncomeScheduleIds ?? [])},
		candidateBillScheduleIds: ${JSON.stringify(summary.candidateBillScheduleIds ?? [])},
		candidateIncomeScheduleIds: ${JSON.stringify(summary.candidateIncomeScheduleIds ?? [])},
		candidateCardAccountIds: ${JSON.stringify(summary.candidateCardAccountIds ?? [])},
		candidateCashAccountIds: ${JSON.stringify(summary.candidateCashAccountIds ?? [])},
		shownPaychecks: ${JSON.stringify(summary.shownPaychecks ?? [])},
		plannedPurchases: ${JSON.stringify(summary.plannedPurchases ?? [])},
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
