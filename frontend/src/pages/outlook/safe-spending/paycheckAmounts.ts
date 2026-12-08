import { moneyCents } from "@/domain/format.ts";

/**
 * From income in integer cents: served left plus the per-paycheck savings
 * goal. Null when left or either cent amount is unknown.
 */
export function fromIncomeCents(
	left: number | null | undefined,
	savingsGoal: number,
): number | null {
	if (left == null) return null;
	const leftCents = moneyCents(left);
	const savingsGoalCents = moneyCents(savingsGoal);
	if (leftCents === null || savingsGoalCents === null) return null;
	return leftCents + savingsGoalCents;
}

/**
 * Value tone for After savings goal (served `left`). Warning when spending
 * only eats into the savings goal (left below zero while From income is
 * still zero or more); undefined otherwise, so BudgetAmount keeps its
 * danger tone once From income is below zero and no tone at or above zero.
 */
export function afterSavingsGoalToneClass(
	left: number | null | undefined,
	savingsGoal: number,
): string | undefined {
	if (left == null || left >= 0) return undefined;
	const income = fromIncomeCents(left, savingsGoal);
	return income !== null && income >= 0 ? "text-warning-text" : undefined;
}
