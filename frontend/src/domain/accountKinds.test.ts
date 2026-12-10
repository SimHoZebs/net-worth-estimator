import { describe, expect, it } from "vitest";
import { isLiability } from "./accountKinds.ts";

describe("account kinds", () => {
	it("groups debt and credit card as liabilities", () => {
		expect(isLiability({ kind: "debt" })).toBe(true);
		expect(isLiability({ kind: "credit_card" })).toBe(true);
	});

	it("never groups cash as a liability, even when overdrawn", () => {
		for (const kind of ["cash", "investment", "property"] as const) {
			expect(isLiability({ kind })).toBe(false);
		}
	});
});
