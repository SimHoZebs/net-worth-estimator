import { ArrowDown, ArrowUp, CalendarDays } from "lucide-react";
import { Button } from "@/components/ui/button.tsx";
import {
	Dialog,
	DialogContent,
	DialogDescription,
	DialogFooter,
	DialogHeader,
	DialogTitle,
} from "@/components/ui/dialog.tsx";
import { dateLabel, exactMoney, money, monthDay } from "../../domain/format.ts";
import type { PurchaseViewItem } from "./purchase.types.ts";
import {
	purchaseReasonLabel,
	maxPositiveLeft,
	BEYOND_LEDGER_SECOND_LINE_PREFIX,
} from "./purchaseReasons.ts";
import { FUNDING_MODE_LABELS } from "./purchase.terms.ts";
import { PurchaseStatus } from "./PurchaseStatus.tsx";

export function PurchaseInspector({
	item,
	locked,
	onClose,
	onEdit,
	onRemove,
	onBought,
	onMove,
	canMoveUp,
	canMoveDown,
	lastPaycheckDate,
	maxLeft,
	paychecks,
}: {
	item: PurchaseViewItem;
	locked?: boolean;
	onClose: () => void;
	onEdit?: () => void;
	onRemove?: () => void;
	/** Bought it: removed because the real charge now counts. */
	onBought?: () => void;
	onMove?: (direction: -1 | 1) => void;
	canMoveUp?: boolean;
	canMoveDown?: boolean;
	/** Last published paycheck, for "Saved $X by <last paycheck>". */
	lastPaycheckDate?: string | null;
	/** Largest positive `left`, for `beyond-ledger`. */
	maxLeft?: number | null;
	paychecks?: readonly { left: number | null | undefined }[] | null;
}) {
	const { purchase, placement } = item;
	const canEdit = !locked && !purchase.readOnly;
	const saving = purchase.setAsidePerPaycheck != null;
	return (
		<Dialog
			open
			onOpenChange={(open) => {
				if (!open) onClose();
			}}
		>
			<DialogContent className="max-h-[calc(100dvh-2rem)] overflow-y-auto sm:max-w-lg">
				<DialogHeader>
					<DialogTitle className="pr-10">{purchase.name}</DialogTitle>
					<DialogDescription>
						Priority {item.priority} · Planned purchase
					</DialogDescription>
				</DialogHeader>
				<div className="space-y-4">
					<div className="flex flex-wrap items-start justify-between gap-3">
						<div>
							<p className="text-xs text-muted-foreground">Cost</p>
							<p className="text-2xl font-semibold tabular-nums text-foreground">
								{money(purchase.amount)}
							</p>
						</div>
						<PurchaseStatus
							item={item}
							maxLeft={maxLeft}
							paychecks={paychecks}
						/>
					</div>
					<dl className="grid grid-cols-[minmax(0,1fr)_auto] gap-x-4 gap-y-2 border-y border-border py-4 text-sm">
						<dt className="text-muted-foreground">Funding account</dt>
						<dd className="text-right font-medium">{item.accountName}</dd>
						<dt className="text-muted-foreground">
							{saving
								? FUNDING_MODE_LABELS.saveOverTime
								: FUNDING_MODE_LABELS.buyFromOnePaycheck}
						</dt>
						<dd className="text-right font-medium">
							{saving
								? `${FUNDING_MODE_LABELS.amountPerPaycheck} ${exactMoney(purchase.setAsidePerPaycheck!)}`
								: "—"}
						</dd>
						<dt className="text-muted-foreground">Earliest allowed</dt>
						<dd className="text-right font-medium">
							{dateLabel(purchase.startDate, true)}
						</dd>
						{placement?.status === "placed" && placement.buyDate && (
							<>
								<dt className="text-muted-foreground">Buy date</dt>
								<dd className="text-right font-medium">
									{dateLabel(placement.buyDate, true)}
								</dd>
							</>
						)}
						{placement?.status === "saving" && placement.paycheckDate && (
							<>
								<dt className="text-muted-foreground">Covered by</dt>
								<dd className="text-right font-medium">
									{monthDay(placement.paycheckDate)} paycheck
								</dd>
							</>
						)}
						{placement?.status === "unplaced" && (
							<>
								<dt className="text-muted-foreground">Unplaced</dt>
								<dd className="text-right font-medium">
									{purchaseReasonLabel(
										placement.reason,
										item.blockerName ?? null,
									)}
								</dd>
							</>
						)}
					</dl>
					{placement?.status === "placed" && (
						<div className="flex gap-2 text-sm text-muted-foreground">
							<CalendarDays size={16} aria-hidden="true" />
							<span>
								The paycheck that pays it keeps a left of at least zero.
							</span>
						</div>
					)}
					{placement?.status === "unplaced" &&
						placement.reason === "beyond-ledger" &&
						purchase.setAsidePerPaycheck == null &&
						(maxLeft ?? maxPositiveLeft(paychecks)) != null && (
							<p className="text-sm text-muted-foreground">
								{BEYOND_LEDGER_SECOND_LINE_PREFIX}{" "}
								{money((maxLeft ?? maxPositiveLeft(paychecks))!)}
							</p>
						)}
					{placement?.status === "unplaced" &&
						placement.reason === "beyond-ledger" &&
						placement.savedByHorizon != null && (
							<p className="text-sm text-muted-foreground">
								Saved {money(placement.savedByHorizon)} by{" "}
								{(lastPaycheckDate ?? item.lastPaycheckDate)
									? monthDay((lastPaycheckDate ?? item.lastPaycheckDate)!)
									: "the last paycheck"}
								.
							</p>
						)}
					<DialogFooter>
						{canEdit && onMove && (
							<>
								<Button
									type="button"
									variant="ghost"
									size="icon"
									aria-label={`Move ${purchase.name} up`}
									disabled={!canMoveUp}
									onClick={() => onMove(-1)}
								>
									<ArrowUp size={16} aria-hidden="true" />
								</Button>
								<Button
									type="button"
									variant="ghost"
									size="icon"
									aria-label={`Move ${purchase.name} down`}
									disabled={!canMoveDown}
									onClick={() => onMove(1)}
								>
									<ArrowDown size={16} aria-hidden="true" />
								</Button>
							</>
						)}
						{canEdit && onRemove && (
							<Button
								type="button"
								variant="secondary"
								size="sm"
								onClick={onRemove}
							>
								Remove
							</Button>
						)}
						{canEdit && onBought && (
							<Button
								type="button"
								variant="secondary"
								size="sm"
								onClick={onBought}
							>
								Bought it
							</Button>
						)}
						{canEdit && onEdit && (
							<Button
								type="button"
								variant="default"
								size="sm"
								onClick={onEdit}
							>
								Edit
							</Button>
						)}
					</DialogFooter>
				</div>
			</DialogContent>
		</Dialog>
	);
}
