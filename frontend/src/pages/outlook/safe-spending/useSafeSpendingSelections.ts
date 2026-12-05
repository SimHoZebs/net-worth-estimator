import type { Schedule } from "@/api/generated/model/schedule.ts";
import type { Account } from "@/domain/model.ts";
import { visibleAccounts } from "@/domain/model.ts";
import { safeSpendingCards } from "@/domain/safeSpending.ts";
import { isLiability } from "@/domain/accountKinds.ts";
import { billCandidates as buildBillCandidates } from "@/domain/safeSpendingBills.ts";
import {
	resolveStoredIds,
	toggleEffectiveId,
} from "@/domain/safeSpendingSelection.ts";
import { incomeSourceCandidates } from "@/domain/safeSpendingIncome.ts";
import type { SafeSpendingSettings } from "@/api/contracts.ts";

/** Server-owned automatic sets the summary served for the saved settings.
 * The configure draft resolves null stored dimensions from these instead of
 * recomputing fallbacks; unknown ids are dropped against the current rows. */
export type SafeSpendingAutomatic = {
	cards: readonly string[];
	cash: readonly string[];
	bills: readonly string[];
	income: readonly string[];
};

export const emptySafeSpendingAutomatic: SafeSpendingAutomatic = {
	cards: [],
	cash: [],
	bills: [],
	income: [],
};

type SafeSpendingSelectionInput = {
	accounts: Account[];
	schedules: Schedule[];
	settings: SafeSpendingSettings;
	automatic: SafeSpendingAutomatic;
	displayToday: string;
};

/** Pure resolution shared by persisted evidence and the Configure draft. Null
 * stored dimensions read the server-owned automatic sets; explicit lists are
 * authoritative. Candidates are enumerated locally so the configure UI can
 * offer every toggle. */
export function resolveSafeSpendingSelections({
	accounts,
	schedules,
	settings,
	automatic,
	displayToday,
}: SafeSpendingSelectionInput) {
	const { cardAccountIds, cashAccountIds, billScheduleIds, incomeScheduleIds } =
		settings;
	const candidateAccounts = visibleAccounts(accounts);
	const cards = safeSpendingCards(accounts);
	const cardIds = cards.map(({ id }) => id);
	const trackedIds = resolveStoredIds(cardAccountIds, cardIds, automatic.cards);
	const spendableAccounts = candidateAccounts.filter(
		(account) => !isLiability(account),
	);
	const knownSpendingIds = spendableAccounts.map((account) => account.id);
	const spendingIds = resolveStoredIds(
		cashAccountIds,
		knownSpendingIds,
		automatic.cash,
	);
	const incomeCandidates = incomeSourceCandidates({
		accounts,
		schedules,
		spendingIds,
		incomeScheduleIds,
		today: displayToday,
	});
	const incomeIds = incomeCandidates.map((source) => source.id);
	const incomeScheduleIdsResolved = resolveStoredIds(
		incomeScheduleIds,
		incomeIds,
		automatic.income,
	);
	const billCandidates = buildBillCandidates(schedules, spendingIds);
	const billIds = billCandidates.map((bill) => bill.id);
	const trackedBillIds = resolveStoredIds(
		billScheduleIds,
		billIds,
		automatic.bills,
	);
	return {
		cards,
		trackedIds,
		spendableAccounts,
		spendingIds,
		incomeCandidates,
		incomeScheduleIds: incomeScheduleIdsResolved,
		billCandidates,
		trackedBillIds,
	};
}

type SafeSpendingSelections = ReturnType<typeof resolveSafeSpendingSelections>;

export type SafeSpendingSelectionUpdate = (
	next: Partial<
		Pick<
			SafeSpendingSettings,
			| "cardAccountIds"
			| "cashAccountIds"
			| "incomeScheduleIds"
			| "billScheduleIds"
		>
	>,
) => void;

type SafeSpendingUpdateSettings = SafeSpendingSelectionUpdate;

/**
 * Toggle rules over one resolved selection set.
 *
 * Cards (`trackedIds`) keep their own null-means-all / empty-means-none
 * semantics: `null` tracks every card, `[]` tracks none. Cash accounts,
 * bills, and income sources toggle against the server-owned automatic set:
 * toggling back to it collapses to null, while an explicit empty list
 * means none.
 */
export function safeSpendingSelectionToggles(
	selections: SafeSpendingSelections,
	settings: SafeSpendingSettings,
	updateSettings: SafeSpendingUpdateSettings,
	automatic: SafeSpendingAutomatic,
) {
	const { trackedIds, spendableAccounts, billCandidates, incomeCandidates } =
		selections;

	// Cards keep null-means-all / empty-means-none: not `toggleEffectiveId`.
	const toggleAccount = (accountId: string) => {
		const next = trackedIds.includes(accountId)
			? trackedIds.filter((id) => id !== accountId)
			: [...trackedIds, accountId];
		updateSettings({ cardAccountIds: next });
	};
	const toggleSpendingAccount = (accountId: string) => {
		const knownIds = spendableAccounts.map((account) => account.id);
		updateSettings({
			cashAccountIds: toggleEffectiveId(
				settings.cashAccountIds,
				knownIds,
				accountId,
				automatic.cash,
			),
		});
	};
	const toggleBill = (transactionId: string) =>
		updateSettings({
			billScheduleIds: toggleEffectiveId(
				settings.billScheduleIds,
				billCandidates.map((bill) => bill.id),
				transactionId,
				automatic.bills,
			),
		});
	// Income mirrors bills: null means the server-owned automatic set;
	// toggling back to it collapses to null, while an explicit empty list
	// means no income.
	const toggleIncomeSource = (id: string) =>
		updateSettings({
			incomeScheduleIds: toggleEffectiveId(
				settings.incomeScheduleIds,
				incomeCandidates.map((source) => source.id),
				id,
				automatic.income,
			),
		});

	return {
		toggleAccount,
		toggleSpendingAccount,
		toggleBill,
		toggleIncomeSource,
	};
}
