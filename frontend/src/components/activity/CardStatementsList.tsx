import { FileText } from "lucide-react";
import { dateLabel, exactMoney } from "@/domain/format.ts";
import { statementStatusLabel } from "@/domain/statementPayment.ts";
import { toDerivedCardStatement } from "@/domain/statementPaymentAdapter.ts";
import { useCardStatements } from "@/state/cardStatements.ts";
import { Badge } from "@/components/ui/badge.tsx";
import { RetryAlert } from "@/components/ui/retry-alert.tsx";
import { cn } from "@/lib/utils.ts";
import { transactionAmountStyles } from "./activityStyles.ts";
import { TransactionItemRow } from "./TransactionItem.tsx";
import { TransactionTable } from "./TransactionTable.tsx";

/**
 * Card statements derived from recorded cycle ends. The list owns its query
 * and maps the API rows into the display model.
 *
 * Ready rows reuse the account activity table and row directly. Statements are
 * derived, read-only records, so the row is rendered statically with no button.
 * Each statement is its own date, so grouping would repeat one header per
 * row; the close date stays in the subtitle instead. The tab already names
 * this panel, so the section keeps only its accessible name and no
 * redundant visible heading.
 */
export function CardStatementsList({ accountId }: { accountId: string }) {
	const query = useCardStatements(accountId);
	const state = query.isError ? "error" : query.isPending ? "pending" : "ready";
	const statements = query.data?.map(toDerivedCardStatement) ?? [];
	return (
		<section aria-label="Card statements" className="grid gap-4">
			{state === "error" ? (
				<RetryAlert
					message="Card statements could not be loaded."
					onRetry={() => void query.refetch()}
				/>
			) : state === "pending" ? (
				<p role="status" className="text-sm text-muted-foreground">
					Loading statements…
				</p>
			) : statements.length === 0 ? (
				<p className="text-sm text-muted-foreground">No recorded statements.</p>
			) : (
				<TransactionTable caption="Statement close dates, balances, and payment status.">
					{statements.map((statement) => {
						const closeLabel = dateLabel(statement.closingDate, true);
						const dueLabel =
							statement.dueDate === null
								? "Due date unknown"
								: `Due ${dateLabel(statement.dueDate, true)}`;
						const billedLabel =
							statement.billedAmount === null
								? "Billed amount unknown"
								: `${exactMoney(statement.billedAmount)} billed`;
						const remainingLabel =
							statement.billedAmount === null || statement.remaining === null
								? "Remaining unknown"
								: `${exactMoney(statement.remaining)} remaining`;
						const subtitleLabel = `${closeLabel} · ${dueLabel} · ${billedLabel}`;
						return (
							<TransactionItemRow
								key={statement.id}
								readOnly
								icon={<FileText aria-hidden="true" />}
								tone="transfer"
								title="Card statement"
								slots={{
									subtitle: <span title={subtitleLabel}>{subtitleLabel}</span>,
									badges: (
										<Badge variant="secondary">
											{statementStatusLabel(statement.status)}
										</Badge>
									),
								}}
								amount={
									<strong
										className={cn(
											transactionAmountStyles(),
											"block max-w-full whitespace-normal text-right",
										)}
									>
										{remainingLabel}
									</strong>
								}
							/>
						);
					})}
				</TransactionTable>
			)}
		</section>
	);
}
