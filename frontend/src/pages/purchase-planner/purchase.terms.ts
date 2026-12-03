/** TERMS section I exact labels for planned purchases, verbatim. */
export const FUNDING_MODE_LABELS = {
	/** Buy from one paycheck (default; `setAsidePerPaycheck` null). */
	buyFromOnePaycheck: "Buy from one paycheck",
	/** Save over time (`setAsidePerPaycheck` set). */
	saveOverTime: "Save over time",
	/** Per-paycheck set-aside amount. */
	amountPerPaycheck: "Amount per paycheck",
} as const;

export const PURCHASE_LABELS = {
	/** The shared paycheck segment. */
	plannedPurchases: "Planned purchases",
	/** Inspector actions. */
	edit: "Edit",
	remove: "Remove",
	boughtIt: "Bought it",
	/** Sections. */
	unplaced: "Unplaced",
	excluded: "Excluded",
	/** The second queue view. */
	priority: "Priority",
	/** Default view. */
	paychecks: "Paychecks",
	/** Header action. */
	addPurchase: "Add purchase",
	/** Editor preview states. */
	previewPending: "Checking your paychecks…",
	/** Empty state. */
	emptyState:
		"Add a purchase to see which paycheck can cover it and what it leaves you",
} as const;
