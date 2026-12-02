import type { PlannedPurchase } from "../../domain/model.ts";

/** These are UI facts, not rules computed in React. The engine is authoritative. */
export type PurchaseOutcome =
	| { kind: "scheduled"; date: string }
	| { kind: "not-scheduled" }
	| { kind: "pending" }
	| { kind: "excluded" };

export interface PurchaseViewItem {
	purchase: PlannedPurchase;
	priority: number;
	accountName: string;
	outcome: PurchaseOutcome;
}

export type PurchasePlannerData =
	| { status: "loading" }
	| { status: "ready"; items: PurchaseViewItem[]; projectionEnd: string };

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
}
