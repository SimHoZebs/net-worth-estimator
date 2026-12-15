import { describe, expect, it } from "vitest";
import { schedule } from "@/mocks/safeSpendingTestBuilders.ts";
import { billCandidates } from "./safeSpendingBills.ts";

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
		recipe.fixedAmount = undefined;
		recipe.amount = {
			resolver: "expression",
			config: { expression: "balance * 0.1" },
			inputs: {},
		};
		expect(billCandidates([recipe], ["percent"])).toEqual([
			{ id: "percent", name: "percent", amount: null },
		]);
	});

	it("offers exactly the server-published candidates, plus stored choices", () => {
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
						fixedAmount: 120,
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
				["rent"],
			),
		).toEqual([{ id: "rent", name: "rent", amount: 120 }]);
	});

	it("keeps an explicitly stored bill visible for removal", () => {
		const stored = schedule({
			id: "paused",
			name: "paused",
			sourceAccountId: "checking",
			enabled: false,
			destinations: [],
			priority: 1,
			fixedAmount: 120,
			amount: {
				resolver: "expression",
				config: { expression: "120" },
				inputs: {},
			},
		});
		expect(billCandidates([stored], [], ["paused"])).toEqual([
			{ id: "paused", name: "paused", amount: 120 },
		]);
	});
});
