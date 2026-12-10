import { ChevronRight } from "lucide-react";
import { Link } from "@tanstack/react-router";
import type { SafeSpendingSummary } from "@/api/generated/model/safeSpendingSummary.ts";
import { buttonVariants } from "@/components/ui/control-styles.ts";
import { cn } from "@/lib/utils.ts";
import type { Account } from "@/domain/model.ts";
import { isIsoDate } from "@/domain/format.ts";
import { amountText } from "./amountText.ts";
import { budgetDate, BudgetMetric } from "./budgetDisplay.tsx";
import { buildCardCyclePaychecks } from "./cardCycles.ts";
import { CardCycles } from "./CardCycles.tsx";
import {
	closingDayMissingText,
	SAFE_SPENDING_LABELS as labels,
} from "./safeSpendingLabels.ts";

/**
 * First day of the month after `cashAsOf` (UTC YYYY-MM-DD): itemized bill
 * rows dated on or after it are hidden. Undefined when `cashAsOf` is
 * missing or unparseable, disabling the cutoff. Pure calendar arithmetic;
 * hidden rows stay counted in that paycheck's Left for card spending.
 */
export function firstOfNextMonth(
	cashAsOf: string | null | undefined,
): string | undefined {
	if (cashAsOf == null || !isIsoDate(cashAsOf)) return undefined;
	const year = Number(cashAsOf.slice(0, 4));
	const month = Number(cashAsOf.slice(5, 7));
	if (month === 12) return `${String(year + 1).padStart(4, "0")}-01-01`;
	return `${cashAsOf.slice(0, 4)}-${String(month + 1).padStart(2, "0")}-01`;
}

function cashEvidenceText(summary: SafeSpendingSummary): string {
	if (summary.reasons?.includes("cash-baseline-missing"))
		return "Cash balance missing";
	return labels.unavailable;
}

export function SafeSpendingBudget({
	summary,
	accounts,
}: {
	summary: SafeSpendingSummary;
	accounts: Account[];
}) {
	const { cash, forecastCashRoom } = summary;
	const nextPaycheckLabel = budgetDate(summary.nextPaycheck);
	const paychecks = summary.paychecks ?? [];
	// The reserve block names the latest received paycheck and captions
	// cash now with the served amount due before the next paycheck (unpaid
	// bills, card payoffs and placed purchases). Card spending lives in the
	// paycheck sections below; spare cash is never added to their left.
	const receivedPaycheck =
		paychecks.filter((paycheck) => paycheck.received).at(-1) ?? null;
	// Itemized bill rows show only for bills dated before the first day of
	// the month after the cash cut; later rows hide but stay counted in
	// Bills paid / Bills scheduled. Unknown or unparseable cashAsOf shows
	// every row. Totals are never filtered.
	const billsVisibleBefore = firstOfNextMonth(summary.cashAsOf);
	// Only paychecks paying an open card cycle; no paycheck stepping.
	// Dropping paychecks without an open cycle changes no amount: their
	// unpaid bills before the next paycheck still count in "Due before",
	// and Details shows them when inside `shownPaychecks`.
	const cyclePaychecks = buildCardCyclePaychecks(summary, accounts);
	// A small link to the Planned purchases page when any shown paycheck
	// carries purchase draws.
	const hasPurchaseDraws = cyclePaychecks.some(
		(group) => (group.paycheck.purchases?.length ?? 0) > 0,
	);
	return (
		<div className="grid min-w-0 gap-4">
			<section aria-label={labels.spareCash} className="grid gap-2">
				<dl className="m-0 grid text-sm">
					<BudgetMetric
						primary
						label={labels.spareCash}
						value={cash.spare}
						testId="spare-cash"
						missingText={cashEvidenceText(summary)}
						describeShortfall={(amount) => `Short by ${amount}`}
					/>
				</dl>
				{receivedPaycheck != null && (
					<p className="m-0 text-xs text-muted-foreground">
						{labels.fromThe}{" "}
						<time dateTime={receivedPaycheck.date}>
							{budgetDate(receivedPaycheck.date) ?? receivedPaycheck.date}
						</time>{" "}
						{labels.paycheck}
					</p>
				)}
				<p className="m-0 text-xs text-muted-foreground">
					{labels.cash} {amountText(cash.available)}
					{cash.paycheckToday != null && (
						<>
							{" "}
							· {labels.todaysPaycheck} {amountText(cash.paycheckToday)}
						</>
					)}{" "}
					· {labels.dueBefore}{" "}
					{nextPaycheckLabel ? (
						<>
							<time dateTime={summary.nextPaycheck ?? undefined}>
								{nextPaycheckLabel}
							</time>
						</>
					) : (
						labels.nextPaycheck
					)}{" "}
					{amountText(cash.dueBeforeNextPaycheck)}
				</p>
				{forecastCashRoom != null &&
					forecastCashRoom < 0 &&
					(cash.spare == null || forecastCashRoom < cash.spare) && (
						<p className="m-0 text-xs font-medium text-danger-text">
							{cash.spare == null ? (
								<>
									{labels.shortBy}{" "}
									{amountText(-forecastCashRoom, labels.unavailable)} before a
									scheduled payment
								</>
							) : (
								<>
									Drops to −{amountText(-forecastCashRoom, labels.unavailable)}{" "}
									before a later payment
								</>
							)}
						</p>
					)}
			</section>
			<CardCycles
				paychecks={cyclePaychecks}
				accounts={accounts}
				visibleBefore={billsVisibleBefore}
				leftMissingText={closingDayMissingText(summary.reasons)}
			/>
			{hasPurchaseDraws && (
				<Link
					to="/purchases"
					className={cn(
						buttonVariants({ variant: "link" }),
						"justify-start gap-1 p-0 text-sm",
					)}
				>
					{labels.plannedPurchases}
					<ChevronRight size={14} aria-hidden="true" />
				</Link>
			)}
		</div>
	);
}
