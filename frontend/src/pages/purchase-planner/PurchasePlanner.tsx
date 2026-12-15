import { Plus, ShoppingBag } from "lucide-react";
import { useState } from "react";
import { Button } from "@/components/ui/button.tsx";
import {
	Empty,
	EmptyHeader,
	EmptyMedia,
	EmptyTitle,
} from "@/components/ui/empty.tsx";
import { Skeleton } from "@/components/ui/skeleton.tsx";
import {
	Tabs,
	TabsList,
	TabsTrigger,
	TabsContent,
} from "@/components/ui/tabs.tsx";
import type { SafeSpendingSummary } from "@/api/generated/model/safeSpendingSummary.ts";
import { PaycheckSection } from "@/pages/outlook/safe-spending/PaycheckSection.tsx";
import {
	closingDayMissingText,
	reasonNoteMessages,
} from "@/pages/outlook/safe-spending/safeSpendingLabels.ts";
import { SafeSpendingReasonNote } from "@/pages/outlook/safe-spending/SafeSpendingReasonNote.tsx";
import type { Account, PlannedPurchase } from "../../domain/model.ts";
import { buildPurchasePlannerModel } from "./purchase.adapter.ts";
import type {
	PurchasePlannerActions,
	PurchasePlannerData,
	PurchaseViewItem,
	PaycheckCard,
} from "./purchase.types.ts";
import { maxPositiveLeft } from "./purchaseReasons.ts";
import { PurchaseInspector } from "./PurchaseInspector.tsx";
import { PurchasePriorityList } from "./PurchasePriorityList.tsx";
import { PurchaseRow } from "./PurchaseRow.tsx";

export const PURCHASES_EMPTY_MESSAGE =
	"Add a purchase to see which paycheck can cover it and what it leaves you";

function PaycheckCardView({
	card,
	accounts,
	cardOrder,
	leftMissingText,
	onInspect,
}: {
	card: PaycheckCard;
	accounts: Account[];
	cardOrder: readonly string[];
	leftMissingText?: string;
	onInspect: (purchase: PlannedPurchase) => void;
}) {
	const { paycheck } = card;
	const purchaseName = (purchaseId: string): string =>
		card.draws.find((draw) => draw.purchaseId === purchaseId)?.name ??
		purchaseId;
	return (
		<PaycheckSection
			paycheck={paycheck}
			accounts={accounts}
			cardOrder={cardOrder}
			purchaseMode="individual"
			purchaseName={purchaseName}
			leftMissingText={leftMissingText}
		>
			{card.draws.length > 0 && (
				<ol
					className="m-0 list-none border-t border-border p-0"
					// oxlint-disable-next-line jsx-a11y/no-redundant-roles -- Safari removes list semantics for list-style:none.
					role="list"
					aria-label={`Purchases on the ${paycheck.date} paycheck`}
				>
					{card.draws.map((draw) => (
						<PurchaseRow
							key={`${paycheck.date}:${draw.purchaseId}`}
							item={draw.item}
							onInspect={onInspect}
							setAside={draw.setAside}
						/>
					))}
				</ol>
			)}
		</PaycheckSection>
	);
}

export function PurchasePlanner({
	data,
	locked = false,
	accounts = [],
	cardOrder = [],
	lastPaycheckDate = null,
	summary = null,
	...actions
}: {
	data: PurchasePlannerData;
	locked?: boolean;
	accounts?: Account[];
	cardOrder?: readonly string[];
	lastPaycheckDate?: string | null;
	/** Served Safe Spending summary for paycheck cards; null when unavailable. */
	summary?: SafeSpendingSummary | null;
} & PurchasePlannerActions) {
	const [selectedId, setSelectedId] = useState<string | null>(null);
	const { items } =
		data.status === "ready" ? data : { items: [] as PurchaseViewItem[] };
	const selected =
		items.find((item) => item.purchase.id === selectedId) ?? null;
	const selectedIndex = selected
		? items.findIndex((item) => item.purchase.id === selected.purchase.id)
		: -1;
	const inspect = (purchase: PurchaseViewItem["purchase"]) =>
		setSelectedId(purchase.id);
	const edit = () => {
		if (!selected) return;
		setSelectedId(null);
		actions.onEdit?.(selected.purchase);
	};
	const remove = () => {
		if (!selected) return;
		setSelectedId(null);
		actions.onRemove?.(selected.purchase);
	};
	const bought = () => {
		if (!selected) return;
		setSelectedId(null);
		actions.onBought?.(selected.purchase);
	};

	const model = buildPurchasePlannerModel({ summary, items });
	const maxLeft = maxPositiveLeft(summary?.paychecks);

	return (
		<section
			aria-label="Planned purchases"
			className="@container/wish-list w-full max-w-3xl"
		>
			<div className="mb-5 flex justify-end">
				{actions.onAdd && (
					<Button
						type="button"
						variant="default"
						size="sm"
						disabled={locked}
						onClick={actions.onAdd}
					>
						<Plus size={16} aria-hidden="true" /> Add purchase
					</Button>
				)}
			</div>
			{data.status === "loading" ? (
				<div
					className="space-y-5"
					aria-label="Loading planned purchases"
					aria-busy="true"
				>
					<Skeleton className="h-16" label="Loading planned purchases" />
					<Skeleton className="h-10 w-48" />
					<Skeleton className="h-24" />
				</div>
			) : items.length === 0 ? (
				<Empty>
					<EmptyHeader>
						<EmptyMedia variant="icon">
							<ShoppingBag aria-hidden="true" />
						</EmptyMedia>
						<EmptyTitle>{PURCHASES_EMPTY_MESSAGE}</EmptyTitle>
					</EmptyHeader>
				</Empty>
			) : (
				<Tabs defaultValue="paychecks">
					<TabsList
						variant="line"
						scrollable
						aria-label="Planned purchase views"
						className="mb-4 gap-6 max-sm:gap-5"
					>
						<TabsTrigger value="paychecks" className="flex-none">
							Paychecks
						</TabsTrigger>
						<TabsTrigger value="priority" className="flex-none">
							Priority
						</TabsTrigger>
					</TabsList>
					<TabsContent value="paychecks" className="space-y-5">
						<SafeSpendingReasonNote
							messages={reasonNoteMessages(summary?.reasons, "purchases")}
						/>
						{model.paychecks.map((card) => (
							<PaycheckCardView
								key={card.paycheck.date}
								card={card}
								accounts={accounts}
								leftMissingText={closingDayMissingText(summary?.reasons)}
								cardOrder={
									cardOrder.length
										? cardOrder
										: (summary?.effectiveCardAccountIds ?? [])
								}
								onInspect={inspect}
							/>
						))}
						{model.unplaced.length > 0 && (
							<section aria-label="Unplaced" className="space-y-2">
								<h3 className="m-0 text-sm font-semibold">Unplaced</h3>
								<ol
									className="m-0 list-none p-0"
									// oxlint-disable-next-line jsx-a11y/no-redundant-roles -- Safari removes list semantics for list-style:none.
									role="list"
								>
									{model.unplaced.map((item) => (
										<PurchaseRow
											key={item.purchase.id}
											item={item}
											onInspect={inspect}
											maxLeft={maxLeft}
										/>
									))}
								</ol>
							</section>
						)}
						{model.excluded.length > 0 && (
							<section aria-label="Excluded" className="space-y-2">
								<h3 className="m-0 text-sm font-semibold text-muted-foreground">
									Excluded
								</h3>
								<ol
									className="m-0 list-none p-0"
									// oxlint-disable-next-line jsx-a11y/no-redundant-roles -- Safari removes list semantics for list-style:none.
									role="list"
								>
									{model.excluded.map((item) => (
										<PurchaseRow
											key={item.purchase.id}
											item={item}
											onInspect={inspect}
										/>
									))}
								</ol>
							</section>
						)}
					</TabsContent>
					<TabsContent value="priority">
						<PurchasePriorityList
							items={items}
							onInspect={inspect}
							onMove={actions.onMove}
							locked={locked}
							maxLeft={maxLeft}
						/>
					</TabsContent>
				</Tabs>
			)}
			{selected && (
				<PurchaseInspector
					item={
						selected.lastPaycheckDate != null
							? selected
							: { ...selected, lastPaycheckDate }
					}
					locked={locked}
					onClose={() => setSelectedId(null)}
					onEdit={actions.onEdit ? edit : undefined}
					onRemove={actions.onRemove ? remove : undefined}
					onBought={actions.onBought ? bought : undefined}
					onMove={
						actions.onMove
							? (direction) => actions.onMove?.(selected.purchase, direction)
							: undefined
					}
					canMoveUp={selectedIndex > 0}
					canMoveDown={selectedIndex >= 0 && selectedIndex < items.length - 1}
					lastPaycheckDate={lastPaycheckDate ?? model.lastPaycheckDate}
					maxLeft={maxLeft}
				/>
			)}
		</section>
	);
}
