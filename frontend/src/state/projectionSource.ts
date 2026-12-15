import { EVALUATION_KINDS } from "../api/contracts.ts";
import type { EvaluationTables } from "../api/contracts.ts";
import { isoDateFromEpochSeconds, todayIso } from "../domain/format.ts";

/** Narrow saved-row slices needed to map a projection result for display. */
export interface ProjectionRows {
	evaluations: EvaluationTables;
	checkpoints: { observedAt: number }[];
	transactions: {
		id: string;
		name: string;
		sourceAccountId: string | null;
		destinations: string[] | null;
		category?: string | null;
	}[];
	schedules: {
		id: string;
		name: string;
		sourceAccountId: string | null;
		destinations: string[] | null;
		startDate: string;
		category?: string | null;
	}[];
}

/** Production projection identity and display inputs, assembled from row queries. */
export interface ProjectionSource extends ProjectionRows {
	modelKey: string;
	startDate: string;
}

/** Fill every evaluation table so the projection contract is complete. */
export function normalizedEvaluations(
	evaluations: EvaluationTables | undefined,
): EvaluationTables {
	const normalized = { ...evaluations } as EvaluationTables;
	const out = normalized as unknown as Record<string, unknown>;
	for (const kind of EVALUATION_KINDS) {
		out[kind] = evaluations?.[kind] ?? [];
	}
	return normalized;
}

/** A named saved row that can identify which model a hook is looking at. */
export interface SavedRowRevision {
	revision: string | null | undefined;
	content: unknown;
}

export type SavedRowName =
	| "balances"
	| "checkpoints"
	| "schedules"
	| "transactions"
	| "evaluations"
	| "purchases";

/**
 * Category segment for the transactions row: each row's id, category, and
 * category source, sorted so row order never changes the key and unrelated
 * row edits never refetch. Categories live outside the model revision, so
 * a re-categorized row changes only this segment. Each entry is JSON, so a
 * newline join cannot blur entry boundaries.
 */
function transactionCategorySegment(content: unknown): string | null {
	if (!Array.isArray(content)) return null;
	return content
		.map((row) => {
			const record = row as {
				id?: unknown;
				category?: unknown;
				categorySource?: unknown;
			} | null;
			return JSON.stringify([
				record?.id ?? null,
				record?.category ?? null,
				record?.categorySource ?? null,
			]);
		})
		.sort()
		.join("\n");
}

/**
 * Fingerprint the saved rows that identify a model in view. A server
 * revision is preferred; without one the row content is serialized.
 * Callers include one entry per selected row; unselected rows stay out
 * of the key. The transactions segment also carries the category segment:
 * category assignments never move the model revision, so the revision
 * alone would keep a stale projection key after a category change.
 */
export function savedRowFingerprint(
	rows: Partial<Record<SavedRowName, SavedRowRevision>>,
	options: {
		includeEvaluations?: boolean;
		skipMissingContent?: boolean;
	} = {},
): string {
	const names: SavedRowName[] = [
		"balances",
		"checkpoints",
		"schedules",
		"transactions",
		"purchases",
	];
	if (options.includeEvaluations) names.push("evaluations");
	const parts: string[] = [];
	for (const name of names) {
		const row = rows[name];
		if (!row) continue;
		if (row.revision) {
			parts.push(`${name}:${row.revision}`);
			if (name === "transactions") {
				const segment = transactionCategorySegment(row.content);
				if (segment !== null) parts.push(`transactions-categories:${segment}`);
			}
		} else if (options.skipMissingContent && row.content === undefined)
			continue;
		else parts.push(`${name}:${JSON.stringify(row.content)}`);
	}
	return parts.join("|");
}

/** Saved display start from the narrow row queries. This preserves the
 * established checkpoint/schedule/transaction derivation for account
 * activity filtering, independent of the projection fallback. */
export function savedStartDateFromRows(input: {
	checkpoints: { observedAt: number }[];
	schedules: { startDate: string }[];
	firstTransactionStartDate: string | undefined;
}): string {
	const latest = input.checkpoints
		.map((checkpoint) => isoDateFromEpochSeconds(checkpoint.observedAt))
		.sort()
		.at(-1);
	return (
		latest ??
		input.schedules[0]?.startDate ??
		input.firstTransactionStartDate ??
		todayIso()
	);
}
