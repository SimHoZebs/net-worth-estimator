import { describe, expect, it } from "vitest";
import type { TransferLink } from "@/api/generated/model/transferLink.ts";
import type { SafeSpendingPaycheck } from "@/api/generated/model/safeSpendingPaycheck.ts";
import type { Account, Transaction } from "@/domain/model.ts";
import { financialModelFixture } from "@/mocks/financialModel.ts";
import { transaction } from "@/mocks/safeSpendingTestBuilders.ts";
import { summaryFixture } from "@/mocks/safeSpendingSummary.ts";
import { buildSafeSpendingActivity } from "./safeSpendingActivity.ts";

const checking = financialModelFixture.accounts[0]!;
const savings = financialModelFixture.accounts[1]!;
const card: Account = {
	...financialModelFixture.accounts[5]!,
	id: "card",
	name: "Test card",
	kind: "credit_card",
	maxBalance: null,
};
const otherCard: Account = { ...card, id: "other-card", name: "Other card" };
const accounts = [checking, savings, card, otherCard];

function link(legA: string, legB: string): TransferLink {
	return {
		legA,
		legB,
		actor: "owner",
		createdAt: 1,
		findingId: `finding-${legA}-${legB}`,
	};
}

function openPaycheck(
	statements: { cardAccountId: string; start: string }[],
): SafeSpendingPaycheck {
	return {
		date: "2026-11-30",
		amount: 1000,
		received: false,
		statements: statements.map(({ cardAccountId, start }) => ({
			cardAccountId,
			start,
			close: "2026-11-19",
			amount: 10,
			kind: "open" as const,
			outstanding: 10,
		})),
		billsPaid: null,
		billsScheduled: null,
		bills: [],
		savingsGoal: 0,
		purchases: [],
		purchasesTotal: 0,
		left: 990,
		cashLow: null,
	};
}

function activity(
	transactions: Transaction[],
	summaryPatch: Record<string, unknown> = {},
	overrides: Partial<Parameters<typeof buildSafeSpendingActivity>[0]> = {},
) {
	return buildSafeSpendingActivity({
		accounts,
		transactions,
		trackedIds: [card.id],
		spendingIds: [checking.id],
		summary: summaryFixture({
			periodStart: "2026-10-30",
			cashAsOf: "2026-11-30",
			paychecks: [
				openPaycheck([{ cardAccountId: card.id, start: "2026-11-01" }]),
			],
			...summaryPatch,
		}),
		...overrides,
	});
}

const ids = (rows: { transactionId: string }[]) =>
	rows.map((row) => row.transactionId);

describe("safe spending recorded activity", () => {
	it("windows card spending on the open statement and cash on the period start", () => {
		const result = activity([
			transaction("before-open", { startDate: "2026-10-31" }),
			transaction("open-start", { startDate: "2026-11-01" }),
			transaction("open-end", { startDate: "2026-11-30" }),
			transaction("after-cut", { startDate: "2026-12-01" }),
			transaction("cash", {
				fromId: checking.id,
				startDate: "2026-10-30",
			}),
			transaction("unselected-cash", {
				fromId: savings.id,
				startDate: "2026-11-15",
			}),
			transaction("unselected-card", {
				fromId: otherCard.id,
				startDate: "2026-11-15",
			}),
		]);
		expect(ids(result.spending)).toEqual(["open-end", "open-start", "cash"]);
		expect(result.count).toBe(3);
		expect(result.summary.total).toBe(30);

		const earlierCut = activity(
			[
				transaction("at-cut", { startDate: "2026-11-15" }),
				transaction("after-cut", { startDate: "2026-11-16" }),
			],
			{ cashAsOf: "2026-11-15" },
		);
		expect(ids(earlierCut.spending)).toEqual(["at-cut"]);
	});

	it("includes later same-day posted and pending rows but excludes next-day instants", () => {
		const result = activity(
			[
				transaction("posted-late", {
					startDate: "2026-11-15",
					transactionTime: Date.parse("2026-11-15T23:59:00Z") / 1000,
				}),
				transaction("pending-late", {
					startDate: "2026-11-15",
					transactionTime: Date.parse("2026-11-15T23:58:00Z") / 1000,
					enabled: false,
					pending: true,
					syncOwned: true,
				}),
				transaction("next-day-posted", {
					startDate: "2026-11-15",
					transactionTime: Date.parse("2026-11-16T00:00:00Z") / 1000,
				}),
				transaction("next-day-pending", {
					startDate: "2026-11-15",
					transactionTime: Date.parse("2026-11-16T00:01:00Z") / 1000,
					enabled: false,
					pending: true,
					syncOwned: true,
				}),
				transaction("untimed", { startDate: "2026-11-15" }),
			],
			{ cashAsOf: "2026-11-15" },
		);
		expect(ids(result.spending)).toEqual([
			"posted-late",
			"pending-late",
			"untimed",
		]);
	});

	it("uses the transactionTime UTC day for the open-statement start", () => {
		const result = activity([
			transaction("instant-before-open", {
				startDate: "2026-11-01",
				transactionTime: Date.parse("2026-10-31T23:59:00Z") / 1000,
			}),
			transaction("instant-at-open", {
				startDate: "2026-11-01",
				transactionTime: Date.parse("2026-11-01T00:00:00Z") / 1000,
			}),
		]);
		expect(ids(result.spending)).toEqual(["instant-at-open"]);
	});

	it("starts cash payments at the period start even before the open statement", () => {
		const result = activity(
			[
				transaction("before-open-purchase", { startDate: "2026-10-31" }),
				transaction("open-start-purchase", { startDate: "2026-11-01" }),
				transaction("open-end-purchase", { startDate: "2026-11-19" }),
				transaction("period-start-payment", {
					fromId: checking.id,
					toId: card.id,
					startDate: "2026-10-30",
				}),
			],
			{ cashAsOf: "2026-11-30" },
		);
		expect(ids(result.spending)).toEqual([
			"open-end-purchase",
			"open-start-purchase",
		]);
		expect(ids(result.cashPayments)).toEqual(["period-start-payment"]);
		expect(result.count).toBe(3);
	});

	it("falls back to the period start when the card has no open statement", () => {
		const result = activity(
			[
				transaction("fallback-in", {
					fromId: otherCard.id,
					startDate: "2026-10-30",
				}),
				transaction("fallback-out", {
					fromId: otherCard.id,
					startDate: "2026-10-29",
				}),
			],
			{},
			{ trackedIds: [card.id, otherCard.id] },
		);
		expect(ids(result.spending)).toContain("fallback-in");
		expect(ids(result.spending)).not.toContain("fallback-out");
	});

	it("includes pending rows and omits void, disabled, excluded, and scheduled rows", () => {
		const result = activity([
			transaction("pending-disabled", {
				enabled: false,
				pending: true,
				syncOwned: true,
				claimScheduleId: null,
				claimOccurrenceDate: null,
			}),
			transaction("void", { void: true, enabled: false, syncOwned: true }),
			transaction("disabled", { enabled: false }),
			transaction("excluded", { enabled: false, syncOwned: false }),
			transaction("schedule", { kind: "schedule" }),
			transaction("pending-after-cut", {
				enabled: false,
				pending: true,
				syncOwned: true,
				startDate: "2026-12-01",
			}),
		]);
		// A pending-disabled unclaimed hold counts as evidence: it appears
		// in the list and in the count and totals.
		expect(ids(result.spending)).toEqual(["pending-disabled"]);
		expect(result.spending[0]).toMatchObject({
			pending: true,
			excluded: false,
		});
		expect(result.count).toBe(1);
		expect(result.summary.total).toBe(10);
		expect(result.summary.byCard).toEqual([
			{ id: card.id, name: "Test card", amount: 10 },
		]);
	});

	it("omits income and retains categorized refunds as spending credits", () => {
		const result = activity([
			transaction("salary", {
				fromId: null,
				toId: checking.id,
				category: "INCOME",
			}),
			transaction("uncategorized-incoming", {
				fromId: null,
				toId: checking.id,
			}),
			transaction("refund", {
				fromId: null,
				toId: card.id,
				amount: 20,
				category: "FOOD_AND_DRINK",
			}),
			transaction("purchase", { amount: 50 }),
		]);
		expect(ids(result.spending)).toEqual(["purchase", "refund"]);
		expect(
			result.spending.find((row) => row.transactionId === "refund"),
		).toMatchObject({
			direction: "in",
			spendingAmount: -20,
		});
		expect(result.summary.total).toBe(30);
	});

	it("classifies incoming spending refunds by category group for leaves, hints, and groups", () => {
		const incoming = (id: string, category: string) =>
			transaction(id, {
				fromId: null,
				toId: checking.id,
				amount: 10,
				category,
			});
		const result = activity([
			incoming("food-group", "FOOD_AND_DRINK"),
			incoming("groceries-leaf", "FOOD_AND_DRINK_GROCERIES"),
			incoming("dining-leaf", "FOOD_AND_DRINK_DINING_OUT"),
			incoming("transportation-group", "TRANSPORTATION"),
			incoming("transit-leaf", "TRANSPORTATION_PUBLIC_TRANSIT"),
			incoming("income-group", "INCOME"),
			incoming("transfer-group", "TRANSFER_IN"),
			incoming("transfer-leaf", "TRANSFER_IN_ACCOUNT_TRANSFER"),
			incoming("from-people-leaf", "TRANSFER_IN_FROM_PEOPLE"),
		]);

		expect(ids(result.spending)).toEqual(
			expect.arrayContaining([
				"food-group",
				"groceries-leaf",
				"dining-leaf",
				"transportation-group",
				"transit-leaf",
			]),
		);
		expect(ids(result.spending)).not.toContain("income-group");
		expect(ids(result.spending)).not.toContain("transfer-group");
		expect(ids(result.spending)).not.toContain("transfer-leaf");
		expect(ids(result.spending)).not.toContain("from-people-leaf");
	});

	it("classifies transfers only through explicit routes or confirmed links", () => {
		const result = activity(
			[
				transaction("explicit-payment", {
					fromId: checking.id,
					toId: card.id,
					amount: 80,
				}),
				transaction("linked-payment", {
					fromId: checking.id,
					amount: 100,
				}),
				transaction("linked-card-leg", {
					fromId: null,
					toId: card.id,
					amount: 100,
				}),
				transaction("Payment to card", {
					fromId: checking.id,
					amount: 25,
				}),
			],
			{},
			{ transferLinks: [link("linked-payment", "linked-card-leg")] },
		);
		expect(ids(result.spending)).toEqual(["Payment to card"]);
		expect(ids(result.cashPayments)).toEqual([
			"explicit-payment",
			"linked-payment",
		]);
		expect(result.cashPayments.every((row) => row.flow === "transfer")).toBe(
			true,
		);
		expect(result.cashPaymentsTotal).toBe(180);
	});

	it("deduplicates overlapping selections and both legs of a confirmed transfer", () => {
		const result = activity(
			[
				transaction("shared-purchase", { fromId: checking.id, amount: 40 }),
				transaction("payment", { fromId: checking.id, amount: 90 }),
				transaction("card-leg", {
					fromId: null,
					toId: card.id,
					amount: 90,
				}),
			],
			{},
			{
				trackedIds: [checking.id, checking.id],
				spendingIds: [checking.id, checking.id],
				transferLinks: [link("payment", "card-leg")],
			},
		);
		expect(ids(result.spending)).toEqual(["shared-purchase"]);
		expect(ids(result.cashPayments)).toEqual(["payment"]);
		expect(result.summary.total).toBe(40);
		expect(result.cashPaymentsTotal).toBe(90);
		expect(result.count).toBe(2);
	});

	it("keeps unknown calculated amounts unknown in every affected aggregate", () => {
		const result = activity([
			transaction("known-card", { amount: 10 }),
			transaction("unknown-cash", {
				fromId: checking.id,
				amount: 0,
				amountKnown: false,
			}),
			transaction("unknown-payment", {
				fromId: checking.id,
				toId: card.id,
				amount: 0,
				amountKnown: false,
			}),
		]);
		expect(result.summary.total).toBeNull();
		expect(result.summary.byCard).toEqual([
			{ id: card.id, name: "Test card", amount: 10 },
		]);
		expect(result.cashPaymentsTotal).toBeNull();

		const unknownCard = activity([
			transaction("calculated-card", { amount: 0, amountKnown: false }),
		]);
		expect(unknownCard.summary.total).toBeNull();
		expect(unknownCard.summary.byCard[0]?.amount).toBeNull();
	});

	it("uses transactionTime for exact same-day chronology and stable ties", () => {
		const rows = [
			transaction("noon", {
				transactionTime: Date.parse("2026-11-10T12:00:00Z") / 1000,
			}),
			transaction("morning", {
				transactionTime: Date.parse("2026-11-10T09:00:00Z") / 1000,
			}),
			transaction("evening", {
				transactionTime: Date.parse("2026-11-10T15:00:00Z") / 1000,
			}),
			transaction("untimed", { transactionTime: null }),
			transaction("tie-b", {
				transactionTime: Date.parse("2026-11-10T12:00:00Z") / 1000,
			}),
			transaction("tie-a", {
				transactionTime: Date.parse("2026-11-10T12:00:00Z") / 1000,
			}),
		];
		expect(ids(activity(rows).spending)).toEqual([
			"evening",
			"noon",
			"tie-a",
			"tie-b",
			"morning",
			"untimed",
		]);
		expect(ids(activity(rows, {}, { order: "oldest" }).spending)).toEqual([
			"untimed",
			"morning",
			"noon",
			"tie-a",
			"tie-b",
			"evening",
		]);
	});
});
