/** TERMS section I exact labels for planned-purchase outcomes. */
export const PURCHASE_REASON_LABELS: Record<string, string> = {
	/** blocked */
	blocked: "Blocked by a higher priority purchase",
	/** funding-account-outside-safe-spending */
	"funding-account-outside-safe-spending":
		"Funding account isn't in Safe Spending",
	/** unknown */
	unknown: "Unavailable",
	/** beyond-ledger */
	"beyond-ledger": "Doesn't fit in the next 12 months",
	/** set-aside-too-large */
	"set-aside-too-large": "Set-aside is larger than a paycheck can spare",
	/** cash-short */
	"cash-short": "Cash is already short before a scheduled payment",
};

/** `blocked` label variant naming the blocker (not in TERMS; see report). */
export const blockedByLabel = (blockerName: string): string =>
	`Blocked by ${blockerName}`;

export function purchaseReasonLabel(
	reason: string | null | undefined,
	blockerName?: string | null,
): string {
	if (!reason) return "";
	if (reason === "blocked" && blockerName) return blockedByLabel(blockerName);
	return PURCHASE_REASON_LABELS[reason] ?? reason;
}

/** Largest positive `left` among published paychecks; null when none. */
export function maxPositiveLeft(
	paychecks: readonly { left: number | null | undefined }[] | null | undefined,
): number | null {
	let best: number | null = null;
	for (const paycheck of paychecks ?? []) {
		const left = paycheck.left;
		if (typeof left === "number" && Number.isFinite(left) && left > 0) {
			if (best == null || left > best) best = left;
		}
	}
	return best;
}

export const BEYOND_LEDGER_SECOND_LINE_PREFIX =
	"The most any paycheck can take is";
