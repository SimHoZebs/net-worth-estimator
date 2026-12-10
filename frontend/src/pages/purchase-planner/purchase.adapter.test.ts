import { describe, expect, it } from "vitest";
import type { PlannedPurchaseSummary } from "@/api/generated/model/plannedPurchaseSummary.ts";
import type { SafeSpendingSummary } from "@/api/generated/model/safeSpendingSummary.ts";
import type { PlannedPurchase } from "../../domain/model.ts";
import { financialModelFixture } from "../../mocks/financialModel.ts";
import {
	toPurchaseViewItems,
	buildPurchasePlannerModel,
} from "./purchase.adapter.ts";

const account = financialModelFixture.accounts[0]!;

function purchase(overrides: Partial<PlannedPurchase> = {}): PlannedPurchase {
	return {
		id: "laptop",
		name: "Laptop",
		amount: 500,
		fromId: account.id,
		startDate: "2026-03-01",
		enabled: true,
		readOnly: false,
		setAsidePerPaycheck: null,
		...overrides,
	};
}

function placement(
	overrides: Partial<PlannedPurchaseSummary> = {},
): PlannedPurchaseSummary {
	return {
		purchaseId: "laptop",
		status: "placed",
		buyDate: "2026-03-10",
		paycheckDate: "2026-03-10",
		savedByHorizon: null,
		reason: null,
		...overrides,
	};
}

describe("toPurchaseViewItems", () => {
	it("keeps the saved start date as the earliest allowed date", () => {
		const saved = purchase({ startDate: "2026-03-01" });
		const [view] = toPurchaseViewItems({
			purchases: [saved],
			accounts: [account],
			placements: [placement({ purchaseId: saved.id })],
		});

		expect(view?.purchase.startDate).toBe("2026-03-01");
		expect(view?.placement?.status).toBe("placed");
		expect(view?.placement?.buyDate).toBe("2026-03-10");
	});

	it("reads server placement from the served summary, null when unavailable", () => {
		const saved = purchase({ startDate: "2026-04-15" });
		const [view] = toPurchaseViewItems({
			purchases: [saved],
			accounts: [account],
			placements: null,
		});

		expect(view?.purchase.startDate).toBe("2026-04-15");
		expect(view?.placement).toBeNull();
	});
});

describe("buildPurchasePlannerModel", () => {
	const accounts = [account];
	const saved = purchase({ id: "laptop", name: "Laptop", amount: 2400 });

	function summaryWith(
		paychecks: SafeSpendingSummary["paychecks"],
		plannedPurchases: PlannedPurchaseSummary[],
		periodStart = "",
	): SafeSpendingSummary {
		return {
			paychecks,
			plannedPurchases,
			periodStart,
		} as SafeSpendingSummary;
	}

	const paycheckRow = (
		date: string,
		received: boolean,
		draws: { purchaseId: string; amount: number; kind: "buy" | "set-aside" }[],
	): NonNullable<SafeSpendingSummary["paychecks"]>[number] =>
		({
			date,
			amount: 4000,
			received,
			statements: [],
			billsPaid: 0,
			billsScheduled: 0,
			bills: [],
			savingsGoal: 0,
			left: 1000,
			cashLow: null,
			purchases: draws,
			purchasesTotal: draws.reduce((sum, draw) => sum + draw.amount, 0),
		}) as NonNullable<SafeSpendingSummary["paychecks"]>[number];

	it("groups set-aside draws with progress and per-purchase totals", () => {
		const savedPurchase = { ...saved, setAsidePerPaycheck: 800 };
		const items = toPurchaseViewItems({
			purchases: [savedPurchase],
			accounts,
			placements: [
				placement({
					purchaseId: "laptop",
					status: "saving",
					paycheckDate: "2027-02-28",
				}),
			],
		});
		const model = buildPurchasePlannerModel({
			summary: summaryWith(
				[
					{
						date: "2026-12-30",
						amount: 7449.65,
						received: false,
						statements: [],
						billsPaid: null,
						billsScheduled: null,
						bills: [],
						savingsGoal: 0,
						left: 100,
						cashLow: null,
						purchases: [
							{ purchaseId: "laptop", amount: 800, kind: "set-aside" },
						],
						purchasesTotal: 800,
					},
					{
						date: "2027-01-30",
						amount: 7449.65,
						received: false,
						statements: [],
						billsPaid: null,
						billsScheduled: null,
						bills: [],
						savingsGoal: 0,
						left: 100,
						cashLow: null,
						purchases: [
							{ purchaseId: "laptop", amount: 800, kind: "set-aside" },
						],
						purchasesTotal: 800,
					},
				],
				[placement({ purchaseId: "laptop", status: "saving" })],
			),
			items,
		});

		expect(model.paychecks).toHaveLength(2);
		const draws = model.paychecks.flatMap((card) => card.draws);
		expect(draws.map((draw) => draw.setAside)).toEqual([
			{ amount: 800, index: 1, total: 2 },
			{ amount: 800, index: 2, total: 2 },
		]);
	});

	it("starts at the anchor paycheck, not at settled history", () => {
		const items = toPurchaseViewItems({
			purchases: [saved],
			accounts,
			placements: [placement({})],
		});
		const model = buildPurchasePlannerModel({
			summary: summaryWith(
				[
					paycheckRow("2026-08-30", true, []),
					paycheckRow("2026-09-30", true, []),
					paycheckRow("2026-10-30", true, []),
					paycheckRow("2026-11-30", false, [
						{ purchaseId: "laptop", amount: 2400, kind: "buy" },
					]),
				],
				[placement({})],
				"2026-10-30",
			),
			items,
		});
		expect(model.paychecks.map((card) => card.paycheck.date)).toEqual([
			"2026-10-30",
			"2026-11-30",
		]);
	});

	it("names the blocking earlier purchase for blocked", () => {
		const items = toPurchaseViewItems({
			purchases: [
				purchase({ id: "a", name: "Plane ticket" }),
				purchase({ id: "b", name: "Korea flight tickets" }),
			],
			accounts,
			placements: [
				placement({
					purchaseId: "a",
					status: "unplaced",
					reason: "beyond-ledger",
				}),
				placement({ purchaseId: "b", status: "unplaced", reason: "blocked" }),
			],
		});
		const blocked = items.find((item) => item.purchase.id === "b")!;
		expect(blocked.blockerName).toBe("Plane ticket");
		// a `funding-account-outside-safe-spending` earlier purchase does not block
		const items2 = toPurchaseViewItems({
			purchases: [
				purchase({ id: "a", name: "X" }),
				purchase({ id: "b", name: "Y" }),
			],
			accounts,
			placements: [
				placement({
					purchaseId: "a",
					status: "unplaced",
					reason: "funding-account-outside-safe-spending",
				}),
				placement({ purchaseId: "b", status: "unplaced", reason: "blocked" }),
			],
		});
		expect(items2.find((i) => i.purchase.id === "b")!.blockerName).toBeNull();
	});

	it("splits unplaced and excluded in queue order", () => {
		const items = toPurchaseViewItems({
			purchases: [
				purchase({ id: "a", name: "A" }),
				purchase({ id: "b", name: "B", enabled: false }),
				purchase({ id: "c", name: "C" }),
			],
			accounts,
			placements: [
				placement({ purchaseId: "a", status: "placed" }),
				placement({ purchaseId: "b", status: "excluded" }),
				placement({
					purchaseId: "c",
					status: "unplaced",
					reason: "blocked",
				}),
			],
		});
		const model = buildPurchasePlannerModel({
			summary: summaryWith([], []),
			items,
		});
		expect(model.unplaced.map((item) => item.purchase.id)).toEqual(["c"]);
		expect(model.excluded.map((item) => item.purchase.id)).toEqual(["b"]);
	});

	it("a purchase with no matching plannedPurchases entry in a loaded summary is Unplaced (Unavailable)", () => {
		const items = toPurchaseViewItems({
			purchases: [purchase({ id: "x", name: "X" })],
			accounts,
			placements: [], // loaded summary, no matching entry
		});
		const model = buildPurchasePlannerModel({
			summary: summaryWith([], []),
			items,
		});
		expect(model.unplaced.map((i) => i.purchase.id)).toEqual(["x"]);
		expect(model.unplaced[0]!.placement).toBeNull();
		expect(model.excluded).toEqual([]);
		// exactly one section
		expect(
			model.paychecks.flatMap((c) => c.draws.map((d) => d.purchaseId)),
		).not.toContain("x");
	});

	it("a purchase appears in exactly one section; sections derive from served status only", () => {
		const items = toPurchaseViewItems({
			purchases: [
				purchase({ id: "a", name: "A", enabled: false }),
				purchase({ id: "b", name: "B", enabled: true }),
				purchase({ id: "c", name: "C", enabled: false }),
			],
			accounts,
			placements: [
				placement({ purchaseId: "a", status: "unplaced", reason: "blocked" }),
				placement({ purchaseId: "b", status: "excluded" }),
				placement({ purchaseId: "c", status: "excluded" }),
			],
		});
		const model = buildPurchasePlannerModel({
			summary: summaryWith([], []),
			items,
		});
		const unplaced = model.unplaced.map((i) => i.purchase.id);
		const excluded = model.excluded.map((i) => i.purchase.id);
		const placed = model.paychecks.flatMap((c) =>
			c.draws.map((d) => d.purchaseId),
		);
		expect(unplaced).toContain("a");
		expect(unplaced).not.toContain("b");
		expect(excluded.sort()).toEqual(["b", "c"]);
		expect(excluded).not.toContain("a");
		const counts = new Map<string, number>();
		for (const id of [...unplaced, ...excluded, ...placed])
			counts.set(id, (counts.get(id) ?? 0) + 1);
		for (const n of counts.values()) expect(n).toBe(1);
	});
});
