import { useState } from "react";
import type { AccountClassificationNotice } from "@/api/generated/model/accountClassificationNotice.ts";
import type { AccountKind } from "@/api/contracts.ts";
import { AccountIcon, accountKindIcons } from "@/components/AccountIcon.tsx";
import { Button } from "@/components/ui/button.tsx";
import {
	Item,
	ItemActions,
	ItemContent,
	ItemDescription,
	ItemGroup,
	ItemTitle,
} from "@/components/ui/item.tsx";
import {
	Select,
	SelectContent,
	SelectItem,
	SelectTrigger,
	SelectValue,
} from "@/components/ui/select.tsx";
import { RetryAlert } from "@/components/ui/retry-alert.tsx";
import { ACCOUNT_KINDS, ACCOUNT_TYPE_LABELS } from "../domain/accountKinds.ts";
import { parseUnion } from "../domain/guards.ts";
import {
	useAccountClassificationNotices,
	useDismissAccountClassification,
	useDismissAccountClassificationBatch,
	useSwitchAccountClassificationKind,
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

type NoticeAction = "switch" | "dismiss" | "dismiss-batch";

/** The kind the notice currently shows, defaulting to the classified card. */
function noticeKind(notice: AccountClassificationNotice): AccountKind {
	return (
		parseUnion(notice.toKind, ACCOUNT_KINDS) ??
		parseUnion(notice.accountKind, ACCOUNT_KINDS) ??
		"credit_card"
	);
}

/** Kind picker options, mirroring the account detail picker's rendering. */
const kindOptions = ACCOUNT_KINDS.map((kind: AccountKind) => ({
	value: kind,
	label: ACCOUNT_TYPE_LABELS[kind],
	icon: accountKindIcons[kind],
}));

/**
 * Automatic credit-card classifications from sync provisioning. The section
 * is absent entirely when no active, non-dismissed notice remains. The kind
 * picker switches the account immediately; Dismiss only hides its notice.
 */
export function AccountClassificationNotices() {
	const notices = useAccountClassificationNotices();
	const dismissMutation = useDismissAccountClassification();
	const dismissBatchMutation = useDismissAccountClassificationBatch();
	const switchMutation = useSwitchAccountClassificationKind();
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

	function onSwitchKind(
		notice: AccountClassificationNotice,
		rawKind: string | null,
	) {
		const kind = parseUnion(rawKind, ACCOUNT_KINDS);
		if (!kind || kind === noticeKind(notice)) return;
		if (notice.classificationId in pending) return;
		void (async () => {
			setPending((current) => ({
				...current,
				[notice.classificationId]: "switch",
			}));
			try {
				await switchMutation.mutateAsync({ notice, kind });
				notifySuccess(
					"account-classification",
					`Marked as ${ACCOUNT_TYPE_LABELS[kind]}.`,
				);
			} catch (cause) {
				notifyError(
					"account-classification",
					cause instanceof Error && cause.message
						? cause.message
						: "The account kind could not be changed.",
				);
			} finally {
				setPending((current) => {
					const next = { ...current };
					delete next[notice.classificationId];
					return next;
				});
			}
		})();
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
			<h3 id="activity-account-notices" className="m-0 text-base font-semibold">
				Account notices
			</h3>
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
								const currentKind = noticeKind(notice);
								const KindIcon = accountKindIcons[currentKind];
								return (
									<Item
										key={notice.classificationId}
										variant="outline"
										role="listitem"
										aria-label={`${notice.accountName}, automatically identified as a card`}
										aria-busy={busy}
									>
										<AccountIcon
											account={{
												id: notice.accountId,
												kind: currentKind,
												color: notice.color ?? null,
											}}
										/>
										<ItemContent>
											<ItemTitle>{notice.accountName}</ItemTitle>
											<ItemDescription>
												Automatically identified as a card.
											</ItemDescription>
										</ItemContent>
										<ItemActions className="flex-wrap gap-2">
											<Select
												value={currentKind}
												disabled={busy}
												onValueChange={(kind) => onSwitchKind(notice, kind)}
											>
												<SelectTrigger
													aria-label={`Account type for ${notice.accountName}`}
													aria-busy={busyAction === "switch"}
												>
													<KindIcon
														size={16}
														aria-hidden="true"
														className="flex-none text-muted-foreground"
													/>
													<SelectValue>
														{(value: string | null) =>
															(value !== null &&
																ACCOUNT_TYPE_LABELS[value as AccountKind]) ||
															"Account type"
														}
													</SelectValue>
												</SelectTrigger>
												<SelectContent>
													{kindOptions.map((option) => (
														<SelectItem key={option.value} value={option.value}>
															<option.icon
																size={16}
																aria-hidden="true"
																className="flex-none text-muted-foreground"
															/>
															<span className="min-w-0 flex-1 truncate">
																{option.label}
															</span>
														</SelectItem>
													))}
												</SelectContent>
											</Select>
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
