import {
	ArrowDownLeft,
	ArrowRightLeft,
	ArrowUpRight,
	ReceiptText,
	TriangleAlert,
} from "lucide-react";
import type { AccountTransaction } from "../../domain/accountActivity.ts";
import {
	excludedBadgeLabel,
	externalCounterpartyName,
} from "../../domain/accountActivity.ts";
import { dateLabel, money } from "../../domain/format.ts";
import type { Transaction } from "../../domain/model.ts";
import { Badge } from "@/components/ui/badge.tsx";
import { Button } from "@/components/ui/button.tsx";
import { TransactionItemRow } from "./TransactionItem.tsx";
import { useTransactionBNPL } from "../analysis/TransactionAnalysis.tsx";
import type { TransactionTransferState } from "./useTransferPeers.ts";
import { findingLabel } from "../../domain/analysisFindings.ts";
import { transactionAmountStyles } from "./activityStyles.ts";
import { cn } from "@/lib/utils.ts";

export function TransactionRow({
	transaction,
	savedTransaction,
	onEdit,
	shortfallLabel,
	divider,
	shortfall,
	onRemove,
	removing,
	transfer,
}: {
	transaction: AccountTransaction;
	savedTransaction: Transaction | null;
	onEdit: (savedTransaction: Transaction) => void;
	shortfallLabel?: string;
	divider?: { tone: "warning" | "danger"; label?: string };
	shortfall?: boolean;
	/** Direct removal that keeps the row click-through intact. */
	onRemove?: () => void;
	removing?: boolean;
	/** Transfer display state resolved once by the owning list. */
	transfer: TransactionTransferState;
}) {
	const linkedName = transfer.loaded
		? (transfer.peer?.accountName ?? transfer.peer?.peerName ?? null)
		: null;
	const isTransfer =
		Boolean(transfer.loaded && (transfer.peer || transfer.linked)) ||
		transaction.flow === "transfer";
	const DirectionIcon = isTransfer
		? ArrowRightLeft
		: transaction.direction === "in"
			? ArrowDownLeft
			: ArrowUpRight;
	const directionIcon = <DirectionIcon aria-hidden="true" />;
	const tone = isTransfer
		? ("transfer" as const)
		: transaction.direction === "in"
			? ("inflow" as const)
			: ("outflow" as const);
	const action = "View";
	// Counterparties that only restate the direction ("External
	// income/spending" just means in/out) carry no information the icon
	// does not already show. Real accounts still show.
	const counterparty =
		transaction.counterparty === externalCounterpartyName("in") ||
		transaction.counterparty === externalCounterpartyName("out")
			? null
			: transaction.counterparty;
	// A confirmed transfer link names the linked account even though the
	// counterparty itself is external and normally hidden.
	const labelCounterparty = linkedName ?? counterparty;
	const receipts = savedTransaction?.receiptIds ?? [];
	const finding = useTransactionBNPL(savedTransaction?.id ?? "");
	const analysisBadge =
		finding &&
		savedTransaction?.kind === "transaction" &&
		!transaction.pending &&
		!transaction.void ? (
			<Badge variant="secondary">{findingLabel(finding)}</Badge>
		) : null;
	// Only the spending review drill sets allocatedAmount, for a
	// transaction a confirmed receipt splits across categories. Both
	// numbers carry the spending sign, as the category row does:
	// spending reads unsigned, a refund reads negative throughout.
	const signedMoney = (value: number) =>
		value < 0 ? `−${money(-value)}` : money(value);
	const partialAmount =
		typeof transaction.allocatedAmount === "number"
			? `${signedMoney(transaction.allocatedAmount)} of ${signedMoney(
					transaction.spendingAmount ??
						(transaction.allocatedAmount < 0
							? -transaction.amount
							: transaction.amount),
				)}`
			: null;
	const receiptBadge =
		savedTransaction && receipts.length > 0 ? (
			<Badge variant="secondary">
				<ReceiptText size={10} aria-hidden="true" />
				{receipts.length}
				<span className="sr-only">
					{receipts.length === 1 ? "1 receipt" : `${receipts.length} receipts`}
				</span>
			</Badge>
		) : null;
	const excludedLabel =
		transaction.excludedLabel ??
		(savedTransaction ? excludedBadgeLabel(savedTransaction) : null) ??
		"Excluded from account";
	return (
		<TransactionItemRow
			icon={directionIcon}
			businessKey={savedTransaction?.recognizedBusinessKey}
			tone={tone}
			title={transaction.name}
			divider={divider}
			shortfall={transaction.shortfall > 0.01 && shortfall}
			slots={{
				subtitle: labelCounterparty && (
					<span>
						{transaction.direction === "in" ? "From" : "To"} {labelCounterparty}
					</span>
				),
				badges: (transaction.void ||
					transaction.excluded ||
					transaction.shortfall > 0.01 ||
					receiptBadge ||
					analysisBadge) && (
					<>
						{analysisBadge}
						{receiptBadge}{" "}
						{transaction.void ? (
							<Badge variant="secondary">
								Did not post
								<span className="sr-only">bank hold that did not post</span>
							</Badge>
						) : (
							transaction.excluded && (
								<Badge variant="warning">{excludedLabel}</Badge>
							)
						)}
						{transaction.shortfall > 0.01 && (
							<Badge variant="warning">
								<TriangleAlert size={10} />
								{shortfallLabel ?? "Shortfall"}
							</Badge>
						)}
					</>
				),
			}}
			amount={
				<>
					<strong
						className={cn(
							transactionAmountStyles({
								positive: transaction.direction === "in",
							}),
							transaction.shortfall > 0.01 && shortfall && "text-warning-text",
						)}
					>
						{partialAmount ??
							(transaction.amount === 0
								? money(0)
								: `${transaction.direction === "in" ? "+" : "−"}${money(transaction.amount)}`)}
					</strong>
					{transaction.pending ? (
						<Badge variant="secondary">Pending</Badge>
					) : null}
					{transaction.shortfall > 0.01 && (
						<small className="block text-xs text-warning-text">
							{money(transaction.requested)} planned
						</small>
					)}
					{onRemove && (
						<Button
							type="button"
							variant="link"
							className="text-destructive"
							disabled={removing}
							onClick={(event) => {
								event.stopPropagation();
								onRemove();
							}}
							aria-label={`Remove ${transaction.name} from history`}
						>
							{removing ? "Removing…" : "Remove"}
						</Button>
					)}
				</>
			}
			actionLabel={`${action} ${transaction.name} on ${dateLabel(transaction.date, true)}${labelCounterparty ? `; ${transaction.direction === "in" ? "money in from" : "money out to"} ${labelCounterparty}` : ""}${transaction.shortfall > 0.01 ? "; shortfall" : ""}${divider?.label ? `; ${divider.label}` : ""}${transaction.void ? "; did not post" : transaction.pending ? "; pending" : transaction.excluded ? `; ${excludedLabel.toLowerCase()}` : ""}${analysisBadge && finding ? `; ${findingLabel(finding)}` : ""}${partialAmount ? `; ${partialAmount} in this category` : ""}`}
			onSelect={() => {
				if (savedTransaction) onEdit(savedTransaction);
			}}
			selectDisabled={!savedTransaction}
		/>
	);
}
