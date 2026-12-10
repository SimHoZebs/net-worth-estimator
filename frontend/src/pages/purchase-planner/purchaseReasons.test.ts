import { describe, expect, it } from "vitest";
import { purchaseReasonLabel, maxPositiveLeft } from "./purchaseReasons.ts";

describe("purchaseReasonLabel", () => {
	it("maxPositiveLeft picks the largest positive left, null when none", () => {
		expect(
			maxPositiveLeft([
				{ left: -5 },
				{ left: 0 },
				{ left: 120 },
				{ left: 300 },
				{ left: null },
			]),
		).toBe(300);
		expect(
			maxPositiveLeft([{ left: -5 }, { left: 0 }, { left: null }]),
		).toBeNull();
		expect(maxPositiveLeft([])).toBeNull();
		expect(maxPositiveLeft(null)).toBeNull();
	});

	it("names the blocking purchase for the blocked variant", () => {
		expect(purchaseReasonLabel("blocked", "Plane ticket")).toBe(
			"Blocked by Plane ticket",
		);
		expect(purchaseReasonLabel("blocked", null)).toBe(
			"Blocked by a higher priority purchase",
		);
		expect(purchaseReasonLabel("blocked")).toBe(
			"Blocked by a higher priority purchase",
		);
	});
});
