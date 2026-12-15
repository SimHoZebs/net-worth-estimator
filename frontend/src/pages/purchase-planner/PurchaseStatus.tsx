import {
	CalendarDays,
	CircleHelp,
	PauseCircle,
	PiggyBank,
	Clock3,
} from "lucide-react";
import { dateLabel, money, monthDay } from "../../domain/format.ts";
import type { PurchaseViewItem } from "./purchase.types.ts";
import {
	purchaseReasonLabel,
	maxPositiveLeft,
	BEYOND_LEDGER_SECOND_LINE_PREFIX,
} from "./purchaseReasons.ts";

export type PurchaseStatusTone = "success" | "warning" | "muted";

/** Tone for a placement alone: placed and saving succeed, every unplaced
 * reason warns, excluded and any other served status stay muted, and a
 * missing placement reads unavailable, so it warns. */
export function purchasePlacementTone(
	placement: PurchaseViewItem["placement"],
	enabled = true,
): PurchaseStatusTone {
	if (!enabled || placement?.status === "excluded") return "muted";
	if (placement?.status === "placed" || placement?.status === "saving")
		return "success";
	if (placement?.status === "unplaced") return "warning";
	if (placement) return "muted";
	return "warning";
}

/** Tone for the status row, including its excluded and set-aside overrides.
 * The editor preview takes its callout tone from this helper so the row and
 * the preview can never disagree. */
export function purchaseStatusTone(
	item: Pick<PurchaseViewItem, "purchase" | "placement">,
	setAside?: { amount: number; index: number; total: number } | null,
): PurchaseStatusTone {
	if (!item.purchase.enabled || item.placement?.status === "excluded")
		return "muted";
	if (setAside) return "success";
	return purchasePlacementTone(item.placement, item.purchase.enabled);
}

/** Placement status line for one purchase; the engine is authoritative. */
export function PurchaseStatus({
	item,
	compact = false,
	/** Set-aside progress override, e.g. "Saving $800.00 · 2 of 3" on a paycheck. */
	setAside,
	/** Largest positive `left` among published paychecks, for `beyond-ledger`. */
	maxLeft,
	/** Paychecks source when `maxLeft` isn't passed. */
	paychecks,
}: {
	item: PurchaseViewItem;
	compact?: boolean;
	setAside?: { amount: number; index: number; total: number };
	maxLeft?: number | null;
	paychecks?: readonly { left: number | null | undefined }[] | null;
}) {
	const placement = item.placement;
	let icon = placement ? (
		<Clock3 size={14} aria-hidden="true" />
	) : (
		<CircleHelp size={14} aria-hidden="true" />
	);
	let label = "";
	let secondLine = "";

	if (!item.purchase.enabled || placement?.status === "excluded") {
		icon = <PauseCircle size={14} aria-hidden="true" />;
		label = "Excluded";
	} else if (setAside) {
		icon = <PiggyBank size={14} aria-hidden="true" />;
		label = `Saving ${money(setAside.amount)} · ${setAside.index} of ${setAside.total}`;
	} else if (placement?.status === "saving") {
		icon = <PiggyBank size={14} aria-hidden="true" />;
		label = placement.paycheckDate
			? `Saving · covered by the ${dateLabel(placement.paycheckDate, true)} paycheck`
			: "Saving";
	} else if (placement?.status === "placed") {
		icon = <CalendarDays size={14} aria-hidden="true" />;
		label = placement.buyDate ? dateLabel(placement.buyDate, true) : "Placed";
	} else if (placement?.status === "unplaced") {
		icon = <CircleHelp size={14} aria-hidden="true" />;
		label = purchaseReasonLabel(placement.reason, item.blockerName ?? null);
		if (
			placement.reason === "beyond-ledger" &&
			placement.savedByHorizon != null
		) {
			const last = item.lastPaycheckDate;
			label += `. Saved ${money(placement.savedByHorizon)} by ${
				last ? monthDay(last) : "the last paycheck"
			}`;
		}
		// `beyond-ledger` on a buy-from-one-paycheck purchase: capacity line.
		const largest = maxLeft ?? maxPositiveLeft(paychecks) ?? null;
		if (
			placement.reason === "beyond-ledger" &&
			item.purchase.setAsidePerPaycheck == null &&
			largest != null
		) {
			secondLine = `${BEYOND_LEDGER_SECOND_LINE_PREFIX} ${money(largest)}`;
		}
	} else if (placement) {
		label = placement.status;
	} else {
		// no matching `plannedPurchases` entry in a loaded summary: Unplaced/Unavailable
		label = purchaseReasonLabel("unknown");
	}

	const tone = purchaseStatusTone(item, setAside);
	const toneClass =
		tone === "success"
			? "text-success-text"
			: tone === "warning"
				? "text-warning-text"
				: "text-muted-foreground";
	return (
		<span
			className={`inline-flex min-w-0 items-start gap-2 text-xs ${toneClass}`}
			title={secondLine ? `${label}. ${secondLine}` : label}
		>
			{icon}
			<span
				className={`flex min-w-0 flex-col gap-0.5 ${compact ? "truncate" : "break-words"}`}
			>
				<span>{label}</span>
				{secondLine && (
					<span className="text-muted-foreground">{secondLine}</span>
				)}
			</span>
		</span>
	);
}
