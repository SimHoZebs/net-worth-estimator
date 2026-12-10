import { categoryGroup } from "../domain/categories.ts";
import { money, percent } from "../domain/format.ts";
import { fundingLabels } from "../domain/fundingTerminology.ts";
import type {
	FundingGap,
	FundingTransactionKind,
} from "../domain/fundingGaps.ts";
import type { Evaluation } from "../domain/model.ts";
import type { EvaluationDisplay, TransactionResult } from "../domain/result.ts";
import { financialIndependenceDisplay } from "./financialIndependence.ts";
import type {
	AccountBalanceEnvelope,
	CycleFulfillmentEnvelope,
	EvaluationKind,
	EvaluationResultEnvelope,
	EvaluationResultStatus,
	NetWorthThresholdEnvelope,
	ProjectionAccountSummary,
	TransactionFulfillmentEnvelope,
} from "./contracts.ts";

/** Everything an outcome mapper reads besides its instance and envelope. */
export interface EvaluationOutcomeContext {
	currentNetWorth: number;
	accountBalances: Map<string, ProjectionAccountSummary>;
	projectionStartDate: string;
	/** First non-historical timeline date. The backend scans only projected
	 * rows for a reached date, so already-met compares against this date,
	 * not the projection start (which may be a historical row). */
	firstProjectedDate: string;
	transactions: TransactionResult[];
	model: {
		accounts?: { id: string; name: string }[];
		transactions?: { id: string; name: string; category?: string | null }[];
		schedules?: { id: string; name: string; category?: string | null }[];
	} | null;
	horizonEndDate: string | null;
	/** Request horizon in whole years, when the caller computed one. The FI
	 * verdict reads available years from here, never from date subtraction. */
	horizonYears?: number | null;
}

function baseDisplay(
	evaluation: Evaluation,
	envelope: EvaluationResultEnvelope | undefined,
): EvaluationDisplay {
	return {
		evaluation,
		status: envelope?.status ?? "indeterminate",
		diagnostics: envelope?.diagnostics ?? [],
		firstDate: null,
		reached: false,
		alreadyMet: false,
		current: null,
		goal: null,
		outcomeDate: null,
		outcomeText: "",
		qualifier: null,
		progress: null,
		transactionIds: null,
		fundingGaps: [],
		financialIndependence: null,
	};
}

/** Display wording for a backend status. Warning and indeterminate stay
 * distinct; the verdict itself always comes from the envelope. */
export function statusLabel(status: EvaluationResultStatus): string {
	switch (status) {
		case "satisfied":
			return "Satisfied";
		case "not-satisfied":
			return "Not satisfied";
		case "warning":
			return "Warning";
		case "indeterminate":
			return "Indeterminate";
	}
}

function reachedDateDisplay(
	evaluation: Evaluation,
	envelope: NetWorthThresholdEnvelope | AccountBalanceEnvelope | undefined,
	context: EvaluationOutcomeContext,
): EvaluationDisplay {
	const deterministic = envelope?.deterministic ?? null;
	const firstDate = deterministic?.firstReachedDate ?? null;
	const accountId =
		evaluation.kind === "accountBalance"
			? (evaluation.config.accountId ?? null)
			: null;
	const current =
		evaluation.kind === "netWorthThreshold"
			? context.currentNetWorth
			: accountId === null
				? 0
				: (context.accountBalances.get(accountId)?.startingBalance ?? 0);
	const status = envelope?.status ?? "indeterminate";
	return {
		...baseDisplay(evaluation, envelope),
		status,
		firstDate,
		reached: deterministic?.reached ?? false,
		alreadyMet: firstDate !== null && firstDate === context.firstProjectedDate,
		current,
		outcomeDate: firstDate,
		outcomeText: statusLabel(status),
	};
}

/** Category-first ledger icon kind, as the deleted derivation mapped it:
 * the saved transaction's category wins, the backend flow is the fallback. */
function kindFor(
	category: string | null | undefined,
	flow: string,
): FundingTransactionKind {
	const group = category == null ? null : categoryGroup(category);
	switch (group) {
		case "INCOME":
			return "income";
		case "TRANSFER_IN":
		case "TRANSFER_OUT":
			return "transfer";
		case "RENT_AND_UTILITIES":
			return "housing";
		case "FOOD_AND_DRINK":
			return "groceries";
		case "HOME_IMPROVEMENT":
			return "repair";
		case "GOVERNMENT_AND_NON_PROFIT":
			return "tax";
		default:
			break;
	}
	if (flow === "transfer") return "transfer";
	if (flow === "income") return "income";
	return "other";
}

/** Present backend funding-gap evidence attached to transaction events.
 * The backend decides which events carry evidence; this only lays the
 * evidence out, scoped to the evaluation's configured transactions.
 * Evidence rounding to a zero shortfall is skipped, mirroring the old
 * frontend guard, so a fractional gap never renders as "$0.00 short". */
function fundingGapsFromEvidence(
	transactions: TransactionResult[],
	transactionIds: string[] | null,
	categoryById: Map<string, string | null>,
): FundingGap[] {
	const selected = transactionIds === null ? null : new Set(transactionIds);
	const occurrenceByKey = new Map<string, number>();
	return transactions.flatMap((transaction): FundingGap[] => {
		const evidence = transaction.fundingGap;
		if (!evidence) return [];
		if (!(evidence.unfulfilledAmount > 0)) return [];
		if (selected !== null && !selected.has(transaction.transactionId))
			return [];
		const baseKey = `${transaction.transactionId}\u0000${transaction.date}`;
		const occurrence = occurrenceByKey.get(baseKey) ?? 0;
		occurrenceByKey.set(baseKey, occurrence + 1);
		return [
			{
				id: `${transaction.transactionId}-${transaction.date}-${occurrence}`,
				date: transaction.date,
				name: transaction.name,
				fundingAccount: {
					id: evidence.fundingAccountId,
					name: evidence.fundingAccountName,
				},
				openingBalance: evidence.openingBalance,
				requiredAmount: evidence.requiredAmount,
				availableAmount: evidence.availableAmount,
				unfulfilledAmount: evidence.unfulfilledAmount,
				windowStartDate: evidence.windowStartDate,
				transactions: (evidence.entries ?? []).map((entry) => ({
					id: entry.id,
					date: entry.date,
					name: entry.name,
					amount: entry.amount,
					kind: kindFor(
						categoryById.get(entry.transactionId) ?? null,
						entry.flow,
					),
					...(entry.counterpartAccountName
						? { counterpartAccountName: entry.counterpartAccountName }
						: {}),
				})),
			},
		];
	});
}

function transactionDisplay(
	evaluation: Evaluation,
	envelope: TransactionFulfillmentEnvelope | undefined,
	context: EvaluationOutcomeContext,
): EvaluationDisplay {
	const deterministic = envelope?.deterministic ?? null;
	const status = envelope?.status ?? "indeterminate";
	const transactionIds =
		evaluation.kind === "transactionFulfillment"
			? (evaluation.config.transactionIds ?? null)
			: null;
	const completion = deterministic?.completionRate ?? null;
	return {
		...baseDisplay(evaluation, envelope),
		status,
		outcomeDate: deterministic?.firstUnderfulfilledDate ?? null,
		outcomeText:
			status === "satisfied"
				? fundingLabels.clear
				: status === "not-satisfied"
					? "Shortfall"
					: statusLabel(status),
		progress:
			completion !== null &&
			completion >= 0 &&
			deterministic?.firstUnderfulfilledDate
				? { fraction: completion, current: percent(completion), share: null }
				: null,
		transactionIds,
		fundingGaps: fundingGapsFromEvidence(
			context.transactions,
			transactionIds,
			new Map(
				[
					...(context.model?.transactions ?? []),
					...(context.model?.schedules ?? []),
				].map((item) => [item.id, item.category ?? null]),
			),
		),
	};
}

function cycleDisplay(
	evaluation: Evaluation,
	envelope: CycleFulfillmentEnvelope | undefined,
): EvaluationDisplay {
	const deterministic = envelope?.deterministic ?? null;
	const status = envelope?.status ?? "indeterminate";
	const spent = deterministic?.spent ?? null;
	const budget = deterministic?.budget ?? null;
	const fraction =
		spent !== null && budget !== null && budget > 0
			? Math.max(0, spent / budget)
			: null;
	return {
		...baseDisplay(evaluation, envelope),
		status,
		outcomeText:
			status === "satisfied"
				? "Within budget"
				: status === "not-satisfied"
					? "Over budget"
					: statusLabel(status),
		progress:
			fraction !== null && spent !== null
				? {
						fraction,
						current: money(spent),
						share: `${Math.round(fraction * 100)}%`,
					}
				: null,
	};
}

/**
 * One outcome mapper per evaluation kind. Each reads its generated per-kind
 * envelope and renders the backend status as the verdict; a missing envelope
 * renders indeterminate instead of fetching. The card registry resolves
 * kinds through the same EVALUATION_KINDS keys.
 */
export const EVALUATION_OUTCOME_RENDERERS: {
	[K in EvaluationKind]: (
		evaluation: Evaluation,
		envelope: EvaluationResultEnvelope | undefined,
		context: EvaluationOutcomeContext,
	) => EvaluationDisplay;
} = {
	financialIndependence: (evaluation, envelope, context) => {
		if (evaluation.kind !== "financialIndependence")
			return baseDisplay(evaluation, envelope);
		return financialIndependenceDisplay(
			evaluation,
			envelope as
				| import("./contracts.ts").FinancialIndependenceEnvelope
				| undefined,
			context.model,
			context.projectionStartDate,
			context.horizonEndDate,
			context.horizonYears,
		);
	},
	netWorthThreshold: (evaluation, envelope, context) =>
		reachedDateDisplay(
			evaluation,
			envelope as NetWorthThresholdEnvelope | undefined,
			context,
		),
	accountBalance: (evaluation, envelope, context) =>
		reachedDateDisplay(
			evaluation,
			envelope as AccountBalanceEnvelope | undefined,
			context,
		),
	transactionFulfillment: (evaluation, envelope, context) =>
		transactionDisplay(
			evaluation,
			envelope as TransactionFulfillmentEnvelope | undefined,
			context,
		),
	cycleFulfillment: (evaluation, envelope) =>
		cycleDisplay(evaluation, envelope as CycleFulfillmentEnvelope | undefined),
};
