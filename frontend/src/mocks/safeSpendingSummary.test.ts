import { describe, expect, it } from "vitest";
import { summaryFixture } from "./safeSpendingSummary.ts";

// The defaults trace to the backend November golden cut; the field-for-field
// trace runs in scripts/safe-spending-fixture.test.mjs, because the Vercel
// build excludes backend/ from the frontend type check.
describe("safe spending summary fixture", () => {
	it("pins the November 17 example paycheck and cash totals", () => {
		const summary = summaryFixture();
		expect(summary.paychecks?.[0]?.date).toBe("2026-11-30");
		expect(summary.paychecks?.[0]?.left).toBe(95.52);
		expect(summary.cash.spare).toBe(300.92);
		expect(summary.cash.available).toBe(392);
		expect(summary.cash.dueBeforeNextPaycheck).toBe(91.08);
		expect(summary.paychecks?.[0]?.billsPaid).toBe(0);
		expect(summary.paychecks?.[0]?.billsScheduled).toBe(3963.57);
		expect(summary.paychecks?.[0]?.billsTotal).toBe(3963.57);
	});
});
