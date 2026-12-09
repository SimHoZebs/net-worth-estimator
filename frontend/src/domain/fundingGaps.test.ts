import { describe, expect, it } from "vitest";
import {
	orderedFundingGaps,
	summarizeFundingGap,
	type FundingGap,
} from "./fundingGaps.ts";

/** A gap laid out from backend evidence; amounts are the server's numbers. */
function gap(overrides: Partial<FundingGap> = {}): FundingGap {
	return {
		id: "bigbill-2026-02-07-0",
		date: "2026-02-07",
		name: "Big bill",
		fundingAccount: { id: "checking", name: "Cash" },
		openingBalance: 1000,
		requiredAmount: 1500,
		availableAmount: 1200,
		unfulfilledAmount: 300,
		windowStartDate: "2026-02-01",
		transactions: [
			{
				id: "salary-1",
				date: "2026-02-05",
				name: "Salary",
				amount: 500,
				kind: "income",
			},
			{
				id: "bill-1",
				date: "2026-02-06",
				name: "Bill",
				amount: -300,
				kind: "other",
			},
		],
		...overrides,
	};
}

describe("summarizeFundingGap", () => {
	it("summarizes the backend evidence amounts without re-deriving them", () => {
		const summary = summarizeFundingGap(gap());
		expect(summary.available).toBe(1200);
		expect(summary.shortfall).toBe(300);
		expect(summary.coveredAmount).toBe(1200);
		expect(summary.coveragePercent).toBe(80);
		expect(summary.moneyIn).toBe(500);
		expect(summary.moneyOut).toBe(300);
		expect(summary.rows.map((row) => row.balanceAfter)).toEqual([1500, 1200]);
	});

	it("orders gaps by date for display", () => {
		const later = gap({ id: "later", date: "2026-03-01" });
		const earlier = gap({ id: "earlier", date: "2026-02-01" });
		expect(
			orderedFundingGaps([later, earlier]).map((entry) => entry.id),
		).toEqual(["earlier", "later"]);
	});
});
