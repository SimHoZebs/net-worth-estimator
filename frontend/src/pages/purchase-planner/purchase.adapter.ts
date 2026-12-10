import type { PlannedPurchaseSummary } from "@/api/generated/model/plannedPurchaseSummary.ts";
import { blockedByName } from "./blockedBy.ts";
import type { SafeSpendingPaycheck } from "@/api/generated/model/safeSpendingPaycheck.ts";
import type { SafeSpendingSummary } from "@/api/generated/model/safeSpendingSummary.ts";
import type { Account, PlannedPurchase } from "../../domain/model.ts";
import type {
	PaycheckCard,
	PurchaseDrawRow,
	PurchaseSetAsideProgress,
	PurchaseViewItem,
} from "./purchase.types.ts";

/**
 * Bridges the served Safe Spending summary to the purchases page without
 * recomputing anything. Placement, draws and left are authoritative;
 * `plannedPurchases` order is queue order.
 */
export function toPurchaseViewItems({
	purchases,
	accounts,
	placements,
	lastPaycheckDate = null,
}: {
	purchases: PlannedPurchase[];
	accounts: Account[];
	placements: PlannedPurchaseSummary[] | null;
	lastPaycheckDate?: string | null;
}): PurchaseViewItem[] {
	const placementById = new Map(
		(placements ?? []).map((placement) => [placement.purchaseId, placement]),
	);
	const accountNames = new Map(
		accounts.map((account) => [account.id, account.name]),
	);
	const nameById = new Map(
		purchases.map((purchase) => [purchase.id, purchase.name]),
	);
	const ordered = (placements ?? []).length
		? (placements ?? [])
		: purchases.map((purchase): PlannedPurchaseSummary => ({
				purchaseId: purchase.id,
				status: purchase.enabled ? "placed" : "excluded",
				buyDate: null,
				paycheckDate: null,
				savedByHorizon: null,
				reason: null,
			}));
	// Saved purchases are already queue-ordered; keep every queued row so
	// unplaced reasons (e.g. funding account outside Safe Spending) stay visible.
	return purchases.map((purchase: PlannedPurchase, index): PurchaseViewItem => {
		const placement = placementById.get(purchase.id) ?? null;
		return {
			purchase,
			priority: index + 1,
			accountName:
				(purchase.fromId ? accountNames.get(purchase.fromId) : undefined) ??
				"Funding account unavailable",
			placement,
			lastPaycheckDate,
			blockerName: blockedByName(placement, ordered, nameById),
		};
	});
}

/** Set-aside progress per purchase per paycheck, in paycheck order. */
function setAsideProgress(
	paychecks: SafeSpendingPaycheck[],
): Map<string, Map<string, PurchaseSetAsideProgress>> {
	// purchaseId -> paycheckDate -> draw amount
	const drawsByPurchase = new Map<
		string,
		{ paycheckDate: string; amount: number }[]
	>();
	for (const paycheck of paychecks) {
		for (const draw of paycheck.purchases ?? []) {
			if (draw.kind !== "set-aside") continue;
			const list = drawsByPurchase.get(draw.purchaseId) ?? [];
			list.push({ paycheckDate: paycheck.date, amount: draw.amount });
			drawsByPurchase.set(draw.purchaseId, list);
		}
	}
	const progress = new Map<string, Map<string, PurchaseSetAsideProgress>>();
	for (const [purchaseId, draws] of drawsByPurchase) {
		const total = draws.length;
		const perPaycheck = new Map<string, PurchaseSetAsideProgress>();
		draws.forEach((draw, index) => {
			perPaycheck.set(draw.paycheckDate, {
				amount: draw.amount,
				index: index + 1,
				total,
			});
		});
		progress.set(purchaseId, perPaycheck);
	}
	return progress;
}

/**
 * Paycheck cards: from the anchor paycheck (`periodStart`: the latest
 * received paycheck, or the first upcoming one) through the last paycheck
 * with a purchase draw, and at least two. Followed by Unplaced and
 * Excluded rows in queue order.
 */
export function buildPurchasePlannerModel({
	summary,
	items,
}: {
	summary: SafeSpendingSummary | null;
	items: PurchaseViewItem[];
}): {
	paychecks: PaycheckCard[];
	unplaced: PurchaseViewItem[];
	excluded: PurchaseViewItem[];
	lastPaycheckDate: string | null;
} {
	const itemById = new Map(items.map((item) => [item.purchase.id, item]));
	const served = summary?.paychecks ?? [];
	// Start at the same anchor the server serves from (`periodStart`), so
	// settled history ahead of the current period never renders here even
	// when a summary still carries earlier paychecks.
	const anchorIndex = summary?.periodStart
		? served.findIndex((paycheck) => paycheck.date >= summary.periodStart)
		: 0;
	const paychecks = anchorIndex > 0 ? served.slice(anchorIndex) : served;
	const progress = setAsideProgress(paychecks);

	let lastDrawIndex = -1;
	paychecks.forEach((paycheck, index) => {
		if ((paycheck.purchases?.length ?? 0) > 0) lastDrawIndex = index;
	});
	const shownCount = Math.max(
		1,
		lastDrawIndex + 1,
		Math.min(2, paychecks.length),
	);
	const shown = paychecks.slice(0, shownCount);

	const cards: PaycheckCard[] = shown.map((paycheck) => ({
		paycheck,
		draws: (paycheck.purchases ?? []).flatMap((draw): PurchaseDrawRow[] => {
			const item = itemById.get(draw.purchaseId);
			// Every draw references a saved queued purchase.
			if (!item) return [];
			const setAside =
				draw.kind === "set-aside"
					? progress.get(draw.purchaseId)?.get(paycheck.date)
					: undefined;
			return [
				{
					purchaseId: draw.purchaseId,
					name: item.purchase.name,
					amount: draw.amount,
					kind: draw.kind === "set-aside" ? "set-aside" : "buy",
					accountName: item.accountName,
					buyDate:
						draw.kind === "buy"
							? (item.placement?.buyDate ?? null)
							: (item.placement?.paycheckDate ?? null),
					...(setAside ? { setAside } : {}),
					item,
				},
			];
		}),
	}));

	// Sections derive from served `status` only; no overlap. A purchase with
	// no matching `plannedPurchases` entry in a loaded summary is Unplaced
	// ("Unavailable"), never in no section.
	const excluded = items.filter(
		(item) => item.placement?.status === "excluded",
	);
	const excludedIds = new Set(excluded.map((item) => item.purchase.id));
	const unplaced = items.filter(
		(item) =>
			!excludedIds.has(item.purchase.id) &&
			(item.placement?.status === "unplaced" ||
				(summary != null && item.placement == null)),
	);
	return {
		paychecks: cards,
		unplaced,
		excluded,
		lastPaycheckDate: paychecks.at(-1)?.date ?? null,
	};
}
