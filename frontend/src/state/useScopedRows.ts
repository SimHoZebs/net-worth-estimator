import { useQuery } from "@tanstack/react-query";
import { useMemo } from "react";
import {
	savedRowFingerprint,
	type SavedRowName,
	type SavedRowRevision,
} from "./projectionSource.ts";
import { serverQueryClient } from "./serverQuery.ts";
import { useUserScope } from "./useUserScope.ts";
import {
	balancesOptions,
	checkpointsOptions,
	evalSummaryOptions,
	purchasesOptions,
	schedulesOptions,
	statusOptions,
	transactionsOptions,
} from "./workspaceResources.ts";

export type ScopedRowKind = SavedRowName | "purchases" | "status";

export interface ScopedRowsOptions {
	/** Caller-owned gate. The scoped hook adds only the ready-scope check. */
	enabled?: boolean;
	/** Saved-row fingerprint options, kept per consumer. */
	fingerprintOptions?: {
		includeEvaluations?: boolean;
		skipMissingContent?: boolean;
	};
}

/**
 * One observation point for the saved rows that identify the active model.
 * Each consumer names the rows it reads and keeps its own enabled condition,
 * error policy and pending policy. The hook only shares cache observation and
 * the two revision derivations (named fingerprint and deduplicated set).
 */
export function useScopedRows(
	kinds: readonly ScopedRowKind[],
	options: ScopedRowsOptions = {},
) {
	const scope = useUserScope();
	const active = (options.enabled ?? true) && scope.status === "ready";
	const client = serverQueryClient();
	const watches = (kind: ScopedRowKind) => active && kinds.includes(kind);
	const status = useQuery(
		{ ...statusOptions(scope), enabled: watches("status") },
		client,
	);
	const balances = useQuery(
		{ ...balancesOptions(scope), enabled: watches("balances") },
		client,
	);
	const checkpoints = useQuery(
		{ ...checkpointsOptions(scope), enabled: watches("checkpoints") },
		client,
	);
	const schedules = useQuery(
		{ ...schedulesOptions(scope), enabled: watches("schedules") },
		client,
	);
	const transactions = useQuery(
		{ ...transactionsOptions(scope), enabled: watches("transactions") },
		client,
	);
	const evaluations = useQuery(
		{ ...evalSummaryOptions(scope), enabled: watches("evaluations") },
		client,
	);
	const purchases = useQuery(
		{ ...purchasesOptions(scope), enabled: watches("purchases") },
		client,
	);

	return useMemo(() => {
		const queries = {
			status,
			balances,
			checkpoints,
			schedules,
			transactions,
			evaluations,
			purchases,
		};
		const rows = {
			balances: balances.data,
			checkpoints: checkpoints.data,
			schedules: schedules.data,
			transactions: transactions.data,
			evaluations: evaluations.data,
			purchases: purchases.data,
		};
		const revisions = kinds
			.filter(
				(kind): kind is Exclude<ScopedRowKind, "status"> => kind !== "status",
			)
			.map((kind) => rows[kind]?.revision);
		const fingerprintRows: Partial<Record<SavedRowName, SavedRowRevision>> = {};
		if (kinds.includes("balances"))
			fingerprintRows.balances = {
				revision: balances.data?.revision,
				content: balances.data?.accounts,
			};
		if (kinds.includes("checkpoints"))
			fingerprintRows.checkpoints = {
				revision: checkpoints.data?.revision,
				content: checkpoints.data?.checkpoints,
			};
		if (kinds.includes("schedules"))
			fingerprintRows.schedules = {
				revision: schedules.data?.revision,
				content: schedules.data?.schedules,
			};
		if (kinds.includes("transactions"))
			fingerprintRows.transactions = {
				revision: transactions.data?.revision,
				content: transactions.data?.transactions,
			};
		if (kinds.includes("evaluations"))
			fingerprintRows.evaluations = {
				revision: evaluations.data?.revision,
				content: evaluations.data?.evaluations,
			};
		return {
			scope,
			active,
			queries,
			rows,
			revisions,
			revision: [...new Set(revisions.filter(Boolean))].sort().join("|"),
			fingerprint: savedRowFingerprint(
				fingerprintRows,
				options.fingerprintOptions,
			),
		};
	}, [
		active,
		balances,
		checkpoints,
		evaluations,
		kinds,
		options.fingerprintOptions,
		purchases,
		schedules,
		scope,
		status,
		transactions,
	]);
}
