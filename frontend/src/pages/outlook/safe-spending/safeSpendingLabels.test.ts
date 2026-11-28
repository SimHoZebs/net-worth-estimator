import { describe, expect, it } from "vitest";
import {
	safeSpendingReasonText,
	safeSpendingStatusText,
	transactionLabel,
} from "./safeSpendingLabels.ts";

describe("safe spending labels", () => {
	it("keeps the action available without inventing a count", () => {
		expect(transactionLabel()).toBe("Transactions");
	});

	it.each([
		[0, "0 transactions"],
		[1, "1 transaction"],
		[2, "2 transactions"],
	])("labels %i visible rows exactly", (count, label) => {
		expect(transactionLabel(count)).toBe(label);
	});

	it("reads the status as an evidence state", () => {
		expect(safeSpendingStatusText("available")).toBe("Cash evidence available");
		expect(safeSpendingStatusText("uncertain")).toBe(
			"Cash evidence incomplete",
		);
		expect(safeSpendingStatusText("unavailable")).toBe(
			"Cash evidence unavailable",
		);
		expect(safeSpendingStatusText(null)).toBe(
			"Cash evidence status unavailable",
		);
	});

	it("translates reason codes and keeps unknown codes generic", () => {
		expect(safeSpendingReasonText("cash-baseline-missing")).toBe(
			"A selected account has no cash observation.",
		);
		expect(safeSpendingReasonText("mystery")).toBe(
			"Some cash evidence is incomplete.",
		);
	});
});
