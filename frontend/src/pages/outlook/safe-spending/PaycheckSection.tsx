import type { ReactNode } from "react";
import { useId } from "react";
import { ChevronLeft, ChevronRight } from "lucide-react";
import type { SafeSpendingPaycheck } from "@/api/generated/model/safeSpendingPaycheck.ts";
import type { SafeSpendingPaycheckStatement } from "@/api/generated/model/safeSpendingPaycheckStatement.ts";
import { SegmentedBar } from "@/components/SegmentedBar.tsx";
import { Button } from "@/components/ui/button.tsx";
import { exactMoney, moneyCents } from "@/domain/format.ts";
import type { Account } from "@/domain/model.ts";
import { BudgetAmount, budgetDate, BudgetMetric } from "./budgetDisplay.tsx";
import { PaycheckBills } from "./PaycheckBills.tsx";
import {
	buildPaycheckBudgetGraph,
	type PurchaseSegmentInput,
} from "./paycheckBudgetGraph.ts";
import { SAFE_SPENDING_LABELS as labels } from "./safeSpendingLabels.ts";

function statementLabel(
	statement: SafeSpendingPaycheckStatement,
	accounts: Account[],
): string {
	const name =
		accounts.find((account) => account.id === statement.cardAccountId)?.name ??
		statement.cardAccountId;
	// A closed statement fully paid reads "paid". `amount` stays the
	// statement figure; `outstanding` is what remains unpaid.
	if (statement.kind === "closed" && statement.outstanding === 0)
		return `${name} ${labels.statementPaidSuffix}`;
	return name;
}

/**
 * One paycheck period: header, the "Left for card spending" row (From
 * income, After savings goal, With cash), the SegmentedBar breakdown from
 * `buildPaycheckBudgetGraph`, and the signed-amount fallback rows. Shared by
 * the Safe Spending card and the Planned purchases page.
 */
export function PaycheckSection({
	paycheck,
	accounts,
	cardOrder,
	purchaseMode = "aggregate",
	purchaseName,
	navigation,
	billsVisibleBefore,
	children,
}: {
	paycheck: SafeSpendingPaycheck;
	accounts: Account[];
	/** Effective card order, so each card keeps its segment look in every paycheck section. */
	cardOrder: readonly string[];
	/**
	 * How planned-purchase draws appear in the bar: one aggregate
	 * "Planned purchases" segment, or one segment per purchase draw.
	 */
	purchaseMode?: "aggregate" | "individual";
	/** Resolve a purchase id to its display name for individual segments. */
	purchaseName?: (purchaseId: string) => string;
	/**
	 * Hide itemized bill rows dated on or after this UTC YYYY-MM-DD date.
	 * Default shows every bill; totals are unaffected.
	 */
	billsVisibleBefore?: string;
	/**
	 * Previous/next paycheck stepping. The buttons sit on either side of
	 * the paycheck header, disabled at each end of the range.
	 */
	navigation?: {
		onPrevious: () => void;
		onNext: () => void;
		previousDisabled: boolean;
		nextDisabled: boolean;
	};
	children?: ReactNode;
}) {
	const captionId = useId();
	const dateLabel = budgetDate(paycheck.date) ?? paycheck.date;
	const heading = `${dateLabel} paycheck`;
	const rank = (cardAccountId: string) => {
		const index = cardOrder.indexOf(cardAccountId);
		return index === -1 ? cardOrder.length : index;
	};
	// Array sort is stable: cards outside the effective order keep the
	// backend order after the ordered ones.
	const statements = [...(paycheck.statements ?? [])].sort(
		(first, second) => rank(first.cardAccountId) - rank(second.cardAccountId),
	);
	const draws = paycheck.purchases ?? [];
	const purchasesTotal = paycheck.purchasesTotal ?? 0;
	let purchaseSegments: PurchaseSegmentInput[] = [];
	if (purchasesTotal > 0) {
		if (purchaseMode === "individual") {
			// One segment per purchase draw; set-aside draws say so.
			purchaseSegments = draws
				.filter((draw) => draw.amount > 0)
				.map((draw) => {
					const name = purchaseName?.(draw.purchaseId) ?? draw.purchaseId;
					return {
						label: draw.kind === "set-aside" ? `${name} set aside` : name,
						amount: draw.amount,
					};
				});
		} else {
			purchaseSegments = [
				{ label: labels.plannedPurchases, amount: purchasesTotal },
			];
		}
	}
	const graph = buildPaycheckBudgetGraph({
		amount: paycheck.amount,
		statements: statements.map((statement) => ({
			label: statementLabel(statement, accounts),
			amount: statement.amount,
		})),
		billsPaid: paycheck.billsPaid,
		billsScheduled: paycheck.billsScheduled,
		savingsGoal: paycheck.savingsGoal,
		left: paycheck.left,
		purchasesTotal: paycheck.purchasesTotal,
		purchases: purchaseSegments,
	});
	// From income is the paycheck minus its statements, bills and planned
	// purchases, which is left plus the savings goal back. Integer cents via
	// the shared shortest-string rule so the row cannot disagree with the
	// served left by a floating-point artifact. Null when left is unknown
	// or an amount is outside the cent domain.
	const leftCents = paycheck.left == null ? null : moneyCents(paycheck.left);
	const savingsGoalCents = moneyCents(paycheck.savingsGoal);
	const fromIncome =
		leftCents === null || savingsGoalCents === null
			? null
			: (leftCents + savingsGoalCents) / 100;
	return (
		<section aria-label={heading} className="grid gap-2">
			<div className="flex items-center gap-1">
				{navigation != null && (
					<Button
						type="button"
						variant="ghost"
						size="icon"
						title="Previous paycheck"
						aria-label="Previous paycheck"
						disabled={navigation.previousDisabled}
						onClick={navigation.onPrevious}
					>
						<ChevronLeft size={16} aria-hidden="true" />
					</Button>
				)}
				<div className="flex min-w-0 flex-1 flex-wrap items-baseline justify-between gap-x-3 gap-y-1">
					<h3 className="m-0 text-sm font-semibold">{heading}</h3>
					<p className="m-0 text-xs text-muted-foreground">
						<BudgetAmount
							value={paycheck.amount}
							testId={`paycheck-amount-${paycheck.date}`}
						/>
					</p>
				</div>
				{navigation != null && (
					<Button
						type="button"
						variant="ghost"
						size="icon"
						title="Next paycheck"
						aria-label="Next paycheck"
						disabled={navigation.nextDisabled}
						onClick={navigation.onNext}
					>
						<ChevronRight size={16} aria-hidden="true" />
					</Button>
				)}
			</div>
			<div className="grid gap-1">
				<p id={captionId} className="m-0 text-sm font-medium">
					{labels.leftForCardSpending}
				</p>
				<dl
					aria-labelledby={captionId}
					className="m-0 grid grid-cols-3 gap-x-2 gap-y-0.5 text-sm"
				>
					<div className="grid min-w-0 grid-rows-subgrid row-span-2 gap-y-0.5">
						<dt className="self-end text-xs text-muted-foreground">
							{labels.fromIncome}
						</dt>
						<dd className="m-0 font-medium">
							<BudgetAmount
								value={fromIncome}
								testId={`paycheck-from-income-${paycheck.date}`}
							/>
						</dd>
					</div>
					<div className="grid min-w-0 grid-rows-subgrid row-span-2 gap-y-0.5">
						<dt className="self-end text-xs text-muted-foreground">
							{labels.afterSavingsGoal}
						</dt>
						<dd className="m-0 font-medium">
							<BudgetAmount
								value={paycheck.left}
								testId={`paycheck-left-${paycheck.date}`}
							/>
						</dd>
					</div>
					<div className="grid min-w-0 grid-rows-subgrid row-span-2 gap-y-0.5">
						<dt className="self-end text-xs text-muted-foreground">
							{labels.withCash}
						</dt>
						<dd className="m-0 font-medium">
							<BudgetAmount
								value={paycheck.cashLow}
								testId={`paycheck-cash-low-${paycheck.date}`}
							/>
						</dd>
					</div>
				</dl>
			</div>
			{graph ? (
				<div
					className="grid gap-2"
					data-testid={`paycheck-graph-${paycheck.date}`}
				>
					<SegmentedBar
						caption="Paycheck breakdown"
						captionClassName="sr-only"
						formatAmount={exactMoney}
						ariaLabel={`${heading} ${exactMoney(graph.headline)}. ${graph.segments.map((segment) => `${segment.label} ${exactMoney(segment.amount)}`).join(". ")}.${graph.boundary ? ` ${graph.boundary.label} ${exactMoney(graph.boundary.amount)}.` : ""}`}
						segments={graph.segments}
						boundary={graph.boundary}
					/>
				</div>
			) : (
				<dl className="m-0 grid gap-2 text-sm">
					{statements.map((statement) => (
						<BudgetMetric
							key={statement.cardAccountId}
							label={statementLabel(statement, accounts)}
							value={statement.amount}
							testId={`paycheck-statement-${statement.cardAccountId}`}
							describeShortfall={(amount) => `Over by ${amount}`}
						/>
					))}
					<BudgetMetric
						label={labels.billsPaid}
						value={paycheck.billsPaid}
						testId={`paycheck-bills-paid-${paycheck.date}`}
					/>
					<BudgetMetric
						label={labels.billsScheduled}
						value={paycheck.billsScheduled}
						testId={`paycheck-bills-scheduled-${paycheck.date}`}
					/>
					<BudgetMetric
						label={labels.savingsGoal}
						value={paycheck.savingsGoal}
						testId={`paycheck-goal-${paycheck.date}`}
						describeShortfall={(amount) => `Over by ${amount}`}
					/>
					{purchasesTotal > 0 && (
						<BudgetMetric
							label={labels.plannedPurchases}
							value={paycheck.purchasesTotal}
							testId={`paycheck-purchases-${paycheck.date}`}
							describeShortfall={(amount) => `Over by ${amount}`}
						/>
					)}
				</dl>
			)}
			<PaycheckBills
				bills={paycheck.bills ?? []}
				visibleBefore={billsVisibleBefore}
			/>
			{children}
		</section>
	);
}
