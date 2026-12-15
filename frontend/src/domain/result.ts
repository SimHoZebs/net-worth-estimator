import type {
	EvaluationDiagnostic,
	EvaluationResultStatus,
	FundingGapEvidence,
	TransactionFulfillment,
} from "../api/contracts.ts";
import type {
	FinancialIndependenceAnalysis,
	FinancialIndependenceRange,
} from "./financialIndependence.ts";
import type { FundingGap } from "./fundingGaps.ts";
import { clampMonth, utcDate } from "./format.ts";
import type { Evaluation } from "./model.ts";

export type { EvaluationResultStatus };

export interface Point {
	date: string;
	total: number;
	balances: Record<string, number>;
}
export interface Occurrence {
	date: string;
	transaction: import("./model.ts").Transaction;
	amount: number;
}
export interface TransactionAccountDelta {
	accountId: string;
	delta: number;
}
export interface TransactionResult {
	date: string;
	transactionId: string;
	name: string;
	requested: number;
	realized: number;
	fromId: string | null;
	toId: string | null;
	available: number | null;
	constraint: string | null;
	accountDeltas: TransactionAccountDelta[];
	constraintTypes?: string[];
	fulfillment?: TransactionFulfillment;
	/** Server-owned funding-gap evidence for a reportable unfulfilled event. */
	fundingGap?: FundingGapEvidence | null;
}

export interface EvaluationProgress {
	fraction: number;
	current: string;
	share: string | null;
}

/**
 * The one evaluation display row, for every kind. The saved instance passes
 * through on `evaluation`; `status` and `diagnostics` are the backend
 * envelope verdict. Kind-specific fields stay null or empty for other kinds.
 */
export interface EvaluationDisplay {
	evaluation: Evaluation;
	status: EvaluationResultStatus;
	diagnostics: EvaluationDiagnostic[];
	/** Reached-date kinds: backend first reached date, verdict and current value. */
	firstDate: string | null;
	reached: boolean;
	alreadyMet: boolean;
	current: number | null;
	/** Short display outcome for the funding, cycle and FI cards. */
	goal: string | null;
	outcomeDate: string | null;
	outcomeText: string;
	qualifier: string | null;
	progress: EvaluationProgress | null;
	/** Configured transaction scope for transaction-fulfillment evidence. Null means all. */
	transactionIds: string[] | null;
	/** Backend funding-gap evidence attached to transaction events. */
	fundingGaps: FundingGap[];
	financialIndependence: FinancialIndependenceAnalysis | null;
}

export interface Projection {
	points: Point[];
	currentNetWorth: number;
	/** Server-owned change since the first bank sync at the projection
	 * start cut; absent when no such checkpoint exists. */
	changeSinceFirstSync?: {
		date: string;
		amount: number;
		fraction: number | null;
		baselineNetWorth: number;
	} | null;
	transactions: TransactionResult[];
	firstFailure: TransactionResult | null;
	evaluations: EvaluationDisplay[];
	startDateHasCheckpoint?: boolean;
}
export interface FinancialIndependenceRanges {
	financialIndependence: Record<string, FinancialIndependenceRange>;
}

function monthDate({
	year,
	month,
	day,
}: {
	year: number;
	month: number;
	day: number;
}) {
	return clampMonth({ year, month, day });
}

// The horizon end date, clamped to month end. The backend resolves its own end
// date; the client uses this to label the visible range.
export function horizonDate({
	start,
	years,
}: {
	start: string;
	years: number;
}) {
	const value = utcDate(start);
	return monthDate({
		year: value.getUTCFullYear() + years,
		month: value.getUTCMonth(),
		day: value.getUTCDate(),
	});
}
