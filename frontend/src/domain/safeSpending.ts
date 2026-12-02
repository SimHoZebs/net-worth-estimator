import type { Account } from "./model.ts";

/**
 * Automatic Safe Spending card set. The declared kind is authoritative: a
 * card is never inferred from an account name or an id suffix. The server
 * owns the effective tracked set; this only enumerates the candidates the
 * configure UI can offer.
 */
export function safeSpendingCards(accounts: Account[]): Account[] {
	return accounts.filter(
		(account) =>
			account.enabled && !account.archived && account.kind === "credit_card",
	);
}
