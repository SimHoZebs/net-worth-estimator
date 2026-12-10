import type { TransactionCategoryOutputBodyCategory } from "../api/generated/model/transactionCategoryOutputBodyCategory.ts";

/**
 * Category keys on the categorize contract come from the generated enum,
 * and this map owns display copy for them: Record exhaustiveness makes a
 * missing label for a new categorize-response key a compile error. Labels
 * rendered for saved transaction rows use the plain-string row category
 * instead, which deliberately falls back to the raw key for any key the
 * label map does not know.
 */
export type TransactionCategory = TransactionCategoryOutputBodyCategory;

export const transactionCategoryLabels: Record<TransactionCategory, string> = {
	INCOME: "Income",
	TRANSFER_IN: "Transfer in",
	TRANSFER_OUT: "Transfer out",
	LOAN_PAYMENTS: "Loan payments",
	BANK_FEES: "Bank fees",
	ENTERTAINMENT: "Entertainment",
	FOOD_AND_DRINK: "Food & drink",
	GENERAL_MERCHANDISE: "General merchandise",
	HOME_IMPROVEMENT: "Home improvement",
	MEDICAL: "Medical",
	PERSONAL_CARE: "Personal care",
	GENERAL_SERVICES: "General services",
	GOVERNMENT_AND_NON_PROFIT: "Government & nonprofit",
	TRANSPORTATION: "Transportation",
	TRAVEL: "Travel",
	RENT_AND_UTILITIES: "Rent & utilities",
};

export type TransactionCategorySource = "bank" | "inferred" | "user";

export const transactionCategoryOptions = Object.entries(
	transactionCategoryLabels,
).map(([value, label]) => ({ value: value as TransactionCategory, label }));

export function transactionCategoryLabel(
	category: string | null | undefined,
): string | null {
	if (!category) return null;
	return transactionCategoryLabels[category as TransactionCategory] ?? category;
}

export function transactionCategorySourceOf(
	source: string | null | undefined,
): TransactionCategorySource | null {
	return source === "bank" || source === "inferred" || source === "user"
		? source
		: null;
}

export function transactionCategorySourceLabel(
	source: TransactionCategorySource | null,
): string {
	switch (source) {
		case "bank":
			return "From your bank";
		case "inferred":
			return "Suggested";
		case "user":
			return "Set by you";
		default:
			return "Not categorized";
	}
}
