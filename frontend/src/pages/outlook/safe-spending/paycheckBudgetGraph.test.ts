import { describe, expect, it } from "vitest";
import { buildPaycheckBudgetGraph } from "./paycheckBudgetGraph.ts";
import { SAFE_SPENDING_LABELS as labels } from "./safeSpendingLabels.ts";

const november = {
	amount: 7449.65,
	statements: [
		{ label: "Card A", amount: 275.55 },
		{ label: "Card B so far", amount: 2615.01 },
	],
	billsTotal: 3963.57,
	savingsGoal: 500,
	left: 95.52,
};

describe("paycheck budget graph model", () => {
	it("splits the cent-exact November paycheck into statements, bills, goal and left", () => {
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
			["Card B so far", 2615.01, "sage", "hatch"],
			[labels.bills, 3963.57, "tan", "stripes"],
			[labels.savingsGoal, 500, "blue", "dots"],
			[labels.left, 95.52, "plum", "solid"],
		]);
		const sum = graph!.segments.reduce(
			(total, segment) => total + segment.amount,
			0,
		);
		expect(Math.round(sum * 100)).toBe(Math.round(november.amount * 100));
	});

	it("omits zero components but keeps a known left", () => {
		const graph = buildPaycheckBudgetGraph({
			...november,
			savingsGoal: 0,
			billsTotal: 0,
			left: 4559.09,
			amount: 275.55 + 2615.01 + 4559.09,
		});
		expect(graph!.segments.map((segment) => segment.label)).toEqual([
			"Card A",
			"Card B so far",
			labels.left,
		]);

		const fullyAllocated = buildPaycheckBudgetGraph({
			...november,
			left: 0,
			amount: 275.55 + 2615.01 + 3963.57 + 500,
		});
		expect(fullyAllocated!.segments.map((segment) => segment.label)).toEqual([
			"Card A",
			"Card B so far",
			labels.bills,
			labels.savingsGoal,
		]);
	});

	it("withholds the graph for missing, overdrawn, negative or inconsistent amounts", () => {
		expect(buildPaycheckBudgetGraph({ ...november, left: null })).toBeNull();
		expect(
			buildPaycheckBudgetGraph({
				...november,
				statements: [
					{ label: "Card A", amount: 275.55 },
					{ label: "Card B so far", amount: null },
				],
			}),
		).toBeNull();
		expect(buildPaycheckBudgetGraph({ ...november, left: -10 })).toBeNull();
		expect(
			buildPaycheckBudgetGraph({ ...november, billsTotal: -1 }),
		).toBeNull();
		expect(buildPaycheckBudgetGraph({ ...november, amount: 0 })).toBeNull();
		expect(buildPaycheckBudgetGraph({ ...november, left: 100 })).toBeNull();
	});
});
