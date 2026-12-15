import { getSpendingReview } from "@/api/generated/endpoints.ts";
import {
	normalizeSpendingReview,
	type SafeSpendingSettings,
} from "@/api/contracts.ts";
import { getUserScope } from "@/auth/resourceScope.ts";
import {
	coherentSummaryOptions,
	useCoherentSettingsQuery,
} from "./useSafeSpendingSummary.ts";

async function fetchSpendingReview(signal: AbortSignal) {
	return normalizeSpendingReview(
		(await getSpendingReview(undefined, { signal, cache: "no-store" })).data,
	);
}

/**
 * One coherent read of the server-owned spending review for the received
 * period. The endpoint owns the anchored period, the selection, and the
 * Safe Spending Details activity rows, so the key carries the same
 * coherence inputs as the summary: the shared saved-row identity (model
 * revisions plus the transaction category segment) and the stable settings
 * fields. A recategorized row changes only the category segment of the
 * identity and refetches the review once, which moves the row between
 * categories in the Spending tab. Previous data stays while that refetch
 * runs so the open sheet (and a transaction detail opened from it) does
 * not unmount mid-save.
 */
export function spendingReviewOptions(
	modelKey: string,
	settings: SafeSpendingSettings,
	scope = getUserScope(),
) {
	return coherentSummaryOptions({
		kind: "spending-review",
		modelKey,
		settings,
		scope,
		fetch: fetchSpendingReview,
		keepPrevious: true,
	});
}

export function useSpendingReview(options: { enabled?: boolean } = {}) {
	return useCoherentSettingsQuery({
		kind: "spending-review",
		fetch: fetchSpendingReview,
		keepPrevious: true,
		enabled: options.enabled ?? true,
	});
}
