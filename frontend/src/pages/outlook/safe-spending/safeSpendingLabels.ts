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
	/** Marker on a pending bill row. */
	billPending: "Pending",
	plannedPurchases: "Planned purchases",
	/** Suffix on a fully paid closed statement row/legend. */
	statementPaidSuffix: "paid",
	shortBy: "Short by",
	cardPayoffDay: "card payoff day",
	unavailable: "Unavailable",
} as const;

export function transactionPeriodLabel(count?: number): string {
	if (count == null) return SAFE_SPENDING_LABELS.transactionsThisPeriod;
	return `${count} ${count === 1 ? "transaction" : "transactions"} this period`;
}
