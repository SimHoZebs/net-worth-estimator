import { describe, expect, it } from "vitest";
import { financialModelFixture } from "../mocks/financialModel.ts";
import { transactionFixture, projectionFixture } from "../mocks/projection.ts";
import type { TransactionResult } from "./result.ts";
import type { FundingGapLedgerEntry } from "../api/contracts.ts";
import { deriveFundingGaps, summarizeFundingGap } from "./fundingGaps.ts";

/** Server evidence for the default renovation shortfall fixture. */
function renovationEvidence(): {
	fundingAccountId: string;
	fundingAccountName: string;
	openingBalance: number;
	requiredAmount: number;
	availableAmount: number;
	unfulfilledAmount: number;
	windowStartDate: string;
	entries: FundingGapLedgerEntry[];
} {
	return {
		fundingAccountId: "checking",
		fundingAccountName: "Everyday checking",
		openingBalance: 18250,
		requiredAmount: 9000,
		availableAmount: 6350,
		unfulfilledAmount: 2650,
		windowStartDate: "2026-03-01",
		entries: [],
	};
}

function withEvidence(
	overrides: Partial<TransactionResult> = {},
	evidence: Partial<ReturnType<typeof renovationEvidence>> = {},
): TransactionResult {
	return transactionFixture({
		...overrides,
		fundingGap: { ...renovationEvidence(), ...evidence },
	});
}

describe("derive funding gaps", () => {
	it("maps server evidence for one golden projection", () => {
		// Contract test: the backend emits this evidence for a projection
		// with one unfulfilled event (see TestFundingGapEvidenceMatchesClientDerivation).
		// The mapper output must equal the client derivation captured before
		// the server took over the ledger.
		const oracle = [
			{
				id: "bigbill-2026-02-07-0",
				date: "2026-02-07",
				name: "Big bill",
				fundingAccount: { id: "checking", name: "Cash" },
				openingBalance: 1000,
				requiredAmount: 1500,
				availableAmount: 1200,
				unfulfilledAmount: 300,
				windowStartDate: "2026-02-01",
				transactions: [
					{
						id: "projected-salary-2026-02-05-0",
						date: "2026-02-05",
						name: "Salary",
						amount: 500,
						kind: "income",
					},
					{
						id: "projected-bill-2026-02-06-1",
						date: "2026-02-06",
						name: "Bill",
						amount: -300,
						kind: "other",
					},
				],
			},
		];
		const transactions = [
			{
				id: "salary",
				name: "Salary",
				amount: 500,
				amountKnown: true,
				fromId: null,
				toId: "checking",
				destinations: ["checking"],
				kind: "schedule" as const,
				startDate: "2026-02-05",
				endDate: null,
				annualIncrease: 0,
				enabled: true,
				readOnly: false,
				claimScheduleId: null,
				claimOccurrenceDate: null,
				postedDate: null,
				void: false,
				category: "INCOME",
			},
			{
				id: "bill",
				name: "Bill",
				amount: 300,
				amountKnown: true,
				fromId: "checking",
				toId: null,
				destinations: [],
				kind: "transaction" as const,
				startDate: "2026-02-06",
				endDate: null,
				annualIncrease: 0,
				enabled: true,
				readOnly: false,
				claimScheduleId: null,
				claimOccurrenceDate: null,
				postedDate: null,
				void: false,
			},
			{
				id: "bigbill",
				name: "Big bill",
				amount: 1500,
				amountKnown: true,
				fromId: "checking",
				toId: null,
				destinations: [],
				kind: "transaction" as const,
				startDate: "2026-02-07",
				endDate: null,
				annualIncrease: 0,
				enabled: true,
				readOnly: false,
				claimScheduleId: null,
				claimOccurrenceDate: null,
				postedDate: null,
				void: false,
			},
		];
		const projection = projectionFixture({
			points: [
				{ date: "2026-02-01", total: 1000, balances: { checking: 1000 } },
				{ date: "2026-02-05", total: 1500, balances: { checking: 1500 } },
				{ date: "2026-02-06", total: 1200, balances: { checking: 1200 } },
				{ date: "2026-02-07", total: 0, balances: { checking: 0 } },
			],
			transactions: [
				transactionFixture({
					date: "2026-02-05",
					transactionId: "salary",
					name: "Salary",
					requested: 500,
					realized: 500,
					fromId: null,
					toId: "checking",
					available: null,
					constraint: null,
					accountDeltas: [{ accountId: "checking", delta: 500 }],
					fulfillment: { unfulfilledAmount: 0 },
				}),
				transactionFixture({
					date: "2026-02-06",
					transactionId: "bill",
					name: "Bill",
					requested: 300,
					realized: 300,
					fromId: "checking",
					toId: null,
					available: null,
					constraint: null,
					accountDeltas: [{ accountId: "checking", delta: -300 }],
					fulfillment: { unfulfilledAmount: 0 },
				}),
				transactionFixture({
					date: "2026-02-07",
					transactionId: "bigbill",
					name: "Big bill",
					requested: 1500,
					realized: 1200,
					fromId: "checking",
					toId: null,
					available: 1200,
					constraint: "Protected account balance",
					accountDeltas: [{ accountId: "checking", delta: -1200 }],
					fulfillment: { unfulfilledAmount: 300 },
					fundingGap: {
						fundingAccountId: "checking",
						fundingAccountName: "Cash",
						openingBalance: 1000,
						requiredAmount: 1500,
						availableAmount: 1200,
						unfulfilledAmount: 300,
						windowStartDate: "2026-02-01",
						entries: [
							{
								id: "projected-salary-2026-02-05-0",
								transactionId: "salary",
								date: "2026-02-05",
								name: "Salary",
								amount: 500,
								flow: "income",
							},
							{
								id: "projected-bill-2026-02-06-1",
								transactionId: "bill",
								date: "2026-02-06",
								name: "Bill",
								amount: -300,
								flow: "expense",
							},
						],
					},
				}),
			],
		});
		const gaps = deriveFundingGaps({ transactions, projection });
		expect(gaps).toEqual(oracle);
		const summary = summarizeFundingGap(gaps[0]!);
		expect(summary.moneyIn).toBe(500);
		expect(summary.moneyOut).toBe(300);
		expect(summary.rows[0]?.balanceAfter).toBe(1500);
	});

	it("keeps evidence within the configured transaction selection", () => {
		const projection = projectionFixture({
			transactions: [
				withEvidence({ transactionId: "renovation" }),
				withEvidence({ transactionId: "other" }),
			],
		});
		expect(
			deriveFundingGaps({
				transactions: financialModelFixture.transactions,
				projection,
				transactionIds: [],
			}),
		).toEqual([]);
		const gaps = deriveFundingGaps({
			transactions: financialModelFixture.transactions,
			projection,
			transactionIds: ["other"],
		});
		expect(gaps.map((gap) => gap.id)).toEqual(["other-2026-03-06-0"]);
		expect(
			deriveFundingGaps({
				transactions: financialModelFixture.transactions,
				projection,
			}),
		).toHaveLength(2);
	});

	it("renders server opening and coverage without re-deriving the ledger", () => {
		const projection = projectionFixture({
			points: [
				{ date: "2026-02-20", total: 0, balances: { checking: 4550 } },
				{ date: "2026-03-01", total: 0, balances: { checking: 10150 } },
				{ date: "2026-03-05", total: 0, balances: { checking: 6350 } },
				{ date: "2026-03-06", total: 0, balances: { checking: 6350 } },
			],
			transactions: [
				withEvidence(
					{
						date: "2026-03-06",
						transactionId: "renovation",
						name: "Home renovation",
						requested: 9000,
						realized: 6350,
						fulfillment: { unfulfilledAmount: 2650 },
					},
					{
						openingBalance: 4550,
						requiredAmount: 9000,
						availableAmount: 6350,
						unfulfilledAmount: 2650,
						windowStartDate: "2026-03-01",
						entries: [
							{
								id: "projected-salary-2026-03-01-0",
								transactionId: "salary",
								date: "2026-03-01",
								name: "Salary",
								amount: 5600,
								flow: "income",
							},
							{
								id: "projected-spend-2026-03-05-1",
								transactionId: "spend",
								date: "2026-03-05",
								name: "Housing and living",
								amount: -3800,
								flow: "expense",
							},
						],
					},
				),
			],
		});
		const gaps = deriveFundingGaps({
			transactions: financialModelFixture.transactions,
			projection,
		});
		expect(gaps).toHaveLength(1);
		expect(gaps[0]?.openingBalance).toBe(4550);
		const summary = summarizeFundingGap(gaps[0]!);
		expect(summary.available).toBe(6350);
		expect(summary.shortfall).toBe(2650);
	});

	it("passes server ledger days and amounts through untouched", () => {
		const projection = projectionFixture({
			transactions: [
				withEvidence(
					{
						date: "2026-01-06",
						requested: 1000,
						realized: 957.9,
						fulfillment: { unfulfilledAmount: 42.1 },
					},
					{
						fundingAccountId: "checking",
						fundingAccountName: "Everyday checking",
						openingBalance: 1000,
						requiredAmount: 1000,
						availableAmount: 957.9,
						unfulfilledAmount: 42.1,
						windowStartDate: "2026-01-01",
						entries: [
							{
								id: "recorded-cross-boundary-charge",
								transactionId: "cross-boundary-charge",
								date: "2026-01-05",
								name: "Corner Store",
								amount: -42.1,
								flow: "expense",
							},
						],
					},
				),
			],
		});
		const [gap] = deriveFundingGaps({
			transactions: financialModelFixture.transactions,
			projection,
		});
		expect(gap?.transactions).toEqual([
			expect.objectContaining({
				date: "2026-01-05",
				name: "Corner Store",
				amount: -42.1,
			}),
		]);
		const summary = summarizeFundingGap(gap!);
		expect(summary.moneyOut).toBe(42.1);
		expect(summary.rows[0]?.balanceAfter).toBeCloseTo(957.9);
	});

	it("uses server fulfillment amounts instead of a recomputed balance", () => {
		const projection = projectionFixture({
			transactions: [withEvidence()],
		});
		const [gap] = deriveFundingGaps({
			transactions: financialModelFixture.transactions,
			projection,
		});
		expect(gap).toBeDefined();
		const summary = summarizeFundingGap(gap!);
		expect(summary.available).toBe(6350);
		expect(summary.shortfall).toBe(2650);
		expect(summary.coveredAmount).toBe(6350);
		// The explanatory ledger has a different balance; it cannot hide or
		// change the backend's funding assessment (for example, a source floor).
		expect(gap!.openingBalance).not.toBe(summary.available);
	});

	it.each([
		{
			name: "nonreportable residual",
			fulfillment: { unfulfilledAmount: 0 },
		},
		{ name: "missing assessment", fulfillment: undefined },
	])("does not invent a funding gap for $name", ({ fulfillment }) => {
		const projection = projectionFixture({
			transactions: [transactionFixture({ fulfillment })],
		});
		expect(
			deriveFundingGaps({
				transactions: financialModelFixture.transactions,
				projection,
			}),
		).toEqual([]);
	});

	it("retains a reportable gap when requested and realized public amounts match", () => {
		const projection = projectionFixture({
			transactions: [
				withEvidence(
					{
						requested: 100,
						realized: 100,
						available: 100,
						fulfillment: { unfulfilledAmount: 1 },
					},
					{
						requiredAmount: 100,
						availableAmount: 100,
						unfulfilledAmount: 1,
					},
				),
			],
		});
		const gaps = deriveFundingGaps({
			transactions: financialModelFixture.transactions,
			projection,
		});
		expect(gaps).toHaveLength(1);
		expect(summarizeFundingGap(gaps[0]!).shortfall).toBe(1);
	});

	it("does not hide annual-limit shortfalls when the account has enough cash", () => {
		const projection = projectionFixture({
			transactions: [
				withEvidence(
					{
						constraintTypes: ["action-limit"],
						available: 500,
						requested: 1000,
						realized: 500,
					},
					{
						requiredAmount: 1000,
						availableAmount: 500,
						unfulfilledAmount: 500,
					},
				),
			],
		});
		const gaps = deriveFundingGaps({
			transactions: financialModelFixture.transactions,
			projection,
		});
		expect(gaps).toHaveLength(1);
		expect(summarizeFundingGap(gaps[0]!).shortfall).toBe(500);
	});

	it("keeps the server ledger entries in order", () => {
		const date = "2026-03-06";
		const projection = projectionFixture({
			transactions: [
				withEvidence(
					{ date },
					{
						requiredAmount: 9000,
						availableAmount: 6350,
						unfulfilledAmount: 2650,
						entries: [
							{
								id: "projected-prior-income-2026-03-06-0",
								transactionId: "prior-income",
								date,
								name: "Prior income",
								amount: 500,
								flow: "income",
							},
						],
					},
				),
			],
		});
		const gaps = deriveFundingGaps({
			transactions: financialModelFixture.transactions,
			projection,
		});
		expect(gaps).toHaveLength(1);
		expect(
			gaps[0]?.transactions.map((transaction) => transaction.amount),
		).toEqual([500]);
		expect(summarizeFundingGap(gaps[0]!).shortfall).toBe(2650);
	});
});

describe("funding gap identity", () => {
	it("keeps ids unique when fragments of one occurrence both fall short", () => {
		const projection = projectionFixture({
			transactions: [
				withEvidence({ transactionId: "split", date: "2026-03-06" }),
				withEvidence({ transactionId: "split", date: "2026-03-06" }),
			],
		});
		const gaps = deriveFundingGaps({
			transactions: financialModelFixture.transactions,
			projection,
		});
		expect(gaps.map((gap) => gap.id)).toEqual([
			"split-2026-03-06-0",
			"split-2026-03-06-1",
		]);
		expect(new Set(gaps.map((gap) => gap.id)).size).toBe(gaps.length);
	});
});
