import { dateLabel, isIsoDate } from "../../../domain/format.ts";

export const SAFE_SPENDING_DETAIL_TABS = [
	{ id: "details", label: "Details" },
	{ id: "configure", label: "Configure" },
] as const;

export type SafeSpendingDetailTab =
	(typeof SAFE_SPENDING_DETAIL_TABS)[number]["id"];

/** The details tab is the only non-configure tab. */
export function isSafeSpendingDetailsTab(
	tab: SafeSpendingDetailTab,
): tab is "details" {
	return tab === "details";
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
