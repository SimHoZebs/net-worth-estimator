import type { SafeSpendingSettings } from "@/api/contracts.ts";

export const SAFE_SPENDING_NUMERIC_FIELDS = [
	{
		key: "cardPayoffDay",
		label: "Card payoff day of month",
		min: 1,
		max: 31,
		step: 1,
	},
] as const;

export type SafeSpendingNumericKey =
	(typeof SAFE_SPENDING_NUMERIC_FIELDS)[number]["key"];
export type SafeSpendingNumericInputs = Record<SafeSpendingNumericKey, string>;

export function safeSpendingNumericInputs(
	settings: SafeSpendingSettings,
): SafeSpendingNumericInputs {
	const inputs = {} as SafeSpendingNumericInputs;
	for (const { key } of SAFE_SPENDING_NUMERIC_FIELDS)
		inputs[key] = String(settings[key]);
	return inputs;
}

function draftNumber(value: string): number {
	return value.trim() === "" ? Number.NaN : Number(value);
}

export function dirtySafeSpendingNumericFields(
	baseline: SafeSpendingSettings,
	inputs: SafeSpendingNumericInputs,
): Record<SafeSpendingNumericKey, boolean> {
	const dirty = {} as Record<SafeSpendingNumericKey, boolean>;
	for (const { key } of SAFE_SPENDING_NUMERIC_FIELDS)
		dirty[key] = draftNumber(inputs[key]) !== baseline[key];
	return dirty;
}

export function applySafeSpendingNumericInputs(
	settings: SafeSpendingSettings,
	inputs: SafeSpendingNumericInputs,
): SafeSpendingSettings {
	const next = { ...settings };
	for (const { key } of SAFE_SPENDING_NUMERIC_FIELDS)
		next[key] = Number(inputs[key]);
	return next;
}

export function sameIds(
	left: readonly string[],
	right: readonly string[],
): boolean {
	const ids = new Set(left);
	return ids.size === new Set(right).size && right.every((id) => ids.has(id));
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
