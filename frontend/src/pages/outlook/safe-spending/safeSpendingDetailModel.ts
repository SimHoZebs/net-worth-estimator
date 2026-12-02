import { dateLabel, isIsoDate } from "../../../domain/format.ts";

export const SAFE_SPENDING_DETAIL_TABS = [
	{ id: "transactions", label: "Transactions" },
	{ id: "configure", label: "Configure" },
] as const;

export type SafeSpendingDetailTab =
	(typeof SAFE_SPENDING_DETAIL_TABS)[number]["id"];

/** The transactions tab is the only non-configure tab. */
export function isSafeSpendingTransactionsTab(
	tab: SafeSpendingDetailTab,
): tab is "transactions" {
	return tab === "transactions";
}

/** The server owns both ends of the first ledger period. Without a published
 * paycheck there is no period to caption, so the caption stays undefined
 * instead of formatting an empty date. */
export function activePeriodCaption({
	start,
	end,
}: {
	start: string;
	end: string;
}): string | undefined {
	if (!isIsoDate(start) || !isIsoDate(end)) return undefined;
	return `${dateLabel(start, true)} – ${dateLabel(end, true)}`;
}

export interface ObligationRow {
	id: string;
	name: string;
	date: string;
	amount: number | null;
	/** Status wording for estimated statement rows. */
	detail: string | null;
}
