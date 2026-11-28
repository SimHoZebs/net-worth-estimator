import type { SafeSpendingSummary } from "@/api/generated/model/safeSpendingSummary.ts";
import { isIsoDate, monthDay } from "@/domain/format.ts";
import { BudgetMetric } from "./budgetDisplay.tsx";
import {
	SAFE_SPENDING_LABELS as labels,
	safeSpendingReasonText,
	safeSpendingStatusText,
} from "./safeSpendingLabels.ts";

/**
 * The card reports only the server's near-term cash evidence. `safeToSpend`
 * is recorded cash less priced near-term commitments; cash on hand is the
 * observation behind it. Amounts the server omits stay unknown, and no cycle,
 * payday, pace or forecast figure is reconstructed in the browser.
 */
export function SafeSpendingBudget({
	summary,
}: {
	summary: SafeSpendingSummary;
}) {
	const reasons = summary.reasons ?? [];
	const asOf = isIsoDate(summary.cashAsOf) ? monthDay(summary.cashAsOf) : null;
	return (
		<div className="grid min-w-0 gap-4">
			<section aria-label={labels.cashEvidence} className="grid gap-2">
				<h3 className="m-0 text-sm font-semibold">{labels.cashEvidence}</h3>
				<p role="status" aria-live="polite" className="m-0 text-sm">
					{safeSpendingStatusText(summary.status)}
				</p>
				{asOf && (
					<p className="m-0 text-xs text-muted-foreground">
						As of <time dateTime={summary.cashAsOf}>{asOf}</time>
					</p>
				)}
				<dl className="m-0 grid gap-2 text-sm">
					<BudgetMetric
						primary
						label={labels.safeToSpend}
						value={summary.safeToSpend}
						testId="safe-to-spend"
					/>
					<BudgetMetric
						label={labels.cashOnHand}
						value={summary.checkingAvailable}
						testId="cash-on-hand"
						missingText={labels.cashUnverified}
					/>
				</dl>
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
			</section>
			<p className="m-0 text-xs text-muted-foreground">
				Safe to spend is recorded cash less near-term commitments, not a
				forecast.
			</p>
		</div>
	);
}
