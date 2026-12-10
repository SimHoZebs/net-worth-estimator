import { describe, expect, it } from "vitest";
import { schedule } from "@/mocks/safeSpendingTestBuilders.ts";
import { incomeSourceCandidates } from "./safeSpendingIncome.ts";

describe("safe spending income candidates", () => {
	it("offers exactly the server-published candidate schedules", () => {
		const income = schedule({ id: "salary" });
		const candidates = incomeSourceCandidates({
			schedules: [income],
			candidateIds: ["salary"],
		});

		expect(candidates).toEqual([income]);
		expect(candidates[0]).toBe(income);
	});

	it("offers nothing the server did not publish, whatever the row looks like", () => {
		const candidates = incomeSourceCandidates({
			schedules: [
				schedule({ id: "transfer", sourceAccountId: "brokerage" }),
				schedule({ id: "other", destinations: ["missing"] }),
				schedule({ id: "disabled", enabled: false }),
				schedule({ id: "ended", endDate: "2026-11-28" }),
			],
			candidateIds: [],
		});

		expect(candidates).toEqual([]);
	});

	it("keeps an ended-but-server-eligible schedule identical in toggles and effective set", () => {
		const income = schedule({ id: "ended", endDate: "2026-11-28" });
		expect(
			incomeSourceCandidates({
				schedules: [income],
				candidateIds: ["ended"],
			}),
		).toEqual([income]);
	});

	it("keeps an explicitly selected inactive schedule available for removal", () => {
		const income = schedule({ id: "paused", enabled: false });
		expect(
			incomeSourceCandidates({
				schedules: [income],
				candidateIds: [],
				incomeScheduleIds: ["paused"],
			}),
		).toEqual([income]);
	});
});
