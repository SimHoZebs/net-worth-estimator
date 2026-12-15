import { describe, expect, it } from "vitest";
import catalog from "./amountRecipes.v1.json";
import {
	blankScheduleAmountField,
	validateScheduleAmountDraft,
} from "./scheduleAmountValidation.ts";

function validate(templateId: string, fields: Record<string, string>) {
	return validateScheduleAmountDraft({ templateId, fields });
}

describe("schedule amount draft validation", () => {
	it.each([
		["fixed", { amount: "" }],
		["schedule-percent", { reference: "", percent: "0.1" }],
		[
			"investment-growth",
			{ refId: "", annualRate: "0.07", volatility: "0.12" },
		],
		["federal-tax", {}],
	])("blocks blank guided fields for %s", (templateId, fields) => {
		expect(validate(templateId, fields)).not.toBeNull();
	});

	it.each([
		["fixed", { amount: "0" }],
		["fixed", { amount: "10000000000" }],
		["growth", { base: "500", annualGrowthRate: "-0.5" }],
		["schedule-percent", { reference: "salary", percent: "2" }],
		["account-percent", { accountId: "checking", pct: "2" }],
		[
			"investment-growth",
			{ refId: "brokerage", annualRate: "-0.5", volatility: "0" },
		],
		["owed-balance", { accountId: "card" }],
	])("accepts valid guided fields for %s", (templateId, fields) => {
		expect(validate(templateId, fields)).toBeNull();
	});

	it.each([
		["fixed", { amount: "-1" }],
		["fixed", { amount: "10000000001" }],
		["fixed", { amount: "NaN" }],
		["growth", { base: "-1", annualGrowthRate: "0.03" }],
		["schedule-percent", { reference: "salary", percent: "-0.1" }],
		["schedule-percent", { reference: "missing", percent: "0.1" }],
		["account-percent", { accountId: "card", pct: "0.04" }],
		["account-percent", { accountId: "grouped", pct: "0.04" }],
		["account-percent", { accountId: "checking", pct: "-0.04" }],
		[
			"investment-growth",
			{ refId: "brokerage", annualRate: "0.07", volatility: "-0.01" },
		],
		["owed-balance", { accountId: "checking" }],
	])(
		"leaves non-blank invalid values for %s to the server",
		(templateId, fields) => {
			expect(validate(templateId, fields)).toBeNull();
		},
	);

	it("leaves saved custom descriptors to their own contract", () => {
		expect(validate("custom", {})).toBeNull();
	});

	it("blocks blanks so the builder never sends a fabricated default", () => {
		const blank = (templateId: string, fields: Record<string, string>) =>
			blankScheduleAmountField({ templateId, fields });
		expect(blank("fixed", { amount: "" })).toBe("Enter dollars each time.");
		expect(blank("schedule-percent", { reference: "", percent: "0.1" })).toBe(
			"Choose a schedule.",
		);
		expect(blank("fixed", { amount: "0" })).toBeNull();
	});

	it("derives blank checks from every recipe field descriptor", () => {
		for (const recipe of catalog.recipes) {
			const filled = Object.fromEntries(
				recipe.fields.map((field) => [field.key, "1"]),
			);
			for (const field of recipe.fields) {
				expect(
					blankScheduleAmountField({
						templateId: recipe.id,
						fields: { ...filled, [field.key]: "" },
					}),
					`${recipe.id}.${field.key} blank must block`,
				).not.toBeNull();
			}
			expect(
				blankScheduleAmountField({
					templateId: recipe.id,
					fields: filled,
				}),
			).toBeNull();
		}
	});

	it("leaves out-of-range values to the server", () => {
		const blank = (templateId: string, fields: Record<string, string>) =>
			blankScheduleAmountField({ templateId, fields });
		expect(blank("fixed", { amount: "-1" })).toBeNull();
		expect(
			blank("schedule-percent", { reference: "missing", percent: "0.1" }),
		).toBeNull();
	});
});
