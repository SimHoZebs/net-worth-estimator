export const SAFE_SPENDING_DETAIL_TABS = [
	{ id: "transactions", label: "Transactions", view: "transactions" },
	{ id: "configure", label: "Configure", view: "configure" },
] as const;

export type SafeSpendingDetailTab =
	(typeof SAFE_SPENDING_DETAIL_TABS)[number]["id"];
export type SafeSpendingTransactionsTab = "transactions";

export function isSafeSpendingTransactionsTab(
	tab: SafeSpendingDetailTab,
): tab is SafeSpendingTransactionsTab {
	return SAFE_SPENDING_DETAIL_TABS.some(
		(item) => item.id === tab && item.view === "transactions",
	);
}

export interface ObligationRow {
	id: string;
	name: string;
	date: string;
	amount: number | null;
	/** Status wording for estimated statement rows. */
	detail: string | null;
}
