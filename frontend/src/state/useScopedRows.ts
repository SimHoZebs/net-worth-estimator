import { type UseQueryResult, useQueries } from "@tanstack/react-query";
import { useMemo } from "react";
import type { ServerStatus } from "../api/contracts.ts";
import {
	savedRowFingerprint,
	type SavedRowName,
	type SavedRowRevision,
} from "./projectionSource.ts";
import { serverQueryClient } from "./serverQuery.ts";
import { useUserScope } from "./useUserScope.ts";
import {
	type AccountBalances,
	type CheckpointList,
	type EvaluationSummary,
	type PurchaseList,
	type ScheduleList,
	type TransactionList,
	balancesOptions,
	checkpointsOptions,
	evalSummaryOptions,
	purchasesOptions,
	schedulesOptions,
	statusOptions,
	transactionsOptions,
} from "./workspaceResources.ts";

export type ScopedRowKind = SavedRowName | "purchases" | "status";

type ScopedRowData = {
	status: ServerStatus;
	balances: AccountBalances;
	checkpoints: CheckpointList;
	schedules: ScheduleList;
	transactions: TransactionList;
	evaluations: EvaluationSummary;
	purchases: PurchaseList;
};

type ScopedRowQueries = {
	[K in ScopedRowKind]?: UseQueryResult<ScopedRowData[K], Error>;
};

export interface ScopedRowsOptions {
	/** Caller-owned gate. The scoped hook adds only the ready-scope check. */
	enabled?: boolean;
	/** Saved-row fingerprint options, kept per consumer. */
	fingerprintOptions?: {
		includeEvaluations?: boolean;
		skipMissingContent?: boolean;
	};
}

function rowOptions(
	kind: ScopedRowKind,
	scope: ReturnType<typeof useUserScope>,
) {
	switch (kind) {
		case "status":
			return statusOptions(scope);
		case "balances":
			return balancesOptions(scope);
		case "checkpoints":
			return checkpointsOptions(scope);
		case "schedules":
			return schedulesOptions(scope);
		case "transactions":
			return transactionsOptions(scope);
		case "evaluations":
			return evalSummaryOptions(scope);
		case "purchases":
			return purchasesOptions(scope);
	}
}

/**
 * One observation point for the saved rows that identify the active model.
 * Only named resources become Query observers. Each consumer keeps its own
 * enabled condition, error policy and pending policy; the hook shares cache
 * observation and the two revision derivations.
 */
export function useScopedRows(
	kinds: readonly ScopedRowKind[],
	options: ScopedRowsOptions = {},
) {
	const scope = useUserScope();
	const active = (options.enabled ?? true) && scope.status === "ready";
	const selectedKinds = useMemo(() => [...new Set(kinds)], [kinds]);
	const results = useQueries(
		{
			queries: selectedKinds.map((kind) => ({
				...rowOptions(kind, scope),
				enabled: active,
			})),
		},
		serverQueryClient(),
	);

	return useMemo(() => {
		const queries = Object.fromEntries(
			selectedKinds.map((kind, index) => [kind, results[index]]),
		) as ScopedRowQueries;
		const rows = {
			balances: queries.balances?.data,
			checkpoints: queries.checkpoints?.data,
			schedules: queries.schedules?.data,
			transactions: queries.transactions?.data,
			evaluations: queries.evaluations?.data,
			purchases: queries.purchases?.data,
		};
		const revisions = selectedKinds
			.filter(
				(kind): kind is Exclude<ScopedRowKind, "status"> => kind !== "status",
			)
			.map((kind) => rows[kind]?.revision);
		const fingerprintRows: Partial<Record<SavedRowName, SavedRowRevision>> = {};
		if (queries.balances)
			fingerprintRows.balances = {
				revision: rows.balances?.revision,
				content: rows.balances?.accounts,
			};
		if (queries.checkpoints)
			fingerprintRows.checkpoints = {
				revision: rows.checkpoints?.revision,
				content: rows.checkpoints?.checkpoints,
			};
		if (queries.schedules)
			fingerprintRows.schedules = {
				revision: rows.schedules?.revision,
				content: rows.schedules?.schedules,
			};
		if (queries.transactions)
			fingerprintRows.transactions = {
				revision: rows.transactions?.revision,
				content: rows.transactions?.transactions,
			};
		if (queries.evaluations)
			fingerprintRows.evaluations = {
				revision: rows.evaluations?.revision,
				content: rows.evaluations?.evaluations,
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
	}, [active, options.fingerprintOptions, results, scope, selectedKinds]);
}
