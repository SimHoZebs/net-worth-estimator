export const SAFE_SPENDING_LABELS = {
	title: "Safe spending",
	transactionsThisPeriod: "Transactions this period",
	cashAccounts: "Cash accounts",
	spareCash: "Spare cash",
	todaysPaycheck: "Today's paycheck",
	leftForCardSpending: "Left for card spending",
	fromIncome: "From income",
	afterSavingsGoal: "After savings goal",
	withCash: "With cash",
	savingsGoalPerPaycheck: "Savings goal per paycheck",
	savingsGoal: "Savings goal",
	left: "Left",
	billsPaid: "Bills paid",
	billsScheduled: "Bills scheduled",
	/** Cash available now, the pool the spare-cash bar splits. */
	cash: "Cash",
	/** Cash-pool segment: money due before the next paycheck. */
	dueBeforeThe: "Due before the",
	/** Registered noun; completes "Due before the <date> paycheck" and "From the <date> paycheck". */
	paycheck: "paycheck",
	/** Due label when the next paycheck date is unknown. */
	nextPaycheck: "next paycheck",
	/** Reserve-source prefix; the paycheck date renders inside a `<time>`. */
	fromThe: "From the",
	/** Marker on a pending bill row. */
	billPending: "Pending",
	plannedPurchases: "Planned purchases",
	/** Suffix on a fully paid closed statement row/legend. */
	statementPaidSuffix: "paid",
	shortBy: "Short by",
	cardPayoffDay: "card payoff day",
	unavailable: "Unavailable",
} as const;

/** `Due before the <date> paycheck` cash-pool segment label; `Due before the next paycheck` when the date is unknown. */
export function dueBeforePaycheckLabel(dateLabel: string | null): string {
	return dateLabel != null
		? `${SAFE_SPENDING_LABELS.dueBeforeThe} ${dateLabel} ${SAFE_SPENDING_LABELS.paycheck}`
		: `${SAFE_SPENDING_LABELS.dueBeforeThe} ${SAFE_SPENDING_LABELS.nextPaycheck}`;
}

export function transactionPeriodLabel(count?: number): string {
	if (count == null) return SAFE_SPENDING_LABELS.transactionsThisPeriod;
	return `${count} ${count === 1 ? "transaction" : "transactions"} this period`;
}
