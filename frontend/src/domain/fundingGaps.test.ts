import { describe, expect, it } from "vitest";
import { financialModelFixture } from "../mocks/financialModel.ts";
import { transactionFixture, projectionFixture } from "../mocks/projection.ts";
import { deriveFundingGaps, summarizeFundingGap } from "./fundingGaps.ts";

describe("derive funding gaps", () => {
	it("keeps evidence within the configured transaction selection", () => {
		const projection = projectionFixture({
			transactions: [
				transactionFixture(),
				transactionFixture({ transactionId: "other" }),
			],
		});
		expect(
			deriveFundingGaps({
				accounts: financialModelFixture.accounts,
				transactions: financialModelFixture.transactions,
				startDate: financialModelFixture.startDate,
				projection,
				transactionIds: [],
			}),
		).toEqual([]);
		const gaps = deriveFundingGaps({
			accounts: financialModelFixture.accounts,
			transactions: financialModelFixture.transactions,
			startDate: financialModelFixture.startDate,
			projection,
			transactionIds: ["other"],
		});
		expect(gaps.map((gap) => gap.id)).toEqual(["other-2026-03-06-0"]);
		expect(
			deriveFundingGaps({
				accounts: financialModelFixture.accounts,
				transactions: financialModelFixture.transactions,
				startDate: financialModelFixture.startDate,
				projection,
				transactionIds: null,
			}),
		).toHaveLength(2);
	});

	it("opens the window before the failure month without double-counting", () => {
		const data = {
			...financialModelFixture,
			startDate: "2026-01-31",
			accounts: financialModelFixture.accounts.map((account) =>
				account.id === "checking" ? { ...account, balance: 4200 } : account,
			),
		};
		const projection = projectionFixture({
			points: [
				{ date: "2026-02-20", total: 0, balances: { checking: 4550 } },
				{ date: "2026-03-01", total: 0, balances: { checking: 10150 } },
				{ date: "2026-03-05", total: 0, balances: { checking: 6350 } },
				{ date: "2026-03-06", total: 0, balances: { checking: 6350 } },
			],
			transactions: [
				transactionFixture({
					date: "2026-03-01",
					transactionId: "salary",
					name: "Salary",
					requested: 5600,
					realized: 5600,
					fromId: null,
					toId: "checking",
					available: 10150,
					constraint: null,
					accountDeltas: [{ accountId: "checking", delta: 5600 }],
				}),
				transactionFixture({
					date: "2026-03-05",
					transactionId: "spend",
					name: "Housing and living",
					requested: 3800,
					realized: 3800,
					fromId: "checking",
					toId: null,
					available: 6350,
					constraint: null,
					accountDeltas: [{ accountId: "checking", delta: -3800 }],
				}),
				transactionFixture({
					date: "2026-03-06",
					transactionId: "renovation",
					name: "Home renovation",
					requested: 9000,
					realized: 6350,
					fromId: "checking",
					toId: null,
					available: 6350,
					constraint: "Protected account balance",
					accountDeltas: [{ accountId: "checking", delta: -6350 }],
				}),
			],
		});
		const gaps = deriveFundingGaps({
			accounts: data.accounts,
			transactions: data.transactions,
			startDate: data.startDate,
			projection,
		});
		expect(gaps).toHaveLength(1);
		expect(gaps[0]?.openingBalance).toBe(4550);
		// The card filters on the recomputed summary: it must agree with the
		// simulation instead of applying the window's salary twice.
		const summary = summarizeFundingGap(gaps[0]!);
		expect(summary.available).toBe(6350);
		expect(summary.shortfall).toBe(2650);
	});

	it("counts a cross-boundary posted movement once on its Posted day", () => {
		const saved = {
			id: "cross-boundary-charge",
			name: "Corner Store",
			amount: 42.1,
			amountKnown: true,
			fromId: "checking",
			toId: null,
			destinations: [],
			kind: "transaction" as const,
			startDate: "2026-01-01",
			endDate: null,
			annualIncrease: 0,
			enabled: true,
			readOnly: true,
			claimScheduleId: null,
			claimOccurrenceDate: null,
			postedDate: "2026-01-05",
			pending: false,
			void: false,
			syncOwned: true,
		};
		const projection = projectionFixture({
			transactions: [
				transactionFixture({
					transactionId: saved.id,
					name: saved.name,
					date: saved.postedDate,
					requested: saved.amount,
					realized: saved.amount,
					available: saved.amount,
					constraint: null,
					accountDeltas: [{ accountId: "checking", delta: -saved.amount }],
				}),
				transactionFixture({
					date: "2026-01-06",
					requested: 1000,
					realized: 957.9,
					available: 957.9,
					accountDeltas: [{ accountId: "checking", delta: -957.9 }],
				}),
			],
		});
		const [gap] = deriveFundingGaps({
			accounts: financialModelFixture.accounts.map((account) =>
				account.id === "checking" ? { ...account, balance: 1000 } : account,
			),
			transactions: [saved],
			startDate: "2026-01-02",
			projection,
		});
		expect(gap?.transactions).toEqual([
			expect.objectContaining({
				date: "2026-01-05",
				name: saved.name,
				amount: -42.1,
			}),
		]);
		const summary = summarizeFundingGap(gap!);
		expect(summary.moneyOut).toBe(42.1);
		expect(summary.rows[0]?.balanceAfter).toBeCloseTo(957.9);
	});

	it("keeps owner evidence on its Occurred day when postedDate differs", () => {
		const saved = {
			id: "owner-charge",
			name: "Owner purchase",
			amount: 42.1,
			amountKnown: true,
			fromId: "checking",
			toId: null,
			destinations: [],
			kind: "transaction" as const,
			startDate: "2026-01-01",
			endDate: null,
			annualIncrease: 0,
			enabled: true,
			readOnly: false,
			claimScheduleId: null,
			claimOccurrenceDate: null,
			postedDate: "2026-01-05",
			pending: false,
			void: false,
			syncOwned: false,
		};
		const [gap] = deriveFundingGaps({
			accounts: financialModelFixture.accounts.map((account) =>
				account.id === "checking" ? { ...account, balance: 1000 } : account,
			),
			transactions: [saved],
			startDate: "2026-01-02",
			projection: projectionFixture({
				transactions: [
					transactionFixture({
						date: "2026-01-06",
						requested: 1000,
						realized: 957.9,
						available: 957.9,
						accountDeltas: [{ accountId: "checking", delta: -957.9 }],
					}),
				],
			}),
		});
		expect(gap?.transactions).toEqual([
			expect.objectContaining({
				date: "2026-01-01",
				name: saved.name,
				amount: -42.1,
			}),
		]);
		const summary = summarizeFundingGap(gap!);
		expect(summary.moneyOut).toBe(42.1);
		expect(summary.rows[0]?.balanceAfter).toBeCloseTo(957.9);
	});

	it("uses fulfillment amounts instead of the reconstructed account balance", () => {
		const projection = projectionFixture({
			transactions: [transactionFixture()],
		});
		const [gap] = deriveFundingGaps({
			accounts: financialModelFixture.accounts,
			transactions: financialModelFixture.transactions,
			startDate: financialModelFixture.startDate,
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
				accounts: financialModelFixture.accounts,
				transactions: financialModelFixture.transactions,
				startDate: financialModelFixture.startDate,
				projection,
			}),
		).toEqual([]);
	});

	it("retains a reportable gap when requested and realized public amounts match", () => {
		const projection = projectionFixture({
			transactions: [
				transactionFixture({
					requested: 100,
					realized: 100,
					available: 100,
					fulfillment: { unfulfilledAmount: 1 },
				}),
			],
		});
		const gaps = deriveFundingGaps({
			accounts: financialModelFixture.accounts,
			transactions: financialModelFixture.transactions,
			startDate: financialModelFixture.startDate,
			projection,
		});
		expect(gaps).toHaveLength(1);
		expect(summarizeFundingGap(gaps[0]!).shortfall).toBe(1);
	});

	it("does not hide annual-limit shortfalls when the account has enough cash", () => {
		const projection = projectionFixture({
			transactions: [
				transactionFixture({
					constraintTypes: ["action-limit"],
					available: 500,
					requested: 1000,
					realized: 500,
				}),
			],
		});
		const gaps = deriveFundingGaps({
			accounts: financialModelFixture.accounts,
			transactions: financialModelFixture.transactions,
			startDate: financialModelFixture.startDate,
			projection,
		});
		expect(gaps).toHaveLength(1);
		expect(summarizeFundingGap(gaps[0]!).shortfall).toBe(500);
	});

	it("excludes later same-day deposits from the explanatory ledger", () => {
		const date = "2026-03-06";
		const projection = projectionFixture({
			transactions: [
				transactionFixture({
					date,
					transactionId: "prior-income",
					fromId: null,
					toId: "checking",
					requested: 500,
					realized: 500,
					accountDeltas: [{ accountId: "checking", delta: 500 }],
				}),
				transactionFixture({ date }),
				transactionFixture({
					date,
					transactionId: "later-income",
					fromId: null,
					toId: "checking",
					requested: 10000,
					realized: 10000,
					accountDeltas: [{ accountId: "checking", delta: 10000 }],
				}),
			],
		});
		const gaps = deriveFundingGaps({
			accounts: financialModelFixture.accounts,
			transactions: financialModelFixture.transactions,
			startDate: "2026-01-31",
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
				transactionFixture({ transactionId: "split", date: "2026-03-06" }),
				transactionFixture({ transactionId: "split", date: "2026-03-06" }),
			],
		});
		const gaps = deriveFundingGaps({
			accounts: financialModelFixture.accounts,
			transactions: financialModelFixture.transactions,
			startDate: financialModelFixture.startDate,
			projection,
		});
		expect(gaps.map((gap) => gap.id)).toEqual([
			"split-2026-03-06-0",
			"split-2026-03-06-1",
		]);
		expect(new Set(gaps.map((gap) => gap.id)).size).toBe(gaps.length);
	});
});
