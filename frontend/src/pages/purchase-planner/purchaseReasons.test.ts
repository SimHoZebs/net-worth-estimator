import { describe, expect, it } from "vitest";
import {
	purchaseReasonLabel,
	PURCHASE_REASON_LABELS,
	maxPositiveLeft,
} from "./purchaseReasons.ts";

describe("purchaseReasonLabel", () => {
	it("maps every unplaced reason code to its exact label", () => {
		expect(purchaseReasonLabel("blocked")).toBe(
			"Blocked by a higher priority purchase",
		);
		expect(purchaseReasonLabel("funding-account-outside-safe-spending")).toBe(
			"Funding account isn't in Safe Spending",
		);
		expect(purchaseReasonLabel("unknown")).toBe("Unavailable");
		expect(purchaseReasonLabel("beyond-ledger")).toBe(
			"Doesn't fit in the next 12 months",
		);
		expect(purchaseReasonLabel("set-aside-too-large")).toBe(
			"Set-aside is larger than a paycheck can spare",
		);
		expect(purchaseReasonLabel("cash-short")).toBe(
			"Cash is already short before a scheduled payment",
		);
	});

	it("registered codes match", () => {
		expect(Object.keys(PURCHASE_REASON_LABELS).sort()).toEqual(
			[
				"blocked",
				"beyond-ledger",
				"cash-short",
				"funding-account-outside-safe-spending",
				"set-aside-too-large",
				"unknown",
			].sort(),
		);
	});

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

	it("returns empty for null", () => {
		expect(purchaseReasonLabel(null)).toBe("");
	});
});
