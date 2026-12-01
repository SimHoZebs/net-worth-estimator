import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it } from "vitest";
import { summaryFixture } from "@/mocks/safeSpendingSummary.ts";
import type { SafeSpendingBill } from "@/api/generated/model/safeSpendingBill.ts";
import type { SafeSpendingSummary } from "@/api/generated/model/safeSpendingSummary.ts";
import { SafeSpendingBudget } from "./SafeSpendingBudget.tsx";
import { SafeSpendingPayday } from "./SafeSpendingPayday.tsx";

// Rendered-output pins for outputs not already covered by the targeted
// assertions in SafeSpendingBudget.test.tsx / SafeSpendingPayday.test.tsx /
// SafeSpendingCyclePanel.test.tsx. Full-markup snapshots pin every displayed
// amount and label. Uses the shared summaryFixture mock.

const rentBill: SafeSpendingBill = {
	id: "schedule:rent:2026-11-21",
	transactionId: null,
	actualDate: null,
	scheduleId: "rent",
	accountId: "main",
	name: "rent",
	date: "2026-11-21",
	amount: 91.08,
	status: "unpaid",
};

// docs "November 17 example" fully-populated summary.
const fullSummary: SafeSpendingSummary = summaryFixture({
	cashAsOf: "2026-11-17",
	payday: "2026-11-30",
	cycleFundingPayday: "2026-11-30",
	payoffDate: "2026-11-30",
	paymentPeriodStart: "2026-10-31",
	cycleStart: "2026-10-20",
	cycleEnd: "2026-11-19",
	cycleReset: "2026-11-20",
	daysUntilReset: 3,
	nextCycleEnd: "2026-12-19",
	checkingAvailable: 300.92,
	expectedPay: 7449.65,
	prePaydayBills: 91.08,
	paydayBills: 0,
	statementReserve: 2890.56,
	prePaydayRoom: 300.92,
	postIncomeRoom: 4860.01,
	incomeFunded: 4559.09,
	savingsAllowance: 4059.09,
	fundingRoom: 4951.09,
	nextCycleIncome: 3395,
	nextCycleCarryover: 4951.09,
	nextCycleDiscretionary: 8346.09,
	forecastCashRoom: 300.92,
	paidByPayday: 0,
	unpaidByPayday: 91.08,
	bills: [rentBill],
});

// Shortfall / unknown: negative funding, missing cash evidence, unknown bills,
// no funding paycheck, negative next-cycle projection.
const shortfallSummary: SafeSpendingSummary = summaryFixture({
	cashAsOf: "2026-11-17",
	payday: "2026-11-30",
	cycleFundingPayday: null,
	payoffDate: "2026-11-30",
	paymentPeriodStart: "2026-10-31",
	cycleReset: "2026-11-20",
	daysUntilReset: 3,
	nextCycleEnd: "2026-12-19",
	checkingAvailable: null,
	reasons: ["cash-baseline-missing", "obligation-amount-unavailable"],
	incomeFunded: -110,
	savingsAllowance: -610,
	fundingRoom: -110,
	nextCycleIncome: -180,
	nextCycleCarryover: 100,
	nextCycleDiscretionary: -80,
	forecastCashRoom: -50,
	paidByPayday: 0,
	unpaidByPayday: null,
	bills: [
		{
			...rentBill,
			id: "schedule:rent:unknown",
			amount: null,
			status: "unknown",
		},
	],
});

describe("rendered output snapshots", () => {
	it("SafeSpendingBudget pins every rendered amount and label for a full summary", () => {
		const html = renderToStaticMarkup(
			<SafeSpendingBudget summary={fullSummary} savingsTarget={500} />,
		);
		expect(html).toMatchSnapshot();
	});

	it("SafeSpendingBudget pins every rendered amount and label for a shortfall/unknown summary", () => {
		const html = renderToStaticMarkup(
			<SafeSpendingBudget summary={shortfallSummary} savingsTarget={500} />,
		);
		expect(html).toMatchSnapshot();
	});

	it("SafeSpendingPayday pins every rendered amount and label for a full summary", () => {
		const html = renderToStaticMarkup(
			<SafeSpendingPayday summary={fullSummary} />,
		);
		expect(html).toMatchSnapshot();
	});

	it("SafeSpendingPayday pins every rendered amount and label for a shortfall/unknown summary", () => {
		const html = renderToStaticMarkup(
			<SafeSpendingPayday summary={shortfallSummary} />,
		);
		expect(html).toMatchSnapshot();
	});
});
