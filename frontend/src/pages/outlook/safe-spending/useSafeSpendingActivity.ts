import { useMemo } from "react";
import type { ListTransferLinksResponse } from "@/api/generated/model/listTransferLinksResponse.ts";
import type { SafeSpendingSummary } from "@/api/generated/model/safeSpendingSummary.ts";
import type { Account, Transaction } from "@/domain/model.ts";
import {
	DEFAULT_TRANSACTION_ORDER,
	type TransactionOrder,
} from "@/domain/transactionSort.ts";
import {
	buildSafeSpendingActivity,
	type SafeSpendingActivity,
} from "./safeSpendingActivity.ts";

/**
 * Derive the recorded activity from the server-owned selections. The summary
 * carries the effective cash account and tracked card ids the server used,
 * plus the cycle window and bills, as the single source; this hook only
 * selects and groups saved rows for display.
 */
export function useSafeSpendingActivity({
	accounts,
	transactions,
	summary,
	transferLinks,
	transferLinksError = false,
	order = DEFAULT_TRANSACTION_ORDER,
}: {
	accounts: Account[] | null;
	transactions: Transaction[] | null;
	summary: SafeSpendingSummary | undefined;
	transferLinks: ListTransferLinksResponse | undefined;
	transferLinksError?: boolean;
	order?: TransactionOrder;
}): SafeSpendingActivity | undefined {
	return useMemo(() => {
		if (
			!summary ||
			accounts === null ||
			transactions === null ||
			transferLinks === undefined ||
			transferLinksError
		)
			return undefined;
		return buildSafeSpendingActivity({
			accounts,
			transactions,
			trackedIds: summary.effectiveCardAccountIds ?? [],
			spendingIds: summary.effectiveCashAccountIds ?? [],
			summary,
			transferLinks: transferLinks.links ?? [],
			order,
		});
	}, [
		summary,
		accounts,
		transactions,
		transferLinks,
		transferLinksError,
		order,
	]);
}
