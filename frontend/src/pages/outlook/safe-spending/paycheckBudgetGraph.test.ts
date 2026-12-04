import { describe, expect, it } from "vitest";
import { buildPaycheckBudgetGraph } from "./paycheckBudgetGraph.ts";
import { SAFE_SPENDING_LABELS as labels } from "./safeSpendingLabels.ts";

const november = {
	amount: 7449.65,
	statements: [
		{ label: "Card A", amount: 275.55 },
		{ label: "Card B", amount: 2615.01 },
	],
	billsPaid: 0,
	billsScheduled: 3963.57,
	savingsGoal: 500,
	left: 95.52,
};

describe("paycheck budget graph model", () => {
	it("splits the cent-exact November paycheck into statements, scheduled bills, goal and left", () => {
		const graph = buildPaycheckBudgetGraph(november);
		expect(graph).not.toBeNull();
		expect(graph!.headline).toBe(7449.65);
		expect(
			graph!.segments.map((segment) => [
				segment.label,
				segment.amount,
				segment.tone,
				segment.pattern,
			]),
		).toEqual([
			["Card A", 275.55, "sage", "solid"],
			["Card B", 2615.01, "emerald", "hatch"],
			[labels.billsScheduled, 3963.57, "orange", "stripes"],
			[labels.savingsGoal, 500, "blue", "dots"],
			[labels.left, 95.52, "plum", "solid"],
		]);
		// the common 2-card + scheduled + goal + left case: every adjacent
		// segment pair differs in tone
		const tones = graph!.segments.map((segment) => segment.tone);
		expect(new Set(tones).size).toBe(tones.length);
		const sum = graph!.segments.reduce(
			(total, segment) => total + segment.amount,
			0,
		);
		expect(Math.round(sum * 100)).toBe(Math.round(november.amount * 100));
	});

	it("splits bills into paid and scheduled segments with distinct textures", () => {
		const graph = buildPaycheckBudgetGraph({
			...november,
			billsPaid: 1000,
			billsScheduled: 2963.57,
		});
		expect(graph).not.toBeNull();
		expect(
			graph!.segments.map((segment) => [
				segment.label,
				segment.amount,
				segment.tone,
				segment.pattern,
			]),
		).toEqual([
			["Card A", 275.55, "sage", "solid"],
			["Card B", 2615.01, "emerald", "hatch"],
			[labels.billsPaid, 1000, "tan", "solid"],
			[labels.billsScheduled, 2963.57, "orange", "stripes"],
			[labels.savingsGoal, 500, "blue", "dots"],
			[labels.left, 95.52, "plum", "solid"],
		]);
		// bills paid vs scheduled differ in tone, not just pattern
		const paid = graph!.segments.find((s) => s.label === labels.billsPaid)!;
		const scheduled = graph!.segments.find(
			(s) => s.label === labels.billsScheduled,
		)!;
		expect(paid.tone).not.toBe(scheduled.tone);
	});

	it("draws an overdrawn paycheck as its obligations with a paycheck boundary", () => {
		const graph = buildPaycheckBudgetGraph({
			...november,
			amount: 7000,
			left: 7000 - 275.55 - 2615.01 - 3963.57 - 500,
		});
		expect(graph).not.toBeNull();
		// total width is the obligations, with no Left segment
		expect(graph!.headline).toBeCloseTo(275.55 + 2615.01 + 3963.57 + 500, 10);
		expect(graph!.segments.map((segment) => segment.label)).toEqual([
			"Card A",
			"Card B",
			labels.billsScheduled,
			labels.savingsGoal,
		]);
		expect(graph!.segments.map((segment) => segment.label)).not.toContain(
			labels.left,
		);
		// the boundary marks the paycheck amount in integer cents
		expect(graph!.boundary?.label).toBe("Paycheck");
		expect(Math.round(graph!.boundary!.amount * 100)).toBe(700000);
	});

	it("omits zero components but keeps a known left", () => {
		const graph = buildPaycheckBudgetGraph({
			...november,
			savingsGoal: 0,
			billsPaid: 0,
			billsScheduled: 0,
			left: 4559.09,
			amount: 275.55 + 2615.01 + 4559.09,
		});
		expect(graph!.segments.map((segment) => segment.label)).toEqual([
			"Card A",
			"Card B",
			labels.left,
		]);

		const fullyAllocated = buildPaycheckBudgetGraph({
			...november,
			left: 0,
			amount: 275.55 + 2615.01 + 3963.57 + 500,
		});
		expect(fullyAllocated!.segments.map((segment) => segment.label)).toEqual([
			"Card A",
			"Card B",
			labels.billsScheduled,
			labels.savingsGoal,
		]);
	});

	it("adds purchase segments with distinct tones, integer cents, and stays additive", () => {
		const graph = buildPaycheckBudgetGraph({
			...november,
			amount: november.amount + 700,
			left: november.left,
			purchasesTotal: 700,
			purchases: [
				{ label: "Headphones", amount: 350 },
				{ label: "Laptop set aside", amount: 350 },
			],
		});
		expect(graph).not.toBeNull();
		const purchases = graph!.segments.filter(
			(s) => s.label === "Headphones" || s.label === "Laptop set aside",
		);
		expect(purchases.map((s) => [s.label, s.amount])).toEqual([
			["Headphones", 350],
			["Laptop set aside", 350],
		]);
		// repeated purchases get distinct tone+pattern per purchase index
		const combos = purchases.map((s) => `${s.tone}/${s.pattern}`);
		expect(new Set(combos).size).toBe(purchases.length);
		const purchaseTones = purchases.map((s) => s.tone);
		expect(new Set(purchaseTones).size).toBe(purchases.length);
		// left segment still last, statements/bills/goal unchanged
		expect(graph!.segments.at(-1)!.label).toBe(labels.left);
		const sum = graph!.segments.reduce((t, s) => t + s.amount, 0);
		expect(Math.round(sum * 100)).toBe(
			Math.round((november.amount + 700) * 100),
		);
	});

	it("aggregates purchasesTotal into one segment", () => {
		const graph = buildPaycheckBudgetGraph({
			...november,
			amount: november.amount + 800,
			purchasesTotal: 800,
			purchases: [{ label: labels.plannedPurchases, amount: 800 }],
		});
		const aggregate = graph!.segments.filter(
			(s) => s.label === labels.plannedPurchases,
		);
		expect(aggregate).toHaveLength(1);
	});

	it("withholds the graph when a purchase part is unknown or inconsistent", () => {
		expect(
			buildPaycheckBudgetGraph({
				...november,
				amount: november.amount + 700,
				purchasesTotal: 700,
				purchases: [{ label: "Headphones", amount: null }],
			}),
		).toBeNull();
		// purchasesTotal null -> unknown, never zero
		expect(
			buildPaycheckBudgetGraph({
				...november,
				purchasesTotal: null,
				purchases: [{ label: "Headphones", amount: 700 }],
			}),
		).toBeNull();
		// purchase parts must add to purchasesTotal
		expect(
			buildPaycheckBudgetGraph({
				...november,
				amount: november.amount + 700,
				purchasesTotal: 700,
				purchases: [{ label: "Headphones", amount: 100 }],
			}),
		).toBeNull();
		// left must be net of purchasesTotal for additivity
		expect(
			buildPaycheckBudgetGraph({
				...november,
				purchasesTotal: 700,
				purchases: [{ label: "Headphones", amount: 700 }],
			}),
		).toBeNull();
	});

	it("withholds the graph for missing, negative or inconsistent amounts", () => {
		expect(buildPaycheckBudgetGraph({ ...november, left: null })).toBeNull();
		expect(
			buildPaycheckBudgetGraph({
				...november,
				statements: [
					{ label: "Card A", amount: 275.55 },
					{ label: "Card B", amount: null },
				],
			}),
		).toBeNull();
		expect(buildPaycheckBudgetGraph({ ...november, left: -10 })).toBeNull();
		expect(
			buildPaycheckBudgetGraph({ ...november, billsScheduled: -1 }),
		).toBeNull();
		expect(buildPaycheckBudgetGraph({ ...november, billsPaid: -1 })).toBeNull();
		expect(buildPaycheckBudgetGraph({ ...november, amount: 0 })).toBeNull();
		expect(buildPaycheckBudgetGraph({ ...november, left: 100 })).toBeNull();
	});
});
