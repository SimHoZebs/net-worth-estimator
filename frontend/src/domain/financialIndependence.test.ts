import { describe, expect, it } from "vitest";
import {
	independenceFunding,
	independenceVerdict,
	type IndependenceCandidate,
} from "./financialIndependence.ts";

function candidate(
	overrides: Partial<IndependenceCandidate> = {},
): IndependenceCandidate {
	return {
		date: "2030-01-01",
		netWorth: 100_000,
		minimumNetWorth: null,
		minimumNetWorthMet: null,
		annualIncome: 40_000,
		annualWithdrawals: 20_000,
		annualCapacity: 30_000,
		annualSpending: 50_000,
		coverage: 0.6,
		covered: null,
		assets: [],
		outcome: null,
		...overrides,
	};
}

describe("independenceFunding", () => {
	it("returns funding figures for complete evidence", () => {
		expect(independenceFunding(candidate())).toMatchObject({
			income: 40_000,
			spending: 50_000,
			coverage: 0.6,
		});
	});

	it("rejects NaN spending", () => {
		expect(
			independenceFunding(candidate({ annualSpending: Number.NaN })),
		).toBeNull();
	});

	it("rejects non-positive spending", () => {
		expect(independenceFunding(candidate({ annualSpending: 0 }))).toBeNull();
		expect(independenceFunding(candidate({ annualSpending: -1 }))).toBeNull();
	});
});

describe("independenceVerdict", () => {
	const base = {
		available: true,
		candidates: [] as IndependenceCandidate[],
		evaluationYears: 10,
		firstSelfSustainingDate: null,
	};

	it("reads available years from the request horizon, not date subtraction", () => {
		expect(independenceVerdict(base, 7)).toEqual({
			reachedDate: null,
			tooShort: true,
			availableYears: 7,
			requiredYears: 10,
		});
		expect(independenceVerdict(base, 20).availableYears).toBe(20);
	});

	it("is not too short without a known horizon or with candidates", () => {
		expect(independenceVerdict(base, null).tooShort).toBe(false);
		expect(independenceVerdict(base, undefined).availableYears).toBeNull();
		expect(
			independenceVerdict({ ...base, candidates: [candidate()] }, 7).tooShort,
		).toBe(false);
	});
});
