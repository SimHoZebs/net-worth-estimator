export const SAFE_SPENDING_LABELS = {
	title: "Safe spending",
	transactions: "Transactions",
	safeToSpend: "Safe to spend",
	cashAccounts: "Cash accounts",
	unavailable: "Unavailable",
	cashEvidence: "Cash evidence",
	cashOnHand: "Cash on hand",
	cashUnverified: "Cash balance missing",
	billsAndPayments: "Bills and payments",
	cardStatements: "Card statements",
	noCashEvidence: "No cash evidence for the selected accounts.",
} as const;

export function transactionLabel(count?: number): string {
	if (count == null) return SAFE_SPENDING_LABELS.transactions;
	return `${count} ${count === 1 ? "transaction" : "transactions"}`;
}

/** The wire status is a code; the status line reads as a short evidence state. */
export function safeSpendingStatusText(
	status: string | null | undefined,
): string {
	switch (status) {
		case "available":
			return "Cash evidence available";
		case "uncertain":
			return "Cash evidence incomplete";
		case "unavailable":
			return "Cash evidence unavailable";
		default:
			return "Cash evidence status unavailable";
	}
}

const REASON_TEXT: Record<string, string> = {
	"posted-routing-unknown": "A posted payment has an unknown destination.",
	"posted-amount-unavailable": "A posted amount could not be verified.",
	"cash-baseline-missing": "A selected account has no cash observation.",
	"pending-after-baseline-coverage-unknown":
		"A pending payment after the cash observation needs review.",
	"pending-hold-coverage-unknown": "A pending hold needs review.",
	"possible-pending-payment-overlap": "Possible pending payment overlap",
	"posted-hold-coverage-unknown": "A posted hold needs review.",
	"cash-accounts-missing": "No cash accounts are selected.",
	"obligation-routing-unknown": "An obligation has an unknown destination.",
	"obligation-amount-unavailable": "An obligation amount is unavailable.",
	"negative-obligation-amount": "An obligation has an invalid amount.",
};

/** Unknown codes stay generic instead of being printed as raw server codes. */
export function safeSpendingReasonText(reason: string): string {
	return REASON_TEXT[reason] ?? "Some cash evidence is incomplete.";
}
