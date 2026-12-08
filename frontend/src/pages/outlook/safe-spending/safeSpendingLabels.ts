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
	/** Savings-goal status suffix/verb on the per-paycheck Savings goal row. */
	kept: "kept",
	/** Savings-goal status when spending passed the goal and income. */
	missed: "Missed",
	left: "Left",
	billsPaid: "Bills paid",
	billsScheduled: "Bills scheduled",
	/** Cash available now, the pool the spare-cash bar splits. */
	cash: "Cash",
	/** Cash-pool segment prefix; money dated strictly before the next paycheck. */
	dueBefore: "Due before",
	/** Registered noun; completes "From the <date> paycheck". */
	paycheck: "paycheck",
	/** Noun phrase for the next paycheck when its date is unknown. */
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

/** `Due before <Mon D>` cash-pool segment label; `Due before next paycheck` when the date is unknown. */
export function dueBeforeLabel(dateLabel: string | null): string {
	return `${SAFE_SPENDING_LABELS.dueBefore} ${dateLabel ?? SAFE_SPENDING_LABELS.nextPaycheck}`;
}

export function transactionPeriodLabel(count?: number): string {
	if (count == null) return SAFE_SPENDING_LABELS.transactionsThisPeriod;
	return `${count} ${count === 1 ? "transaction" : "transactions"} this period`;
}
