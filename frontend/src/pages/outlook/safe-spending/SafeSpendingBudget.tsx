import type { SafeSpendingSummary } from "@/api/generated/model/safeSpendingSummary.ts";
import { SegmentedBar } from "@/components/SegmentedBar.tsx";
import { exactMoney } from "@/domain/format.ts";
import { amountText } from "./amountText.ts";
import {
	BudgetAmount,
	budgetDate,
	BudgetMetric,
	firstBudgetShare,
} from "./budgetDisplay.tsx";
import { buildCycleBudgetGraph } from "./cycleBudgetGraph.ts";
import { SAFE_SPENDING_LABELS as labels } from "./safeSpendingLabels.ts";
import { SafeSpendingPayday } from "./SafeSpendingPayday.tsx";

// A null cash figure has many causes. Name the actual one instead of blaming
// the balance for every uncertain summary.
function cashEvidenceText(summary: SafeSpendingSummary): string {
	const reasons = summary.reasons ?? [];
	if (reasons.includes("cash-accounts-missing")) return "No cash account selected";
	// A missing summary means cash evidence was genuinely absent at the cut.
	// Reasons such as posting uncertainty still have a recorded balance.
	if (summary.status === "missing" || reasons.includes("cash-baseline-missing"))
		return "Cash balance missing";
	if (reasons.length > 0) return "Cash evidence incomplete";
	return "Cash balance unavailable";
}

export function SafeSpendingBudget({
	summary,
	savingsTarget,
}: {
	summary: SafeSpendingSummary;
	savingsTarget: number;
}) {
	const {
		cycleReset,
		daysUntilReset,
		nextCycleEnd,
		nextCycleDiscretionary,
		nextCycleIncome,
		nextCycleCarryover,
		forecastCashRoom,
		cycleFundingPayday,
	} = summary;
	const reset = budgetDate(cycleReset);
	const nextEnd = budgetDate(nextCycleEnd);
	const fundingPaycheck = budgetDate(cycleFundingPayday);
	const missingIncome =
		cycleFundingPayday == null ? "No funding paycheck" : undefined;
	const composition =
		nextCycleIncome != null &&
		nextCycleCarryover != null &&
		firstBudgetShare(nextCycleIncome, nextCycleCarryover) !== null
			? { income: nextCycleIncome, carryover: nextCycleCarryover }
			: null;
	const graph = buildCycleBudgetGraph({
		fundingRoom: summary.fundingRoom,
		incomeFunded: summary.incomeFunded,
		savingsAllowance: summary.savingsAllowance,
		savingsTarget,
	});
	return (
		<div className="grid min-w-0 gap-4">
			<section aria-label={labels.cycleBudget} className="grid gap-2">
				<div className="flex flex-wrap items-baseline justify-between gap-x-3 gap-y-1">
					<h3 className="m-0 text-sm font-semibold">{labels.cycleBudget}</h3>
					{fundingPaycheck && (
						<p className="m-0 text-xs text-muted-foreground">
							<time dateTime={cycleFundingPayday ?? undefined}>
								{fundingPaycheck}
							</time>{" "}
							paycheck
						</p>
					)}
				</div>
				{reset && (
					<p className="m-0 text-xs text-muted-foreground">
						{daysUntilReset === 0
							? "Resets today"
							: daysUntilReset > 0
								? `Resets in ${daysUntilReset} ${daysUntilReset === 1 ? "day" : "days"}`
								: "Resets"}{" "}
						· <time dateTime={cycleReset}>{reset}</time>
					</p>
				)}
				{graph ? (
					<div className="grid gap-2" data-testid="cycle-budget-graph">
						<dl className="m-0 grid text-sm">
							<BudgetMetric
								primary
								label={labels.withCashCushion}
								value={graph.headline}
								testId="with-cash-cushion"
								describeShortfall={(amount) => `Over by ${amount}`}
							/>
						</dl>
						<SegmentedBar
							caption="Funding breakdown"
							captionClassName="sr-only"
							formatAmount={exactMoney}
							ariaLabel={`${labels.withCashCushion} ${exactMoney(graph.headline)}. ${graph.segments.map((segment) => `${segment.label} ${exactMoney(segment.amount)}`).join(". ")}. ${labels.withoutCashCushion} ${exactMoney(graph.boundary)}.`}
							boundary={{
								amount: graph.boundary,
								label: labels.withoutCashCushion,
								testId: "income-funded",
							}}
							segments={graph.segments}
						/>
					</div>
				) : (
					<dl className="m-0 grid gap-2 text-sm">
						<BudgetMetric
							primary
							label={labels.withCashCushion}
							value={summary.fundingRoom}
							testId="with-cash-cushion"
							missingText={
								summary.checkingAvailable == null
									? cashEvidenceText(summary)
									: missingIncome
							}
							describeShortfall={(amount) => `Over by ${amount}`}
						/>
						<BudgetMetric
							primary
							label={labels.withoutCashCushion}
							value={summary.incomeFunded}
							testId="income-funded"
							missingText={missingIncome}
							showPlus
							describeShortfall={(amount) => `Over by ${amount}`}
						/>
						<BudgetMetric
							primary
							label={`${labels.afterSavingsGoal} (${amountText(savingsTarget, labels.unavailable)} goal)`}
							value={summary.savingsAllowance}
							testId="savings-allowance"
							missingText={missingIncome}
							showPlus
							describeShortfall={(amount) => `Short by ${amount}`}
						/>
					</dl>
				)}
			</section>
			<SafeSpendingPayday summary={summary} />
			<section
				aria-label="Next cycle spending"
				className="grid gap-2 border-t border-border pt-3"
			>
				<div className="flex flex-wrap items-baseline justify-between gap-x-3 gap-y-1">
					<h3 className="m-0 text-sm font-semibold">Next cycle spending</h3>
					{(reset || nextEnd) && (
						<p className="m-0 text-xs text-muted-foreground">
							{reset && (
								<>
									{!nextEnd && "Starts "}
									<time dateTime={cycleReset}>{reset}</time>
								</>
							)}
							{reset && nextEnd ? " – " : nextEnd ? "Through " : ""}
							{nextEnd && (
								<time dateTime={nextCycleEnd ?? undefined}>{nextEnd}</time>
							)}
						</p>
					)}
				</div>
				<p className="m-0 text-xl font-semibold">
					<BudgetAmount
						value={nextCycleDiscretionary}
						testId="discretionary-next-cycle"
						describeShortfall={(amount) => `Over by ${amount}`}
					/>
				</p>
				{forecastCashRoom != null && forecastCashRoom < 0 && (
					<p className="m-0 text-xs font-medium text-danger-text">
						Short by {amountText(-forecastCashRoom, labels.unavailable)} before
						a scheduled payment
					</p>
				)}
				{composition ? (
					<SegmentedBar
						caption="Funding composition"
						captionClassName="sr-only"
						formatAmount={exactMoney}
						ariaLabel={`Next cycle funding: From income ${exactMoney(composition.income)}. Cash carried forward ${exactMoney(composition.carryover)}.`}
						segments={[
							{
								label: "From income",
								amount: composition.income,
								tone: "sage",
								pattern: "solid",
								testId: "next-cycle-income",
							},
							{
								label: "Cash carried forward",
								amount: composition.carryover,
								tone: "plum",
								pattern: "solid",
								testId: "next-cycle-carryover",
							},
						]}
					/>
				) : (
					<dl className="m-0 grid gap-1 text-sm">
						<BudgetMetric
							label="From income"
							value={nextCycleIncome}
							testId="next-cycle-income"
							describeShortfall={(amount) => `Over by ${amount}`}
						/>
						<BudgetMetric
							label="Cash carried forward"
							value={nextCycleCarryover}
							testId="next-cycle-carryover"
							describeShortfall={(amount) => `Over by ${amount}`}
						/>
					</dl>
				)}
			</section>
		</div>
	);
}
