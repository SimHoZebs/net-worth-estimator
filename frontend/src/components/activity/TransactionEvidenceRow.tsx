import { ArrowDownLeft, ArrowUpRight } from "lucide-react";
import { scheduleTransaction } from "@/domain/accountActivity.ts";
import { dateLabel, exactMoney } from "@/domain/format.ts";
import type { Transaction } from "@/domain/model.ts";
import { transactionAmountStyles } from "./activityStyles.ts";
import { TransactionItemRow } from "./TransactionItem.tsx";

/**
 * Read-only transaction row for evidence lists: pattern payments in
 * PatternReview and matched occurrences in the schedule link view.
 * One row owns the direction icon, business logo, name, date subtitle,
 * and signed amount for both hosts.
 *
 * `date` and `amount` override the saved transaction's own values when
 * the host records different ones. Link assignments name the scheduled
 * occurrence date and the source-fact amount the link will record, so
 * they win over the transaction's start date and saved amount.
 * `inflow` overrides derived direction; when omitted, direction comes
 * from the saved transaction through the domain `scheduleTransaction`
 * rule (a source account means money out). Without a transaction the
 * caller supplies `title` and the row reads as money out.
 */
export function TransactionEvidenceRow({
	transaction,
	title,
	date,
	amount,
	inflow,
}: {
	transaction?: Transaction;
	/** Fallback title when the transaction cannot be resolved. */
	title?: string;
	/** ISO day for the subtitle; defaults to the transaction start date. */
	date?: string;
	/** Amount override; a string is parsed as a decimal dollar value. */
	amount?: number | string;
	inflow?: boolean;
}) {
	const resolvedTitle = title ?? transaction?.name ?? "";
	const resolvedDate = date ?? transaction?.startDate;
	const resolvedInflow =
		inflow ??
		(transaction
			? scheduleTransaction({
					transaction,
					accounts: [],
					startDate: transaction.startDate,
				}).direction === "in"
			: false);
	const DirectionIcon = resolvedInflow ? ArrowDownLeft : ArrowUpRight;
	const amountText =
		typeof amount === "string" ? amount.trim().replace(/[$,]/g, "") : "";
	const parsedAmount =
		typeof amount === "string"
			? amountText
				? Number(amountText)
				: undefined
			: amount;
	const knownAmount =
		parsedAmount !== undefined && Number.isFinite(parsedAmount)
			? parsedAmount
			: transaction?.amountKnown
				? transaction.amount
				: undefined;
	return (
		<TransactionItemRow
			readOnly
			icon={<DirectionIcon aria-hidden="true" />}
			businessKey={transaction?.recognizedBusinessKey}
			tone={resolvedInflow ? "inflow" : "outflow"}
			title={resolvedTitle}
			slots={{
				subtitle: resolvedDate ? dateLabel(resolvedDate, true) : undefined,
			}}
			amount={
				knownAmount === undefined ? (
					<strong
						className={transactionAmountStyles({ positive: resolvedInflow })}
						title="Amount varies"
					>
						{resolvedInflow ? "+" : "−"}Varies
					</strong>
				) : (
					<strong
						className={transactionAmountStyles({ positive: resolvedInflow })}
					>
						{knownAmount === 0
							? exactMoney(0)
							: `${resolvedInflow ? "+" : "−"}${exactMoney(Math.abs(knownAmount))}`}
					</strong>
				)
			}
		/>
	);
}
