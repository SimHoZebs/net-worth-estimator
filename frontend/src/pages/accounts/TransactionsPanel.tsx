import { ArrowDownLeft, ArrowRight, ArrowUpRight } from "lucide-react";
import { Fragment, useMemo, useState } from "react";
import { Badge } from "@/components/ui/badge.tsx";
import {
	Empty,
	EmptyHeader,
	EmptyMedia,
	EmptyTitle,
} from "@/components/ui/empty.tsx";
import { TransactionItemRow } from "../../components/activity/TransactionItem.tsx";
import { TransactionDetail } from "../../components/activity/TransactionDetail.tsx";
import {
	TransactionGroupHeader,
	TransactionTable,
} from "../../components/activity/TransactionTable.tsx";
import { scheduleTransaction } from "../../domain/accountActivity.ts";
import { dateLabel, money } from "../../domain/format.ts";
import { groupConsecutiveBy } from "../../domain/transactionGroups.ts";
import { cn } from "@/lib/utils.ts";
import {
	isPendingTransaction,
	type Account,
	type Transaction,
} from "../../domain/model.ts";

export function TransactionsPanel({
	transactions,
	accounts,
	startDate,
	readOnly,
	ruleCadence,
	showHeaders = false,
}: {
	transactions: Transaction[];
	accounts: Account[];
	startDate: string;
	readOnly: boolean;
	/** Display cadence per rule id, read from the rule rows by the caller. */
	ruleCadence?: Map<string, string>;
	showHeaders?: boolean;
}) {
	const cadenceOf = (id: string) => ruleCadence?.get(id) ?? "Recurring";
	const names = new Map(accounts.map((account) => [account.id, account.name]));
	const [selectedId, setSelectedId] = useState<string | null>(null);
	const groups = useMemo(
		() =>
			groupConsecutiveBy(transactions, (transaction) =>
				transaction.kind === "transaction"
					? `date:${transaction.startDate}`
					: `cadence:${cadenceOf(transaction.id)}`,
			),
		// ruleCadence is a caller-owned map; its identity changes only when
		// the rule rows change, matching the previous per-row lookup.
		// eslint-disable-next-line react-hooks/exhaustive-deps
		[transactions, ruleCadence],
	);
	if (!transactions.length)
		return (
			<Empty>
				<EmptyHeader>
					<EmptyMedia variant="icon">
						<ArrowRight aria-hidden="true" />
					</EmptyMedia>
					<EmptyTitle>No matching transactions</EmptyTitle>
				</EmptyHeader>
			</Empty>
		);
	const selected = selectedId
		? (transactions.find((transaction) => transaction.id === selectedId) ??
			null)
		: null;
	const selectedClaimRuleName = selected?.claimScheduleId
		? (transactions.find(
				(transaction) => transaction.id === selected.claimScheduleId,
			)?.name ?? null)
		: null;
	return (
		<>
			<TransactionTable
				caption="Transactions grouped by date, recurring schedules grouped by cadence."
				showHeaders={showHeaders}
			>
				{groups.map((group, index) => {
					const first = group.items[0]!;
					const isDateGroup = first.kind === "transaction";
					return (
						<Fragment key={`${group.key}-${index}`}>
							<TransactionGroupHeader>
								{isDateGroup ? (
									<time dateTime={first.startDate}>
										{dateLabel(first.startDate, true)}
									</time>
								) : (
									cadenceOf(first.id)
								)}
							</TransactionGroupHeader>
							{group.items.map((transaction) => {
								const pending = isPendingTransaction(transaction);
								// Bank lifecycle states are evidence, never exclusions: a
								// settled sync row counts as excluded only when the owner
								// disables it.
								const excluded =
									!transaction.enabled &&
									(transaction.syncOwned !== true ||
										(!pending && transaction.void !== true));
								// External endpoints only restate the direction, so the
								// route names real accounts only. Dates and cadences
								// live in the group headers above the rows.
								const route = [transaction.fromId, transaction.toId]
									.map((id) => (id ? names.get(id) : null))
									.filter((name): name is string => Boolean(name))
									.join(" → ");
								const isTransfer = Boolean(
									transaction.fromId && transaction.toId,
								);
								const tone = isTransfer
									? ("transfer" as const)
									: transaction.fromId
										? ("outflow" as const)
										: ("inflow" as const);
								const DirectionIcon = isTransfer
									? ArrowRight
									: transaction.fromId
										? ArrowUpRight
										: ArrowDownLeft;
								const directionIcon = (
									<DirectionIcon size={16} aria-hidden="true" />
								);
								const dateText =
									transaction.kind === "transaction"
										? dateLabel(transaction.startDate, true)
										: cadenceOf(transaction.id);
								return (
									<TransactionItemRow
										key={transaction.id}
										dimmed={!transaction.enabled && !pending}
										icon={directionIcon}
										businessKey={transaction.recognizedBusinessKey}
										tone={tone}
										title={transaction.name}
										slots={{
											subtitle: route ? <span>{route}</span> : undefined,
											badges: (transaction.void || excluded) && (
												<>
													{transaction.void ? (
														<Badge variant="secondary">Did not post</Badge>
													) : (
														excluded && (
															<Badge variant="warning">
																Excluded from account
															</Badge>
														)
													)}
												</>
											),
										}}
										amount={
											<>
												<TransactionAmount
													transaction={transaction}
													showDirection={Boolean(
														transaction.recognizedBusinessKey,
													)}
												/>
												{pending ? (
													<Badge variant="secondary">Pending</Badge>
												) : null}
											</>
										}
										actionLabel={`View ${transaction.name} on ${dateText}`}
										onSelect={() => setSelectedId(transaction.id)}
									/>
								);
							})}
						</Fragment>
					);
				})}
			</TransactionTable>
			{selected && (
				<TransactionDetail
					transaction={scheduleTransaction({
						transaction: selected,
						accounts,
						startDate,
					})}
					savedTransaction={selected}
					accounts={accounts}
					readOnly={readOnly}
					claimScheduleName={selectedClaimRuleName}
					onClose={() => setSelectedId(null)}
				/>
			)}
		</>
	);
}

function TransactionAmount({
	transaction,
	showDirection,
}: {
	transaction: Transaction;
	showDirection: boolean;
}) {
	const sign = showDirection ? (transaction.fromId ? "−" : "+") : "";
	if (transaction.amountKnown) {
		return (
			<strong className={cn("text-sm font-semibold max-sm:text-xs")}>
				{transaction.amount === 0 ? "" : sign}
				{money(transaction.amount)}
			</strong>
		);
	}
	return (
		<strong
			className={cn("text-sm font-semibold max-sm:text-xs")}
			title="Calculated during projection · varies each occurrence"
		>
			{sign}Varies
		</strong>
	);
}
