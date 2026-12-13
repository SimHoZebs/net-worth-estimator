import { ArrowDownLeft, ArrowRightLeft, ArrowUpRight } from "lucide-react";
import { Badge } from "@/components/ui/badge.tsx";
import { exactMoney } from "../../domain/format.ts";
import { literalAmountOf } from "../../domain/transactionRows.ts";
import { transactionAmountStyles } from "./activityStyles.ts";
import {
	TransactionItemRow,
	type TransactionItemActionProps,
	type TransactionItemSlots,
} from "./TransactionItem.tsx";

/** The fields both shared-transaction hosts carry for one preview row. */
type SharedTransaction = {
	name: string;
	amount: Parameters<typeof literalAmountOf>[0];
	sourceAccountId: string | null;
	destinations: readonly string[] | null | undefined;
	pending?: boolean;
};

type SharedTransactionRowProps = TransactionItemSlots &
	TransactionItemActionProps & {
		transaction: SharedTransaction;
	};

/**
 * Canonical row for a transaction shared with the viewer. It owns the
 * direction icon and tone, the exact signed amount or Varies for a
 * calculated amount, and the pending marker; hosts own the subtitle,
 * extra badges, and any save action.
 */
export function SharedTransactionRow(props: SharedTransactionRowProps) {
	const { transaction, subtitle, badges, ...action } = props;
	const literal = literalAmountOf(transaction.amount);
	const from = transaction.sourceAccountId;
	const to = transaction.destinations ?? [];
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
	const amount = (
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
			{transaction.pending ? <Badge variant="secondary">Pending</Badge> : null}
		</>
	);
	return (
		<TransactionItemRow
			{...action}
			icon={<DirectionIcon aria-hidden="true" />}
			tone={tone}
			title={transaction.name}
			slots={{ subtitle, badges }}
			amount={amount}
		/>
	);
}
