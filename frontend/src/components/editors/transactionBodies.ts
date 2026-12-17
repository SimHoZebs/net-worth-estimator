import type { ScheduleAmendBody } from "@/api/generated/model/scheduleAmendBody.ts";
import type { ScheduleCreateBody } from "@/api/generated/model/scheduleCreateBody.ts";
import type { ScheduleRescheduleBody } from "@/api/generated/model/scheduleRescheduleBody.ts";
import type { TransactionAmendBody } from "@/api/generated/model/transactionAmendBody.ts";
import type { TransactionClaimBody } from "@/api/generated/model/transactionClaimBody.ts";
import type { TransactionRecordBody } from "@/api/generated/model/transactionRecordBody.ts";
import type { TransactionAmountResolution as GeneratedTransactionAmountResolution } from "@/api/generated/model/transactionAmountResolution.ts";
import {
	toGeneratedAmountResolution,
	type TransactionAmountResolution,
} from "../../api/contracts.ts";
import { amountRecipe, buildAmount } from "../../domain/amountCatalog.ts";
import { recurrenceEqual, type Recurrence } from "../../domain/recurrence.ts";
import { destinationIdsOf, type Transaction } from "../../domain/model.ts";
import { parseDisplayNumber } from "./formValues.ts";
import { calendarDayMs } from "../../domain/calendarDay.ts";

/**
 * A transaction is one fact. Its form carries the day it happened and never a
 * cadence. Growth and end dates belong to schedules.
 */
export interface TransactionFormValues {
	name: string;
	amount: number;
	fromId: string | null;
	toId: string | null;
	startDate: string;
	postedDate: string | null;
	enabled: boolean;
	claimScheduleId: string | null;
	claimOccurrenceDate: string | null;
	transactionTime?: number | null;
	pending?: boolean;
	void?: boolean;
}

/** A schedule owns recurrence: cadence, growth, and the end date. */
export interface ScheduleFormValues {
	name: string;
	amount: number;
	annualIncrease: number;
	/** Claimed-average descriptor when the amount kind is average-based; null keeps the literal amount and yearly increase. */
	amountResolution: TransactionAmountResolution | null;
	fromId: string | null;
	toId: string | null;
	recurrence: Recurrence;
	startDate: string;
	endDate: string | null;
	enabled: boolean;
}

export interface TransactionDraftValues {
	name: string;
	amount: string;
	fromId: string;
	toId: string;
	startDate: string;
	postedDate: string;
	transactionTime?: string;
	enabled: boolean;
	claimScheduleId: string;
	claimOccurrenceDate: string;
	pending?: boolean;
	void?: boolean;
}

export interface ScheduleDraftValues {
	name: string;
	amount: string;
	fromId: string;
	toId: string;
	recurrence: Recurrence;
	startDate: string;
	endDate: string;
	noEndDate: boolean;
	annualIncrease: string;
	/** Absent on drafts that predate the amount-kind control; treated as fixed. */
	amountKind?: "fixed" | "claimed-average";
	claimedAverageFallback?: string;
	enabled: boolean;
}

/** Fallback dollars when a descriptor is a claimed-average amount, else null. */
export function claimedAverageFallbackOf(amount: unknown): number | null {
	if (!amount || typeof amount !== "object") return null;
	const inputs = (amount as { inputs?: Record<string, unknown> }).inputs;
	if (!inputs) return null;
	for (const binding of Object.values(inputs)) {
		if (!binding || typeof binding !== "object") continue;
		const provider = (binding as { provider?: unknown }).provider;
		if (provider !== "claimed-average") continue;
		const args = (binding as { arguments?: Record<string, unknown> }).arguments;
		const fallback = Number(args?.fallback);
		return Number.isFinite(fallback) && fallback > 0 ? fallback : null;
	}
	return null;
}

export function midnightOfDay(day: string): number {
	const ms = calendarDayMs(day);
	return ms === null ? Number.NaN : Math.floor(ms / 1000);
}

/** UTC wall time for the editor, with seconds when the stored instant has them. */
export function timeOfDay(stamp: number | null | undefined): string {
	if (typeof stamp !== "number" || !Number.isFinite(stamp) || stamp <= 0)
		return "";
	const time = new Date(stamp * 1000).toISOString().slice(11, 19);
	return time.endsWith(":00") ? time.slice(0, 5) : time;
}

export function combineDayTime(day: string, time: string): number {
	if (calendarDayMs(day) === null) return Number.NaN;
	return time
		? Math.floor(new Date(`${day}T${time}Z`).getTime() / 1000)
		: midnightOfDay(day);
}

/** Literal amounts and yearly increases use the server's semantic input form. */
function authoredAmount(amount: number, annualIncrease: number) {
	return annualIncrease ? { value: amount, annualIncrease } : { value: amount };
}

/**
 * Explicit new transaction body for creates. Every authored field is stated
 * outright; lifecycle state belongs to the server.
 */
export function transactionBody(
	values: TransactionFormValues,
): TransactionRecordBody {
	return {
		name: values.name,
		amount: authoredAmount(values.amount, 0),
		enabled: values.enabled,
		date: values.startDate,
		...(typeof values.transactionTime === "number" &&
		Number.isFinite(values.transactionTime) &&
		values.transactionTime > 0
			? { time: timeOfDay(values.transactionTime) }
			: {}),
		...(values.postedDate ? { postedDate: values.postedDate } : {}),
		...(values.fromId ? { sourceAccountId: values.fromId } : {}),
		destinations: values.toId ? [values.toId] : null,
		...(values.claimScheduleId && values.claimOccurrenceDate
			? {
					claim: {
						scheduleId: values.claimScheduleId,
						occurrenceDate: values.claimOccurrenceDate,
					},
				}
			: {}),
	};
}

/**
 * The form edits one destination; the stored row may route to several. An
 * edit to the primary destination replaces only that slot and keeps the
 * remaining stored destinations in their original order.
 */
function editedDestinations(
	baseline: Transaction,
	values: { toId: string | null },
): string[] | null {
	if (!values.toId) return null;
	const stored = destinationIdsOf(baseline);
	if (stored.length <= 1) return [values.toId];
	return [values.toId, ...stored.slice(1).filter((id) => id !== values.toId)];
}

export type ScheduleTerms = Omit<
	ScheduleFormValues,
	"amount" | "annualIncrease" | "amountResolution"
>;

/**
 * Schedule create payload without the amount: recurrence, dates, and routes.
 * The generated create body already carries recurrence instead of frequency.
 */
export function scheduleTermsBody(
	values: ScheduleTerms,
): Omit<ScheduleCreateBody, "amount"> {
	return {
		name: values.name,
		enabled: values.enabled,
		recurrence: values.recurrence,
		startDate: values.startDate,
		...(values.endDate ? { endDate: values.endDate } : {}),
		...(values.fromId ? { sourceAccountId: values.fromId } : {}),
		destinations: values.toId ? [values.toId] : null,
	};
}

/**
 * Transaction amend: only the members the edit changed. Absent members keep
 * their stored values on the server, so exact timestamps, amount descriptors,
 * and extra destinations never need to be restated.
 */
export function transactionUpdate({
	baseline,
	values,
}: {
	baseline: Transaction;
	values: TransactionFormValues;
}): TransactionAmendBody {
	const patch: TransactionAmendBody = {};
	if (values.name !== baseline.name) patch.name = values.name;
	if (values.fromId !== baseline.fromId)
		patch.sourceAccountId = values.fromId ?? null;
	if (values.toId !== baseline.toId)
		patch.destinations = editedDestinations(baseline, values);
	if (values.amount !== baseline.amount)
		patch.amount = authoredAmount(values.amount, 0);
	if (values.startDate !== baseline.startDate) patch.date = values.startDate;
	const storedTime = timeOfDay(baseline.transactionTime);
	const editedTime =
		typeof values.transactionTime === "number" &&
		Number.isFinite(values.transactionTime)
			? timeOfDay(values.transactionTime)
			: storedTime;
	if (editedTime !== storedTime)
		patch.time = editedTime === "" ? null : editedTime;
	if ((values.postedDate ?? null) !== baseline.postedDate)
		patch.postedDate = values.postedDate ?? null;
	if (values.enabled !== baseline.enabled) patch.enabled = values.enabled;
	if (
		typeof values.pending === "boolean" &&
		values.pending !== (baseline.pending === true)
	)
		patch.pending = values.pending;
	if (
		typeof values.void === "boolean" &&
		values.void !== (baseline.void === true)
	)
		patch.void = values.void;
	return patch;
}

/**
 * Schedule terms an edit changes. The stored recurrence is passed in
 * because the display row never carries it; without it the reschedule leg
 * is omitted and the server keeps the stored cadence.
 */
export function scheduleUpdate({
	baseline,
	values,
	storedRecurrence,
	storedAmount,
}: {
	baseline: Transaction;
	values: ScheduleFormValues;
	storedRecurrence?: Recurrence;
	storedAmount?: GeneratedTransactionAmountResolution | null;
}): { amend: ScheduleAmendBody; reschedule: ScheduleRescheduleBody } {
	const amend: ScheduleAmendBody = {};
	const reschedule: ScheduleRescheduleBody = {};
	if (values.name !== baseline.name) amend.name = values.name;
	const storedFallback = claimedAverageFallbackOf(storedAmount);
	if (values.amountResolution) {
		const nextFallback = claimedAverageFallbackOf(values.amountResolution);
		if (storedFallback === null || nextFallback !== storedFallback)
			amend.amount = toGeneratedAmountResolution(values.amountResolution);
	} else if (
		storedFallback !== null ||
		values.amount !== baseline.amount ||
		values.annualIncrease !== baseline.annualIncrease
	)
		amend.amount = authoredAmount(values.amount, values.annualIncrease);
	if (values.fromId !== baseline.fromId)
		amend.sourceAccountId = values.fromId ?? null;
	if (values.toId !== baseline.toId)
		amend.destinations = editedDestinations(baseline, values);
	if (values.enabled !== baseline.enabled) amend.enabled = values.enabled;
	if (
		storedRecurrence !== undefined &&
		!recurrenceEqual(values.recurrence, storedRecurrence)
	)
		reschedule.recurrence = values.recurrence;
	if (values.startDate !== baseline.startDate)
		reschedule.startDate = values.startDate;
	if ((values.endDate ?? null) !== baseline.endDate)
		reschedule.endDate = values.endDate ?? null;
	return { amend, reschedule };
}

/** Occurrence claim: one link changes, every other stored value stays. */
export function claimUpdate(
	scheduleId: string,
	occurrenceDate: string,
): TransactionClaimBody {
	return { scheduleId, occurrenceDate };
}

/** Form values from the in-place one-time transaction draft. Only
 * unparsable input blocks here: recurrence and amount rules belong to the
 * server, which reports them with issue codes while the form keeps its
 * values for retry. */
export function detailTransactionValues({
	draft,
	item,
}: {
	draft: TransactionDraftValues;
	item: Transaction;
}): TransactionFormValues | Error {
	const amount = parseDisplayNumber(draft.amount);
	if (amount === null) return new Error("Enter an amount of zero or more.");
	// An unparsable time never silently clears the stored time; the form
	// keeps its values and shows the warning for retry.
	let transactionTime: number | null | undefined;
	if (draft.transactionTime !== undefined) {
		if (
			draft.startDate === item.startDate &&
			draft.transactionTime === timeOfDay(item.transactionTime)
		) {
			transactionTime = item.transactionTime ?? null;
		} else {
			const combined = combineDayTime(draft.startDate, draft.transactionTime);
			if (draft.transactionTime !== "" && !Number.isFinite(combined))
				return new Error("Choose a valid time.");
			transactionTime = Number.isFinite(combined) ? combined : undefined;
		}
	}
	const values: TransactionFormValues = {
		name: draft.name.trim(),
		amount,
		fromId: draft.fromId || null,
		toId: draft.toId || null,
		startDate: draft.startDate,
		postedDate: draft.postedDate || item.postedDate,
		transactionTime,
		enabled: draft.enabled,
		claimScheduleId: draft.claimScheduleId || null,
		claimOccurrenceDate:
			draft.claimScheduleId && draft.claimOccurrenceDate
				? draft.claimOccurrenceDate
				: null,
		pending: typeof draft.pending === "boolean" ? draft.pending : item.pending,
		void: typeof draft.void === "boolean" ? draft.void : item.void,
	};
	return values;
}

/** Form values from the in-place schedule draft. Only unparsable input
 * blocks here: recurrence and amount rules belong to the server, which
 * reports them with issue codes while the form keeps its values. */
export function detailScheduleValues({
	draft,
}: {
	draft: ScheduleDraftValues;
}): ScheduleFormValues | Error {
	if (draft.amountKind === "claimed-average") {
		const fallback = parseDisplayNumber(draft.claimedAverageFallback ?? "");
		if (fallback === null || fallback <= 0)
			return new Error("Enter a starting amount above zero.");
		const recipe = amountRecipe("claimed-average");
		if (!recipe) return new Error("Average of recent payments is unavailable.");
		const values: ScheduleFormValues = {
			name: draft.name.trim(),
			amount: fallback,
			annualIncrease: 0,
			amountResolution: buildAmount(
				recipe,
				{ fallback: String(fallback) },
				"checking",
			),
			fromId: draft.fromId || null,
			toId: draft.toId || null,
			recurrence: draft.recurrence,
			startDate: draft.startDate,
			endDate: !draft.noEndDate && draft.endDate ? draft.endDate : null,
			enabled: draft.enabled,
		};
		return values;
	}
	const amount = parseDisplayNumber(draft.amount);
	if (amount === null) return new Error("Enter an amount of zero or more.");
	const annualIncrease =
		draft.annualIncrease.trim() !== ""
			? parseDisplayNumber(draft.annualIncrease)
			: 0;
	if (annualIncrease === null)
		return new Error("Enter a yearly increase as a number.");
	const values: ScheduleFormValues = {
		name: draft.name.trim(),
		amount,
		annualIncrease,
		amountResolution: null,
		fromId: draft.fromId || null,
		toId: draft.toId || null,
		recurrence: draft.recurrence,
		startDate: draft.startDate,
		endDate: !draft.noEndDate && draft.endDate ? draft.endDate : null,
		enabled: draft.enabled,
	};
	return values;
}
