import type { ScheduleRow } from "@/api/generated/model/scheduleRow.ts";
import type { TransactionRow } from "@/api/generated/model/transactionRow.ts";
import type { Transaction } from "./model.ts";

import { isoDateFromEpochSeconds } from "./format.ts";
import { transactionCategorySourceOf } from "./categories.ts";

function settledDayOf(postedTime: number | undefined): string | null {
	if (typeof postedTime !== "number" || postedTime <= 0) return null;
	return isoDateFromEpochSeconds(postedTime);
}

/**
 * Effective start day of a stored transaction row. An explicit date wins;
 * otherwise the transaction instant or the posted instant supplies the day.
 */
export function transactionStartDateOf(row: TransactionRow): string {
	const stamp =
		typeof row.transactionTime === "number" && row.transactionTime > 0
			? row.transactionTime
			: typeof row.postedTime === "number" && row.postedTime > 0
				? row.postedTime
				: 0;
	return row.startDate || (stamp ? isoDateFromEpochSeconds(stamp) : "");
}

/**
 * Narrow query transaction to display transaction. The served fixed
 * amount is the amount authority; non-fixed amounts resolve through the
 * caller's projection figure, and without one the transaction stays Varies.
 */
export function transactionToDisplay(
	row: TransactionRow,
	resolved?: { requested: number } | null,
): Transaction {
	const requested =
		resolved && Number.isFinite(resolved.requested) ? resolved.requested : null;
	const amount = row.fixedAmount ?? requested;
	const pending = row.pending === true;
	const voided = row.void === true;
	return {
		kind: "transaction",
		id: row.id,
		name: row.name || row.id,
		amount: Math.max(0, amount ?? 0),
		amountKnown: amount != null,
		fromId: row.sourceAccountId,
		toId: row.destinations?.[0] ?? null,
		destinations: row.destinations ?? [],
		startDate: transactionStartDateOf(row),
		endDate: row.endDate,
		annualIncrease: row.annualIncreasePercent ?? 0,
		enabled: row.enabled,
		claimScheduleId: row.claim?.scheduleId ?? null,
		claimOccurrenceDate: row.claim?.occurrenceDate ?? null,
		// Pending holds and vanished holds have no posted date.
		postedDate: !pending && !voided ? settledDayOf(row.postedTime) : null,
		pending,
		void: voided,
		syncOwned: row.syncOwned === true,
		category: row.category ?? null,
		categorySource: transactionCategorySourceOf(row.categorySource),
		recognizedBusinessKey: row.recognizedBusinessKey,
		transactionTime:
			typeof row.transactionTime === "number" && row.transactionTime > 0
				? row.transactionTime
				: typeof row.postedTime === "number" && row.postedTime > 0
					? row.postedTime
					: null,
		receiptIds: row.receiptIds ?? [],
	};
}

/**
 * Narrow rule row to the display transaction the shared row views edit.
 * A rule is not a transaction: kind marks the source table, cadence stays on
 * the rule row itself, and no transaction lifecycle fields apply.
 */
export function scheduleToDisplay(rule: ScheduleRow): Transaction {
	const literal = rule.fixedAmount ?? null;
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
		annualIncrease: rule.annualIncreasePercent ?? 0,
		enabled: rule.enabled,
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
