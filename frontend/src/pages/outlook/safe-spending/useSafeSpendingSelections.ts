import type { ScheduleRow } from "@/api/generated/model/scheduleRow.ts";
import type { Account } from "@/domain/model.ts";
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
	candidateBills: readonly string[];
	candidateIncome: readonly string[];
	candidateCards: readonly string[];
	candidateCash: readonly string[];
};

export const emptySafeSpendingAutomatic: SafeSpendingAutomatic = {
	cards: [],
	cash: [],
	bills: [],
	income: [],
	candidateBills: [],
	candidateIncome: [],
	candidateCards: [],
	candidateCash: [],
};

type SafeSpendingSelectionInput = {
	accounts: Account[];
	schedules: ScheduleRow[];
	settings: SafeSpendingSettings;
	automatic: SafeSpendingAutomatic;
};

/** Pure resolution shared by persisted evidence and the Configure draft. Null
 * stored dimensions read the server-owned automatic sets; explicit lists are
 * authoritative. Candidate rows come from the server-published candidate
 * lists (plus explicitly stored ids) so the configure UI offers exactly the
 * toggles the server counts. */
export function resolveSafeSpendingSelections({
	accounts,
	schedules,
	settings,
	automatic,
}: SafeSpendingSelectionInput) {
	const { cardAccountIds, cashAccountIds, billScheduleIds, incomeScheduleIds } =
		settings;
	// Card and cash rows come from the server-published candidate lists
	// (plus explicitly stored ids, like bills and income), so Configure
	// offers exactly the accounts the server counts — a paid-off card with
	// payment terms included, because the server still tracks it.
	const cardCandidateIds = new Set([
		...automatic.candidateCards,
		...(cardAccountIds ?? []),
	]);
	const cards = accounts.filter((account) => cardCandidateIds.has(account.id));
	const cardIds = cards.map(({ id }) => id);
	const trackedIds = resolveStoredIds(cardAccountIds, cardIds, automatic.cards);
	const cashCandidateIds = new Set([
		...automatic.candidateCash,
		...(cashAccountIds ?? []),
	]);
	const spendableAccounts = accounts.filter((account) =>
		cashCandidateIds.has(account.id),
	);
	const knownSpendingIds = spendableAccounts.map((account) => account.id);
	const spendingIds = resolveStoredIds(
		cashAccountIds,
		knownSpendingIds,
		automatic.cash,
	);
	const incomeCandidates = incomeSourceCandidates({
		schedules,
		candidateIds: automatic.candidateIncome,
		incomeScheduleIds,
	});
	const incomeIds = incomeCandidates.map((source) => source.id);
	const incomeScheduleIdsResolved = resolveStoredIds(
		incomeScheduleIds,
		incomeIds,
		automatic.income,
	);
	const billCandidates = buildBillCandidates(
		schedules,
		automatic.candidateBills,
		billScheduleIds,
	);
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
 * Toggle rules over one resolved selection set. All four selections share
 * one shape: null means the server-owned automatic set, an explicit list
 * (including empty for none) is authoritative, and toggling back to the
 * automatic set collapses to null — cards included, so a card added later
 * is tracked automatically again.
 */
export function safeSpendingSelectionToggles(
	selections: SafeSpendingSelections,
	settings: SafeSpendingSettings,
	updateSettings: SafeSpendingUpdateSettings,
	automatic: SafeSpendingAutomatic,
) {
	const { cards, spendableAccounts, billCandidates, incomeCandidates } =
		selections;

	const toggleAccount = (accountId: string) =>
		updateSettings({
			cardAccountIds: toggleEffectiveId(
				settings.cardAccountIds,
				cards.map((card) => card.id),
				accountId,
				automatic.cards,
			),
		});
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
