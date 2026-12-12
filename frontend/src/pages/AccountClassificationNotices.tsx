import { useState } from "react";
import type { AccountClassificationNotice } from "@/api/generated/model/accountClassificationNotice.ts";
import { Badge } from "@/components/ui/badge.tsx";
import { Button } from "@/components/ui/button.tsx";
import {
	Item,
	ItemActions,
	ItemContent,
	ItemDescription,
	ItemGroup,
	ItemTitle,
} from "@/components/ui/item.tsx";
import { RetryAlert } from "@/components/ui/retry-alert.tsx";
import {
	useAccountClassificationNotices,
	useDismissAccountClassification,
	useDismissAccountClassificationBatch,
	useRevertAccountClassification,
} from "../state/accountClassifications.ts";
import { notifyError, notifySuccess } from "../state/notifications.ts";

// An instant uses the viewer's time zone, not the server's UTC display.
const timeFormat = new Intl.DateTimeFormat(undefined, {
	month: "short",
	day: "numeric",
	hour: "numeric",
	minute: "2-digit",
});

function at(seconds: number): string {
	return timeFormat.format(new Date(seconds * 1000));
}

type NoticeAction = "undo" | "dismiss" | "dismiss-batch";

/**
 * Automatic credit-card classifications from sync provisioning. The section
 * is absent entirely when no active, non-dismissed notice remains. Undo
 * reverts one classification; Dismiss only hides its notice.
 */
export function AccountClassificationNotices() {
	const notices = useAccountClassificationNotices();
	const dismissMutation = useDismissAccountClassification();
	const dismissBatchMutation = useDismissAccountClassificationBatch();
	const revertMutation = useRevertAccountClassification();
	const [pending, setPending] = useState<Record<string, NoticeAction>>({});

	const batches = notices.data ?? [];

	async function run(
		key: string,
		action: NoticeAction,
		operation: () => Promise<unknown>,
		successMessage: string,
		failureMessage: string,
	) {
		if (key in pending) return;
		setPending((current) => ({ ...current, [key]: action }));
		try {
			await operation();
			notifySuccess("account-classification", successMessage);
		} catch {
			notifyError("account-classification", failureMessage);
		} finally {
			setPending((current) => {
				const next = { ...current };
				delete next[key];
				return next;
			});
		}
	}

	function onUndo(notice: AccountClassificationNotice) {
		void run(
			notice.classificationId,
			"undo",
			() => revertMutation.mutateAsync(notice.classificationId),
			"Classification undone. The account is yours to classify now.",
			"The classification could not be undone.",
		);
	}

	function onDismiss(notice: AccountClassificationNotice) {
		void run(
			notice.classificationId,
			"dismiss",
			() => dismissMutation.mutateAsync(notice.classificationId),
			"Notice dismissed.",
			"The notice could not be dismissed.",
		);
	}

	function onDismissBatch(syncBatchId: string) {
		void run(
			`batch:${syncBatchId}`,
			"dismiss-batch",
			() => dismissBatchMutation.mutateAsync(syncBatchId),
			"Notices dismissed.",
			"The notices could not be dismissed.",
		);
	}

	if (notices.isError) {
		return (
			<section
				aria-labelledby="activity-account-notices"
				className="grid gap-3"
			>
				<h3
					id="activity-account-notices"
					className="m-0 text-base font-semibold"
				>
					Account notices
				</h3>
				<RetryAlert
					icon
					message="Account notices could not be loaded."
					retryLabel="Retry account notices"
					onRetry={() => void notices.refetch()}
				/>
			</section>
		);
	}
	if (notices.isPending || batches.length === 0) return null;

	return (
		<section aria-labelledby="activity-account-notices" className="grid gap-3">
			<div>
				<h3
					id="activity-account-notices"
					className="m-0 text-base font-semibold"
				>
					Account notices
				</h3>
				<p className="m-0 text-sm text-muted-foreground">
					Accounts classified automatically when they first synced. Undo a
					classification, or dismiss the notice and keep the kind.
				</p>
			</div>
			{batches.map((batch) => {
				const batchKey = `batch:${batch.syncBatchId}`;
				const batchBusy = pending[batchKey] === "dismiss-batch";
				return (
					<div key={batch.syncBatchId} className="grid gap-2">
						<div className="flex flex-wrap items-center justify-between gap-2">
							<h4 className="m-0 text-sm font-medium">
								Synced {at(batch.decidedAt)}
							</h4>
							<Button
								size="sm"
								variant="ghost"
								disabled={batchBusy}
								aria-busy={batchBusy}
								onClick={() => onDismissBatch(batch.syncBatchId)}
							>
								{batchBusy ? "Dismissing…" : "Dismiss all"}
							</Button>
						</div>
						<ItemGroup
							role="list"
							aria-label={`Account notices synced ${at(batch.decidedAt)}`}
						>
							{(batch.notices ?? []).map((notice) => {
								const busyAction = pending[notice.classificationId];
								const busy = busyAction !== undefined;
								return (
									<Item
										key={notice.classificationId}
										variant="outline"
										role="listitem"
										aria-label={`${notice.accountName}, classified as a credit card automatically`}
										aria-busy={busy}
									>
										<ItemContent>
											<ItemTitle>{notice.accountName}</ItemTitle>
											<ItemDescription>
												{(notice.reasons ?? []).join(" ")}
											</ItemDescription>
										</ItemContent>
										<ItemActions className="flex-wrap gap-2">
											<Badge variant="outline">Credit card</Badge>
											<Button
												size="sm"
												variant="default"
												disabled={busy}
												aria-busy={busyAction === "undo"}
												onClick={() => onUndo(notice)}
											>
												{busyAction === "undo" ? "Undoing…" : "Undo"}
											</Button>
											<Button
												size="sm"
												variant="ghost"
												disabled={busy}
												aria-busy={busyAction === "dismiss"}
												onClick={() => onDismiss(notice)}
											>
												{busyAction === "dismiss" ? "Dismissing…" : "Dismiss"}
											</Button>
										</ItemActions>
									</Item>
								);
							})}
						</ItemGroup>
					</div>
				);
			})}
		</section>
	);
}
