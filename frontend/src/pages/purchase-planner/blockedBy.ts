import type { PlannedPurchaseSummary } from "@/api/generated/model/plannedPurchaseSummary.ts";

/** Reasons that do NOT hold the queue: not a blocker. */
export const NON_BLOCKING_UNPLACED_REASONS = new Set([
	"funding-account-outside-safe-spending",
	"blocked",
]);

/**
 * One rule: name of the first earlier purchase in queue order whose reason
 * blocks — `unplaced` with any reason other than
 * `funding-account-outside-safe-spending` or `blocked`. Used by the row, the
 * inspector and the editor preview. Returns null when not `blocked` or no
 * blocking earlier purchase is found.
 */
export function blockedByName(
	placement: PlannedPurchaseSummary | null,
	ordered: readonly PlannedPurchaseSummary[],
	nameById: Map<string, string>,
): string | null {
	if (placement?.status !== "unplaced" || placement.reason !== "blocked")
		return null;
	const myIndex = ordered.findIndex(
		(entry) => entry.purchaseId === placement.purchaseId,
	);
	const earlier = myIndex === -1 ? ordered.length : myIndex;
	for (let index = 0; index < earlier; index += 1) {
		const entry = ordered[index]!;
		if (entry.status !== "unplaced") continue;
		if (NON_BLOCKING_UNPLACED_REASONS.has(entry.reason ?? "")) continue;
		return nameById.get(entry.purchaseId) ?? null;
	}
	return null;
}
