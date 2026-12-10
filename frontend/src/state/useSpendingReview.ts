import {
	keepPreviousData,
	queryOptions,
	useQuery,
} from "@tanstack/react-query";
import { getSpendingReview } from "@/api/generated/endpoints.ts";
import type { SafeSpendingSettings } from "@/api/contracts.ts";
import { getUserScope } from "@/auth/resourceScope.ts";
import { nextUtcMidnight } from "@/domain/format.ts";
import { serverQueryClient } from "./serverQuery.ts";
import { userResourceKey } from "./scopedState.ts";
import {
	stableSettingsFields,
	transactionCategoryFingerprint,
} from "./useSafeSpendingSummary.ts";
import { useSafeSpendingSettings } from "./useSafeSpendingSettings.ts";
import { useScopedRows } from "./useScopedRows.ts";

/**
 * One coherent read of the server-owned spending review for the received
 * period. The endpoint owns the anchored period, the selection, and the
 * Safe Spending Details activity rows, so the key carries the same
 * coherence inputs as the summary: model revisions, the transaction
 * category fingerprint, and the stable settings fields. A recategorized
 * row changes only the fingerprint segment and refetches the review once,
 * which moves the row between categories in the Spending tab. Previous
 * data stays while that refetch runs so the open sheet (and a transaction
 * detail opened from it) does not unmount mid-save.
 */
export function spendingReviewOptions(
	revisions: readonly (string | null | undefined)[],
	settings: SafeSpendingSettings,
	categories: string | readonly string[],
	scope = getUserScope(),
) {
	return queryOptions({
		queryKey: [
			...userResourceKey("spending-review", scope),
			...revisions,
			...stableSettingsFields(settings),
			typeof categories === "string" ? categories : categories.join("\n"),
		],
		queryFn: async ({ signal }) =>
			(
				await getSpendingReview(undefined, {
					signal,
					cache: "no-store",
				})
			).data,
		placeholderData: keepPreviousData,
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

const REVIEW_ROWS = ["balances", "transactions", "schedules"] as const;

export function useSpendingReview(options: { enabled?: boolean } = {}) {
	const scoped = useScopedRows(REVIEW_ROWS);
	const { scope } = scoped;
	const { saved: settings, mutating: savingSettings } =
		useSafeSpendingSettings();
	const revisions = scoped.revisions;
	const coherent = revisions.every(
		(revision) => revision != null && revision === revisions[0],
	);
	const categories = transactionCategoryFingerprint(
		scoped.rows.transactions?.transactions,
	);
	const enabled =
		(options.enabled ?? true) &&
		scope.status === "ready" &&
		coherent &&
		!savingSettings;
	return useQuery(
		{
			...spendingReviewOptions(revisions, settings, categories, scope),
			enabled,
		},
		serverQueryClient(),
	);
}
