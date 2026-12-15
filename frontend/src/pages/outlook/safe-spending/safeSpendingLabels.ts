export const SAFE_SPENDING_LABELS = {
	title: "Safe spending",
	settings: "Safe spending settings",
	detailView: "Safe spending detail view",
	automaticFollows: "Automatic follows new cards and accounts.",
	cashAccounts: "Cash accounts",
	spareCash: "Spare cash",
	todaysPaycheck: "Today's paycheck",
	leftForCardSpending: "Left for card spending",
	fromIncome: "From income",
	afterSavingsGoal: "After savings goal",
	withCash: "With cash",
	savingsGoal: "Savings goal",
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

function closingDayNames(
	reasons: readonly string[] | null | undefined,
): string[] {
	return (reasons ?? [])
		.filter((reason) => reason.startsWith(CLOSING_DAY_UNKNOWN_PREFIX))
		.map((reason) => reason.slice(CLOSING_DAY_UNKNOWN_PREFIX.length))
		.filter((name) => name !== "");
}

/** Missing-value copy for a null left caused by a tracked card with no
 * statement closing day: the server reason names the card, and the copy
 * shown where left renders null names it too. Undefined when no such
 * reason is present, so other nulls keep the plain Unavailable text. */
export function closingDayMissingText(
	reasons: readonly string[] | null | undefined,
): string | undefined {
	const names = closingDayNames(reasons);
	return names.length
		? `${names.join(", ")} statement closing day unknown`
		: undefined;
}

/** One message per summary reason code, each a single sentence stating one
 * failure and one action. Amount slots themselves keep the plain
 * Unavailable text (the Left columns keep the closing-day naming above);
 * surfaces list these messages once in a warning note instead. */
export const SAFE_SPENDING_REASON_MESSAGES = {
	"cash-accounts-missing":
		"No cash account is selected, so cash is unknown; select a cash account in Configure.",
	"cash-baseline-missing":
		"Cash is unknown because a selected cash account has no balance check, so add a balance check for that account.",
	"posted-routing-unknown":
		"Cash is unknown because a recorded payment goes to more than one account, so change that payment to one account.",
	"posted-amount-unavailable":
		"Cash is unknown because a recorded payment amount cannot be read, so fix that payment amount.",
	"payday-unavailable":
		"The next paycheck is unknown, so select an income schedule in Configure.",
	"income-unavailable":
		"A selected income schedule amount cannot be read, so fix that schedule amount.",
	"obligation-routing-unknown":
		"A bill amount is unknown because its destination includes a cash account, so change the bill destination.",
	"obligation-amount-unavailable":
		"A bill amount cannot be read, so fix the bill amount.",
	"negative-obligation-amount":
		"A bill amount is below zero, so change it to zero or more.",
	"statement-balance-unavailable":
		"A closed statement balance cannot be read from balance checks, so add a balance check for that card.",
	"statement-estimate-unavailable":
		"An open or scheduled statement amount cannot be read, so add an opening balance check or fix the card charges and payments in that period.",
} as const;

export type SafeSpendingReasonMessageCode =
	keyof typeof SAFE_SPENDING_REASON_MESSAGES;

/** A surface whose shown amounts the summary reasons can null. Planned
 * purchases shows paycheck amounts and With cash lows, but no spare cash or
 * due-before total, so a missing next paycheck is not listed there. */
export type SafeSpendingReasonSurface = "card" | "details" | "purchases";

/** The distinct reason messages a surface warning note lists, most
 * fundamental cause first: cash accounts and baseline, posted cash,
 * closing day, paycheck income, bills, then statements. Every listed
 * reason nulls a value shown on the card and on Details; Planned purchases
 * omits only the missing-next-paycheck reason, which nulls no paycheck
 * amount or With cash low it shows. Empty when no known reason is present. */
export function reasonNoteMessages(
	reasons: readonly string[] | null | undefined,
	surface: SafeSpendingReasonSurface,
): string[] {
	const present = new Set(reasons ?? []);
	const messages: string[] = [];
	const add = (code: SafeSpendingReasonMessageCode) => {
		if (present.has(code)) messages.push(SAFE_SPENDING_REASON_MESSAGES[code]);
	};
	add("cash-accounts-missing");
	add("cash-baseline-missing");
	add("posted-routing-unknown");
	add("posted-amount-unavailable");
	for (const name of closingDayNames(reasons)) {
		messages.push(
			`${name} has no statement closing day, so set a statement closing day for that card.`,
		);
	}
	if (surface !== "purchases") add("payday-unavailable");
	add("income-unavailable");
	add("obligation-routing-unknown");
	add("obligation-amount-unavailable");
	add("negative-obligation-amount");
	add("statement-balance-unavailable");
	add("statement-estimate-unavailable");
	return messages;
}
