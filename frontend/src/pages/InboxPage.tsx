import { Archive, ArrowLeft, Inbox } from "lucide-react";
import { useRef, useState } from "react";
import { SharedTransactionRow } from "@/components/activity/SharedTransactionRow.tsx";
import { TransactionTable } from "@/components/activity/TransactionTable.tsx";
import { Button } from "@/components/ui/button.tsx";
import {
	Empty,
	EmptyDescription,
	EmptyHeader,
	EmptyMedia,
	EmptyTitle,
} from "@/components/ui/empty.tsx";
import { RetryAlert } from "@/components/ui/retry-alert.tsx";
import {
	Card,
	CardContent,
	CardDescription,
	CardFooter,
	CardHeader,
} from "@/components/ui/card.tsx";
import { dateLabel, isoDateFromEpochSeconds } from "../domain/format.ts";
import type { InboxShareItem, InboxStatus } from "./inboxApi.ts";
import {
	useAcceptInboxShare,
	useDeclineInboxShare,
	useInbox,
} from "../state/inbox.ts";
import { notifyError, notifySuccess } from "../state/notifications.ts";
import { InboxActivity } from "./InboxActivity.tsx";

// receivedAt is an instant, so it reads in the viewer's time zone. The
// transaction day is a calendar day instead and stays on the UTC dateLabel.
const receivedTimeFormat = new Intl.DateTimeFormat(undefined, {
	month: "short",
	day: "numeric",
	year: "numeric",
	hour: "numeric",
	minute: "2-digit",
});

type InboxAction = "accept" | "decline";

/** Resolved outcomes read as quiet metadata, never as a status badge. A
 * pending share's outcome is implicit in the Inbox list, so it carries no
 * pending label at all. */
const outcomeLabels: Record<Exclude<InboxStatus, "pending">, string> = {
	accepted: "Accepted",
	declined: "Declined",
	canceled: "Canceled",
};

function InboxItemCard({
	item,
	busyAction,
	onAccept,
	onDecline,
}: {
	item: InboxShareItem;
	busyAction: InboxAction | null;
	onAccept: () => void;
	onDecline: () => void;
}) {
	const transaction = item.transaction;
	const busy = busyAction !== null;
	const isPending = item.status === "pending";
	const senderName = item.senderDisplayName?.trim();
	const senderLabel = senderName
		? `Shared by ${senderName}`
		: "Sender unavailable";
	const receivedAt = new Date(item.receivedAt * 1000);
	const receivedLabel = Number.isNaN(receivedAt.getTime())
		? null
		: receivedTimeFormat.format(receivedAt);
	const transactionDay = transaction
		? isoDateFromEpochSeconds(transaction.transactionTime)
		: null;
	return (
		<Card
			role="article"
			aria-label={`Shared transaction ${item.transactionId}`}
			aria-busy={busy}
			size="sm"
			className="gap-1.5 pt-2 pb-2"
		>
			<CardHeader>
				<CardDescription className="flex flex-wrap justify-between gap-x-4 gap-y-1">
					<span className="font-medium text-foreground wrap-anywhere">
						{senderLabel}
					</span>
					{receivedLabel && (
						<time dateTime={receivedAt.toISOString()}>
							Received {receivedLabel}
						</time>
					)}
				</CardDescription>
			</CardHeader>
			<CardContent className="grid gap-2">
				{transaction ? (
					<TransactionTable
						caption="Shared transaction"
						className="[&_td]:py-1 [&_th]:py-1 [&_th]:pl-0 [&_th>div]:px-0 [&_th>div]:py-0"
					>
						<SharedTransactionRow
							readOnly
							transaction={{
								...transaction,
								fixedAmount: item.fixedAmount ?? null,
							}}
							subtitle={
								transactionDay && (
									<time className="whitespace-normal" dateTime={transactionDay}>
										Transaction date{" "}
										<span className="whitespace-nowrap">
											{dateLabel(transactionDay, true)}
										</span>
									</time>
								)
							}
						/>
					</TransactionTable>
				) : (
					<p className="m-0 text-sm text-muted-foreground">
						{item.status === "canceled"
							? "Share taken back before your decision."
							: "Share no longer available."}
					</p>
				)}
				{item.status !== "pending" && (
					<p className="m-0 text-sm text-muted-foreground">
						{outcomeLabels[item.status]}
					</p>
				)}
				{item.status === "accepted" && item.copyTransactionId && (
					<p className="m-0 text-sm text-muted-foreground">
						Independent copy saved in your records.
					</p>
				)}
			</CardContent>
			{/* Decision controls belong to pending shares only. Resolved
			    shares are already filed in the archive. */}
			{isPending && transaction && (
				<CardFooter className="flex-wrap gap-2 px-(--card-spacing) py-1.5">
					<Button
						size="sm"
						variant="default"
						disabled={busy}
						aria-busy={busyAction === "accept"}
						onClick={onAccept}
					>
						{busyAction === "accept" ? "Accepting…" : "Accept and save a copy"}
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
				</CardFooter>
			)}
		</Card>
	);
}

function ActivityDisclosure() {
	const [open, setOpen] = useState(false);
	return (
		<details
			className="text-sm"
			onToggle={(event) => setOpen(event.currentTarget.open)}
		>
			<summary className="cursor-pointer text-muted-foreground">
				Activity
			</summary>
			{open && (
				<div className="mt-2">
					<InboxActivity />
				</div>
			)}
		</details>
	);
}

export function InboxPage() {
	const [archived, setArchived] = useState(false);
	// The inbox is the pending queue. The archive asks for every outcome,
	// then keeps only resolved outcomes.
	const inboxQuery = useInbox(archived ? "all" : "pending");
	const queriedItems = inboxQuery.data?.items ?? [];
	const items = archived
		? queriedItems.filter((item) => item.status !== "pending")
		: queriedItems;
	const acceptMutation = useAcceptInboxShare();
	const declineMutation = useDeclineInboxShare();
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
		successMessage: string,
		failureMessage: string,
	) {
		const key = `${item.ownerUserId}/${item.transactionId}`;
		if (pendingItems.current.has(key)) return;
		pendingItems.current.add(key);
		setPendingActions((current) => ({ ...current, [key]: action }));
		try {
			await operation();
			notifySuccess("inbox-notice", successMessage);
		} catch {
			notifyError("inbox", failureMessage);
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

	return (
		<section
			aria-label={archived ? "Archived" : "Inbox"}
			className="grid min-w-0 gap-4"
		>
			<div className="flex flex-wrap items-center gap-2">
				<h2 className="m-0 min-w-0 flex-1 text-xl">
					{archived ? "Archived" : "Inbox"}
				</h2>
				{archived ? (
					<Button variant="ghost" onClick={() => setArchived(false)}>
						<ArrowLeft aria-hidden="true" />
						Back to inbox
					</Button>
				) : (
					<Button variant="ghost" onClick={() => setArchived(true)}>
						<Archive aria-hidden="true" />
						Archived
					</Button>
				)}
			</div>
			{inboxQuery.isError ? (
				<RetryAlert
					icon
					message={
						archived
							? "Archived shares could not be loaded."
							: "Inbox could not be loaded."
					}
					onRetry={() => void inboxQuery.refetch()}
				/>
			) : inboxQuery.isPending ? (
				<p role="status" className="text-sm text-muted-foreground">
					{archived ? "Loading archived shares…" : "Loading inbox…"}
				</p>
			) : items.length === 0 ? (
				<Empty>
					<EmptyHeader>
						<EmptyMedia variant="icon">
							<Inbox aria-hidden="true" />
						</EmptyMedia>
						<EmptyTitle>
							{archived ? "Nothing archived" : "Nothing waiting"}
						</EmptyTitle>
						{archived && (
							<EmptyDescription>
								Accepted, declined, and canceled shares appear here.
							</EmptyDescription>
						)}
					</EmptyHeader>
				</Empty>
			) : (
				<div className="grid gap-2">
					{items.map((item) => (
						<InboxItemCard
							key={`${item.ownerUserId}/${item.transactionId}`}
							item={item}
							busyAction={
								pendingActions[`${item.ownerUserId}/${item.transactionId}`] ??
								null
							}
							onAccept={() => void onAccept(item)}
							onDecline={() => void onDecline(item)}
						/>
					))}
				</div>
			)}
			{!archived && <ActivityDisclosure />}
		</section>
	);
}
