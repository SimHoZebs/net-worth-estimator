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

export type ScopedRowKind = SavedRowName | "status";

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
 * observation and the single model identity.
 */
export function useScopedRows(
	kinds: readonly ScopedRowKind[],
	options: ScopedRowsOptions = {},
) {
	const scope = useUserScope();
	const active = (options.enabled ?? true) && scope.status === "ready";
	// Contents, not identity: callers may pass an inline list, and a fresh
	// array each render must not invalidate every downstream memo. The key
	// round-trips the same valid kinds, so the split restores them exactly.
	const kindsKey = kinds.join(",");
	const selectedKinds = useMemo(
		() =>
			kindsKey === ""
				? []
				: [...new Set(kindsKey.split(",") as ScopedRowKind[])],
		[kindsKey],
	);
	// One queries array per selection: an inline literal must not rebuild the
	// observer inputs each render, or useQueries hands back a fresh results
	// array that invalidates every downstream memo.
	const queryInputs = useMemo(
		() =>
			selectedKinds.map((kind) => ({
				...rowOptions(kind, scope),
				enabled: active,
			})),
		[selectedKinds, scope, active],
	);
	const queryOptions = useMemo(() => ({ queries: queryInputs }), [queryInputs]);
	const results = useQueries(queryOptions, serverQueryClient());

	// Live observer wrappers: useQueries hands back tracked results whose
	// identity refreshes each render by design, so this map stays a cheap
	// lookup and only data-backed derivations below are memoized. Status
	// flags stay live for loading and error UI.
	const queries = Object.fromEntries(
		selectedKinds.map((kind, index) => [kind, results[index]]),
	) as ScopedRowQueries;
	const balancesData = queries.balances?.data;
	const checkpointsData = queries.checkpoints?.data;
	const schedulesData = queries.schedules?.data;
	const transactionsData = queries.transactions?.data;
	const evaluationsData = queries.evaluations?.data;
	const purchasesData = queries.purchases?.data;

	const derived = useMemo(() => {
		const rows = {
			balances: balancesData,
			checkpoints: checkpointsData,
			schedules: schedulesData,
			transactions: transactionsData,
			evaluations: evaluationsData,
			purchases: purchasesData,
		};
		const revisions = selectedKinds
			.filter(
				(kind): kind is Exclude<ScopedRowKind, "status"> => kind !== "status",
			)
			.map((kind) => rows[kind]?.revision);
		const keyRows: Partial<Record<SavedRowName, SavedRowRevision>> = {};
		if (selectedKinds.includes("balances"))
			keyRows.balances = {
				revision: rows.balances?.revision,
				content: rows.balances?.accounts,
			};
		if (selectedKinds.includes("checkpoints"))
			keyRows.checkpoints = {
				revision: rows.checkpoints?.revision,
				content: rows.checkpoints?.checkpoints,
			};
		if (selectedKinds.includes("schedules"))
			keyRows.schedules = {
				revision: rows.schedules?.revision,
				content: rows.schedules?.schedules,
			};
		if (selectedKinds.includes("transactions"))
			keyRows.transactions = {
				revision: rows.transactions?.revision,
				content: rows.transactions?.transactions,
			};
		if (selectedKinds.includes("evaluations"))
			keyRows.evaluations = {
				revision: rows.evaluations?.revision,
				content: rows.evaluations?.evaluations,
			};
		if (selectedKinds.includes("purchases"))
			keyRows.purchases = {
				revision: rows.purchases?.revision,
				content: rows.purchases?.plannedPurchases,
			};
		return {
			rows,
			revisions,
			// One model identity for the selected rows: a server revision
			// where one exists, the serialized row content only where it
			// does not. The evaluation overlay key stays separate, appended
			// by each calculation's own query key.
			modelKey: savedRowFingerprint(keyRows, {
				includeEvaluations: true,
				skipMissingContent: true,
			}),
		};
		// Query data is cache-stable, so unchanged server rows keep every
		// derived value.
	}, [
		selectedKinds,
		balancesData,
		checkpointsData,
		schedulesData,
		transactionsData,
		evaluationsData,
		purchasesData,
	]);

	return { scope, active, queries, selectedKinds, ...derived };
}
