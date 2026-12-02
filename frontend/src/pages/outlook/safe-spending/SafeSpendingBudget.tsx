import type { SafeSpendingPaycheck } from "@/api/generated/model/safeSpendingPaycheck.ts";
import type { SafeSpendingSummary } from "@/api/generated/model/safeSpendingSummary.ts";
import { SegmentedBar } from "@/components/SegmentedBar.tsx";
import { exactMoney } from "@/domain/format.ts";
import type { Account } from "@/domain/model.ts";
import { amountText } from "./amountText.ts";
import { BudgetAmount, budgetDate, BudgetMetric } from "./budgetDisplay.tsx";
import { buildPaycheckBudgetGraph } from "./paycheckBudgetGraph.ts";
import { SAFE_SPENDING_LABELS as labels } from "./safeSpendingLabels.ts";
import { SafeSpendingPayday } from "./SafeSpendingPayday.tsx";

function cashEvidenceText(summary: SafeSpendingSummary): string {
	if (summary.reasons?.includes("cash-baseline-missing"))
		return "Cash balance missing";
	return labels.unavailable;
}

function statementLabel(
	statement: NonNullable<
		NonNullable<SafeSpendingPaycheck["statements"]>[number]
	>,
	accounts: Account[],
): string {
	const name =
		accounts.find((account) => account.id === statement.cardAccountId)?.name ??
		statement.cardAccountId;
	return statement.kind === "open" ? `${name} so far` : name;
}

function PaycheckSection({
	paycheck,
	accounts,
	cardOrder,
}: {
	paycheck: SafeSpendingPaycheck;
	accounts: Account[];
	/** Effective card order, so each card keeps its segment look in every paycheck section. */
	cardOrder: readonly string[];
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
	const graph = buildPaycheckBudgetGraph({
		amount: paycheck.amount,
		statements: statements.map((statement) => ({
			label: statementLabel(statement, accounts),
			amount: statement.amount,
		})),
		billsTotal: paycheck.billsTotal,
		savingsGoal: paycheck.savingsGoal,
		left: paycheck.left,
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
				</dl>
			)}
		</section>
	);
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
				{forecastCashRoom != null && forecastCashRoom < 0 && (
					<p className="m-0 text-xs font-medium text-danger-text">
						{labels.shortBy} {amountText(-forecastCashRoom, labels.unavailable)}{" "}
						before a scheduled payment
					</p>
				)}
			</section>
			{paychecks.map((paycheck) => (
				<PaycheckSection
					key={paycheck.date}
					paycheck={paycheck}
					accounts={accounts}
					cardOrder={cardOrder}
				/>
			))}
			<SafeSpendingPayday summary={summary} />
		</div>
	);
}
