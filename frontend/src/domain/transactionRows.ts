import type { Schedule } from "@/api/generated/model/schedule.ts";
import type { TransactionRow } from "@/api/generated/model/transactionRow.ts";
import type { Transaction } from "./model.ts";

import { isoDateFromEpochSeconds } from "./format.ts";
import { transactionCategorySourceOf } from "./categories.ts";

const NUMERIC_EXPRESSION = /^-?(?:\d+\.?\d*|\.\d+)(?:e[-+]?\d+)?$/i;

/** Literal figure from a stored amount, or null for calculated recipes.
 * Takes the minimal amount shape so rated lists and shared previews share
 * one policy instead of re-declaring the expression test. */
export function literalAmountOf(
	amount:
		| { resolver?: unknown; config?: unknown; inputs?: unknown }
		| null
		| undefined,
): number | null {
	const config = (amount?.config ?? {}) as Record<string, unknown>;
	const expression = config["expression"];
	if (
		typeof expression === "string" &&
		NUMERIC_EXPRESSION.test(expression.trim())
	) {
		const value = Number(expression.trim());
		if (Number.isFinite(value)) return value;
	}
	for (const key of ["value", "amount"] as const) {
		const candidate = config[key];
		if (typeof candidate === "number" && Number.isFinite(candidate))
			return candidate;
	}
	return null;
}

/** Yearly percent from a stored growth-factor input, or zero. */
export function growthPercentOf(amount: TransactionRow["amount"]): number {
	const inputs = (amount?.inputs ?? {}) as Record<
		string,
		{
			source?: unknown;
			provider?: unknown;
			arguments?: unknown;
		}
	>;
	for (const name of Object.keys(inputs).sort()) {
		const binding = inputs[name];
		if (binding?.source !== "provider" || binding.provider !== "growth-factor")
			continue;
		const rate = (binding.arguments as Record<string, unknown> | null)?.[
			"annualGrowthRate"
		];
		if (typeof rate === "number" && Number.isFinite(rate)) return rate * 100;
	}
	return 0;
}

type TransactionQueryExtras = {
	claim?: { scheduleId?: unknown; occurrenceDate?: unknown } | null;
	pending?: unknown;
	void?: unknown;
	postedTime?: unknown;
	transactionTime?: unknown;
	annualCap?: unknown;
	receiptIds?: unknown;
};

function dayFromStamps(
	transactionTime: unknown,
	postedTime: unknown,
): string | null {
	const stamp =
		typeof transactionTime === "number" && transactionTime > 0
			? transactionTime
			: typeof postedTime === "number" && postedTime > 0
				? postedTime
				: 0;
	if (!stamp) return null;
	return isoDateFromEpochSeconds(stamp);
}

function settledDayOf(postedTime: unknown): string | null {
	if (typeof postedTime !== "number" || postedTime <= 0) return null;
	return isoDateFromEpochSeconds(postedTime);
}

/**
 * Effective start day of a stored transaction row. An explicit date wins;
 * otherwise the transaction instant or the posted instant supplies the day.
 */
export function transactionStartDateOf(row: TransactionRow): string {
	const extra = row as TransactionRow & TransactionQueryExtras;
	return (
		row.startDate ||
		dayFromStamps(extra.transactionTime, extra.postedTime) ||
		""
	);
}

/**
 * Narrow query transaction to display transaction. Non-literal amounts resolve
 * through the caller's projection figure; without one the transaction stays
 * Varies.
 */
export function transactionToDisplay(
	row: TransactionRow,
	resolved?: { requested: number } | null,
): Transaction {
	const extra = row as TransactionRow & TransactionQueryExtras;
	const literal = literalAmountOf(row.amount);
	const requested =
		resolved && Number.isFinite(resolved.requested) ? resolved.requested : null;
	const amount = literal ?? requested;
	const claim = extra.claim;
	return {
		kind: "transaction",
		id: row.id,
		name: row.name || row.id,
		amount: Math.max(0, amount ?? 0),
		amountKnown: amount !== null,
		fromId: row.sourceAccountId,
		toId: row.destinations?.[0] ?? null,
		destinations: row.destinations ?? [],
		startDate: transactionStartDateOf(row),
		endDate: row.endDate,
		annualIncrease: growthPercentOf(row.amount),
		enabled: row.enabled,
		readOnly: row.readOnly,
		claimScheduleId:
			typeof claim?.scheduleId === "string" && claim.scheduleId
				? claim.scheduleId
				: null,
		claimOccurrenceDate:
			typeof claim?.occurrenceDate === "string" && claim.occurrenceDate
				? claim.occurrenceDate
				: null,
		// Neither pending holds nor vanished holds have posted: legacy
		// rows may still carry a fabricated sync-time posted instant.
		postedDate:
			extra.pending !== true && extra.void !== true
				? settledDayOf(extra.postedTime)
				: null,
		pending: extra.pending === true,
		void: extra.void === true,
		syncOwned: row.syncOwned === true,
		category: row.category ?? null,
		categorySource: transactionCategorySourceOf(row.categorySource),
		recognizedBusinessKey: row.recognizedBusinessKey,
		transactionTime:
			typeof extra.transactionTime === "number" && extra.transactionTime > 0
				? extra.transactionTime
				: typeof extra.postedTime === "number" && extra.postedTime > 0
					? extra.postedTime
					: null,
		receiptIds: Array.isArray(extra.receiptIds)
			? extra.receiptIds.filter(
					(id): id is string => typeof id === "string" && id !== "",
				)
			: [],
	};
}

/**
 * Narrow rule row to the display transaction the shared row views edit.
 * A rule is not a transaction: kind marks the source table, cadence stays on
 * the rule row itself, and no transaction lifecycle fields apply.
 */
export function scheduleToDisplay(rule: Schedule): Transaction {
	const literal = literalAmountOf(rule.amount);
	return {
		kind: "schedule",
		id: rule.id,
		name: rule.name || rule.id,
		amount: Math.max(0, literal ?? 0),
		amountKnown: literal !== null,
		fromId: rule.sourceAccountId,
		toId: rule.destinations?.[0] ?? null,
		destinations: rule.destinations ?? [],
		startDate: rule.startDate,
		endDate: rule.endDate,
		annualIncrease: growthPercentOf(rule.amount),
		enabled: rule.enabled,
		readOnly: false,
		claimScheduleId: null,
		claimOccurrenceDate: null,
		postedDate: null,
		pending: false,
		void: false,
		syncOwned: false,
		category: null,
		categorySource: null,
		transactionTime: null,
	};
}
