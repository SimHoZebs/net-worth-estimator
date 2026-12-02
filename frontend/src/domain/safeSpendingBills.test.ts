import { describe, expect, it } from "vitest";
import { schedule } from "@/mocks/safeSpendingTestBuilders.ts";
import { billCandidates, effectiveBillIds } from "./safeSpendingBills.ts";

describe("billCandidates", () => {
	it("keeps calculated bills selectable without inventing their amount", () => {
		const recipe = schedule({
			id: "percent",
			name: "percent",
			sourceAccountId: "checking",
			enabled: true,
			destinations: [],
			priority: 1,
			amount: {
				resolver: "expression",
				config: { expression: "120" },
				inputs: {},
			},
		});
		recipe.amount = {
			resolver: "expression",
			config: { expression: "balance * 0.1" },
			inputs: {},
		};
		expect(billCandidates([recipe], ["checking"])).toEqual([
			{ id: "percent", name: "percent", amount: null },
		]);
	});

	it("keeps enabled schedules sourced from selected cash accounts", () => {
		expect(
			billCandidates(
				[
					schedule({
						id: "rent",
						name: "rent",
						sourceAccountId: "checking",
						enabled: true,
						destinations: [],
						priority: 1,
						amount: {
							resolver: "expression",
							config: { expression: "120" },
							inputs: {},
						},
					}),
					schedule({
						id: "savings-plan",
						name: "savings-plan",
						sourceAccountId: "savings",
						enabled: true,
						destinations: [],
						priority: 1,
						amount: {
							resolver: "expression",
							config: { expression: "120" },
							inputs: {},
						},
					}),
					schedule({
						id: "closed",
						name: "closed",
						sourceAccountId: "checking",
						enabled: false,
						destinations: [],
						priority: 1,
						amount: {
							resolver: "expression",
							config: { expression: "120" },
							inputs: {},
						},
					}),
					schedule({
						id: "external",
						name: "external",
						sourceAccountId: null,
						enabled: true,
						destinations: [],
						priority: 1,
						amount: {
							resolver: "expression",
							config: { expression: "120" },
							inputs: {},
						},
					}),
				],
				["checking"],
			),
		).toEqual([{ id: "rent", name: "rent", amount: 120 }]);
	});

	it("resolves the effective bill selection with null-means-automatic", () => {
		const candidates = billCandidates(
			[
				schedule({
					id: "rent",
					name: "rent",
					sourceAccountId: "checking",
					enabled: true,
					destinations: [],
					priority: 1,
					amount: {
						resolver: "expression",
						config: { expression: "120" },
						inputs: {},
					},
				}),
				schedule({
					id: "gym",
					name: "gym",
					sourceAccountId: "checking",
					enabled: true,
					destinations: [],
					priority: 1,
					amount: {
						resolver: "expression",
						config: { expression: "120" },
						inputs: {},
					},
				}),
			],
			["checking"],
		);
		expect(effectiveBillIds(null, candidates)).toEqual(["rent", "gym"]);
		expect(effectiveBillIds(["gym"], candidates)).toEqual(["gym"]);
		// An explicit empty or stale list means no bills, not every bill.
		expect(effectiveBillIds([], candidates)).toEqual([]);
		expect(effectiveBillIds(["deleted"], candidates)).toEqual([]);
	});
});
