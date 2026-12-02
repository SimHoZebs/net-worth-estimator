import { describe, expect, it } from "vitest";
import golden from "../../../backend/internal/safespending/testdata/characterization/novemberForecastFixture.json";
import { summaryFixture } from "./safeSpendingSummary.ts";

const cut = golden.cuts.find((entry) => entry.name === "close-day");
if (!cut) throw new Error("golden cut close-day is missing");

// The mock defaults trace to the backend November golden cut, not
// hand-picked numbers. Regenerate with
// frontend/scripts/generate-safe-spending-fixture.mjs after an intentional
// golden change; this test fails on drift either way.
describe("safe spending summary fixture", () => {
	it("matches the November golden cut field for field", () => {
		const summary = cut.summary;
		expect(summaryFixture()).toEqual({
			revision: "synthetic",
			cashAsOf: summary.cashAsOf,
			reasons: summary.reasons,
			cashAvailable: summary.cashAvailable,
			bills: summary.bills,
			cycleFundingPayday: summary.cycleFundingPayday,
			payoffDate: summary.payoffDate,
			cycleStart: summary.cycleStart,
			cycleEnd: summary.cycleEnd,
			cycleReset: summary.cycleReset,
			daysUntilReset: summary.daysUntilReset,
			nextCycleEnd: summary.nextCycleEnd,
			incomeFunded: summary.incomeFunded,
			savingsAllowance: summary.savingsAllowance,
			fundingRoom: summary.fundingRoom,
			forecastCashRoom: summary.forecastCashRoom,
			nextCycleIncome: summary.nextCycleIncome,
			nextCycleDiscretionary: summary.nextCycleDiscretionary,
			paymentPeriodStart: summary.paymentPeriodStart,
			paidByPayday: summary.paidByPayday,
			unpaidByPayday: summary.unpaidByPayday,
			cashCushion: summary.cashCushion,
			effectiveCashAccountIds: summary.effectiveCashAccountIds,
			effectiveCardAccountIds: summary.effectiveCardAccountIds,
			effectiveBillScheduleIds: summary.effectiveBillScheduleIds,
		});
	});

	it("pins the November 17 example totals", () => {
		const summary = summaryFixture();
		expect(summary.incomeFunded).toBe(4559.09);
		expect(summary.fundingRoom).toBe(4951.09);
		expect(summary.cashCushion).toBe(392);
		expect(summary.nextCycleDiscretionary).toBe(8346.09);
	});
});
