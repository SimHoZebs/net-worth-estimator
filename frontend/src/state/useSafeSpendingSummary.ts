import {
	keepPreviousData,
	queryOptions,
	useQuery,
} from "@tanstack/react-query";
import { getSafeSpendingSummary } from "@/api/generated/endpoints.ts";
import {
	normalizeSafeSpendingSummary,
	type SafeSpendingSettings,
} from "@/api/contracts.ts";
import { getUserScope } from "@/auth/resourceScope.ts";
import { nextUtcMidnight } from "@/domain/format.ts";
import { useSafeSpendingSettings } from "./useSafeSpendingSettings.ts";
import { scopedQueryFn, userResourceKey } from "./scopedState.ts";
import { serverQueryClient } from "./serverQuery.ts";
import { useScopedRows } from "./useScopedRows.ts";

function sortedOrNull(ids: readonly string[] | null): string[] | null {
	return ids === null ? null : [...ids].sort();
}

/** Stable settings fields the summary answer depends on. Id lists sort so
 * reorderings do not refetch; null stays null so automatic never reads as
 * an explicit empty selection. */
export function stableSettingsFields(settings: SafeSpendingSettings) {
	return [
		settings.cardPayoffDay,
		sortedOrNull(settings.cardAccountIds),
		sortedOrNull(settings.cashAccountIds),
		sortedOrNull(settings.incomeScheduleIds),
		sortedOrNull(settings.billScheduleIds),
	];
}

type CoherentSummaryKind = "safe-spending-summary" | "spending-review";

/**
 * Shared options for the server-owned safe-spending reads. The endpoint
 * owns the date, obligations, and calculation, so the key carries only the
 * shared saved-row identity (model revisions plus the transaction category
 * segment, which lives outside the revision) and the stable settings
 * fields that can change the answer.
 */
export function coherentSummaryOptions<T>({
	kind,
	modelKey,
	settings,
	scope,
	fetch,
	keepPrevious,
}: {
	kind: CoherentSummaryKind;
	modelKey: string;
	settings: SafeSpendingSettings;
	scope: ReturnType<typeof getUserScope>;
	fetch: (signal: AbortSignal) => Promise<T>;
	keepPrevious?: boolean;
}) {
	return queryOptions<T>({
		queryKey: [
			...userResourceKey(kind, scope),
			modelKey,
			...stableSettingsFields(settings),
		],
		queryFn: scopedQueryFn({ scope, fetch }),
		...(keepPrevious ? { placeholderData: keepPreviousData } : {}),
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

/**
 * One coherent read behind both exported hooks: the scoped rows, the
 * settings subscription, the revision coherence check, and the UTC-midnight
 * refetch timing live here once, parameterized by resource kind, fetcher,
 * and the placeholder option. The shared saved-row identity in the key
 * already carries the revisions and the transaction category segment, so a
 * change in either re-keys to an uncached entry (pending, no stale data)
 * instead of needing a render gate to hide the previous answer. The fetch
 * stays disabled while revisions disagree or a settings save is in flight;
 * a disabled query with no entry for its key reports pending on its own.
 */
export function useCoherentSettingsQuery<T>({
	kind,
	fetch,
	keepPrevious = false,
	enabled: callerEnabled = true,
}: {
	kind: CoherentSummaryKind;
	fetch: (signal: AbortSignal) => Promise<T>;
	keepPrevious?: boolean;
	enabled?: boolean;
}) {
	const scoped = useScopedRows(COHERENT_ROWS);
	const { scope } = scoped;
	// The settings query cache is the saved-plus-optimistic source, so this
	// subscription re-keys the summary on every saved or optimistic change.
	const { saved: settings, mutating: savingSettings } =
		useSafeSpendingSettings();
	const revisions = scoped.revisions;
	const coherent = revisions.every(
		(revision) => revision != null && revision === revisions[0],
	);
	return useQuery(
		{
			...coherentSummaryOptions({
				kind,
				modelKey: scoped.modelKey,
				settings,
				scope,
				fetch,
				keepPrevious,
			}),
			enabled:
				callerEnabled &&
				scope.status === "ready" &&
				coherent &&
				!savingSettings,
		},
		serverQueryClient(),
	);
}

const COHERENT_ROWS = ["balances", "transactions", "schedules"] as const;

/**
 * One coherent read of the server-owned safe-spending summary. The endpoint
 * owns the date, obligations and calculation, so the key carries only the
 * shared saved-row identity and the stable settings fields that can change
 * its answer.
 */
export function safeSpendingSummaryOptions(
	modelKey: string,
	settings: SafeSpendingSettings,
	scope = getUserScope(),
) {
	return coherentSummaryOptions({
		kind: "safe-spending-summary",
		modelKey,
		settings,
		scope,
		fetch: async (signal) =>
			normalizeSafeSpendingSummary(
				(await getSafeSpendingSummary({ signal, cache: "no-store" })).data,
			),
	});
}

export function useSafeSpendingSummary() {
	return useCoherentSettingsQuery({
		kind: "safe-spending-summary",
		fetch: async (signal) =>
			normalizeSafeSpendingSummary(
				(await getSafeSpendingSummary({ signal, cache: "no-store" })).data,
			),
	});
}
