import { queryOptions, useIsMutating, useQuery } from "@tanstack/react-query";
import { useEffect } from "react";
import { getSafeSpendingSummary } from "@/api/generated/endpoints.ts";
import { getUserScope } from "@/auth/resourceScope.ts";
import { nextUtcMidnight } from "@/domain/format.ts";
import { userResourceKey } from "./scopedState.ts";
import { serverQueryClient } from "./serverQuery.ts";
import { useScopedRows } from "./useScopedRows.ts";
import {
	getSafeSpendingSettings,
	safeSpendingSettingsKey,
} from "./useSafeSpendingSettings.ts";

/**
 * One coherent read of the server-owned before-payday summary. The endpoint
 * owns the date, obligations and calculation, so the key carries only the
 * model revisions and the effective settings that can change its answer.
 */
export function safeSpendingSummaryOptions(
	revisions: readonly (string | null | undefined)[],
	scope = getUserScope(),
) {
	return queryOptions({
		queryKey: [
			...userResourceKey("safe-spending-summary", scope),
			...revisions,
			getSafeSpendingSettings(scope),
		],
		queryFn: async ({ signal }) =>
			(await getSafeSpendingSummary({ signal, cache: "no-store" })).data,
		staleTime: ({ state }) =>
			nextUtcMidnight(state.dataUpdatedAt) - state.dataUpdatedAt,
		refetchInterval: () => {
			const now = Date.now();
			return nextUtcMidnight(now) - now;
		},
		refetchOnWindowFocus: true,
		retry: false,
	});
}

const SUMMARY_ROWS = ["balances", "transactions", "schedules"] as const;

export function useSafeSpendingSummary() {
	const scoped = useScopedRows(SUMMARY_ROWS);
	const { scope } = scoped;
	const savingSettings =
		useIsMutating(
			{ mutationKey: safeSpendingSettingsKey(scope) },
			serverQueryClient(),
		) > 0;
	const revisions = scoped.revisions;
	const coherent = revisions.every(
		(revision) => revision != null && revision === revisions[0],
	);
	const expectedRevision = revisions[0];
	const revisionsKey = revisions.join("|");
	const loaded = revisions.every((revision) => revision != null);
	const query = useQuery(
		{
			...safeSpendingSummaryOptions(revisions, scope),
			enabled: scope.status === "ready" && coherent && !savingSettings,
		},
		serverQueryClient(),
	);
	const canUseData =
		coherent &&
		!savingSettings &&
		!query.isError &&
		query.data?.revision === expectedRevision;
	const summaryRevision = query.data?.revision;
	useEffect(() => {
		if (
			!loaded ||
			(coherent && (!summaryRevision || summaryRevision === expectedRevision))
		)
			return;
		const cache = serverQueryClient();
		for (const kind of [
			"balances",
			"transactions",
			"rules",
			"checkpoints",
		] as const)
			void cache.invalidateQueries({ queryKey: userResourceKey(kind, scope) });
	}, [
		summaryRevision,
		coherent,
		expectedRevision,
		revisionsKey,
		loaded,
		scope,
	]);
	return {
		...query,
		data: canUseData ? query.data : undefined,
		isPending:
			query.isPending ||
			savingSettings ||
			(!canUseData && (query.isFetching || !coherent)) ||
			(!!query.data && query.data.revision !== expectedRevision),
	};
}
