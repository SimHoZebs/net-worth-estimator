import { useMemo } from "react";
import { TransactionAnalysisProvider } from "../../../components/analysis/TransactionAnalysis.tsx";
import { TransactionDetail } from "../../../components/activity/TransactionDetail.tsx";
import { TransactionSortButton } from "../../../components/activity/TransactionSortButton.tsx";
import { useTransactionSelection } from "../../../components/activity/useTransactionSelection.ts";
import { useTransferPeers } from "../../../components/activity/useTransferPeers.ts";
import type { SafeSpendingBill } from "@/api/generated/model/safeSpendingBill.ts";
import type { SafeSpendingStatement } from "@/api/generated/model/safeSpendingStatement.ts";
import type { SafeSpendingSummary } from "@/api/generated/model/safeSpendingSummary.ts";
import { isoDateFromEpochSeconds, monthDay } from "../../../domain/format.ts";
import type { Account, Transaction } from "../../../domain/model.ts";
import type { TransactionOrder } from "../../../domain/transactionSort.ts";
import { amountText } from "./amountText.ts";
import { type SafeSpendingActivity } from "./safeSpendingActivity.ts";
import { ObligationRows } from "./ObligationRows.tsx";
import {
	SAFE_SPENDING_LABELS as labels,
	safeSpendingReasonText,
} from "./safeSpendingLabels.ts";
import type { ObligationRow } from "./safeSpendingDetailModel.ts";
import {
	SafeSpendingSectionHeader,
	TransactionSectionView,
} from "./TransactionSectionView.tsx";

function billDetail(status: string): string {
	switch (status) {
		case "pending":
			return "Pending · Estimated";
		case "unknown":
			return "Payment unverified";
		case "paid":
			return "Paid";
		default:
			return "Still to pay · Estimated";
	}
}

function billRow(bill: SafeSpendingBill): ObligationRow {
	return {
		id: bill.id,
		name: bill.name,
		date: bill.actualDate || bill.date,
		amount: bill.amount,
		detail: billDetail(bill.status),
	};
}

function statementRow(statement: SafeSpendingStatement): ObligationRow {
	return {
		id: `${statement.accountId}-${statement.closingDate}`,
		name: statement.name,
		date: statement.closingDate,
		amount: statement.amount,
		detail:
			statement.kind === "closed" ? "Closed statement" : "Estimated payoff",
	};
}

/** Read-only evidence behind the card: observed cash, obligations, statements
 * and the recorded activity that supports them. No derived allowance lives
 * here; a field the server leaves unknown reads as unknown. */
export function SafeSpendingEvidencePanel({
	activity,
	summary,
	accounts,
	transactions,
	readOnly,
	transactionOrder,
	onTransactionOrderChange,
}: {
	activity: SafeSpendingActivity;
	summary: SafeSpendingSummary;
	accounts: Account[];
	transactions: Transaction[];
	readOnly: boolean;
	transactionOrder: TransactionOrder;
	onTransactionOrderChange: (order: TransactionOrder) => void;
}) {
	const savedById = useMemo(
		() => new Map(transactions.map((saved) => [saved.id, saved])),
		[transactions],
	);
	const transferState = useTransferPeers(transactions, accounts);
	const visible = [...activity.spending, ...activity.cashPayments];
	const { selected, inspect, close } = useTransactionSelection(
		visible,
		savedById,
	);
	const bills = (summary.bills ?? []).map(billRow);
	const statements = (summary.statements ?? []).map(statementRow);
	const reasons = summary.reasons ?? [];

	return (
		<TransactionAnalysisProvider
			transactionIds={visible.map((row) => row.transactionId)}
		>
			<div className="grid content-start gap-4">
				<section aria-label={labels.cashAccounts} className="grid gap-2">
					<h3 className="m-0 text-sm font-semibold">{labels.cashAccounts}</h3>
					{(summary.baselines ?? []).length ? (
						<ul className="m-0 list-none divide-y divide-border p-0">
							{(summary.baselines ?? []).map((baseline) => {
								const observed = baseline.observedAt
									? isoDateFromEpochSeconds(baseline.observedAt)
									: "";
								const observedLabel = observed ? monthDay(observed) : "";
								const value =
									baseline.basis === "available"
										? baseline.availableBalance
										: baseline.postedBalance;
								return (
									<li
										key={baseline.accountId}
										className="flex items-start justify-between gap-3 py-2 text-sm first:pt-0 last:pb-0"
									>
										<div className="grid min-w-0 gap-1">
											<span>{baseline.accountName}</span>
											<p className="m-0 text-xs text-muted-foreground">
												{baseline.basis || "basis missing"}
												{observedLabel && ` · ${observedLabel}`}
											</p>
										</div>
										<span className="shrink-0 tabular-nums">
											{amountText(value)}
										</span>
									</li>
								);
							})}
						</ul>
					) : (
						<p className="m-0 text-xs text-muted-foreground">
							{labels.noCashEvidence}
						</p>
					)}
				</section>
				<section
					aria-label={labels.billsAndPayments}
					className="grid gap-2 border-t border-border pt-3"
				>
					<h3 className="m-0 text-sm font-semibold">
						{labels.billsAndPayments}
					</h3>
					<details className="text-sm">
						<summary className="cursor-pointer py-1.5 font-medium">
							Payment details
						</summary>
						{bills.length ? (
							<ObligationRows label="Bills" rows={bills} />
						) : (
							<p className="m-0 text-xs text-muted-foreground">
								No bill details
							</p>
						)}
					</details>
				</section>
				<section
					aria-label={labels.cardStatements}
					className="grid gap-2 border-t border-border pt-3"
				>
					<h3 className="m-0 text-sm font-semibold">{labels.cardStatements}</h3>
					{statements.length ? (
						<ObligationRows label={labels.cardStatements} rows={statements} />
					) : (
						<p className="m-0 text-xs text-muted-foreground">
							No statement details
						</p>
					)}
				</section>
				{reasons.length > 0 && (
					<ul
						aria-label="Evidence limitations"
						className="m-0 list-disc space-y-1 ps-5 text-xs text-muted-foreground"
					>
						{reasons.map((reason) => (
							<li key={reason}>{safeSpendingReasonText(reason)}</li>
						))}
					</ul>
				)}
				<div className="grid gap-1">
					<div className="flex items-center justify-between gap-3">
						<span className="text-sm text-muted-foreground">Spent</span>
						<strong className="m-0 text-base font-bold tabular-nums text-foreground [overflow-wrap:anywhere]">
							{amountText(activity.summary.total)}
						</strong>
					</div>
					{activity.summary.byCard.map((card) => (
						<div
							key={card.id}
							className="flex items-center justify-between gap-3 text-sm"
						>
							<span className="text-muted-foreground">{card.name}</span>
							<span className="font-semibold text-foreground">
								{amountText(card.amount)}
							</span>
						</div>
					))}
				</div>
				<SafeSpendingSectionHeader
					title="Spending"
					action={
						<TransactionSortButton
							order={transactionOrder}
							onChange={onTransactionOrderChange}
						/>
					}
				/>
				<TransactionSectionView
					transactions={activity.spending}
					caption="Spending"
					emptyMessage="No recorded spending yet."
					savedTransactions={savedById}
					transferState={transferState}
					onInspect={inspect}
					order={transactionOrder}
				/>
				{activity.cashPayments.length > 0 && (
					<>
						<SafeSpendingSectionHeader
							title="Cash payments"
							subtitle={`Recorded through ${monthDay(summary.cashAsOf)}`}
							total={activity.cashPaymentsTotal}
						/>
						<TransactionSectionView
							transactions={activity.cashPayments}
							caption="Cash payments"
							emptyMessage="No recorded cash payments in this period."
							savedTransactions={savedById}
							transferState={transferState}
							onInspect={inspect}
							order={transactionOrder}
						/>
					</>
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
