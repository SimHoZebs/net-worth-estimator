import type { SafeSpendingSettings } from "@/api/contracts.ts";

export const SAFE_SPENDING_NUMERIC_FIELDS = [
	{ key: "cycleStartDay", label: "Cycle start day", min: 1, max: 31, step: 1 },
	{
		key: "cardPayoffDay",
		label: "Card payoff day of month",
		min: 1,
		max: 31,
		step: 1,
	},
	{
		key: "savingsTarget",
		label: "Monthly savings goal ($)",
		min: 0,
		step: 0.01,
	},
] as const;

export type SafeSpendingNumericKey =
	(typeof SAFE_SPENDING_NUMERIC_FIELDS)[number]["key"];
export type SafeSpendingNumericInputs = Record<SafeSpendingNumericKey, string>;

export function safeSpendingNumericInputs(
	settings: SafeSpendingSettings,
): SafeSpendingNumericInputs {
	return {
		cycleStartDay: String(settings.cycleStartDay),
		cardPayoffDay: String(settings.cardPayoffDay),
		savingsTarget: String(settings.savingsTarget),
	};
}

function draftNumber(value: string): number {
	return value.trim() === "" ? Number.NaN : Number(value);
}

export function dirtySafeSpendingNumericFields(
	baseline: SafeSpendingSettings,
	inputs: SafeSpendingNumericInputs,
): Record<SafeSpendingNumericKey, boolean> {
	return {
		cycleStartDay: draftNumber(inputs.cycleStartDay) !== baseline.cycleStartDay,
		cardPayoffDay: draftNumber(inputs.cardPayoffDay) !== baseline.cardPayoffDay,
		savingsTarget: draftNumber(inputs.savingsTarget) !== baseline.savingsTarget,
	};
}

export function applySafeSpendingNumericInputs(
	settings: SafeSpendingSettings,
	inputs: SafeSpendingNumericInputs,
): SafeSpendingSettings {
	return {
		...settings,
		cycleStartDay: Number(inputs.cycleStartDay),
		cardPayoffDay: Number(inputs.cardPayoffDay),
		savingsTarget: Number(inputs.savingsTarget),
	};
}

export function sameIds(
	left: readonly string[],
	right: readonly string[],
): boolean {
	const ids = new Set(left);
	return ids.size === new Set(right).size && right.every((id) => ids.has(id));
}

function sameIdSelection(
	left: readonly string[] | null,
	right: readonly string[] | null,
): boolean {
	return sameIds(left ?? [], right ?? []);
}

function sameAccountIds(
	left: readonly string[] | null,
	right: readonly string[] | null,
): boolean {
	if (left === null || right === null) return left === right;
	return sameIds(left, right);
}

export function sameSafeSpendingSettings(
	left: SafeSpendingSettings,
	right: SafeSpendingSettings,
): boolean {
	return (
		left.cycleStartDay === right.cycleStartDay &&
		left.cardPayoffDay === right.cardPayoffDay &&
		left.savingsTarget === right.savingsTarget &&
		sameAccountIds(left.cardAccountIds, right.cardAccountIds) &&
		sameIdSelection(left.cashAccountIds, right.cashAccountIds) &&
		sameIds(left.incomeScheduleIds, right.incomeScheduleIds) &&
		sameIdSelection(left.billScheduleIds, right.billScheduleIds)
	);
}

export function changedIds(
	baseline: readonly string[],
	draft: readonly string[],
): Set<string> {
	const baselineIds = new Set(baseline);
	const draftIds = new Set(draft);
	return new Set([
		...baseline.filter((id) => !draftIds.has(id)),
		...draft.filter((id) => !baselineIds.has(id)),
	]);
}
