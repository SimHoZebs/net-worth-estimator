import { describe, expect, it } from "vitest";
import { defaultSafeSpendingSettings } from "@/mocks/safeSpendingTestBuilders.ts";
import {
	SAFE_SPENDING_NUMERIC_FIELDS,
	applySafeSpendingNumericInputs,
	changedIds,
	dirtySafeSpendingNumericFields,
	safeSpendingNumericInputs,
	sameIds,
} from "./safeSpendingDraft.ts";

const settings = defaultSafeSpendingSettings;

describe("safe spending draft comparisons", () => {
	it("keeps the monthly savings goal out of the numeric draft fields", () => {
		expect(SAFE_SPENDING_NUMERIC_FIELDS.map(({ key }) => key)).toEqual([
			"cardPayoffDay",
		]);
	});

	it("compares numeric strings numerically and keeps empty required values dirty", () => {
		const inputs = safeSpendingNumericInputs(settings);
		expect(
			dirtySafeSpendingNumericFields(settings, {
				...inputs,
				cardPayoffDay: "30.0",
			}),
		).toEqual({
			cardPayoffDay: false,
		});
		expect(
			dirtySafeSpendingNumericFields(settings, {
				...inputs,
				cardPayoffDay: "",
			}),
		).toMatchObject({ cardPayoffDay: true });
	});

	it("applies validated numeric inputs to one settings snapshot", () => {
		expect(
			applySafeSpendingNumericInputs(settings, {
				cardPayoffDay: "29",
			}),
		).toMatchObject({
			cardPayoffDay: 29,
		});
	});

	it("compares id selections without order and reports only changed ids", () => {
		expect(sameIds(["card", "cash"], ["cash", "card"])).toBe(true);
		expect(sameIds(["card"], ["cash"])).toBe(false);
		expect([...changedIds(["card", "cash"], ["cash", "loan"])]).toEqual([
			"card",
			"loan",
		]);
	});
});
