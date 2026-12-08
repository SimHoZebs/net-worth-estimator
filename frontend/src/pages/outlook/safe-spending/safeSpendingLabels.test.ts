import { describe, expect, it } from "vitest";
import { dueBeforeLabel } from "./safeSpendingLabels.ts";

describe("safe spending labels", () => {
	it("names the due-before segment with its date", () => {
		expect(dueBeforeLabel("Dec 30")).toBe("Due before Dec 30");
	});

	it("names the next paycheck when the date is unknown", () => {
		expect(dueBeforeLabel(null)).toBe("Due before next paycheck");
	});
});
