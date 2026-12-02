import type { SafeSpendingBill } from "@/api/generated/model/safeSpendingBill.ts";
import type { SafeSpendingSummary } from "@/api/generated/model/safeSpendingSummary.ts";
import { SegmentedBar } from "@/components/SegmentedBar.tsx";
import { exactMoney, shiftDate } from "@/domain/format.ts";
import {
	budgetDate,
	BudgetMetric,
	firstBudgetShare,
} from "./budgetDisplay.tsx";
import { ObligationRows } from "./ObligationRows.tsx";
import { SAFE_SPENDING_LABELS as labels } from "./safeSpendingLabels.ts";
import type { ObligationRow } from "./safeSpendingDetailModel.ts";

function billRow(bill: SafeSpendingBill): ObligationRow {
	return {
		id: bill.id,
		name: bill.name,
		date: bill.actualDate || bill.date,
		amount: bill.amount,
		detail: null,
	};
}

export function SafeSpendingPayday({
	summary,
}: {
	summary: SafeSpendingSummary;
}) {
	const { periodStart, nextPaycheck, paidThisPeriod, stillToPayThisPeriod } =
		summary;
	const startLabel = budgetDate(periodStart);
	const nextLabel = budgetDate(nextPaycheck);
	// Each paycheck period runs through the day before the next paycheck.
	const periodEnd = nextPaycheck
		? shiftDate({ date: nextPaycheck, days: -1 })
		: null;
	const endLabel = periodEnd ? budgetDate(periodEnd) : null;
	const progress =
		paidThisPeriod != null &&
		stillToPayThisPeriod != null &&
		firstBudgetShare(paidThisPeriod, stillToPayThisPeriod) !== null
			? { paid: paidThisPeriod, unpaid: stillToPayThisPeriod }
			: null;
	const bills = (summary.bills ?? [])
		.filter((bill) => {
			// The server only serves a pre-period row when a posted or pending
			// claim links it, and that row counts in the period totals, so
			// only the period end bounds the details.
			if (periodEnd && bill.date > periodEnd) return false;
			return bill.status !== "paid";
		})
		.map((bill) => ({
			...billRow(bill),
			detail:
				bill.status === "pending"
					? "Pending · Estimated"
					: bill.status === "unknown"
						? "Payment unverified"
						: "Still to pay · Estimated",
		}));
	const detailsLabel =
		startLabel && endLabel
			? `${labels.bills} ${startLabel} – ${endLabel}`
			: labels.bills;

	return (
		<section
			aria-label={labels.bills}
			className="grid gap-2 border-t border-border pt-3"
		>
			<div className="flex flex-wrap items-baseline justify-between gap-x-3 gap-y-1">
				<h3 className="m-0 text-sm font-semibold">
					{nextLabel ? (
						<>
							{labels.bills} before the{" "}
							<time dateTime={nextPaycheck ?? undefined}>{nextLabel}</time>{" "}
							paycheck
						</>
					) : (
						labels.bills
					)}
				</h3>
				{startLabel && endLabel && periodEnd && (
					<p className="m-0 text-xs text-muted-foreground">
						<time dateTime={periodStart}>{startLabel}</time> –{" "}
						<time dateTime={periodEnd}>{endLabel}</time>
					</p>
				)}
			</div>
			{progress ? (
				<SegmentedBar
					caption="Payment progress"
					captionClassName="sr-only"
					formatAmount={exactMoney}
					ariaLabel={`Payment progress: ${labels.paid} ${exactMoney(progress.paid)}. ${labels.stillToPay} ${exactMoney(progress.unpaid)}.`}
					segments={[
						{
							label: labels.paid,
							amount: progress.paid,
							tone: "sage",
							pattern: "solid",
							testId: "paid-this-period",
						},
						{
							label: labels.stillToPay,
							amount: progress.unpaid,
							tone: "tan",
							pattern: "dots",
							testId: "still-to-pay-this-period",
						},
					]}
				/>
			) : (
				<dl className="m-0 grid grid-cols-2 gap-x-4 gap-y-1 text-sm">
					<BudgetMetric
						label={labels.paid}
						value={paidThisPeriod}
						testId="paid-this-period"
						stacked
					/>
					<BudgetMetric
						label={labels.stillToPay}
						value={stillToPayThisPeriod}
						testId="still-to-pay-this-period"
						stacked
					/>
				</dl>
			)}
			<details className="text-sm">
				<summary className="cursor-pointer py-1.5 font-medium">
					Payment details
				</summary>
				{bills.length ? (
					<ObligationRows label={detailsLabel} rows={bills} />
				) : (
					<p className="m-0 text-xs text-muted-foreground">No bill details</p>
				)}
			</details>
		</section>
	);
}
