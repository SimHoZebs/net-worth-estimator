import { Inbox } from "lucide-react";
import { useId, useRef, useState } from "react";
import type { Transaction } from "@/api/contracts.ts";
import { Badge } from "@/components/ui/badge.tsx";
import { Button } from "@/components/ui/button.tsx";
import {
	Empty,
	EmptyDescription,
	EmptyHeader,
	EmptyMedia,
	EmptyTitle,
} from "@/components/ui/empty.tsx";
import { RetryAlert } from "@/components/ui/retry-alert.tsx";
import { Checkbox } from "@/components/ui/checkbox.tsx";
import { Field, FieldContent, FieldLabel } from "@/components/ui/field.tsx";
import {
	Tabs,
	TabsContent,
	TabsList,
	TabsTrigger,
} from "@/components/ui/tabs.tsx";
import {
	Card,
	CardContent,
	CardDescription,
	CardFooter,
	CardHeader,
	CardTitle,
} from "@/components/ui/card.tsx";
import { cn } from "@/lib/utils.ts";
import { dateLabel, isoDateFromEpochSeconds, money } from "../domain/format.ts";
import { literalAmountOf } from "../domain/transactionRows.ts";
import type { InboxShareItem, InboxStatus } from "./inboxApi.ts";
import {
	useAcceptInboxShare,
	useDeclineInboxShare,
	useDismissInboxShare,
	useInbox,
	useMarkInboxShareRead,
	useMarkInboxShareUnread,
	useUndismissInboxShare,
} from "../state/inbox.ts";
import { notifyError, notifySuccess } from "../state/notifications.ts";
import { InboxActivity } from "./InboxActivity.tsx";

/** Stored literal figure from a shared amount, or null for recipes. */
function previewAmount(transaction: Transaction): number | null {
	return literalAmountOf(transaction.amount);
}

type InboxAction =
	| "accept"
	| "decline"
	| "dismiss"
	| "undismiss"
	| "mark-read"
	| "mark-unread";

type InboxView = InboxStatus | "activity";

const tabs: Array<{ id: InboxView; label: string }> = [
	{ id: "pending", label: "Pending" },
	{ id: "accepted", label: "Accepted" },
	{ id: "declined", label: "Declined" },
	{ id: "canceled", label: "Canceled" },
	{ id: "activity", label: "Activity" },
];

const statusVariant: Record<
	InboxStatus,
	{ variant: "outline" | "default" | "secondary"; className?: string }
> = {
	pending: { variant: "outline" },
	accepted: {
		variant: "default",
		className: "bg-success-bg text-success-text",
	},
	declined: { variant: "secondary" },
	canceled: {
		variant: "default",
		className: "bg-warning-bg text-warning-text",
	},
};

const emptyCopy: Record<InboxStatus, { title: string; description?: string }> =
	{
		pending: {
			title: "Nothing waiting",
		},
		accepted: {
			title: "Nothing accepted yet",
			description: "Accepted shares are saved as independent copies.",
		},
		declined: {
			title: "Nothing declined",
			description:
				"Declining a direct share removes you from the sender's sharing list.",
		},
		canceled: {
			title: "Nothing taken back",
			description: "Shares withdrawn before your decision appear here.",
		},
	};

function InboxItemCard({
	item,
	busyAction,
	onAccept,
	onDecline,
	onDismiss,
	onUndismiss,
	onMarkRead,
	onMarkUnread,
}: {
	item: InboxShareItem;
	busyAction: InboxAction | null;
	onAccept: () => void;
	onDecline: () => void;
	onDismiss: () => void;
	onUndismiss: () => void;
	onMarkRead: () => void;
	onMarkUnread: () => void;
}) {
	const transaction = item.transaction;
	const amount = transaction ? previewAmount(transaction) : null;
	const busy = busyAction !== null;
	return (
		<Card
			role="article"
			aria-label={`Shared transaction ${item.transactionId}`}
			aria-busy={busy}
		>
			<CardHeader>
				<div className="flex flex-wrap items-center gap-2">
					<Badge
						variant={statusVariant[item.status].variant}
						className={cn("capitalize", statusVariant[item.status].className)}
					>
						{item.status}
					</Badge>
					{item.unread && (
						<Badge
							variant="default"
							className="bg-success-bg text-success-text"
						>
							New
						</Badge>
					)}
					{item.dismissed && <Badge variant="secondary">Hidden</Badge>}
				</div>
				<CardTitle>
					<h3>{transaction?.name ?? "Shared transaction"}</h3>
				</CardTitle>
				<CardDescription>
					{item.senderDisplayName
						? `Shared by ${item.senderDisplayName}`
						: "Shared with you"}
					{transaction
						? ` · ${dateLabel(isoDateFromEpochSeconds(transaction.postedTime), true)}`
						: ""}
				</CardDescription>
			</CardHeader>
			<CardContent>
				{transaction ? (
					<p className="m-0 text-sm">
						{amount != null ? <strong>{money(amount)}</strong> : "Varies"}
					</p>
				) : (
					<p className="m-0 text-sm text-muted-foreground">
						{item.status === "canceled"
							? "Share taken back before your decision."
							: "Share no longer available."}
					</p>
				)}
				{item.status === "accepted" && item.copyTransactionId && (
					<p className="m-0 text-sm text-muted-foreground">
						Independent copy saved in your records.
					</p>
				)}
			</CardContent>
			<CardFooter className="flex-wrap gap-2">
				{item.status === "pending" && transaction && (
					<>
						<Button
							size="sm"
							variant="default"
							disabled={busy}
							aria-busy={busyAction === "accept"}
							onClick={onAccept}
						>
							{busyAction === "accept"
								? "Accepting…"
								: "Accept and save a copy"}
						</Button>
						<Button
							size="sm"
							variant="secondary"
							disabled={busy}
							aria-busy={busyAction === "decline"}
							onClick={onDecline}
						>
							{busyAction === "decline" ? "Declining…" : "Decline"}
						</Button>
					</>
				)}
				{item.dismissed ? (
					<Button
						size="sm"
						variant="ghost"
						disabled={busy}
						aria-busy={busyAction === "undismiss"}
						onClick={onUndismiss}
					>
						{busyAction === "undismiss" ? "Restoring…" : "Unhide"}
					</Button>
				) : (
					<Button
						size="sm"
						variant="ghost"
						disabled={busy}
						aria-busy={busyAction === "dismiss"}
						onClick={onDismiss}
					>
						{busyAction === "dismiss" ? "Hiding…" : "Hide"}
					</Button>
				)}
				{item.unread ? (
					<Button
						size="sm"
						variant="ghost"
						disabled={busy}
						aria-busy={busyAction === "mark-read"}
						onClick={onMarkRead}
					>
						{busyAction === "mark-read" ? "Marking read…" : "Mark read"}
					</Button>
				) : (
					<Button
						size="sm"
						variant="ghost"
						disabled={busy}
						aria-busy={busyAction === "mark-unread"}
						onClick={onMarkUnread}
					>
						{busyAction === "mark-unread" ? "Marking unread…" : "Mark unread"}
					</Button>
				)}
			</CardFooter>
		</Card>
	);
}

export function InboxPage() {
	const [view, setView] = useState<InboxView>("pending");
	// Activity is live status, not a share list. The share query keeps its
	// last share tab so switching back is instant.
	const [filter, setFilter] = useState<InboxStatus>("pending");
	const [showDismissed, setShowDismissed] = useState(false);
	const showDismissedId = useId();
	const inboxQuery = useInbox(filter, showDismissed);
	const items = inboxQuery.data?.items ?? [];
	const acceptMutation = useAcceptInboxShare();
	const declineMutation = useDeclineInboxShare();
	const dismissMutation = useDismissInboxShare();
	const undismissMutation = useUndismissInboxShare();
	const markReadMutation = useMarkInboxShareRead();
	const markUnreadMutation = useMarkInboxShareUnread();
	const [pendingActions, setPendingActions] = useState<
		Record<string, InboxAction>
	>({});
	const pendingItems = useRef(new Set<string>());

	function target(item: InboxShareItem) {
		return { ownerUserId: item.ownerUserId, transactionId: item.transactionId };
	}

	async function runAction(
		item: InboxShareItem,
		action: InboxAction,
		operation: () => Promise<unknown>,
		successMessage?: string,
		failureMessage?: string,
	) {
		const key = `${item.ownerUserId}/${item.transactionId}`;
		if (pendingItems.current.has(key)) return;
		pendingItems.current.add(key);
		setPendingActions((current) => ({ ...current, [key]: action }));
		try {
			await operation();
			if (successMessage) notifySuccess("inbox-notice", successMessage);
		} catch {
			if (failureMessage) notifyError("inbox", failureMessage);
		} finally {
			pendingItems.current.delete(key);
			setPendingActions((current) => {
				const next = { ...current };
				delete next[key];
				return next;
			});
		}
	}

	function onAccept(item: InboxShareItem) {
		void runAction(
			item,
			"accept",
			() => acceptMutation.mutateAsync(target(item)),
			"Share accepted and saved to your records.",
			"Share could not be accepted.",
		);
	}

	function onDecline(item: InboxShareItem) {
		void runAction(
			item,
			"decline",
			() => declineMutation.mutateAsync(target(item)),
			"Share declined.",
			"Share could not be declined.",
		);
	}

	function onDismiss(item: InboxShareItem) {
		void runAction(
			item,
			"dismiss",
			() => dismissMutation.mutateAsync(target(item)),
			"Share hidden. Unhide it any time.",
			"Share could not be hidden.",
		);
	}

	function onUndismiss(item: InboxShareItem) {
		void runAction(
			item,
			"undismiss",
			() => undismissMutation.mutateAsync(target(item)),
			"Share restored.",
			"Share could not be restored.",
		);
	}

	function onMarkRead(item: InboxShareItem) {
		void runAction(
			item,
			"mark-read",
			() => markReadMutation.mutateAsync(target(item)),
			undefined,
			"Share could not be marked read.",
		);
	}

	function onMarkUnread(item: InboxShareItem) {
		void runAction(
			item,
			"mark-unread",
			() => markUnreadMutation.mutateAsync(target(item)),
			undefined,
			"Share could not be marked unread.",
		);
	}

	const empty = emptyCopy[filter];

	return (
		<section aria-label="Inbox" className="grid gap-6">
			<div>
				<h2 className="m-0 text-xl">Inbox</h2>
			</div>
			<Tabs
				value={view}
				onValueChange={(next) => {
					const selected = next as InboxView;
					setView(selected);
					if (selected !== "activity") setFilter(selected);
				}}
				className="min-w-0"
			>
				<TabsList
					variant="line"
					scrollable
					aria-label="Inbox status"
					className="mb-6 gap-6"
				>
					{tabs.map((tab) => (
						<TabsTrigger key={tab.id} value={tab.id} className="flex-none">
							{tab.label}
						</TabsTrigger>
					))}
				</TabsList>
				<TabsContent value="activity">
					<InboxActivity />
				</TabsContent>
				<TabsContent value={filter}>
					{inboxQuery.isError ? (
						<RetryAlert
							icon
							message="Inbox could not be loaded."
							onRetry={() => void inboxQuery.refetch()}
						/>
					) : (
						<div>
							<Field orientation="horizontal" className="mb-4">
								<Checkbox
									id={showDismissedId}
									checked={showDismissed}
									onCheckedChange={(checked) =>
										setShowDismissed(checked === true)
									}
								/>
								<FieldContent>
									<FieldLabel htmlFor={showDismissedId}>
										Show hidden items
									</FieldLabel>
								</FieldContent>
							</Field>
							{inboxQuery.isPending ? (
								<p className="text-sm text-muted-foreground">Loading inbox…</p>
							) : items.length === 0 ? (
								<Empty>
									<EmptyHeader>
										<EmptyMedia variant="icon">
											<Inbox aria-hidden="true" />
										</EmptyMedia>
										<EmptyTitle>{empty.title}</EmptyTitle>
										{empty.description && (
											<EmptyDescription>{empty.description}</EmptyDescription>
										)}
									</EmptyHeader>
								</Empty>
							) : (
								<div className="grid gap-3">
									{items.map((item) => (
										<InboxItemCard
											key={`${item.ownerUserId}/${item.transactionId}`}
											item={item}
											busyAction={
												pendingActions[
													`${item.ownerUserId}/${item.transactionId}`
												] ?? null
											}
											onAccept={() => void onAccept(item)}
											onDecline={() => void onDecline(item)}
											onDismiss={() => void onDismiss(item)}
											onUndismiss={() => void onUndismiss(item)}
											onMarkRead={() => void onMarkRead(item)}
											onMarkUnread={() => void onMarkUnread(item)}
										/>
									))}
								</div>
							)}
						</div>
					)}
				</TabsContent>
			</Tabs>
		</section>
	);
}
