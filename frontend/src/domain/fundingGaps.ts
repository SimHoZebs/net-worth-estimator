import type { Transaction } from "./model.ts";
import type { Projection } from "./result.ts";

export type FundingTransactionKind =
	| "income"
	| "housing"
	| "utilities"
	| "groceries"
	| "insurance"
	| "repair"
	| "transfer"
	| "tax"
	| "education"
	| "other";

export interface FundingGapAccount {
	id: string;
	name: string;
}

export interface FundingGapTransaction {
	id: string;
	date: string;
	name: string;
	/** Positive = money enters funding account; negative = money leaves. */
	amount: number;
	kind: FundingTransactionKind;
	counterpartAccountName?: string;
}

export interface FundingGap {
	id: string;
	date: string;
	name: string;
	fundingAccount: FundingGapAccount;
	openingBalance: number;
	requiredAmount: number;
	availableAmount: number;
	unfulfilledAmount: number;
	windowStartDate: string;
	/** Execution order, same-day order significant. Never re-sort. */
	transactions: FundingGapTransaction[];
	currency?: string;
}

export interface FundingGapRow extends FundingGapTransaction {
	balanceAfter: number;
}

export interface FundingGapSummary {
	available: number;
	shortfall: number;
	coveredAmount: number;
	coveragePercent: number;
	projectedBalanceIfExecuted: number;
	moneyIn: number;
	moneyOut: number;
	rows: FundingGapRow[];
}

export function summarizeFundingGap(gap: FundingGap): FundingGapSummary {
	let balance = gap.openingBalance;
	let moneyIn = 0;
	let moneyOut = 0;
	const rows = gap.transactions.map((transaction) => {
		balance += transaction.amount;
		if (transaction.amount >= 0) moneyIn += transaction.amount;
		else moneyOut -= transaction.amount;
		return { ...transaction, balanceAfter: balance };
	});
	const shortfall = gap.unfulfilledAmount;
	const coveredAmount = Math.max(0, gap.requiredAmount - shortfall);
	return {
		available: gap.availableAmount,
		shortfall,
		coveredAmount,
		coveragePercent:
			gap.requiredAmount > 0 ? (100 * coveredAmount) / gap.requiredAmount : 100,
		projectedBalanceIfExecuted: balance - gap.requiredAmount,
		moneyIn,
		moneyOut,
		rows,
	};
}

export function orderedFundingGaps(gaps: FundingGap[]): FundingGap[] {
	return [...gaps].sort((a, b) => a.date.localeCompare(b.date));
}

function kindFor(
	category: string | null | undefined,
	flow: string,
): FundingTransactionKind {
	switch (category) {
		case "INCOME":
			return "income";
		case "TRANSFER_IN":
		case "TRANSFER_OUT":
			return "transfer";
		case "RENT_AND_UTILITIES":
			return "housing";
		case "FOOD_AND_DRINK":
			return "groceries";
		case "HOME_IMPROVEMENT":
			return "repair";
		case "GOVERNMENT_AND_NON_PROFIT":
			return "tax";
		default:
			break;
	}
	if (flow === "transfer") return "transfer";
	if (flow === "income") return "income";
	return "other";
}

/**
 * Present the backend's server-owned funding-gap evidence. The ledger
 * explains the result; it never decides fundability: only events the
 * server assessed as reportable unfulfilled carry evidence.
 */
export function deriveFundingGaps({
	transactions,
	projection,
	transactionIds = null,
}: {
	transactions: Transaction[];
	projection: Projection | null;
	transactionIds?: readonly string[] | null;
}): FundingGap[] {
	if (!projection) return [];
	const selectedIds = transactionIds === null ? null : new Set(transactionIds);
	const categoryById = new Map(
		transactions.map((transaction) => [
			transaction.id,
			transaction.category ?? null,
		]),
	);
	// Count duplicate failures per transaction and date. The count keeps the
	// React key unique without renumbering unrelated gaps on a refresh.
	const occurrenceByKey = new Map<string, number>();
	return projection.transactions.flatMap((transaction): FundingGap[] => {
		const evidence = transaction.fundingGap;
		if (!evidence) return [];
		if ((transaction.fulfillment?.unfulfilledAmount ?? 0) <= 0) return [];
		if (selectedIds !== null && !selectedIds.has(transaction.transactionId))
			return [];
		const baseKey = `${transaction.transactionId}\u0000${transaction.date}`;
		const occurrence = occurrenceByKey.get(baseKey) ?? 0;
		occurrenceByKey.set(baseKey, occurrence + 1);
		return [
			{
				// Fragments may share a rule and date; the per-key count keeps gap keys distinct.
				id: `${transaction.transactionId}-${transaction.date}-${occurrence}`,
				date: transaction.date,
				name: transaction.name,
				fundingAccount: {
					id: evidence.fundingAccountId,
					name: evidence.fundingAccountName,
				},
				openingBalance: evidence.openingBalance,
				requiredAmount: evidence.requiredAmount,
				availableAmount: evidence.availableAmount,
				unfulfilledAmount: evidence.unfulfilledAmount,
				windowStartDate: evidence.windowStartDate,
				transactions: evidence.entries.map((entry) => ({
					id: entry.id,
					date: entry.date,
					name: entry.name,
					amount: entry.amount,
					kind: kindFor(
						categoryById.get(entry.transactionId) ?? null,
						entry.flow,
					),
					...(entry.counterpartAccountName
						? { counterpartAccountName: entry.counterpartAccountName }
						: {}),
				})),
			},
		];
	});
}
