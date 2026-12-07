import type { PlannedPurchaseSummary } from "@/api/generated/model/plannedPurchaseSummary.ts";
import type { SafeSpendingPaycheck } from "@/api/generated/model/safeSpendingPaycheck.ts";
import type { PlannedPurchase } from "../../domain/model.ts";

/** These are UI facts, not rules computed in React. The engine is authoritative. */
export interface PurchaseViewItem {
	purchase: PlannedPurchase;
	priority: number;
	accountName: string;
	/** Server placement from the Safe Spending summary; null when unavailable. */
	placement: PlannedPurchaseSummary | null;
	/** Last published paycheck date, for "Saved $X by <last paycheck>". */
	lastPaycheckDate?: string | null;
	/** Name of the blocking earlier purchase, for `blocked` -> "Blocked by X". */
	blockerName?: string | null;
}

/** One purchase draw on one paycheck. */
export interface PurchaseDrawRow {
	purchaseId: string;
	name: string;
	amount: number;
	kind: "buy" | "set-aside";
	accountName: string;
	/** Buy date for a `buy` draw; covering paycheck for set-asides. */
	buyDate: string | null;
	/** "Saving $800.00 · 2 of 3" progress for a set-aside draw. */
	setAside?: PurchaseSetAsideProgress;
	item: PurchaseViewItem;
}

export interface PurchaseSetAsideProgress {
	/** This paycheck's set-aside draw. */
	amount: number;
	/** 1-based index among this purchase's set-aside paychecks. */
	index: number;
	/** Total set-aside paychecks for this purchase. */
	total: number;
}

export interface PaycheckCard {
	paycheck: SafeSpendingPaycheck;
	draws: PurchaseDrawRow[];
}

export type PurchasePlannerData =
	| { status: "loading" }
	| { status: "ready"; items: PurchaseViewItem[] };

export interface PurchaseReorder {
	onMove: (purchase: PlannedPurchase, direction: -1 | 1) => void;
	canMoveUp: boolean;
	canMoveDown: boolean;
	locked?: boolean;
}

export interface PurchasePlannerActions {
	onAdd?: () => void;
	onEdit?: (purchase: PlannedPurchase) => void;
	onRemove?: (purchase: PlannedPurchase) => void;
	onMove?: (purchase: PlannedPurchase, direction: -1 | 1) => void;
	/** Bought it: remove once the real charge now counts. */
	onBought?: (purchase: PlannedPurchase) => void;
}
