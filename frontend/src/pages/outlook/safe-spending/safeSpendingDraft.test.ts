import { describe, expect, it } from "vitest";
import { defaultSafeSpendingSettings } from "@/mocks/safeSpendingTestBuilders.ts";
import {
	applySafeSpendingNumericInputs,
	changedIds,
	dirtySafeSpendingNumericFields,
	safeSpendingNumericInputs,
	sameIds,
} from "./safeSpendingDraft.ts";

const settings = defaultSafeSpendingSettings;

describe("safe spending draft comparisons", () => {
	it("compares numeric strings numerically and keeps empty required values dirty", () => {
		const inputs = safeSpendingNumericInputs(settings);
		expect(
			dirtySafeSpendingNumericFields(settings, {
				...inputs,
				cardPayoffDay: "30.0",
				savingsTarget: "0.00",
			}),
		).toEqual({
			cardPayoffDay: false,
			savingsTarget: false,
		});
		expect(
			dirtySafeSpendingNumericFields(settings, {
				...inputs,
				savingsTarget: "",
			}),
		).toMatchObject({ savingsTarget: true });
	});

	it("applies all validated numeric inputs to one settings snapshot", () => {
		expect(
			applySafeSpendingNumericInputs(settings, {
				cardPayoffDay: "29",
				savingsTarget: "500.25",
			}),
		).toMatchObject({
			cardPayoffDay: 29,
			savingsTarget: 500.25,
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
