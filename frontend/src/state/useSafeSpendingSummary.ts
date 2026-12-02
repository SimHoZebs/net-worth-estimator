import { queryOptions, useQuery } from "@tanstack/react-query";
import { useMemo } from "react";
import { getSafeSpendingSummary } from "@/api/generated/endpoints.ts";
import type { SafeSpendingSettings } from "@/api/contracts.ts";
import type { TransactionRow } from "@/api/generated/model/transactionRow.ts";
import { getUserScope } from "@/auth/resourceScope.ts";
import { nextUtcMidnight } from "@/domain/format.ts";
import { useSafeSpendingSettings } from "./useSafeSpendingSettings.ts";
import { userResourceKey } from "./scopedState.ts";
import { serverQueryClient } from "./serverQuery.ts";
import { useScopedRows } from "./useScopedRows.ts";

function sortedOrNull(ids: readonly string[] | null): string[] | null {
	return ids === null ? null : [...ids].sort();
}

/** Stable settings fields the summary answer depends on. Id lists sort so
 * reorderings do not refetch; null stays null so automatic never reads as
 * an explicit empty selection. */
function stableSettingsFields(settings: SafeSpendingSettings) {
	return [
		settings.cycleStartDay,
		settings.cardPayoffDay,
		settings.savingsTarget,
		sortedOrNull(settings.cardAccountIds),
		sortedOrNull(settings.cashAccountIds),
		[...settings.incomeScheduleIds].sort(),
		sortedOrNull(settings.billScheduleIds),
	];
}

/** Stable fingerprint of the subscribed transaction rows' category fields.
 * Categories live outside the model ETag, so a re-categorized row changes
 * only this part of the key and refetches the summary exactly once. Sorted
 * so row order never refetches. */
export function transactionCategoryFingerprint(
	transactions:
		| readonly Pick<TransactionRow, "id" | "category" | "categorySource">[]
		| undefined,
): string[] {
	return (transactions ?? [])
		.map((row) =>
			JSON.stringify([
				row.id,
				row.category ?? null,
				row.categorySource ?? null,
			]),
		)
		.sort();
}

/**
 * One coherent read of the server-owned safe-spending summary. The endpoint
 * owns the date, obligations and calculation, so the key carries only the
 * model revisions, the transaction category fingerprint, and the stable
 * settings fields that can change its answer.
 */
export function safeSpendingSummaryOptions(
	revisions: readonly (string | null | undefined)[],
	settings: SafeSpendingSettings,
	categories: readonly string[],
	scope = getUserScope(),
) {
	return queryOptions({
		queryKey: [
			...userResourceKey("safe-spending-summary", scope),
			...revisions,
			...stableSettingsFields(settings),
			...categories,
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
	// The settings query cache is the saved-plus-optimistic source, so this
	// subscription re-keys the summary on every saved or optimistic change.
	const { saved: settings, mutating: savingSettings } =
		useSafeSpendingSettings();
	const revisions = scoped.revisions;
	const coherent = revisions.every(
		(revision) => revision != null && revision === revisions[0],
	);
	const expectedRevision = revisions[0];
	const categories = useMemo(
		() =>
			transactionCategoryFingerprint(scoped.rows.transactions?.transactions),
		[scoped.rows.transactions],
	);
	const query = useQuery(
		{
			...safeSpendingSummaryOptions(revisions, settings, categories, scope),
			enabled: scope.status === "ready" && coherent && !savingSettings,
		},
		serverQueryClient(),
	);
	const summaryRevision = query.data?.revision;
	const canUseData =
		coherent &&
		!savingSettings &&
		!query.isError &&
		query.data?.revision === expectedRevision;
	const dataUpdatedAt = query.dataUpdatedAt;
	return useMemo(
		() => ({
			...query,
			data: canUseData ? query.data : undefined,
			dataUpdatedAt,
			summaryRevision,
			isPending:
				query.isPending ||
				savingSettings ||
				(!canUseData && (query.isFetching || !coherent)) ||
				(!!query.data && query.data.revision !== expectedRevision),
		}),
		[
			query,
			canUseData,
			dataUpdatedAt,
			summaryRevision,
			savingSettings,
			coherent,
			expectedRevision,
		],
	);
}
