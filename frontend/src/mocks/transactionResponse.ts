import type { FinancialModel } from "../api/contracts.ts";

// Cache priming and HTTP responses share the same raw row and ownership flags.
export function transactionResponse(
	transaction: FinancialModel["transactions"][number],
) {
	const stamp = transaction.transactionTime || transaction.postedTime;
	return {
		...transaction,
		annualIncreasePercent: 0,
		destinations: transaction.destinations ?? null,
		endDate: null,
		sourceAccountId: transaction.sourceAccountId ?? null,
		startDate: stamp ? new Date(stamp * 1000).toISOString().slice(0, 10) : "",
		syncOwned: Boolean(transaction.source && transaction.source !== "user"),
		source: transaction.source ?? "user",
	};
}
