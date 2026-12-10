import { ChevronDown, ChevronRight, Store, Tag } from "lucide-react";
import { useId, useState } from "react";
import type { SpendingReview } from "@/api/generated/model/spendingReview.ts";
import { TransactionAnalysisProvider } from "../../../components/analysis/TransactionAnalysis.tsx";
import { TransactionDetail } from "../../../components/activity/TransactionDetail.tsx";
import { categoryIcon } from "../../../components/categories/CategoryPicker.tsx";
import { useTransactionSelection } from "../../../components/activity/useTransactionSelection.ts";
import { useTransferPeers } from "../../../components/activity/useTransferPeers.ts";
import { dateLabel, exactMoney } from "../../../domain/format.ts";
import type { Account, Transaction } from "../../../domain/model.ts";
import type { TransactionOrder } from "../../../domain/transactionSort.ts";
import { amountText } from "./amountText.ts";
import { SAFE_SPENDING_LABELS as labels } from "./safeSpendingLabels.ts";
import {
	drillDownRows,
	reviewTransactionsById,
} from "./safeSpendingActivity.ts";
import {
	buildSpendingSections,
	uncategorizedDisplayRow,
	type SpendingDisplayRow,
} from "./spendingReviewModel.ts";
import { TransactionSectionView } from "./TransactionSectionView.tsx";

function countAverageText(count: number, average: number | null): string {
	if (average === null) return `${count} × ${labels.unavailable} avg`;
	return `${count} × ${exactMoney(average)} avg`;
}

function typicalText(typical: number | null): string | null {
	return typical === null ? null : `usually ${amountText(typical)}`;
}

function secondaryText(row: {
	count: number;
	average: number | null;
	total?: number | null;
	typical: number | null;
}): string {
	const typical = typicalText(row.typical);
	const average =
		row.average !== null
			? countAverageText(row.count, row.average)
			: row.total === null
				? `${row.count} × ${labels.unavailable} avg`
				: `${row.count} ${row.count === 1 ? "transaction" : "transactions"}`;
	return typical ? `${average} · ${typical}` : average;
}

function renderRowIcon(row: SpendingDisplayRow, iconKey: string) {
	const Icon = row.categoryKey
		? categoryIcon(row.categoryKey)
		: iconKey === "merchant"
			? Store
			: iconKey === "uncategorized"
				? Tag
				: categoryIcon(iconKey);
	return (
		<Icon
			size={16}
			aria-hidden="true"
			className="shrink-0 text-muted-foreground"
		/>
	);
}

function SpendingRow({
	row,
	iconKey,
	expanded,
	onToggle,
	children,
}: {
	row: SpendingDisplayRow;
	iconKey: string;
	expanded: boolean;
	onToggle: () => void;
	children?: React.ReactNode;
}) {
	const panelId = useId();
	const Chevron = expanded ? ChevronDown : ChevronRight;
	return (
		<li>
			<button
				type="button"
				aria-expanded={expanded}
				aria-controls={panelId}
				onClick={onToggle}
				className="flex w-full min-w-0 items-center gap-3 rounded-md px-2 py-2 text-left hover:bg-muted/60 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring"
			>
				{renderRowIcon(row, iconKey)}
				<span className="flex min-w-0 flex-1 flex-col gap-0.5">
					<span className="truncate text-sm font-semibold text-foreground">
						{row.label}
					</span>
					<span className="text-xs text-muted-foreground">
						{secondaryText(row)}
					</span>
				</span>
				<strong className="shrink-0 text-sm font-bold tabular-nums text-foreground">
					{amountText(row.total)}
				</strong>
				<Chevron
					size={14}
					aria-hidden="true"
					className="shrink-0 text-muted-foreground"
				/>
			</button>
			{expanded && (
				<div
					id={panelId}
					role="region"
					aria-label={`${row.label} transactions`}
				>
					{children}
				</div>
			)}
		</li>
	);
}

export function SafeSpendingSpendingPanel({
	review,
	accounts,
	transactions,
	readOnly,
	transactionOrder,
}: {
	review: SpendingReview;
	accounts: Account[];
	transactions: Transaction[];
	readOnly: boolean;
	transactionOrder: TransactionOrder;
}) {
	const [expandedKey, setExpandedKey] = useState<string | null>(null);
	const savedById = new Map(transactions.map((saved) => [saved.id, saved]));
	const byId = reviewTransactionsById({
		review,
		savedTransactions: transactions,
		accounts,
	});
	const allRows = [...byId.values()];
	const transferState = useTransferPeers(transactions, accounts);
	const { selected, inspect, close } = useTransactionSelection(
		allRows,
		savedById,
	);
	const sections = buildSpendingSections(review);
	const uncategorized = uncategorizedDisplayRow(review);
	const merchants = (review.merchants ?? []).slice(0, 5);
	const recurring = review.recurring ?? [];

	const drill = (row: SpendingDisplayRow, caption: string) => (
		<TransactionSectionView
			transactions={drillDownRows({
				transactionIds: row.transactionIds,
				byId,
				order: transactionOrder,
			}).map((transaction) => {
				const allocatedAmount = row.allocations.get(transaction.transactionId);
				return allocatedAmount === undefined
					? transaction
					: { ...transaction, allocatedAmount };
			})}
			caption={caption}
			emptyMessage="No transactions to show."
			savedTransactions={savedById}
			transferState={transferState}
			onInspect={inspect}
			order={transactionOrder}
		/>
	);

	const toggle = (key: string) =>
		setExpandedKey((current) => (current === key ? null : key));

	return (
		<TransactionAnalysisProvider
			transactionIds={allRows.map((row) => row.transactionId)}
		>
			<div className="grid content-start gap-6">
				<div className="grid gap-1">
					<div className="flex items-center justify-between gap-3">
						<span className="text-sm text-muted-foreground">Spent</span>
						<strong className="m-0 text-base font-bold tabular-nums text-foreground [overflow-wrap:anywhere]">
							{amountText(review.total)}
						</strong>
					</div>
					<p className="m-0 text-xs text-muted-foreground">
						{dateLabel(review.periodStart, true)} –{" "}
						{dateLabel(review.through, true)}
					</p>
				</div>

				{review.count <= 0 && sections.length === 0 && !uncategorized && (
					<p className="m-0 text-sm text-muted-foreground">
						No spending recorded in this period.
					</p>
				)}

				{sections.map((section) => (
					<section
						key={section.group}
						aria-label={section.label}
						className="grid gap-1"
					>
						<div className="flex items-center justify-between gap-3 px-2">
							<div className="flex min-w-0 flex-col gap-0.5">
								<h3 className="m-0 text-xs font-semibold text-foreground">
									{section.label}
								</h3>
								<p className="m-0 text-xs text-muted-foreground">
									{secondaryText(section)}
								</p>
							</div>
							<strong className="shrink-0 text-sm font-bold tabular-nums text-foreground">
								{amountText(section.total)}
							</strong>
						</div>
						<ul className="m-0 grid list-none gap-0.5 p-0">
							{section.categories.map((row) => (
								<SpendingRow
									key={row.key}
									row={row}
									iconKey={section.group}
									expanded={expandedKey === row.key}
									onToggle={() => toggle(row.key)}
								>
									{drill(row, `${row.label} transactions`)}
								</SpendingRow>
							))}
							{section.needsCategory && (
								<SpendingRow
									row={section.needsCategory}
									iconKey={section.group}
									expanded={expandedKey === section.needsCategory.key}
									onToggle={() => toggle(section.needsCategory!.key)}
								>
									{drill(
										section.needsCategory,
										`${section.label} · Needs a category transactions`,
									)}
								</SpendingRow>
							)}
						</ul>
					</section>
				))}

				{uncategorized && (
					<section aria-label="Uncategorized" className="grid gap-1">
						<div className="flex items-center justify-between gap-3 px-2">
							<div className="flex min-w-0 flex-col gap-0.5">
								<h3 className="m-0 text-xs font-semibold text-foreground">
									Uncategorized
								</h3>
								<p className="m-0 text-xs text-muted-foreground">
									{secondaryText(uncategorized)}
								</p>
							</div>
							<strong className="shrink-0 text-sm font-bold tabular-nums text-foreground">
								{amountText(uncategorized.total)}
							</strong>
						</div>
						<ul className="m-0 grid list-none gap-0.5 p-0">
							<SpendingRow
								row={uncategorized}
								iconKey="uncategorized"
								expanded={expandedKey === uncategorized.key}
								onToggle={() => toggle(uncategorized.key)}
							>
								{drill(uncategorized, "Uncategorized transactions")}
							</SpendingRow>
						</ul>
					</section>
				)}

				{merchants.length > 0 && (
					<section aria-label="Top merchants" className="grid gap-1">
						<h3 className="m-0 px-2 text-xs font-semibold text-foreground">
							Top merchants
						</h3>
						<ul className="m-0 grid list-none gap-0.5 p-0">
							{merchants.map((merchant) => {
								const key = `merchant:${merchant.merchantKey}`;
								const row: SpendingDisplayRow = {
									key,
									label: merchant.name,
									categoryKey: null,
									total: merchant.total,
									count: merchant.count,
									average: null,
									typical: null,
									transactionIds: merchant.transactionIds ?? [],
									allocations: new Map(),
								};
								return (
									<SpendingRow
										key={key}
										row={row}
										iconKey="merchant"
										expanded={expandedKey === key}
										onToggle={() => toggle(key)}
									>
										{drill(row, `${merchant.name} transactions`)}
									</SpendingRow>
								);
							})}
						</ul>
					</section>
				)}

				{recurring.length > 0 && (
					<section aria-label="Recurring charges" className="grid gap-1">
						<h3 className="m-0 px-2 text-xs font-semibold text-foreground">
							Recurring charges
						</h3>
						<ul className="m-0 grid list-none gap-0.5 p-0">
							{recurring.map((charge) => {
								const accountRow = byId.get(charge.transactionId);
								return (
									<li key={`${charge.scheduleId}:${charge.transactionId}`}>
										<button
											type="button"
											aria-label={`View ${charge.name} on ${dateLabel(charge.date, true)}`}
											disabled={!accountRow}
											onClick={() => accountRow && inspect(accountRow)}
											className="flex w-full min-w-0 items-center gap-3 rounded-md px-2 py-2 text-left hover:bg-muted/60 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring disabled:opacity-60"
										>
											<span className="flex min-w-0 flex-1 flex-col gap-0.5">
												<span className="truncate text-sm font-semibold text-foreground">
													{charge.name}
												</span>
												<span className="text-xs text-muted-foreground">
													{charge.scheduleName} · {dateLabel(charge.date, true)}
												</span>
											</span>
											<strong className="shrink-0 text-sm font-bold tabular-nums text-foreground">
												{amountText(charge.spendingAmount)}
											</strong>
										</button>
									</li>
								);
							})}
						</ul>
					</section>
				)}

				{selected && (
					<TransactionDetail
						transaction={selected.transaction}
						savedTransaction={selected.savedTransaction}
						accounts={accounts}
						readOnly={readOnly}
						claimScheduleName={
							selected.savedTransaction.claimScheduleId
								? (transactions.find(
										(item) =>
											item.id === selected.savedTransaction.claimScheduleId,
									)?.name ?? null)
								: null
						}
						onClose={close}
					/>
				)}
			</div>
		</TransactionAnalysisProvider>
	);
}
