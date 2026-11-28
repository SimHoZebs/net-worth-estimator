import { useMemo } from "react";
import type { Account } from "@/domain/model.ts";
import { visibleAccounts } from "@/domain/model.ts";
import {
	checkingAccountId,
	safeSpendingCards,
	selectedCardIds,
} from "@/domain/safeSpending.ts";
import { isLiability } from "@/domain/accountKinds.ts";
import {
	resolveEffectiveIds,
	toggleEffectiveId,
} from "@/domain/safeSpendingSelection.ts";
import type { SafeSpendingSettings } from "@/api/contracts.ts";

type SafeSpendingSelectionInput = {
	accounts: Account[];
	settings: SafeSpendingSettings;
};

/** The owner-selected cash accounts and tracked cards behind the evidence
 * cut. Income and bill lists are no longer owner inputs here; the server owns
 * the obligations it publishes. */
export function resolveSafeSpendingSelections({
	accounts,
	settings,
}: SafeSpendingSelectionInput) {
	const { accountIds, spendingAccountIds } = settings;
	const candidateAccounts = visibleAccounts(accounts);
	const cards = safeSpendingCards(accounts);
	const cardIds = cards.map(({ id }) => id);
	const trackedIds = selectedCardIds(accountIds, cardIds);
	const spendableAccounts = candidateAccounts.filter(
		(account) => !isLiability(account),
	);
	const knownSpendingIds = spendableAccounts.map((account) => account.id);
	const fallbackId = checkingAccountId(accounts);
	const fallback =
		fallbackId && knownSpendingIds.includes(fallbackId) ? [fallbackId] : [];
	const spendingIds = resolveEffectiveIds(
		spendingAccountIds,
		knownSpendingIds,
		fallback,
	);
	return { cards, trackedIds, spendableAccounts, spendingIds };
}

export function useSafeSpendingSelections({
	accounts,
	settings,
	updateSettings,
}: SafeSpendingSelectionInput & {
	updateSettings: (next: Partial<SafeSpendingSettings>) => void;
}) {
	const selections = useMemo(
		() => resolveSafeSpendingSelections({ accounts, settings }),
		[accounts, settings],
	);
	const { trackedIds, spendableAccounts } = selections;

	const toggleAccount = (accountId: string) => {
		const next = trackedIds.includes(accountId)
			? trackedIds.filter((id) => id !== accountId)
			: [...trackedIds, accountId];
		updateSettings({ accountIds: next });
	};
	const toggleSpendingAccount = (accountId: string) => {
		const knownIds = spendableAccounts.map((account) => account.id);
		const fallbackId = checkingAccountId(accounts);
		const fallback =
			fallbackId && knownIds.includes(fallbackId) ? [fallbackId] : [];
		updateSettings({
			spendingAccountIds: toggleEffectiveId(
				settings.spendingAccountIds,
				knownIds,
				accountId,
				fallback,
			),
		});
	};

	return { ...selections, toggleAccount, toggleSpendingAccount };
}
