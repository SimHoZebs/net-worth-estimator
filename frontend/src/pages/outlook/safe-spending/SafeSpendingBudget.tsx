import { ChevronRight } from "lucide-react";
import { Link } from "@tanstack/react-router";
import { useState } from "react";
import type { SafeSpendingSummary } from "@/api/generated/model/safeSpendingSummary.ts";
import { buttonVariants } from "@/components/ui/control-styles.ts";
import { cn } from "@/lib/utils.ts";
import type { Account } from "@/domain/model.ts";
import { amountText } from "./amountText.ts";
import { budgetDate, BudgetMetric } from "./budgetDisplay.tsx";
import { PaycheckSection } from "./PaycheckSection.tsx";
import { SAFE_SPENDING_LABELS as labels } from "./safeSpendingLabels.ts";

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
	const nextPaycheckLabel = budgetDate(cash.nextPaycheck);
	const paychecks = summary.paychecks ?? [];
	const cardOrder = summary.effectiveCardAccountIds ?? [];
	// The card shows one paycheck at a time: the first not yet received, or
	// the last published one when all are received. The selection tracks the
	// paycheck date, so a refetch keeps the same paycheck when it still
	// exists and otherwise falls back to the default.
	const defaultDate =
		paychecks.find((paycheck) => !paycheck.received)?.date ??
		paychecks.at(-1)?.date ??
		null;
	const [selectedDate, setSelectedDate] = useState<string | null>(null);
	const activeDate =
		selectedDate != null &&
		paychecks.some((paycheck) => paycheck.date === selectedDate)
			? selectedDate
			: defaultDate;
	const activeIndex = paychecks.findIndex(
		(paycheck) => paycheck.date === activeDate,
	);
	const selected = activeIndex >= 0 ? paychecks[activeIndex]! : null;
	// A small link to the Planned purchases page when the shown paycheck
	// carries purchase draws.
	const hasPurchaseDraws = (selected?.purchases?.length ?? 0) > 0;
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
				<p className="m-0 text-xs text-muted-foreground">
					Cash {amountText(cash.available)}
					{cash.paycheckToday != null && (
						<>
							{" "}
							· {labels.todaysPaycheck} {amountText(cash.paycheckToday)}
						</>
					)}{" "}
					· Due before the{" "}
					{nextPaycheckLabel ? (
						<>
							<time dateTime={cash.nextPaycheck ?? undefined}>
								{nextPaycheckLabel}
							</time>{" "}
							paycheck
						</>
					) : (
						"next paycheck"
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
			{selected != null && (
				<PaycheckSection
					paycheck={selected}
					accounts={accounts}
					cardOrder={cardOrder}
					purchaseMode="aggregate"
					navigation={{
						onPrevious: () => setSelectedDate(paychecks[activeIndex - 1]!.date),
						onNext: () => setSelectedDate(paychecks[activeIndex + 1]!.date),
						previousDisabled: activeIndex <= 0,
						nextDisabled:
							activeIndex < 0 || activeIndex >= paychecks.length - 1,
					}}
				/>
			)}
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
