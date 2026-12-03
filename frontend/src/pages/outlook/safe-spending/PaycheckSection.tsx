import type { ReactNode } from "react";
import type { SafeSpendingPaycheck } from "@/api/generated/model/safeSpendingPaycheck.ts";
import type { SafeSpendingPaycheckStatement } from "@/api/generated/model/safeSpendingPaycheckStatement.ts";
import { SegmentedBar } from "@/components/SegmentedBar.tsx";
import { exactMoney } from "@/domain/format.ts";
import type { Account } from "@/domain/model.ts";
import { BudgetAmount, budgetDate, BudgetMetric } from "./budgetDisplay.tsx";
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
	// Open statements read "so far"; a closed statement fully paid reads
	// "paid". `amount` stays the billed / so-far figure; `outstanding` is
	// what remains unpaid.
	if (statement.kind === "open") return `${name} so far`;
	if (statement.kind === "closed" && statement.outstanding === 0)
		return `${name} ${labels.statementPaidSuffix}`;
	return name;
}

/**
 * One paycheck period: header, headline "Left for card spending", the
 * SegmentedBar breakdown from `buildPaycheckBudgetGraph`, and the
 * signed-amount fallback rows. Shared by the Safe Spending card and the
 * Planned purchases page.
 */
export function PaycheckSection({
	paycheck,
	accounts,
	cardOrder,
	purchaseMode = "aggregate",
	purchaseName,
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
	children?: ReactNode;
}) {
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
		billsTotal: paycheck.billsTotal,
		savingsGoal: paycheck.savingsGoal,
		left: paycheck.left,
		purchasesTotal: paycheck.purchasesTotal,
		purchases: purchaseSegments,
	});
	return (
		<section aria-label={heading} className="grid gap-2">
			<div className="flex flex-wrap items-baseline justify-between gap-x-3 gap-y-1">
				<h3 className="m-0 text-sm font-semibold">{heading}</h3>
				<p className="m-0 text-xs text-muted-foreground">
					<BudgetAmount
						value={paycheck.amount}
						testId={`paycheck-amount-${paycheck.date}`}
					/>
				</p>
			</div>
			<dl className="m-0 grid text-sm">
				<BudgetMetric
					primary
					label={labels.leftForCardSpending}
					value={paycheck.left}
					testId={`paycheck-left-${paycheck.date}`}
					describeShortfall={(amount) => `Over by ${amount}`}
				/>
			</dl>
			{graph ? (
				<div
					className="grid gap-2"
					data-testid={`paycheck-graph-${paycheck.date}`}
				>
					<SegmentedBar
						caption="Paycheck breakdown"
						captionClassName="sr-only"
						formatAmount={exactMoney}
						ariaLabel={`${heading} ${exactMoney(graph.headline)}. ${graph.segments.map((segment) => `${segment.label} ${exactMoney(segment.amount)}`).join(". ")}.`}
						segments={graph.segments}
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
						label={labels.bills}
						value={paycheck.billsTotal}
						testId={`paycheck-bills-${paycheck.date}`}
						describeShortfall={(amount) => `Over by ${amount}`}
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
			{children}
		</section>
	);
}
