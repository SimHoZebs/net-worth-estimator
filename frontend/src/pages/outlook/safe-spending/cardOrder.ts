import type { SafeSpendingPaycheckStatement } from "@/api/generated/model/safeSpendingPaycheckStatement.ts";
import type { Account } from "@/domain/model.ts";

/** Position of a card in effective card order; unknown cards sort last. */
export function cardRank(
	cardAccountId: string,
	cardOrder: readonly string[],
): number {
	const index = cardOrder.indexOf(cardAccountId);
	return index === -1 ? cardOrder.length : index;
}

/** Display name for a tracked card; the raw id when the account is gone. */
export function cardName(
	accounts: readonly Account[],
	cardAccountId: string,
): string {
	return (
		accounts.find((account) => account.id === cardAccountId)?.name ??
		cardAccountId
	);
}

/** Copy of `statements` in effective card order; ties keep served order. */
export function sortStatementsByCardOrder(
	statements: readonly SafeSpendingPaycheckStatement[],
	cardOrder: readonly string[],
): SafeSpendingPaycheckStatement[] {
	// Array sort is stable: cards outside the effective order keep the
	// backend order after the ordered ones.
	return [...statements].sort(
		(first, second) =>
			cardRank(first.cardAccountId, cardOrder) -
			cardRank(second.cardAccountId, cardOrder),
	);
}
