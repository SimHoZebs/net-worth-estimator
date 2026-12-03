import { ChevronRight } from "lucide-react";
import { Link } from "@tanstack/react-router";
import type { SafeSpendingSummary } from "@/api/generated/model/safeSpendingSummary.ts";
import { buttonVariants } from "@/components/ui/control-styles.ts";
import type { Account } from "@/domain/model.ts";
import { amountText } from "./amountText.ts";
import { budgetDate, BudgetMetric } from "./budgetDisplay.tsx";
import { PaycheckSection } from "./PaycheckSection.tsx";
import { SAFE_SPENDING_LABELS as labels } from "./safeSpendingLabels.ts";
import { SafeSpendingPayday } from "./SafeSpendingPayday.tsx";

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
	const paychecks = (summary.paychecks ?? []).slice(0, 2);
	const cardOrder = summary.effectiveCardAccountIds ?? [];
	// A small link to the Planned purchases page when any purchase draws on a shown paycheck.
	const hasPurchaseDraws = paychecks.some(
		(paycheck) => (paycheck.purchases?.length ?? 0) > 0,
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
			{paychecks.map((paycheck) => (
				<PaycheckSection
					key={paycheck.date}
					paycheck={paycheck}
					accounts={accounts}
					cardOrder={cardOrder}
					purchaseMode="aggregate"
				/>
			))}
			{hasPurchaseDraws && (
				<Link
					to="/purchases"
					className={`${buttonVariants({ variant: "link" })} justify-start gap-1 p-0 text-sm`}
				>
					{labels.plannedPurchases}
					<ChevronRight size={14} aria-hidden="true" />
				</Link>
			)}
			<SafeSpendingPayday summary={summary} />
		</div>
	);
}
