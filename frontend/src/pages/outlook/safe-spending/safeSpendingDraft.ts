import type { SafeSpendingSettings } from "@/api/contracts.ts";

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

/** Only the two account selections are owner inputs in the simplified view. */
export function sameSafeSpendingSettings(
	left: SafeSpendingSettings,
	right: SafeSpendingSettings,
): boolean {
	return (
		sameAccountIds(left.accountIds, right.accountIds) &&
		sameIdSelection(left.spendingAccountIds, right.spendingAccountIds)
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
