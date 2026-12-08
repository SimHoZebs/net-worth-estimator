import { describe, expect, it } from "vitest";
import {
	fromIncomeCents,
	savingsGoalStatus,
	savingsGoalStatusText,
	savingsGoalToneClass,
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

describe("savings goal status", () => {
	it("renders no row when the savings goal is zero or negative in cents", () => {
		expect(savingsGoalStatus(0, 0)).toBeNull();
		expect(savingsGoalStatus(-100, 0)).toBeNull();
		expect(savingsGoalStatus(100, 0)).toBeNull();
		expect(savingsGoalStatus(0, -1)).toBeNull();
		expect(savingsGoalStatus(0, 0.001)).toBeNull();
	});

	it("reports the full goal kept while spending stays within income", () => {
		expect(savingsGoalStatus(1, 500)).toEqual({
			state: "kept",
			keptCents: 50_000,
			goalCents: 50_000,
		});
		expect(savingsGoalStatus(25.25, 500)).toEqual({
			state: "kept",
			keptCents: 50_000,
			goalCents: 50_000,
		});
	});

	it("reports partly-kept spending in exact cents with K = G + left", () => {
		expect(savingsGoalStatus(-123.45, 500)).toEqual({
			state: "partly-kept",
			keptCents: 37_655,
			goalCents: 50_000,
		});
		expect(savingsGoalStatus(-300, 500)).toEqual({
			state: "partly-kept",
			keptCents: 20_000,
			goalCents: 50_000,
		});
		expect(savingsGoalStatus(-0.01, 0.03)).toEqual({
			state: "partly-kept",
			keptCents: 2,
			goalCents: 3,
		});
	});

	it("reports Missed only after spending passes income plus goal", () => {
		expect(savingsGoalStatus(-500.01, 500)).toEqual({
			state: "missed",
			goalCents: 50_000,
		});
		expect(savingsGoalStatus(-501, 500)).toEqual({
			state: "missed",
			goalCents: 50_000,
		});
	});

	it("keeps left = 0 in the full-goal boundary", () => {
		expect(savingsGoalStatus(0, 500)).toEqual({
			state: "kept",
			keptCents: 50_000,
			goalCents: 50_000,
		});
	});

	it("keeps left = -G in the partly-kept boundary with K = 0", () => {
		expect(savingsGoalStatus(-500, 500)).toEqual({
			state: "partly-kept",
			keptCents: 0,
			goalCents: 50_000,
		});
		expect(savingsGoalStatus(-500.01, 500.01)).toEqual({
			state: "partly-kept",
			keptCents: 0,
			goalCents: 50_001,
		});
	});

	it("reports Unavailable when left is null without inventing a zero", () => {
		expect(savingsGoalStatus(null, 500)).toEqual({ state: "unavailable" });
	});
});

describe("savings goal status rendering", () => {
	it("formats kept, partly-kept, Missed and Unavailable with shared money", () => {
		expect(
			savingsGoalStatusText({
				state: "kept",
				keptCents: 50_000,
				goalCents: 50_000,
			}),
		).toBe("$500.00 kept");
		expect(
			savingsGoalStatusText({
				state: "partly-kept",
				keptCents: 20_000,
				goalCents: 50_000,
			}),
		).toBe("$200.00 of $500.00 kept");
		expect(
			savingsGoalStatusText({
				state: "partly-kept",
				keptCents: 37_655,
				goalCents: 50_000,
			}),
		).toBe("$376.55 of $500.00 kept");
		expect(savingsGoalStatusText({ state: "missed", goalCents: 50_000 })).toBe(
			"Missed",
		);
		expect(savingsGoalStatusText({ state: "unavailable" })).toBe("Unavailable");
	});

	it("uses warning tone for partly-kept and danger tone for Missed", () => {
		expect(
			savingsGoalToneClass({
				state: "kept",
				keptCents: 1,
				goalCents: 1,
			}),
		).toBeNull();
		expect(
			savingsGoalToneClass({
				state: "partly-kept",
				keptCents: 1,
				goalCents: 2,
			}),
		).toBe("text-warning-text");
		expect(savingsGoalToneClass({ state: "missed", goalCents: 1 })).toBe(
			"text-danger-text",
		);
		expect(savingsGoalToneClass({ state: "unavailable" })).toBeNull();
	});
});
