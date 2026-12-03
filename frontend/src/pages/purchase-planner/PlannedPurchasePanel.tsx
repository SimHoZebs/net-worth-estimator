import { useState } from "react";
import {
	AlertDialog,
	AlertDialogAction,
	AlertDialogCancel,
	AlertDialogContent,
	AlertDialogDescription,
	AlertDialogFooter,
	AlertDialogHeader,
	AlertDialogTitle,
} from "@/components/ui/alert-dialog.tsx";
import { RetryAlert } from "@/components/ui/retry-alert.tsx";
import type { PlannedPurchase } from "../../domain/model.ts";
import {
	moveSavedPurchase,
	removeSavedPurchase,
} from "../../state/purchaseWrites.ts";
import { useSafeSpendingSummary } from "../../state/useSafeSpendingSummary.ts";
import { useUserReadOnly } from "../../state/useUserScope.ts";
import {
	useSavedAccounts,
	useSavedPurchases,
	useSavedStartDate,
} from "../../state/savedState.ts";
import { PlannedPurchaseEditor } from "./PlannedPurchaseEditor.tsx";
import { toPurchaseViewItems } from "./purchase.adapter.ts";
import { PurchasePlanner } from "./PurchasePlanner.tsx";

/**
 * Planned-purchase panel over saved account and purchase rows plus the
 * served Safe Spending summary; no projection request. Each save writes
 * targeted row operations and refreshes authoritative state; the form only
 * closes after the server persisted the change.
 */
export function PlannedPurchasePanel() {
	const accounts = useSavedAccounts();
	const purchases = useSavedPurchases();
	const startDate = useSavedStartDate();
	const summary = useSafeSpendingSummary();
	const blocked = useUserReadOnly();
	const locked = blocked;
	const [editor, setEditor] = useState<{ item: PlannedPurchase | null } | null>(
		null,
	);
	const [remove, setRemove] = useState<PlannedPurchase | null>(null);
	const [removeMode, setRemoveMode] = useState<"remove" | "bought">("remove");
	const [removing, setRemoving] = useState(false);
	const [announcement, setAnnouncement] = useState("");

	const safeSummary = summary.data ?? null;
	const paychecks = safeSummary?.paychecks ?? [];
	const lastPaycheckDate = paychecks.at(-1)?.date ?? null;
	// Keep saved rows visible while their placement is calculated.
	const savedPending = !accounts || !purchases || !startDate;
	const items = toPurchaseViewItems({
		purchases: purchases ?? [],
		accounts: accounts ?? [],
		placements: safeSummary?.plannedPurchases ?? null,
		lastPaycheckDate,
	});

	const moveItem = (purchase: PlannedPurchase, direction: -1 | 1) => {
		if (locked || purchase.readOnly || !purchases) return;
		void moveSavedPurchase(purchases, purchase.id, direction).then(
			({ ok, next }) => {
				if (!ok) return;
				if (!next) return;
				const index = next.findIndex((item) => item.id === purchase.id);
				setAnnouncement(`${purchase.name} is now priority ${index + 1}.`);
			},
		);
	};

	const confirmRemove = async () => {
		if (!remove || removing) return;
		setRemoving(true);
		const ok = await removeSavedPurchase(remove.id);
		setRemoving(false);
		// A failure reaches the toast from the purchase write; the dialog
		// stays open for retry with no inline mirror.
		if (ok) setRemove(null);
	};

	const editorPriority = editor?.item
		? (purchases ?? []).findIndex((item) => item.id === editor.item!.id)
		: (purchases ?? []).length;

	const loading = savedPending || (summary.isPending && !safeSummary);

	return (
		<>
			{summary.isError && !summary.isPending ? (
				<RetryAlert
					message="The Safe Spending summary could not be loaded."
					onRetry={() => void summary.refetch()}
					retryLabel="Retry"
					alertLabel="Safe Spending summary error"
					className="mb-4"
				/>
			) : null}
			<PurchasePlanner
				data={loading ? { status: "loading" } : { status: "ready", items }}
				locked={locked || savedPending}
				accounts={accounts ?? []}
				summary={safeSummary}
				lastPaycheckDate={lastPaycheckDate}
				onAdd={() => setEditor({ item: null })}
				onEdit={(purchase) => setEditor({ item: purchase })}
				onRemove={(purchase) => {
					setRemoveMode("remove");
					setRemove(purchase);
				}}
				onMove={moveItem}
				onBought={(purchase) => {
					setRemoveMode("bought");
					setRemove(purchase);
				}}
			/>
			<p className="sr-only" role="status">
				{announcement}
			</p>
			{editor && accounts && startDate && (
				<PlannedPurchaseEditor
					accounts={accounts}
					startDate={startDate}
					item={editor.item}
					priority={Math.max(editorPriority, 0)}
					onSaved={() => setEditor(null)}
					onClose={() => setEditor(null)}
				/>
			)}
			{remove && (
				<AlertDialog
					open
					onOpenChange={(open) => {
						if (!open && !removing) {
							setRemove(null);
						}
					}}
				>
					<AlertDialogContent>
						<AlertDialogHeader>
							<p className="mb-2 text-xs font-bold tracking-widest text-muted-foreground">
								Planned purchases
							</p>
							<AlertDialogTitle>
								{removeMode === "bought"
									? `Mark ${remove.name} as bought?`
									: `Remove ${remove.name}?`}
							</AlertDialogTitle>
							<AlertDialogDescription>
								{removeMode === "bought"
									? "Removes the purchase because the real charge now counts."
									: "Removes the purchase and saves immediately."}
							</AlertDialogDescription>
						</AlertDialogHeader>
						<AlertDialogFooter>
							<AlertDialogCancel disabled={removing}>
								{removeMode === "bought" ? "Cancel" : "Keep item"}
							</AlertDialogCancel>
							<AlertDialogAction
								variant="destructive"
								disabled={removing}
								onClick={() => void confirmRemove()}
							>
								{removing
									? "Removing…"
									: removeMode === "bought"
										? "Bought it"
										: "Remove and save"}
							</AlertDialogAction>
						</AlertDialogFooter>
					</AlertDialogContent>
				</AlertDialog>
			)}
		</>
	);
}
