import type {
	BackendPlannedPurchase,
	EvaluationTables,
} from "../api/contracts.ts";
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
	}[];
	schedules: {
		id: string;
		name: string;
		sourceAccountId: string | null;
		destinations: string[] | null;
		startDate: string;
	}[];
	plannedPurchases?: Pick<
		BackendPlannedPurchase,
		"id" | "name" | "fundingAccountId"
	>[];
}

/** Production projection identity and display inputs, assembled from row queries. */
export interface ProjectionSource extends ProjectionRows {
	revision: string;
	startDate: string;
	plannedPurchases: BackendPlannedPurchase[];
}

/** Fill optional evaluation tables so the projection contract is complete. */
export function normalizedEvaluations(
	evaluations: EvaluationTables | undefined,
): EvaluationTables {
	return {
		...evaluations,
		financialIndependence: evaluations?.financialIndependence ?? [],
		netWorthThreshold: evaluations?.netWorthThreshold ?? [],
		accountBalance: evaluations?.accountBalance ?? [],
		transactionFulfillment: evaluations?.transactionFulfillment ?? [],
		cycleFulfillment: evaluations?.cycleFulfillment ?? [],
		plannedPurchases: evaluations?.plannedPurchases ?? [],
	};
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
	| "evaluations";

/**
 * Fingerprint the saved rows that identify a model in view. A server
 * revision is preferred; without one the row content is serialized. Callers
 * choose their row set: current position omits evaluations, which are
 * backend-owned and must not move its key.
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
	];
	if (options.includeEvaluations) names.push("evaluations");
	const parts: string[] = [];
	for (const name of names) {
		const row = rows[name];
		if (!row) continue;
		if (row.revision) parts.push(`${name}:${row.revision}`);
		else if (options.skipMissingContent && row.content === undefined) continue;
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
