import type { SafeSpendingSummary } from "@/api/generated/model/safeSpendingSummary.ts";

export function summaryFixture(
	overrides: Partial<SafeSpendingSummary> = {},
): SafeSpendingSummary {
	return {
		revision: "synthetic",
		cashAsOf: "2026-11-17",
		reasons: [],
		cashAvailable: null,
		bills: [],
		cycleFundingPayday: "2026-11-27",
		payoffDate: "2026-11-30",
		cycleStart: "2026-10-20",
		cycleEnd: "2026-11-19",
		cycleReset: "2026-11-20",
		daysUntilReset: 3,
		nextCycleEnd: "2026-12-19",
		incomeFunded: null,
		savingsAllowance: null,
		fundingRoom: null,
		forecastCashRoom: null,
		nextCycleIncome: null,
		nextCycleDiscretionary: null,
		paymentPeriodStart: "2026-10-31",
		paidByPayday: null,
		unpaidByPayday: null,
		cashCushion: null,
		effectiveCashAccountIds: [],
		effectiveCardAccountIds: [],
		effectiveBillScheduleIds: [],
		...overrides,
	};
}
