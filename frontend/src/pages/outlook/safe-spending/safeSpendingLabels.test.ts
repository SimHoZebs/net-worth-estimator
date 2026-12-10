import { describe, expect, it } from "vitest";
import { closingDayMissingText } from "./safeSpendingLabels.ts";

describe("safe spending labels", () => {
	it("names the card behind a null left from an unknown closing day", () => {
		expect(closingDayMissingText(["card-closing-day-unknown: Card A"])).toBe(
			"Card A statement closing day unknown",
		);
		expect(
			closingDayMissingText([
				"card-closing-day-unknown: Card A",
				"card-closing-day-unknown: Card B",
			]),
		).toBe("Card A, Card B statement closing day unknown");
	});

	it("falls back to plain Unavailable copy without the closing-day reason", () => {
		expect(closingDayMissingText(["income-unavailable"])).toBeUndefined();
		expect(closingDayMissingText([])).toBeUndefined();
		expect(closingDayMissingText(null)).toBeUndefined();
		expect(closingDayMissingText(undefined)).toBeUndefined();
	});
});
