import { useId } from "react";
import type { SafeSpendingBill } from "@/api/generated/model/safeSpendingBill.ts";
import { BudgetAmount, budgetDate } from "./budgetDisplay.tsx";
import { SAFE_SPENDING_LABELS as labels } from "./safeSpendingLabels.ts";

/** Bills paid group: money already left cash (paid) or is held (pending). */
function isPaid(bill: SafeSpendingBill): boolean {
	return bill.status === "paid" || bill.status === "pending";
}

function BillGroup({
	label,
	bills,
}: {
	label: string;
	bills: readonly SafeSpendingBill[];
}) {
	const headingId = useId();
	if (bills.length === 0) return null;
	return (
		<div className="grid gap-1">
			<h4 id={headingId} className="m-0 text-xs font-medium">
				{label}
			</h4>
			<ul
				aria-labelledby={headingId}
				className="m-0 grid list-none gap-0.5 p-0"
			>
				{bills.map((bill) => (
					<li
						key={bill.id}
						data-testid={`paycheck-bill-${bill.id}`}
						className="flex flex-wrap items-baseline justify-between gap-x-3 text-sm"
					>
						<span className="min-w-0 flex-1 [overflow-wrap:anywhere]">
							<time
								dateTime={bill.date}
								className="mr-2 text-xs text-muted-foreground tabular-nums"
							>
								{budgetDate(bill.date) ?? bill.date}
							</time>
							{bill.name}
							{bill.status === "pending" && (
								<span className="ml-2 text-xs text-muted-foreground">
									{labels.billPending}
								</span>
							)}
						</span>
						<BudgetAmount value={bill.amount} className="text-xs" />
					</li>
				))}
			</ul>
		</div>
	);
}

/**
 * Per-paycheck bill list: the in-period direct bills behind Bills paid and
 * Bills scheduled. One list per group labelled by its heading; Bills
 * scheduled (status unpaid or unknown) first, then Bills paid (status paid
 * or pending). Renders nothing when the paycheck has no bills.
 */
export function PaycheckBills({
	bills,
	visibleBefore,
}: {
	bills: readonly SafeSpendingBill[];
	/**
	 * Hide bill rows dated on or after this UTC YYYY-MM-DD date. Default
	 * shows every bill. Hidden rows only leave the itemized list; they stay
	 * counted in the caller's served totals (Left for card spending on Safe
	 * Spending, Bills paid / Bills scheduled on Planned purchases).
	 */
	visibleBefore?: string;
}) {
	const shown =
		visibleBefore == null
			? bills
			: bills.filter((bill) => bill.date < visibleBefore);
	const scheduled = shown.filter((bill) => !isPaid(bill));
	const paid = shown.filter(isPaid);
	if (scheduled.length === 0 && paid.length === 0) return null;
	return (
		<div className="grid gap-2">
			<BillGroup label={labels.billsScheduled} bills={scheduled} />
			<BillGroup label={labels.billsPaid} bills={paid} />
		</div>
	);
}
