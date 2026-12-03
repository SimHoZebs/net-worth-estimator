import type { PlannedPurchase } from "../../domain/model.ts";
import type { PurchaseViewItem } from "./purchase.types.ts";
import { PurchaseRow } from "./PurchaseRow.tsx";

export function PurchasePriorityList({
	items,
	locked,
	onInspect,
	onMove,
	maxLeft,
}: {
	items: PurchaseViewItem[];
	locked?: boolean;
	onInspect: (item: PlannedPurchase) => void;
	onMove?: (item: PlannedPurchase, direction: -1 | 1) => void;
	maxLeft?: number | null;
}) {
	return (
		<section aria-label="Purchase priority">
			<p className="mb-2 text-xs text-muted-foreground">
				Higher priorities are considered first. Move an item to recalculate what
				each paycheck can cover.
			</p>
			<ol
				className="m-0 list-none p-0"
				// oxlint-disable-next-line jsx-a11y/no-redundant-roles -- Safari removes list semantics for list-style:none.
				role="list"
			>
				{items.map((item, index) => (
					<PurchaseRow
						key={item.purchase.id}
						item={item}
						onInspect={onInspect}
						maxLeft={maxLeft}
						reorder={
							onMove
								? {
										onMove,
										canMoveUp: index > 0,
										canMoveDown: index < items.length - 1,
										locked,
									}
								: undefined
						}
					/>
				))}
			</ol>
		</section>
	);
}
