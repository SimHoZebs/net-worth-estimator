export const SAFE_SPENDING_LABELS = {
	title: "Safe spending",
	transactionsThisPeriod: "Transactions this period",
	cashAccounts: "Cash accounts",
	spareCash: "Spare cash",
	todaysPaycheck: "Today's paycheck",
	leftForCardSpending: "Left for card spending",
	savingsGoalPerPaycheck: "Savings goal per paycheck",
	savingsGoal: "Savings goal",
	left: "Left",
	bills: "Bills",
	plannedPurchases: "Planned purchases",
	paid: "Paid",
	/** Suffix on a fully paid closed statement row/legend (like "so far"). */
	statementPaidSuffix: "paid",
	stillToPay: "Still to pay",
	shortBy: "Short by",
	cardPayoffDay: "card payoff day",
	unavailable: "Unavailable",
} as const;

export function transactionPeriodLabel(count?: number): string {
	if (count == null) return SAFE_SPENDING_LABELS.transactionsThisPeriod;
	return `${count} ${count === 1 ? "transaction" : "transactions"} this period`;
}
