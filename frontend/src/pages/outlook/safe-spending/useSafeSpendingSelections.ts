import { useMemo } from "react";
import type { Schedule } from "@/api/generated/model/schedule.ts";
import type { Account } from "@/domain/model.ts";
import { visibleAccounts } from "@/domain/model.ts";
import {
	fallbackCashAccountId,
	safeSpendingCards,
	selectedCardIds,
} from "@/domain/safeSpending.ts";
import { isLiability } from "@/domain/accountKinds.ts";
import {
	billCandidates as buildBillCandidates,
	effectiveBillIds,
} from "@/domain/safeSpendingBills.ts";
import {
	resolveEffectiveIds,
	toggleEffectiveId,
} from "@/domain/safeSpendingSelection.ts";
import { incomeSourceCandidates } from "@/domain/safeSpendingIncome.ts";
import type { SafeSpendingSettings } from "@/api/contracts.ts";

type SafeSpendingSelectionInput = {
	accounts: Account[];
	schedules: Schedule[];
	settings: SafeSpendingSettings;
	displayToday: string;
};

/** Pure resolution shared by persisted evidence and the Configure draft. */
export function resolveSafeSpendingSelections({
	accounts,
	schedules,
	settings,
	displayToday,
}: SafeSpendingSelectionInput) {
	const { accountIds, spendingAccountIds, transactionIds, incomeScheduleIds } =
		settings;
	const candidateAccounts = visibleAccounts(accounts);
	const cards = safeSpendingCards(accounts);
	const cardIds = cards.map(({ id }) => id);
	const trackedIds = selectedCardIds(accountIds, cardIds);
	const spendableAccounts = candidateAccounts.filter(
		(account) => !isLiability(account),
	);
	const knownSpendingIds = spendableAccounts.map((account) => account.id);
	const fallbackId = fallbackCashAccountId(accounts);
	const fallback =
		fallbackId && knownSpendingIds.includes(fallbackId) ? [fallbackId] : [];
	const spendingIds = resolveEffectiveIds(
		spendingAccountIds,
		knownSpendingIds,
		fallback,
	);
	const incomeCandidates = incomeSourceCandidates({
		accounts,
		schedules,
		spendingIds,
		incomeScheduleIds,
		today: displayToday,
	});
	const billCandidates = buildBillCandidates(schedules, spendingIds);
	const trackedBillIds = effectiveBillIds(transactionIds, billCandidates);
	return {
		cards,
		trackedIds,
		spendableAccounts,
		spendingIds,
		incomeCandidates,
		billCandidates,
		trackedBillIds,
	};
}

type SafeSpendingSelections = ReturnType<typeof resolveSafeSpendingSelections>;

type SafeSpendingUpdateSettings = (next: Partial<SafeSpendingSettings>) => void;

/**
 * Toggle rules over one resolved selection set.
 *
 * Cards (`trackedIds`) keep their own null-means-all / empty-means-none
 * semantics: `null` tracks every card, `[]` tracks none, so they cannot use
 * `toggleEffectiveId`, which collapses an empty or automatic result back to
 * `null`. Cash accounts and bills use `toggleEffectiveId` (null-means-all
 * with a fallback, collapse-to-null when back to automatic). Income sources
 * keep an explicit list because an empty list opts out of all automatic
 * income and never collapses to `null`.
 */
export function safeSpendingSelectionToggles(
	selections: SafeSpendingSelections,
	settings: SafeSpendingSettings,
	updateSettings: SafeSpendingUpdateSettings,
	accounts: Account[],
) {
	const { trackedIds, spendableAccounts, billCandidates } = selections;

	// Cards keep null-means-all / empty-means-none: not `toggleEffectiveId`.
	const toggleAccount = (accountId: string) => {
		const next = trackedIds.includes(accountId)
			? trackedIds.filter((id) => id !== accountId)
			: [...trackedIds, accountId];
		updateSettings({ accountIds: next });
	};
	const toggleSpendingAccount = (accountId: string) => {
		const knownIds = spendableAccounts.map((account) => account.id);
		const fallbackId = fallbackCashAccountId(accounts);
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
	const toggleBill = (transactionId: string) =>
		updateSettings({
			transactionIds: toggleEffectiveId(
				settings.transactionIds,
				billCandidates.map((bill) => bill.id),
				transactionId,
			),
		});
	// An empty explicit list is meaningful for income: it opts out of all
	// automatic income, so it must not collapse back to the automatic null.
	// Income schedules have no null-means-all form and no fallback, so this
	// cannot use `toggleEffectiveId`.
	const toggleIncomeSource = (id: string) =>
		updateSettings({
			incomeScheduleIds: settings.incomeScheduleIds.includes(id)
				? settings.incomeScheduleIds.filter((item) => item !== id)
				: [...settings.incomeScheduleIds, id],
		});

	return {
		toggleAccount,
		toggleSpendingAccount,
		toggleBill,
		toggleIncomeSource,
	};
}

/**
 * The one place that resolves and toggles the four user selections behind
 * safe spending. `null` means automatic for cards, cash accounts and bills.
 * Cards are the exception that an explicit empty list means no cards
 * (`[]` = none, `null` = all); cash accounts and bills fall back to the
 * automatic set when empty. Income schedules keep their explicit list because
 * an empty list means no automatic income.
 */
export function useSafeSpendingSelections({
	accounts,
	schedules,
	settings,
	displayToday,
	updateSettings,
}: SafeSpendingSelectionInput & {
	updateSettings: SafeSpendingUpdateSettings;
}) {
	const selections = useMemo(
		() =>
			resolveSafeSpendingSelections({
				accounts,
				schedules,
				settings,
				displayToday,
			}),
		[accounts, schedules, settings, displayToday],
	);

	return {
		...selections,
		...safeSpendingSelectionToggles(
			selections,
			settings,
			updateSettings,
			accounts,
		),
	};
}
