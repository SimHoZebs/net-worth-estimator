import { describe, expect, it } from "vitest";
import { transactionPeriodLabel } from "./safeSpendingLabels.ts";

describe("safe spending transaction count label", () => {
	it("keeps the action available without inventing a count", () => {
		expect(transactionPeriodLabel()).toBe("Transactions this period");
	});

	it.each([
		[0, "0 transactions this period"],
		[1, "1 transaction this period"],
		[2, "2 transactions this period"],
	])("labels %i visible rows exactly", (count, label) => {
		expect(transactionPeriodLabel(count)).toBe(label);
	});
});
