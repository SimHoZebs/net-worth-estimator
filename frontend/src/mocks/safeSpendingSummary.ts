import type { SafeSpendingSummary } from "@/api/generated/model/safeSpendingSummary.ts";

// Generated from backend/internal/safespending/testdata/characterization/novemberForecastFixture.json cut "close-day" (2026-11-17) by
// frontend/scripts/generate-safe-spending-fixture.mjs. Do not hand-edit the
// defaults: scripts/safe-spending-fixture.test.mjs pins them to the golden cut.
export function summaryFixture(
	overrides: Partial<SafeSpendingSummary> = {},
): SafeSpendingSummary {
	return {
		revision: "synthetic",
		cashAsOf: "2026-11-17",
		reasons: [],
		cashAvailable: 392,
		bills: [
			{
				id: "schedule:rent:2026-11-21",
				transactionId: null,
				actualDate: null,
				scheduleId: "rent",
				accountId: "checking",
				name: "rent",
				date: "2026-11-21",
				amount: 91.08,
				status: "unpaid",
			},
		],
		cycleFundingPayday: "2026-11-30",
		payoffDate: "2026-11-30",
		cycleStart: "2026-10-20",
		cycleEnd: "2026-11-19",
		cycleReset: "2026-11-20",
		daysUntilReset: 3,
		nextCycleEnd: "2026-12-19",
		incomeFunded: 4559.09,
		savingsAllowance: 4059.09,
		fundingRoom: 4951.09,
		forecastCashRoom: 300.92,
		nextCycleIncome: 3395,
		nextCycleDiscretionary: 8346.09,
		paymentPeriodStart: "2026-10-31",
		paidByPayday: 0,
		unpaidByPayday: 91.08,
		cashCushion: 392,
		effectiveCashAccountIds: ["checking"],
		effectiveCardAccountIds: ["card-a", "card-b"],
		effectiveBillScheduleIds: ["rent", "housing", "later-period"],
		...overrides,
	};
}
