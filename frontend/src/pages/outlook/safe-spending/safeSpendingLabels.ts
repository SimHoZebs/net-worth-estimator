export const SAFE_SPENDING_LABELS = {
	title: "Safe spending",
	cashAccounts: "Cash accounts",
	spareCash: "Spare cash",
	todaysPaycheck: "Today's paycheck",
	leftForCardSpending: "Left for card spending",
	fromIncome: "From income",
	afterSavingsGoal: "After savings goal",
	withCash: "With cash",
	savingsGoal: "Savings goal share",
	left: "Left",
	billsPaid: "Bills paid",
	billsScheduled: "Bills scheduled",
	/** Cash available now, first on the Spare cash caption. */
	cash: "Cash",
	/** Due prefix; money dated strictly before the next paycheck. */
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
	short: "Short",
	shortBy: "Short by",
	/** Legend note for the part of an obligation a paycheck cannot cover. */
	notCovered: "not covered",
	cardPayoffDay: "card payoff day",
	unavailable: "Unavailable",
} as const;

/** `Due before <Mon D>` label; `Due before next paycheck` when the date is unknown. */
export function dueBeforeLabel(dateLabel: string | null): string {
	return `${SAFE_SPENDING_LABELS.dueBefore} ${dateLabel ?? SAFE_SPENDING_LABELS.nextPaycheck}`;
}

const CLOSING_DAY_UNKNOWN_PREFIX = "card-closing-day-unknown: ";

/** Missing-value copy for a null left caused by a tracked card with no
 * statement closing day: the server reason names the card, and the copy
 * shown where left renders null names it too. Undefined when no such
 * reason is present, so other nulls keep the plain Unavailable text. */
export function closingDayMissingText(
	reasons: readonly string[] | null | undefined,
): string | undefined {
	const names = (reasons ?? [])
		.filter((reason) => reason.startsWith(CLOSING_DAY_UNKNOWN_PREFIX))
		.map((reason) => reason.slice(CLOSING_DAY_UNKNOWN_PREFIX.length))
		.filter((name) => name !== "");
	return names.length
		? `${names.join(", ")} statement closing day unknown`
		: undefined;
}
