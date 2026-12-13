import { useInfiniteQuery } from "@tanstack/react-query";
import {
	ArrowDownLeft,
	ArrowRightLeft,
	ArrowUpRight,
	Users,
} from "lucide-react";
import { Fragment, useId, useState } from "react";
import { AlertCircle } from "lucide-react";
import { UserScopeError } from "@/api/scopedRequest.ts";
import { getUserScope, ownerResource } from "@/auth/resourceScope.ts";
import { useUserScope } from "@/state/useUserScope.ts";
import { Badge } from "@/components/ui/badge.tsx";
import { Button } from "@/components/ui/button.tsx";
import {
	Empty,
	EmptyDescription,
	EmptyHeader,
	EmptyMedia,
	EmptyTitle,
} from "@/components/ui/empty.tsx";
import { Alert, AlertDescription } from "@/components/ui/alert.tsx";
import { Field, FieldLabel } from "@/components/ui/field.tsx";
import { Input } from "@/components/ui/input.tsx";
import {
	Select,
	SelectContent,
	SelectItem,
	SelectTrigger,
	SelectValue,
} from "@/components/ui/select.tsx";
import { TransactionItemRow } from "../../components/activity/TransactionItem.tsx";
import {
	TransactionGroupHeader,
	TransactionTable,
} from "../../components/activity/TransactionTable.tsx";
import { groupConsecutiveBy } from "../../domain/transactionGroups.ts";
import { transactionAmountStyles } from "../../components/activity/activityStyles.ts";
import {
	dateLabel,
	exactMoney,
	isoDateFromEpochSeconds,
} from "@/domain/format.ts";
import { literalAmountOf } from "@/domain/transactionRows.ts";
import { notifyError, notifySuccess } from "../../state/notifications.ts";
import { useGroupDetail } from "../../state/groups.ts";
import { useSharedCardTotals } from "../../state/sharing.ts";
import { serverQueryClient } from "../../state/serverQuery.ts";
import {
	fetchGroupFeed,
	saveSharedCopy,
	type FeedDirection,
	type FeedItem,
} from "./sharedFeedApi.ts";
import { mintShareRequestId } from "@/pages/sharingApi.ts";

const DIRECTION_LABELS: Record<FeedDirection, string> = {
	in: "Money in",
	out: "Money out",
	transfer: "Transfer",
};

function useFeedScope() {
	return useUserScope();
}

function currentScope(scope: ReturnType<typeof getUserScope>) {
	if (scope !== getUserScope() || scope.status !== "ready")
		throw new UserScopeError();
}

function audienceLabel(item: FeedItem): string {
	return item.audiences
		.map((audience) =>
			audience.type === "direct" ? "Direct share" : audience.name,
		)
		.join(" · ");
}

/**
 * Card totals shared with this group: aggregates only, computed
 * server-side from each owner's Safe Spending window. Nothing
 * transaction-like renders here, and the section is absent entirely
 * when no card total is shared with this group.
 */
function SharedCardTotals({ groupId }: { groupId: string }) {
	const totalsQuery = useSharedCardTotals();
	const totals = (totalsQuery.data ?? []).filter(
		(total) => total.groupId === groupId,
	);
	if (totals.length === 0) return null;
	return (
		<section aria-label="Card totals" className="grid gap-2">
			<h3 className="m-0 text-base">Card totals</h3>
			<p className="m-0 text-sm text-muted-foreground">
				Totals only — no transactions are shared here.
			</p>
			<ul className="m-0 grid gap-2 p-0">
				{totals.map((total) => (
					<li
						key={`${total.ownerUserId}/${total.groupId}/${total.accountId}`}
						className="flex flex-wrap items-baseline gap-x-3 gap-y-1"
					>
						<span className="font-medium">{total.accountName}</span>
						{total.sourceDisplayName ? (
							<span className="text-sm text-muted-foreground">
								Shared by {total.sourceDisplayName}
							</span>
						) : null}
						<strong>
							{total.unavailable || total.total === null
								? "Unavailable"
								: exactMoney(total.total)}
						</strong>
						<span className="text-sm text-muted-foreground">
							{total.periodStart
								? `Total spent since ${total.periodStart}${total.through ? ` through ${total.through}` : ""}`
								: "Total spent"}
						</span>
					</li>
				))}
			</ul>
		</section>
	);
}

export function SharedFeed({ groupId }: { groupId: string }) {
	const scope = useFeedScope();
	const members = useGroupDetail(groupId).data?.members ?? [];
	const [startDate, setStartDate] = useState("");
	const [endDate, setEndDate] = useState("");
	const [member, setMember] = useState("");
	const [direction, setDirection] = useState("" as "" | FeedDirection);
	const [saving, setSaving] = useState<string | null>(null);
	const [saved, setSaved] = useState<Record<string, boolean>>({});
	const fromDateId = useId();
	const toDateId = useId();
	const memberId = useId();
	const movementId = useId();

	const filtersKey = { startDate, endDate, member, direction };
	const feedQuery = useInfiniteQuery(
		{
			queryKey: [
				"user-resources",
				scope.key,
				"group-feed",
				groupId,
				filtersKey,
			] as const,
			enabled: scope.status === "ready",
			initialPageParam: "",
			queryFn: async ({ signal, pageParam }) => {
				currentScope(scope);
				return fetchGroupFeed(
					groupId,
					{
						startDate: startDate || undefined,
						endDate: endDate || undefined,
						members: member ? [ownerResource(member)] : undefined,
						directions: direction ? [direction] : undefined,
						limit: 20,
						cursor: pageParam || undefined,
					},
					signal,
				);
			},
			getNextPageParam: (lastPage) =>
				lastPage.page.hasMore ? lastPage.page.nextCursor : undefined,
		},
		serverQueryClient(),
	);

	const pages = feedQuery.data?.pages ?? [];
	const items = pages.flatMap((page) => page.items);
	const totals = pages.at(-1)?.totals ?? null;

	async function onSave(item: FeedItem) {
		const key = `${item.ownerUserId}/${item.transaction.id}`;
		const requestId = mintShareRequestId();
		setSaving(key);
		try {
			await saveSharedCopy(item.ownerUserId, item.transaction.id, requestId);
			setSaved((previous) => ({ ...previous, [key]: true }));
			notifySuccess("groups-notice", "Saved to your transactions.");
		} catch {
			notifyError("groups", "The copy could not be saved.");
		} finally {
			setSaving((current) => (current === key ? null : current));
		}
	}

	return (
		<section aria-label="Shared feed" className="grid gap-4">
			<div>
				<h3 className="m-0 text-base">Shared transactions</h3>
				{totals && (
					<p className="mb-0 text-sm text-muted-foreground" role="status">
						{totals.count} transaction{totals.count === 1 ? "" : "s"} ·{" "}
						{exactMoney(totals.totalAmount)} shared
						{totals.varyingCount > 0 &&
							` · ${totals.varyingCount} calculated amount${totals.varyingCount === 1 ? "" : "s"} not summed`}
						{totals.pendingCount > 0 && ` · ${totals.pendingCount} pending`}
					</p>
				)}
			</div>

			<SharedCardTotals groupId={groupId} />

			<form
				className="grid gap-2 sm:grid-cols-2"
				onSubmit={(event) => event.preventDefault()}
			>
				<Field>
					<FieldLabel htmlFor={fromDateId}>From date</FieldLabel>
					<Input
						id={fromDateId}
						type="date"
						value={startDate}
						onChange={(event) => setStartDate(event.target.value)}
					/>
				</Field>
				<Field>
					<FieldLabel htmlFor={toDateId}>To date</FieldLabel>
					<Input
						id={toDateId}
						type="date"
						value={endDate}
						onChange={(event) => setEndDate(event.target.value)}
					/>
				</Field>
				<Field>
					<FieldLabel htmlFor={memberId}>Member</FieldLabel>
					<Select
						value={member || "all"}
						items={{
							all: "Everyone",
							...Object.fromEntries(
								members.map((entry) => [
									entry.accountId,
									entry.displayName || entry.accountId,
								]),
							),
						}}
						onValueChange={(value) =>
							setMember(value === "all" ? "" : (value ?? ""))
						}
					>
						<SelectTrigger id={memberId}>
							<SelectValue />
						</SelectTrigger>
						<SelectContent>
							<SelectItem value="all">Everyone</SelectItem>
							{members.map((entry) => (
								<SelectItem key={entry.accountId} value={entry.accountId}>
									{entry.displayName || entry.accountId}
								</SelectItem>
							))}
						</SelectContent>
					</Select>
				</Field>
				<Field>
					<FieldLabel htmlFor={movementId}>Movement</FieldLabel>
					<Select
						value={direction || "all"}
						items={{ all: "All movements", ...DIRECTION_LABELS }}
						onValueChange={(value) => {
							const next = value ?? "all";
							setDirection(next === "all" ? "" : (next as FeedDirection));
						}}
					>
						<SelectTrigger id={movementId}>
							<SelectValue />
						</SelectTrigger>
						<SelectContent>
							<SelectItem value="all">All movements</SelectItem>
							{(Object.keys(DIRECTION_LABELS) as FeedDirection[]).map(
								(value) => (
									<SelectItem key={value} value={value}>
										{DIRECTION_LABELS[value]}
									</SelectItem>
								),
							)}
						</SelectContent>
					</Select>
				</Field>
			</form>

			{feedQuery.isError ? (
				<Alert variant="destructive">
					<AlertCircle size={16} aria-hidden="true" />
					<AlertDescription>
						Shared transactions could not be loaded.{" "}
						<Button variant="link" onClick={() => void feedQuery.refetch()}>
							Retry
						</Button>
					</AlertDescription>
				</Alert>
			) : null}

			{!feedQuery.isError && items.length === 0 && !feedQuery.isPending && (
				<Empty>
					<EmptyHeader>
						<EmptyMedia variant="icon">
							<Users aria-hidden="true" />
						</EmptyMedia>
						<EmptyTitle>No shared transactions</EmptyTitle>
						<EmptyDescription>
							Nothing shared in this group matches these filters.
						</EmptyDescription>
					</EmptyHeader>
				</Empty>
			)}

			{items.length > 0 && (
				<TransactionTable caption="Shared transactions, grouped by date">
					{groupConsecutiveBy(items, (item) =>
						isoDateFromEpochSeconds(item.transaction.transactionTime),
					).map((group, index) => (
						<Fragment key={`${group.key}-${index}`}>
							<TransactionGroupHeader>
								<time dateTime={group.key}>{dateLabel(group.key, true)}</time>
							</TransactionGroupHeader>
							{group.items.map((item) => {
								const key = `${item.ownerUserId}/${item.transaction.id}`;
								const literal = literalAmountOf(item.transaction.amount);
								const day = isoDateFromEpochSeconds(
									item.transaction.transactionTime,
								);
								const from = item.transaction.sourceAccountId;
								const to = item.transaction.destinations;
								const tone = from
									? to.length > 0
										? ("transfer" as const)
										: ("outflow" as const)
									: ("inflow" as const);
								const DirectionIcon =
									tone === "transfer"
										? ArrowRightLeft
										: tone === "inflow"
											? ArrowDownLeft
											: ArrowUpRight;
								const isSaved = saved[key] === true;
								const busy = saving === key;
								return (
									<TransactionItemRow
										key={key}
										icon={<DirectionIcon aria-hidden="true" />}
										tone={tone}
										title={item.transaction.name}
										slots={{
											subtitle: (
												<span>
													Shared by {item.sourceDisplayName} ·{" "}
													{audienceLabel(item)}
												</span>
											),
											badges: isSaved ? (
												<Badge variant="secondary">Saved</Badge>
											) : null,
										}}
										amount={
											<>
												{literal === null ? (
													<strong
														className={transactionAmountStyles()}
														title="Shared amount is calculated"
													>
														Varies
													</strong>
												) : (
													<strong
														className={transactionAmountStyles({
															positive: tone === "inflow",
														})}
													>
														{tone === "inflow"
															? `+${exactMoney(literal)}`
															: tone === "outflow"
																? `−${exactMoney(literal)}`
																: exactMoney(literal)}
													</strong>
												)}
												{item.transaction.pending ? (
													<Badge variant="secondary">Pending</Badge>
												) : null}
											</>
										}
										actionLabel={`Save a copy of ${item.transaction.name} on ${dateLabel(day, true)}${item.transaction.pending ? "; pending" : ""}${busy ? "; saving" : ""}`}
										onSelect={() => void onSave(item)}
										selectDisabled={isSaved || busy}
									/>
								);
							})}
						</Fragment>
					))}
				</TransactionTable>
			)}

			{feedQuery.hasNextPage && (
				<div>
					<Button
						variant="secondary"
						size="sm"
						disabled={feedQuery.isFetchingNextPage}
						onClick={() => void feedQuery.fetchNextPage()}
					>
						{feedQuery.isFetchingNextPage
							? "Loading…"
							: "Show more shared transactions"}
					</Button>
				</div>
			)}
		</section>
	);
}
