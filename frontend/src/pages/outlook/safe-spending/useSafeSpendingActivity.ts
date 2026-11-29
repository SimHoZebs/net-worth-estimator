import { useMemo } from "react";
import type { SafeSpendingSettings } from "@/api/contracts.ts";
import type { ListTransferLinksResponse } from "@/api/generated/model/listTransferLinksResponse.ts";
import type { SafeSpendingSummary } from "@/api/generated/model/safeSpendingSummary.ts";
import type { Schedule } from "@/api/generated/model/schedule.ts";
import type { Account, Transaction } from "@/domain/model.ts";
import {
	DEFAULT_TRANSACTION_ORDER,
	type TransactionOrder,
} from "@/domain/transactionSort.ts";
import {
	buildSafeSpendingActivity,
	type SafeSpendingActivity,
} from "./safeSpendingActivity.ts";
import { resolveSafeSpendingSelections } from "./useSafeSpendingSelections.ts";

/**
 * Derive the recorded activity once from already-resolved inputs. The preview
 * owns the settings, summary, saved rows and transfer links, so the normal
 * preview/detail tree keeps one observer of each and one revision effect.
 */
export function useSafeSpendingActivity({
	accounts,
	transactions,
	savedRules,
	rules,
	settings,
	summary,
	transferLinks,
	transferLinksError = false,
	order = DEFAULT_TRANSACTION_ORDER,
}: {
	accounts: Account[] | null;
	transactions: Transaction[] | null;
	savedRules: Schedule[];
	rules: Transaction[];
	settings: SafeSpendingSettings;
	summary: SafeSpendingSummary | undefined;
	transferLinks: ListTransferLinksResponse | undefined;
	transferLinksError?: boolean;
	order?: TransactionOrder;
}): SafeSpendingActivity | undefined {
	const accountList = useMemo(() => accounts ?? [], [accounts]);

	return useMemo(() => {
		if (
			!summary ||
			accounts === null ||
			transactions === null ||
			transferLinks === undefined ||
			transferLinksError
		)
			return undefined;
		const { trackedIds, spendingIds } = resolveSafeSpendingSelections({
			accounts: accountList,
			rules,
			savedRules,
			settings,
			displayToday: summary.cashAsOf,
		});
		return buildSafeSpendingActivity({
			accounts,
			transactions,
			trackedIds,
			spendingIds,
			summary,
			transferLinks: transferLinks.links ?? [],
			order,
		});
	}, [
		summary,
		accounts,
		accountList,
		transactions,
		rules,
		savedRules,
		settings,
		transferLinks,
		transferLinksError,
		order,
	]);
}
