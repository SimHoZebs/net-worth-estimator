import type { TransferLink } from "@/api/generated/model/transferLink.ts";
import type { SafeSpendingPaycheck } from "@/api/generated/model/safeSpendingPaycheck.ts";
import type { SafeSpendingSummary } from "@/api/generated/model/safeSpendingSummary.ts";
import {
	accountTransactions,
	type AccountTransaction,
} from "@/domain/accountActivity.ts";
import {
	categoryGroup,
	transactionCategoryLabels,
} from "@/domain/categories.ts";
import { isoDate, moneyCents, roundMoney } from "@/domain/format.ts";
import type { Account, Transaction } from "@/domain/model.ts";
import {
	DEFAULT_TRANSACTION_ORDER,
	sortTransactionsByDate,
	type TransactionOrder,
} from "@/domain/transactionSort.ts";

/** The server-owned received-period start plus the paycheck ledger that carries
 * each tracked card's open statement start. */
export type ActivityWindow = Pick<
	SafeSpendingSummary,
	"periodStart" | "cashAsOf" | "paychecks"
>;

export interface SafeSpendingActivitySummary {
	total: number | null;
	byCard: { id: string; name: string; amount: number | null }[];
}

export interface SafeSpendingActivity {
	spending: AccountTransaction[];
	cashPayments: AccountTransaction[];
	summary: SafeSpendingActivitySummary;
	cashPaymentsTotal: number | null;
	count: number;
}

const roundCents = roundMoney;

function isSpendCategory(category: string | null | undefined): boolean {
	if (category == null || !Object.hasOwn(transactionCategoryLabels, category))
		return false;
	const group = categoryGroup(category);
	return (
		group !== "INCOME" && group !== "TRANSFER_IN" && group !== "TRANSFER_OUT"
	);
}

function transferEdgeKey(link: TransferLink): string {
	return JSON.stringify([link.legA, link.legB].sort());
}

/** The summary owns a UTC calendar day, not an exact evidence instant. */
function activityUtcDay(saved: Transaction, fallback: string): string {
	const instant = saved.transactionTime;
	if (typeof instant !== "number" || !Number.isFinite(instant)) return fallback;
	const date = new Date(instant * 1000);
	return Number.isFinite(date.getTime()) ? isoDate(date) : fallback;
}

function activityRow({
	row,
	saved,
	transfer,
}: {
	row: AccountTransaction;
	saved: Transaction;
	transfer: boolean;
}): AccountTransaction {
	const direction = saved.fromId ? ("out" as const) : ("in" as const);
	const refund = direction === "in" && isSpendCategory(saved.category);
	const instant = saved.transactionTime;
	return {
		...row,
		direction,
		flow: transfer ? "transfer" : row.flow,
		sortDate:
			typeof instant === "number" && Number.isFinite(instant)
				? new Date(instant * 1000).toISOString()
				: row.date,
		spendingAmount: transfer
			? 0
			: direction === "out"
				? row.amount
				: refund
					? -row.amount
					: 0,
		spendingAmountUnknown:
			!transfer &&
			saved.category !== "INCOME" &&
			(direction === "out" || refund) &&
			saved.amountKnown === false,
	};
}

function knownTotal(
	rows: readonly AccountTransaction[],
	amountOf: (row: AccountTransaction) => number,
	unknown: (row: AccountTransaction) => boolean,
): number | null {
	if (rows.some(unknown)) return null;
	let cents = 0;
	for (const row of rows) {
		// Shared shortest-string cent conversion; an unrepresentable amount
		// makes the total unknown, never zero.
		const rowCents = moneyCents(amountOf(row));
		if (rowCents === null) return null;
		cents += rowCents;
	}
	return roundCents(cents / 100);
}

function sortRows(
	rows: readonly AccountTransaction[],
	order: TransactionOrder,
): AccountTransaction[] {
	return sortTransactionsByDate({
		items: rows,
		getDate: (row) => row.sortDate ?? row.date,
		getId: (row) => row.id,
		order,
	});
}

/** The earliest open statement start per tracked card across the ledger. A
 * card's spending runs from that statement's start through the cash cut. */
export function openStatementStartByCard(
	paychecks: SafeSpendingPaycheck[] | null | undefined,
): Map<string, string> {
	const starts = new Map<string, string>();
	for (const paycheck of paychecks ?? []) {
		for (const statement of paycheck.statements ?? []) {
			if (statement.kind !== "open") continue;
			const known = starts.get(statement.cardAccountId);
			if (known === undefined || statement.start < known)
				starts.set(statement.cardAccountId, statement.start);
		}
	}
	return starts;
}

/**
 * Recorded activity for the server-owned received period. Card spending
 * runs from each tracked card's open statement start through the full
 * `cashAsOf` UTC day; cash rows run from `periodStart` through `cashAsOf`.
 * This adapter only selects and groups saved rows for display; it does not
 * recreate allowance, bill, payoff, or threshold calculations.
 */
export function buildSafeSpendingActivity({
	accounts,
	transactions,
	trackedIds,
	spendingIds,
	summary,
	transferLinks = [],
	order = DEFAULT_TRANSACTION_ORDER,
}: {
	accounts: Account[];
	transactions: Transaction[];
	trackedIds: string[];
	spendingIds: string[];
	summary: ActivityWindow;
	transferLinks?: TransferLink[];
	order?: TransactionOrder;
}): SafeSpendingActivity {
	const savedById = new Map(transactions.map((row) => [row.id, row]));
	const accountById = new Map(accounts.map((account) => [account.id, account]));
	const cardIds = [...new Set(trackedIds)];
	const cashIds = [...new Set(spendingIds)];
	const openStarts = openStatementStartByCard(summary.paychecks);
	const linkById = new Map<string, TransferLink>();
	for (const link of transferLinks) {
		linkById.set(link.legA, link);
		linkById.set(link.legB, link);
	}

	const spendingById = new Map<string, AccountTransaction>();
	const cashByEdge = new Map<string, AccountTransaction>();
	const selections = [
		...cardIds.map((accountId) => ({
			accountId,
			cash: false,
			start: openStarts.get(accountId) ?? summary.periodStart,
		})),
		...cashIds.map((accountId) => ({
			accountId,
			cash: true,
			start: summary.periodStart,
		})),
	];
	for (const { accountId, cash, start } of selections) {
		for (const row of accountTransactions({
			accountId,
			accounts,
			transactions,
			startDate: summary.cashAsOf,
		})) {
			const saved = savedById.get(row.transactionId);
			const day = saved ? activityUtcDay(saved, row.date) : row.date;
			if (
				!saved ||
				saved.kind !== "transaction" ||
				row.source !== "historical" ||
				saved.void ||
				(!saved.enabled && !saved.pending) ||
				day < start ||
				day > summary.cashAsOf
			)
				continue;
			const link = linkById.get(saved.id);
			const transfer = Boolean(saved.fromId && saved.toId) || Boolean(link);
			const activity = activityRow({ row, saved, transfer });
			if (transfer) {
				// Cash payments are the outgoing cash leg. The opposite card or
				// cash leg remains inspectable through its confirmed link without
				// being counted or rendered a second time.
				if (!cash || activity.direction !== "out") continue;
				const key = link ? transferEdgeKey(link) : saved.id;
				if (!cashByEdge.has(key)) cashByEdge.set(key, activity);
				continue;
			}
			if (
				saved.category === "INCOME" ||
				(activity.direction === "in" && !isSpendCategory(saved.category))
			)
				continue;
			if (!spendingById.has(saved.id)) spendingById.set(saved.id, activity);
		}
	}

	const spending = sortRows([...spendingById.values()], order);
	const cashPayments = sortRows([...cashByEdge.values()], order);
	const byCard = cardIds.map((id) => {
		const rows = spending.filter((row) => {
			const saved = savedById.get(row.transactionId);
			return saved?.fromId === id || saved?.toId === id;
		});
		return {
			id,
			name: accountById.get(id)?.name ?? id,
			amount: knownTotal(
				rows,
				(row) => row.spendingAmount ?? 0,
				(row) => row.spendingAmountUnknown === true,
			),
		};
	});
	return {
		spending,
		cashPayments,
		summary: {
			total: knownTotal(
				spending,
				(row) => row.spendingAmount ?? 0,
				(row) => row.spendingAmountUnknown === true,
			),
			byCard,
		},
		cashPaymentsTotal: knownTotal(
			cashPayments,
			(row) => row.amount,
			(row) => savedById.get(row.transactionId)?.amountKnown === false,
		),
		count: spending.length + cashPayments.length,
	};
}
