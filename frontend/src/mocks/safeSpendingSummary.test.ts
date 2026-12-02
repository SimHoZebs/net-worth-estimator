import { describe, expect, it } from "vitest";
import { summaryFixture } from "./safeSpendingSummary.ts";

// The defaults trace to the backend November golden cut; the field-for-field
// trace runs in scripts/safe-spending-fixture.test.mjs, because the Vercel
// build excludes backend/ from the frontend type check.
describe("safe spending summary fixture", () => {
	it("pins the November 17 example totals", () => {
		const summary = summaryFixture();
		expect(summary.incomeFunded).toBe(4559.09);
		expect(summary.fundingRoom).toBe(4951.09);
		expect(summary.cashCushion).toBe(392);
		expect(summary.nextCycleDiscretionary).toBe(8346.09);
	});
});
