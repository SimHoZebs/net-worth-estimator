import { moneyCents } from "@/domain/format.ts";
import { amountText } from "./amountText.ts";
import { SAFE_SPENDING_LABELS as labels } from "./safeSpendingLabels.ts";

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

export type SavingsGoalStatus =
	| { state: "unavailable" }
	| { state: "kept"; keptCents: number; goalCents: number }
	| { state: "partly-kept"; keptCents: number; goalCents: number }
	| { state: "missed"; goalCents: number };

/**
 * Savings-goal status for one paycheck in integer cents. Null when the
 * paycheck has no savings goal; K = G + left for a partly-kept goal.
 */
export function savingsGoalStatus(
	left: number | null,
	savingsGoal: number,
): SavingsGoalStatus | null {
	const leftCents = left == null ? null : moneyCents(left);
	const goalCents = moneyCents(savingsGoal);
	if (goalCents === null || goalCents <= 0) return null;
	if (leftCents === null) return { state: "unavailable" };
	if (leftCents >= 0) {
		return { state: "kept", keptCents: goalCents, goalCents };
	}
	if (leftCents >= -goalCents) {
		return {
			state: "partly-kept",
			keptCents: goalCents + leftCents,
			goalCents,
		};
	}
	return { state: "missed", goalCents };
}

function moneyFromCents(cents: number): string {
	return amountText(cents / 100);
}

export function savingsGoalStatusText(status: SavingsGoalStatus): string {
	switch (status.state) {
		case "unavailable":
			return labels.unavailable;
		case "kept":
			return `${moneyFromCents(status.keptCents)} ${labels.kept}`;
		case "partly-kept":
			return `${moneyFromCents(status.keptCents)} of ${moneyFromCents(status.goalCents)} ${labels.kept}`;
		case "missed":
			return labels.missed;
	}
}

export function savingsGoalToneClass(status: SavingsGoalStatus): string | null {
	if (status.state === "partly-kept") return "text-warning-text";
	if (status.state === "missed") return "text-danger-text";
	return null;
}
