import type { EvaluationDiagnostic } from "../api/contracts.ts";

export type PrincipalPolicy =
	| "allow-drawdown"
	| "preserve-nominal-principal"
	| "preserve-real-principal";

export interface IndependenceWithdrawalFailure {
	date: string;
	requested: number | null;
	realized: number | null;
	shortfall: number | null;
	constraints: string[];
	accountIds: string[];
}

export interface IndependenceOutcome {
	kind: "summary" | "ineligible" | "evaluated";
	attempted: boolean;
	cycleEstablished: boolean | null;
	/** Backend outcome booleans, passed through unchanged. */
	expensesFullyCovered: boolean | null;
	principalReplenished: boolean | null;
	hadWithdrawalShortfall: boolean | null;
	firstShortfallDate: string | null;
	firstShortfall: IndependenceWithdrawalFailure | null;
	startingBalance: number | null;
	endingBalance: number | null;
	endingRealBalance: number | null;
	trajectory: { date: string; balance: number }[];
}

export interface IndependenceCandidate {
	date: string;
	netWorth: number | null;
	minimumNetWorth: number | null;
	minimumNetWorthMet: boolean | null;
	annualIncome: number | null;
	annualWithdrawals: number | null;
	annualCapacity: number | null;
	annualSpending: number | null;
	coverage: number | null;
	covered: boolean | null;
	assets: {
		accountId: string;
		capacity: number;
		balance: number;
		rate: number;
	}[];
	outcome: IndependenceOutcome | null;
}

/** The single FI verdict, computed once when the analysis is mapped. */
export interface IndependenceVerdictInfo {
	reachedDate: string | null;
	tooShort: boolean;
	availableYears: number | null;
	requiredYears: number | null;
}

export interface FinancialIndependenceAnalysis {
	available: boolean;
	startDate: string;
	endDate: string | null;
	evaluationYears: number | null;
	principalPolicy: PrincipalPolicy | null;
	requiredConfidence: number | null;
	expenseBasis: string | null;
	candidates: IndependenceCandidate[];
	firstCoverageDate: string | null;
	firstSelfSustainingDate: string | null;
	defaultDate: string | null;
	verdict: IndependenceVerdictInfo;
	diagnostics: EvaluationDiagnostic[];
	accountNames: Record<string, string>;
	incomeNames: string[];
	continuingNames: string[];
}

export interface FinancialIndependenceRange {
	probability: number | null;
	date: string | null;
	dateProbability: number | null;
	count: number;
}

/** Display the engine's annual funding amounts without rerunning the FI test. */
export function independenceFunding(candidate: IndependenceCandidate) {
	const {
		annualIncome: income,
		annualWithdrawals: withdrawals,
		annualCapacity: capacity,
		annualSpending: spending,
		coverage,
	} = candidate;
	if (
		income === null ||
		withdrawals === null ||
		capacity === null ||
		spending === null ||
		!(spending > 0) ||
		coverage === null
	)
		return null;
	return {
		income,
		withdrawals,
		capacity,
		spending,
		coverage,
		gap: Math.max(0, spending - capacity),
		surplus: Math.max(0, capacity - spending),
	};
}

/**
 * Compute the FI verdict once from the backend milestones and candidates.
 * A horizon too short for the configured window shows up as an available
 * analysis with no candidate rows, so no client date math decides it.
 * Available years are the request horizon itself, passed through from the
 * evaluation-outcome context; deriving them from start/end dates would
 * misstate any span that is not a whole number of years.
 */
export function independenceVerdict(
	analysis: Pick<
		FinancialIndependenceAnalysis,
		"available" | "candidates" | "evaluationYears" | "firstSelfSustainingDate"
	>,
	horizonYears: number | null | undefined,
): IndependenceVerdictInfo {
	const availableYears =
		horizonYears !== undefined && horizonYears !== null ? horizonYears : null;
	const requiredYears = analysis.evaluationYears;
	const tooShort =
		analysis.available &&
		!analysis.candidates.length &&
		availableYears !== null &&
		requiredYears !== null;
	return {
		reachedDate: analysis.firstSelfSustainingDate,
		tooShort,
		availableYears,
		requiredYears,
	};
}
