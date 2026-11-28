import { useMemo } from "react";
import { scheduleToDisplay } from "@/domain/transactionRows.ts";
import {
	DEFAULT_TRANSACTION_ORDER,
	type TransactionOrder,
} from "@/domain/transactionSort.ts";
import {
	useSavedAccounts,
	useSavedSchedules,
	useSavedTransactions,
} from "@/state/savedState.ts";
import { useTransferLinks } from "@/state/analyses.ts";
import { useSafeSpendingSettings } from "@/state/useSafeSpendingSettings.ts";
import { useSafeSpendingSummary } from "@/state/useSafeSpendingSummary.ts";
import {
	buildSafeSpendingActivity,
	type SafeSpendingActivity,
} from "./safeSpendingActivity.ts";
import { useSafeSpendingSelections } from "./useSafeSpendingSelections.ts";

const noopUpdateSettings = () => {};

/**
 * Recorded activity for the server-owned active cycle. Fetches its own inputs
 * (saved rows, summary, transfer links, saved settings) and resolves selections
 * for saved settings; shared so callers don't prop-drill a derived value.
 */
export function useSafeSpendingActivity(
	order: TransactionOrder = DEFAULT_TRANSACTION_ORDER,
): SafeSpendingActivity | undefined {
	const accounts = useSavedAccounts();
	const transactions = useSavedTransactions();
	const savedRules = useSavedSchedules();
	const summary = useSafeSpendingSummary().data;
	const transferLinks = useTransferLinks();
	const settings = useSafeSpendingSettings().saved;

	const accountList = useMemo(() => accounts ?? [], [accounts]);
	const savedRulesList = useMemo(() => savedRules ?? [], [savedRules]);
	const rules = useMemo(
		() => savedRulesList.map(scheduleToDisplay),
		[savedRulesList],
	);

	const selections = useSafeSpendingSelections({
		accounts: accountList,
		rules,
		savedRules: savedRulesList,
		settings,
		displayToday: summary?.cashAsOf ?? "",
		updateSettings: noopUpdateSettings,
	});

	const trackedIds = selections.trackedIds;
	const spendingIds = selections.spendingIds;

	return useMemo(() => {
		if (
			!summary ||
			accounts === null ||
			transactions === null ||
			transferLinks.data === undefined ||
			transferLinks.isError
		)
			return undefined;
		return buildSafeSpendingActivity({
			accounts,
			transactions,
			trackedIds,
			spendingIds,
			summary,
			transferLinks: transferLinks.data.links ?? [],
			order,
		});
	}, [
		summary,
		accounts,
		transactions,
		trackedIds,
		spendingIds,
		transferLinks.data,
		transferLinks.isError,
		order,
	]);
}
