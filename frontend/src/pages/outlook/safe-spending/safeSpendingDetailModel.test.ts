import { describe, expect, it } from "vitest";
import {
	activePeriodCaption,
	isSafeSpendingDetailsTab,
	SAFE_SPENDING_DETAIL_TABS,
} from "./safeSpendingDetailModel.ts";

describe("safe spending detail model", () => {
	it("keeps Details first, Spending second, and Configure last", () => {
		expect(SAFE_SPENDING_DETAIL_TABS).toEqual([
			{ id: "details", label: "Details" },
			{ id: "spending", label: "Spending" },
			{ id: "configure", label: "Configure" },
		]);
		expect(isSafeSpendingDetailsTab("details")).toBe(true);
		expect(isSafeSpendingDetailsTab("spending")).toBe(false);
		expect(isSafeSpendingDetailsTab("configure")).toBe(false);
	});

	it("captions the server-owned first ledger period", () => {
		expect(
			activePeriodCaption({
				start: "2026-10-30",
				end: "2026-11-30",
			}),
		).toBe("Oct 30, 2026 – Nov 30, 2026");
	});

	it("withholds the caption when no paycheck period is published", () => {
		expect(
			activePeriodCaption({ start: "", end: "2026-11-30" }),
		).toBeUndefined();
		expect(
			activePeriodCaption({ start: "2026-10-30", end: "" }),
		).toBeUndefined();
	});
});
