import { ArrowRightLeft, ListFilter, Plus } from "lucide-react";
import { Fragment, useId, useMemo, useState } from "react";
import {
	type AccountTransaction,
	type ActivityFilters,
	defaultAccountViewFilters,
	filterTransactions,
} from "../../domain/accountActivity.ts";
import type { Account, Transaction } from "../../domain/model.ts";
import type { EditorTarget } from "../../domain/accountEdits.ts";
import { useTransactionSelection } from "./useTransactionSelection.ts";
import {
	Empty,
	EmptyContent,
	EmptyHeader,
	EmptyMedia,
	EmptyTitle,
} from "@/components/ui/empty.tsx";
import { TransactionDetail } from "./TransactionDetail.tsx";
import { TransactionFilters } from "./TransactionFilters.tsx";
import { TransactionRow } from "./TransactionRow.tsx";
import {
	TransactionGroupHeader,
	TransactionTable,
} from "./TransactionTable.tsx";
import { groupConsecutiveBy } from "../../domain/transactionGroups.ts";
import { dateLabel } from "../../domain/format.ts";
import { TablePagination } from "../TablePagination.tsx";
import { Button } from "@/components/ui/button.tsx";
import { TransactionAnalysisProvider } from "../analysis/TransactionAnalysis.tsx";
import {
	transactionTransferState,
	useTransferPeers,
} from "./useTransferPeers.ts";

const PAGE_SIZE = 10;
export function Transactions({
	occurrences,
	rows,
	accounts,
	startDate,
	readOnly,
	showHeaders = false,
	onEdit,
	onSourceChange,
	canRequestProjection = false,
	projected,
}: {
	/** Projected/recorded occurrences for the current view. */
	occurrences: AccountTransaction[];
	/** All saved transaction rows (detail mapping, claim names). */
	rows: Transaction[];
	accounts: Account[];
	startDate: string;
	readOnly: boolean;
	showHeaders?: boolean;
	onEdit: (target: EditorTarget) => void;
	/** Notifies the dialog when the viewer asks for projected activity. */
	onSourceChange?: (source: ActivityFilters["source"]) => void;
	/**
	 * Saved rules can project for this account even with zero recorded
	 * facts. Keeps the source select available so projected activity
	 * stays requestable; truly empty accounts keep the add-only state.
	 */
	canRequestProjection?: boolean;
	/** Projection state scoped to projected activity only. */
	projected?: {
		loading: boolean;
		error: string | null;
		requested: boolean;
		retry: () => void;
	};
}) {
	const [filters, setFilters] = useState<ActivityFilters>(
		defaultAccountViewFilters,
	);
	const [page, setPage] = useState(0);
	const id = useId();
	const filtered = useMemo(
		() => filterTransactions({ transactions: occurrences, filters, startDate }),
		[occurrences, filters, startDate],
	);
	const pageCount = Math.max(1, Math.ceil(filtered.length / PAGE_SIZE));
	const currentPage = Math.min(page, pageCount - 1);
	const pageRows = filtered.slice(
		currentPage * PAGE_SIZE,
		(currentPage + 1) * PAGE_SIZE,
	);
	const savedState = useMemo(
		() => new Map(rows.map((transaction) => [transaction.id, transaction])),
		[rows],
	);
	// Rows arrive sorted, so consecutive dates form each visible section.
	// Grouping here (after paging) keeps headers aligned with the rows on
	// the current page; a date split across pages repeats its header.
	const groupedPageRows = useMemo(
		() => groupConsecutiveBy(pageRows, (transaction) => transaction.date),
		[pageRows],
	);
	// One cached link query for the list; each row receives its
	// resolved peer, link membership, and load state explicitly.
	const transferState = useTransferPeers(rows, accounts);
	const { selected, inspect, close } = useTransactionSelection(
		occurrences,
		savedState,
	);
	const update = (change: Partial<ActivityFilters>) => {
		setFilters((previous) => ({ ...previous, ...change }));
		setPage(0);
		if (change.source !== undefined) onSourceChange?.(change.source);
	};
	const resetFilters = () => update(defaultAccountViewFilters);
	const showsProjected = filters.source !== "historical";
	if (!occurrences.length && !canRequestProjection)
		return (
			<Empty>
				<EmptyHeader>
					<EmptyMedia variant="icon">
						<ArrowRightLeft aria-hidden="true" />
					</EmptyMedia>
					<EmptyTitle>No transactions for this account yet</EmptyTitle>
				</EmptyHeader>
				<EmptyContent>
					<Button
						type="button"
						onClick={() => onEdit({ kind: "transaction", item: null })}
					>
						Add transaction
					</Button>
				</EmptyContent>
			</Empty>
		);
	return (
		<>
			<TransactionFilters
				filters={filters}
				recordedCount={
					occurrences.filter(
						(transaction) => transaction.source === "historical",
					).length
				}
				totalCount={occurrences.length}
				onChange={update}
				action={
					!readOnly && occurrences.length > 0 ? (
						<Button
							type="button"
							variant="default"
							size="sm"
							onClick={() => onEdit({ kind: "transaction", item: null })}
						>
							<Plus size={16} />
							Add transaction
						</Button>
					) : undefined
				}
			/>
			{showsProjected && (
				<div>
					{projected?.loading ? (
						<p role="status">Loading projected activity…</p>
					) : null}
					{projected?.error ? (
						<p role="alert">
							{projected.error}{" "}
							<Button
								type="button"
								variant="link"
								size="sm"
								onClick={projected.retry}
							>
								Retry projection
							</Button>
						</p>
					) : null}
				</div>
			)}
			{filtered.length ? (
				<>
					<TransactionAnalysisProvider
						transactionIds={pageRows.map(
							(transaction) => transaction.transactionId,
						)}
					>
						<TransactionTable
							caption="Transactions involving this account, grouped by date."
							showHeaders={showHeaders}
							scrollId={`${id}-table`}
						>
							{groupedPageRows.map((group, index) => (
								<Fragment key={`${group.key}-${index}`}>
									<TransactionGroupHeader>
										<time dateTime={group.key}>
											{dateLabel(group.key, true)}
										</time>
									</TransactionGroupHeader>
									{group.items.map((transaction) => (
										<TransactionRow
											key={transaction.id}
											transaction={transaction}
											savedTransaction={
												savedState.get(transaction.transactionId) ?? null
											}
											transfer={transactionTransferState(
												transferState,
												transaction.transactionId,
											)}
											onEdit={() => {
												const savedTransaction = savedState.get(
													transaction.transactionId,
												);
												if (savedTransaction) inspect(transaction);
											}}
										/>
									))}
								</Fragment>
							))}
						</TransactionTable>
					</TransactionAnalysisProvider>
					<TablePagination
						page={currentPage}
						pageCount={pageCount}
						total={filtered.length}
						pageSize={PAGE_SIZE}
						onPage={setPage}
					/>
					{selected && (
						<TransactionDetail
							transaction={selected.transaction}
							savedTransaction={selected.savedTransaction}
							accounts={accounts}
							readOnly={readOnly}
							claimScheduleName={
								selected.savedTransaction.claimScheduleId
									? (rows.find(
											(item) =>
												item.id === selected.savedTransaction.claimScheduleId,
										)?.name ?? null)
									: null
							}
							onClose={close}
						/>
					)}
				</>
			) : !occurrences.length ? (
				<Empty>
					<EmptyHeader>
						<EmptyMedia variant="icon">
							<ArrowRightLeft aria-hidden="true" />
						</EmptyMedia>
						<EmptyTitle>No transactions for this account yet</EmptyTitle>
					</EmptyHeader>
					<EmptyContent>
						<Button
							type="button"
							onClick={() => onEdit({ kind: "transaction", item: null })}
						>
							Add transaction
						</Button>
					</EmptyContent>
				</Empty>
			) : (
				<Empty>
					<EmptyHeader>
						<EmptyMedia variant="icon">
							<ListFilter aria-hidden="true" />
						</EmptyMedia>
						<EmptyTitle>No matching transactions</EmptyTitle>
					</EmptyHeader>
					<EmptyContent>
						<Button type="button" onClick={resetFilters}>
							Clear transaction filters
						</Button>
					</EmptyContent>
				</Empty>
			)}
		</>
	);
}
