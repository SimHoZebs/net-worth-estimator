import { describe, expect, it } from "vitest";
import type { Schedule } from "@/api/generated/model/schedule.ts";
import { financialModelFixture } from "@/mocks/financialModel.ts";
import { incomeSourceCandidates } from "./safeSpendingIncome.ts";

function schedule(overrides: Partial<Schedule> = {}): Schedule {
	return {
		id: "income",
		name: "Income",
		amount: {
			resolver: "expression",
			config: { expression: "1000" },
			inputs: {},
		},
		annualCap: null,
		destinations: ["checking"],
		enabled: true,
		endDate: null,
		priority: 0,
		recurrence: { unit: "month", interval: 1, monthlyMode: "byDate" },
		sourceAccountId: null,
		startDate: "2026-01-01",
		...overrides,
	};
}

describe("safe spending income candidates", () => {
	it("keeps a raw schedule selectable when any destination is a cash account", () => {
		const income = schedule({
			destinations: ["brokerage", "checking", "savings"],
		});
		const candidates = incomeSourceCandidates({
			accounts: financialModelFixture.accounts,
			schedules: [income],
			spendingIds: ["savings"],
			today: "2026-11-29",
		});

		expect(candidates).toEqual([income]);
		expect(candidates[0]).toBe(income);
	});

	it("excludes transfers, unavailable destinations, and inactive schedules", () => {
		const candidates = incomeSourceCandidates({
			accounts: financialModelFixture.accounts,
			schedules: [
				schedule({ id: "transfer", sourceAccountId: "brokerage" }),
				schedule({ id: "other", destinations: ["missing"] }),
				schedule({ id: "disabled", enabled: false }),
				schedule({ id: "ended", endDate: "2026-11-28" }),
			],
			spendingIds: ["checking"],
			today: "2026-11-29",
		});

		expect(candidates).toEqual([]);
	});

	it("keeps an explicitly selected inactive schedule available for removal", () => {
		const income = schedule({ id: "paused", enabled: false });
		expect(
			incomeSourceCandidates({
				accounts: financialModelFixture.accounts,
				schedules: [income],
				spendingIds: ["checking"],
				incomeScheduleIds: ["paused"],
				today: "2026-11-29",
			}),
		).toEqual([income]);
	});
});
