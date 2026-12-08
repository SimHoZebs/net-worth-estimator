import { describe, expect, it } from "vitest";
import {
	afterSavingsGoalToneClass,
	fromIncomeCents,
} from "./paycheckAmounts.ts";

describe("from income cents", () => {
	it("adds served left and savings goal in integer cents", () => {
		expect(fromIncomeCents(-300, 500)).toBe(20_000);
		expect(fromIncomeCents(-0.01, 0.03)).toBe(2);
		expect(fromIncomeCents(-123.45, 500)).toBe(37_655);
		expect(fromIncomeCents(0.01, 0.02)).toBe(3);
	});

	it("keeps proven zero left available and null left unknown", () => {
		expect(fromIncomeCents(0, 500)).toBe(50_000);
		expect(fromIncomeCents(null, 500)).toBeNull();
		expect(fromIncomeCents(undefined, 500)).toBeNull();
	});

	it("returns null when an amount is outside the cent domain", () => {
		expect(fromIncomeCents(Number.POSITIVE_INFINITY, 500)).toBeNull();
		expect(fromIncomeCents(1, Number.NaN)).toBeNull();
		expect(fromIncomeCents(1, Number.POSITIVE_INFINITY)).toBeNull();
	});
});

describe("after savings goal tone", () => {
	it("has no tone at or above zero", () => {
		expect(afterSavingsGoalToneClass(0, 500)).toBeUndefined();
		expect(afterSavingsGoalToneClass(25.25, 500)).toBeUndefined();
	});

	it("warns while spending only eats into the savings goal", () => {
		expect(afterSavingsGoalToneClass(-0.01, 500)).toBe("text-warning-text");
		expect(afterSavingsGoalToneClass(-300, 500)).toBe("text-warning-text");
		// From income exactly zero: the goal is fully used, the paycheck is not overspent.
		expect(afterSavingsGoalToneClass(-500, 500)).toBe("text-warning-text");
	});

	it("leaves the danger tone once the paycheck itself is overspent", () => {
		expect(afterSavingsGoalToneClass(-500.01, 500)).toBeUndefined();
		expect(afterSavingsGoalToneClass(-49.32, 0)).toBeUndefined();
	});

	it("has no tone when left is unknown", () => {
		expect(afterSavingsGoalToneClass(null, 500)).toBeUndefined();
		expect(afterSavingsGoalToneClass(undefined, 500)).toBeUndefined();
	});
});
