import { describe, expect, it } from "vitest";
import { financialModelFixture } from "@/mocks/financialModel.ts";
import { transaction } from "@/mocks/safeSpendingTestBuilders.ts";
import {
	spendingActivity,
	spendingReviewFixture,
	spendingRow,
} from "@/mocks/spendingReview.ts";
import type { Account } from "@/domain/model.ts";
import {
	reviewTransactionsById,
	spendingActivityRowToAccountTransaction,
	toSafeSpendingActivity,
} from "./safeSpendingActivity.ts";

const checking = financialModelFixture.accounts[0]!;
const card: Account = {
	...financialModelFixture.accounts[5]!,
	id: "card",
	name: "Test card",
	kind: "credit_card",
	maxBalance: null,
};
const accounts = [checking, card];

describe("server spending activity adapter", () => {
	it("passes server totals and per-card figures through untouched", () => {
		const result = toSafeSpendingActivity({
			activity: spendingActivity({
				spending: [
					spendingRow("known-card", { amount: 10, spendingAmount: 10 }),
					spendingRow("unknown-cash", {
						amount: 0,
						spendingAmount: 0,
						spendingAmountUnknown: true,
						amountKnown: false,
						sourceAccountId: checking.id,
					}),
				],
				byCard: [{ id: card.id, name: "Test card", amount: 10 }],
				total: null,
				cashPayments: [
					spendingRow("unknown-payment", {
						amount: 0,
						flow: "transfer",
						spendingAmount: 0,
						amountKnown: false,
						sourceAccountId: checking.id,
						destinations: [card.id],
					}),
				],
				cashPaymentsTotal: null,
				count: 3,
			}),
			savedTransactions: [
				transaction("known-card"),
				transaction("unknown-cash", { fromId: checking.id }),
				transaction("unknown-payment", { fromId: checking.id }),
			],
			accounts,
			order: "newest",
		});
		expect(result.summary.total).toBeNull();
		expect(result.summary.byCard).toEqual([
			{ id: card.id, name: "Test card", amount: 10 },
		]);
		expect(result.cashPaymentsTotal).toBeNull();
		expect(result.count).toBe(3);
	});

	it("joins saved rows for route names, refunds, and pending state", () => {
		const result = toSafeSpendingActivity({
			activity: spendingActivity({
				spending: [
					spendingRow("refund", {
						direction: "in",
						flow: "income",
						amount: 20,
						spendingAmount: -20,
						sourceAccountId: null,
						destinations: [card.id],
					}),
					spendingRow("pending-charge", {
						amount: 12.34,
						spendingAmount: 12.34,
						pending: true,
					}),
				],
				total: -7.66,
				count: 2,
			}),
			savedTransactions: [
				transaction("refund", {
					fromId: null,
					toId: card.id,
					destinations: [card.id],
					amount: 20,
					category: "FOOD_AND_DRINK_DINING_OUT",
				}),
				transaction("pending-charge", {
					amount: 12.34,
					pending: true,
					enabled: false,
					syncOwned: true,
				}),
			],
			accounts,
			order: "newest",
		});
		expect(result.spending).toHaveLength(2);
		const refund = result.spending.find(
			(row) => row.transactionId === "refund",
		);
		expect(refund).toMatchObject({
			direction: "in",
			spendingAmount: -20,
			from: "External income",
			to: "Test card",
			counterparty: "External income",
		});
		const pending = result.spending.find(
			(row) => row.transactionId === "pending-charge",
		);
		expect(pending).toMatchObject({ pending: true, amount: 12.34 });
	});

	it("sorts adapted rows by the display order with stable ties", () => {
		const make = (order: "newest" | "oldest") =>
			toSafeSpendingActivity({
				activity: spendingActivity({
					spending: [
						spendingRow("noon", {
							sortDate: "2026-11-10T12:00:00Z",
							date: "2026-11-10",
						}),
						spendingRow("morning", {
							sortDate: "2026-11-10T09:00:00Z",
							date: "2026-11-10",
						}),
						spendingRow("evening", {
							sortDate: "2026-11-10T15:00:00Z",
							date: "2026-11-10",
						}),
					],
					count: 3,
				}),
				savedTransactions: [
					transaction("noon"),
					transaction("morning"),
					transaction("evening"),
				],
				accounts,
				order,
			});
		expect(make("newest").spending.map((row) => row.transactionId)).toEqual([
			"evening",
			"noon",
			"morning",
		]);
		expect(make("oldest").spending.map((row) => row.transactionId)).toEqual([
			"morning",
			"noon",
			"evening",
		]);
	});

	it("serves past-period drill rows from anchored activity, never from saved rows", () => {
		const byId = reviewTransactionsById({
			review: spendingReviewFixture({
				groups: [
					{
						group: "FOOD_AND_DRINK",
						total: 30,
						count: 2,
						average: 15,
						typical: null,
						needsCategoryTotal: 0,
						needsCategoryCount: 0,
						needsCategoryTransactionIds: [],
						categories: [
							{
								category: "FOOD_AND_DRINK_GROCERIES",
								total: 30,
								count: 2,
								average: 15,
								typical: null,
								transactionIds: ["in-activity", "anchored-only"],
							},
						],
						transactionIds: ["in-activity", "anchored-only"],
					},
				],
				activity: spendingActivity({
					spending: [
						spendingRow("in-activity", {
							amount: 25,
							spendingAmount: 25,
						}),
					],
					total: 25,
					count: 1,
				}),
				anchoredActivity: [
					spendingRow("anchored-only", {
						amount: 5,
						spendingAmount: 5,
						direction: "out",
						sourceAccountId: checking.id,
						date: "2026-11-12",
						sortDate: "2026-11-12T00:00:00Z",
					}),
				],
			}),
			savedTransactions: [
				transaction("in-activity", { amount: 10 }),
				transaction("anchored-only", {
					amount: 999,
					fromId: checking.id,
					startDate: "2026-11-12",
				}),
			],
			accounts,
		});
		expect(byId.get("in-activity")?.amount).toBe(25);
		expect(byId.get("anchored-only")).toMatchObject({
			transactionId: "anchored-only",
			amount: 5,
			spendingAmount: 5,
			direction: "out",
			date: "2026-11-12",
			counterparty: "External spending",
		});
	});

	it("prefers the saved row's display-remapped endpoints over raw server ids", () => {
		const displayAccounts: Account[] = [
			{ ...checking, id: "checking-display", name: "Everyday checking" },
			{ ...card, id: "card-display", name: "Display card" },
		];
		const row = spendingRow("remapped", {
			flow: "transfer",
			spendingAmount: 0,
			sourceAccountId: "raw-checking",
			destinations: ["raw-card"],
		});
		const saved = transaction("remapped", {
			fromId: "checking-display",
			toId: "card-display",
			destinations: ["card-display"],
		});
		const adapted = spendingActivityRowToAccountTransaction({
			row,
			saved,
			accounts: displayAccounts,
		});
		expect(adapted).toMatchObject({
			from: "Everyday checking",
			to: "Display card",
			counterparty: "Display card",
		});
		// Without a saved row the raw server ids name nothing in the
		// display account list.
		const orphan = spendingActivityRowToAccountTransaction({
			row,
			saved: undefined,
			accounts: displayAccounts,
		});
		expect(orphan.from).toBe("Unknown account");
		expect(orphan.to).toBe("Unknown account");
	});

	it("passes server-signed anchored amounts through untouched", () => {
		const byId = reviewTransactionsById({
			review: spendingReviewFixture({
				anchoredActivity: [
					spendingRow("refund-only", {
						direction: "in",
						flow: "income",
						amount: 20,
						spendingAmount: -20,
						sourceAccountId: null,
						destinations: [checking.id],
					}),
					spendingRow("pay-only", {
						direction: "in",
						flow: "income",
						amount: 500,
						spendingAmount: 0,
						sourceAccountId: null,
						destinations: [checking.id],
					}),
					spendingRow("unknown-only", {
						amount: 0,
						spendingAmount: 0,
						spendingAmountUnknown: true,
						amountKnown: false,
						sourceAccountId: checking.id,
					}),
				],
				activity: spendingActivity({
					cashPayments: [
						spendingRow("transfer-only", {
							flow: "transfer",
							spendingAmount: 0,
							amount: 80,
							amountKnown: false,
							sourceAccountId: checking.id,
							destinations: [card.id],
						}),
					],
				}),
			}),
			savedTransactions: [
				transaction("refund-only", { amount: 999, category: "INCOME" }),
				transaction("pay-only", { amount: 999 }),
				transaction("unknown-only", { amount: 999, amountKnown: true }),
				transaction("transfer-only", { amount: 999, amountKnown: true }),
			],
			accounts,
		});
		expect(byId.get("refund-only")).toMatchObject({
			direction: "in",
			spendingAmount: -20,
			spendingAmountUnknown: false,
		});
		expect(byId.get("pay-only")?.spendingAmount).toBe(0);
		expect(byId.get("unknown-only")).toMatchObject({
			spendingAmount: 0,
			spendingAmountUnknown: true,
		});
		expect(byId.get("transfer-only")).toMatchObject({
			flow: "transfer",
			spendingAmount: 0,
			spendingAmountUnknown: false,
		});
	});
});
