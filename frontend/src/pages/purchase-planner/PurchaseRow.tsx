import { ArrowDown, ArrowUp } from "lucide-react";
import { Button } from "@/components/ui/button.tsx";
import { cn } from "@/lib/utils.ts";
import { money } from "../../domain/format.ts";
import type { PlannedPurchase } from "../../domain/model.ts";
import type {
	PurchaseReorder,
	PurchaseSetAsideProgress,
	PurchaseViewItem,
} from "./purchase.types.ts";
import { PurchaseStatus } from "./PurchaseStatus.tsx";

/**
 * Queue-row geometry: name opens the inspector, status reads as secondary
 * text under the name, amount and funding account on the right.
 */
export function PurchaseRow({
	item,
	onInspect,
	reorder,
	setAside,
	maxLeft,
}: {
	item: PurchaseViewItem;
	onInspect: (purchase: PlannedPurchase) => void;
	reorder?: PurchaseReorder;
	/** Paycheck-card context: "Saving $800.00 · 2 of 3" for a set-aside draw. */
	setAside?: PurchaseSetAsideProgress;
	/** Largest positive `left` among published paychecks, for `beyond-ledger`. */
	maxLeft?: number | null;
}) {
	const disabledMove = reorder?.locked || item.purchase.readOnly;
	return (
		<li
			className="group/purchase grid grid-cols-[--spacing(8)_minmax(0,1fr)_auto_auto] items-center gap-4 border-b border-border py-5 @max-xl/wish-list:grid-cols-[--spacing(6)_minmax(0,1fr)_auto] @max-xl/wish-list:gap-3"
			data-excluded={!item.purchase.enabled}
		>
			<span
				className="text-sm text-muted-foreground tabular-nums"
				aria-hidden="true"
			>
				{String(item.priority).padStart(2, "0")}
			</span>
			<div className="flex min-w-0 flex-col gap-2 [overflow-wrap:anywhere]">
				<Button
					type="button"
					variant="ghost"
					size="sm"
					onClick={() => onInspect(item.purchase)}
					className="h-auto justify-start px-0 py-0.5 text-left whitespace-normal"
					aria-label={`Inspect ${item.purchase.name}, priority ${item.priority}`}
				>
					<strong className="text-sm group-data-[excluded=true]/purchase:text-muted-foreground group-data-[excluded=true]/purchase:line-through">
						{item.purchase.name}
					</strong>
				</Button>
				<PurchaseStatus item={item} setAside={setAside} maxLeft={maxLeft} />
			</div>
			<div className="flex min-w-0 flex-col items-end gap-1 text-right">
				<strong className="text-sm tabular-nums">
					{money(item.purchase.amount)}
				</strong>
				<span className="max-w-full truncate text-xs text-muted-foreground">
					{item.accountName}
					{!item.purchase.enabled && " · Excluded"}
				</span>
			</div>
			{reorder ? (
				<div className="flex flex-wrap gap-1 @max-xl/wish-list:col-[2/-1]">
					<Button
						type="button"
						variant="ghost"
						size="icon"
						title={`Move ${item.purchase.name} up`}
						aria-label={`Move ${item.purchase.name} up`}
						disabled={disabledMove || !reorder.canMoveUp}
						onClick={() => reorder.onMove(item.purchase, -1)}
						className={cn(
							"min-h-8 min-w-8 max-sm:min-h-9 max-sm:min-w-9 [@media(pointer:coarse)]:min-h-12 [@media(pointer:coarse)]:min-w-12",
						)}
					>
						<ArrowUp size={16} aria-hidden="true" />
					</Button>
					<Button
						type="button"
						variant="ghost"
						size="icon"
						title={`Move ${item.purchase.name} down`}
						aria-label={`Move ${item.purchase.name} down`}
						disabled={disabledMove || !reorder.canMoveDown}
						onClick={() => reorder.onMove(item.purchase, 1)}
						className={cn(
							"min-h-8 min-w-8 max-sm:min-h-9 max-sm:min-w-9 [@media(pointer:coarse)]:min-h-12 [@media(pointer:coarse)]:min-w-12",
						)}
					>
						<ArrowDown size={16} aria-hidden="true" />
					</Button>
				</div>
			) : (
				<span aria-hidden="true" />
			)}
		</li>
	);
}
