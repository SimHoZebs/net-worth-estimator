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

	it("clips an overdrawn paycheck inside bills scheduled and legends the full obligations", () => {
		// Paycheck ends $42.10 inside bills scheduled; the savings goal is
		// wholly past the paycheck.
		const graph = buildPaycheckBudgetGraph({
			...november,
			amount: 6812.03,
			left: 6812.03 - 275.55 - 2615.01 - 3963.57 - 500,
		});
		expect(graph).not.toBeNull();
		// the bar always equals the paycheck, never the obligations total
		expect(Math.round(graph!.headline * 100)).toBe(681203);
		expect(graph!.segments.map((segment) => segment.label)).toEqual([
			"Card A",
			"Card B",
			labels.billsScheduled,
			labels.savingsGoal,
		]);
		expect(graph!.segments.map((segment) => segment.label)).not.toContain(
			labels.left,
		);
		// drawn amounts are the covered shares, in integer cents
		expect(
			graph!.segments.map((segment) => Math.round(segment.amount * 100)),
		).toEqual([27555, 261501, 392147, 0]);
		expect(
			graph!.segments.reduce(
				(sum, segment) => sum + Math.round(segment.amount * 100),
				0,
			),
		).toBe(681203);
		// covered segments carry no legend override
		expect(graph!.segments[0]!.legendAmount).toBeUndefined();
		expect(graph!.segments[0]!.legendDetail).toBeUndefined();
		expect(graph!.segments[1]!.legendAmount).toBeUndefined();
		expect(graph!.segments[1]!.legendDetail).toBeUndefined();
		// the crossing segment legends its full amount plus the uncovered part
		expect(Math.round(graph!.segments[2]!.legendAmount! * 100)).toBe(396357);
		expect(graph!.segments[2]!.legendDetail).toBe("$42.10 not covered");
		// the wholly uncovered segment still legends at its full amount
		expect(graph!.segments[3]!.legendAmount).toBe(500);
		expect(graph!.segments[3]!.legendDetail).toBe("$500.00 not covered");
		// the shortfall is stated outside the bar, with no boundary marker
		expect(Math.round(graph!.shortfall! * 100)).toBe(54210);
		expect(graph).not.toHaveProperty("boundary");
	});

	it("clips an overdrawn paycheck exactly at a segment edge", () => {
		// Paycheck covers statements and bills scheduled exactly; the
		// savings goal draws nothing and is wholly uncovered.
		const graph = buildPaycheckBudgetGraph({
			...november,
			amount: 6854.13,
			left: 6854.13 - 275.55 - 2615.01 - 3963.57 - 500,
		});
		expect(graph).not.toBeNull();
		expect(Math.round(graph!.headline * 100)).toBe(685413);
		expect(
			graph!.segments.map((segment) => Math.round(segment.amount * 100)),
		).toEqual([27555, 261501, 396357, 0]);
		// the segment ending exactly at the paycheck is fully covered
		expect(graph!.segments[2]!.legendAmount).toBeUndefined();
		expect(graph!.segments[2]!.legendDetail).toBeUndefined();
		expect(graph!.segments[3]!.legendAmount).toBe(500);
		expect(graph!.segments[3]!.legendDetail).toBe("$500.00 not covered");
		expect(Math.round(graph!.shortfall! * 100)).toBe(50000);
	});

	it("clips inside the first segment when the shortfall exceeds everything after it", () => {
		const graph = buildPaycheckBudgetGraph({
			...november,
			amount: 100,
			left: 100 - 275.55 - 2615.01 - 3963.57 - 500,
		});
		expect(graph).not.toBeNull();
		expect(Math.round(graph!.headline * 100)).toBe(10000);
		expect(
			graph!.segments.map((segment) => Math.round(segment.amount * 100)),
		).toEqual([10000, 0, 0, 0]);
		expect(Math.round(graph!.segments[0]!.legendAmount! * 100)).toBe(27555);
		expect(graph!.segments[0]!.legendDetail).toBe("$175.55 not covered");
		expect(graph!.segments[1]!.legendDetail).toBe("$2,615.01 not covered");
		expect(graph!.segments[2]!.legendDetail).toBe("$3,963.57 not covered");
		expect(graph!.segments[3]!.legendDetail).toBe("$500.00 not covered");
		expect(Math.round(graph!.shortfall! * 100)).toBe(725413);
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
