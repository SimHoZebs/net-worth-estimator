import type { IndependenceCandidate } from "./financialIndependence.ts";
import { utcDate } from "./format.ts";

export interface IndependenceCoveragePoint {
	time: number;
	coverage: number | null;
	income: number | null;
}

/**
 * One timeline point per candidate date. Incomplete evidence stays null, so
 * TanStack line and area marks break the path instead of drawing through a
 * date the engine could not evaluate.
 */
export function independenceCoveragePoints(
	candidates: ReadonlyArray<
		Pick<
			IndependenceCandidate,
			"date" | "coverage" | "annualIncome" | "annualSpending"
		>
	>,
): IndependenceCoveragePoint[] {
	return candidates.map((row) => {
		const { coverage, annualIncome, annualSpending } = row;
		if (
			coverage === null ||
			annualIncome === null ||
			annualSpending === null ||
			!(annualSpending > 0)
		)
			return {
				time: utcDate(row.date).getTime(),
				coverage: null,
				income: null,
			};
		return {
			time: utcDate(row.date).getTime(),
			coverage: Math.max(0, coverage),
			income: Math.max(0, annualIncome / annualSpending),
		};
	});
}
