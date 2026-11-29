import {
	accountTransactions,
	type AccountTransaction,
} from "./accountActivity.ts";
import { calendarDayMs } from "./calendarDay.ts";
import { dateLabel, money, monthDay } from "./format.ts";
import type { Account, Transaction } from "./model.ts";
import type { TransactionResult, Projection } from "./result.ts";

export interface LedgerRow {
	transaction: AccountTransaction;
	savedTransaction: Transaction | null;
	failing: boolean;
}

export interface FailureLedger {
	accountName: string;
	accountIcon: Pick<
		Account,
		"id" | "kind" | "color" | "recognizedBusinessKey"
	> | null;
	month: string;
	rows: LedgerRow[];
	overflow: number;
	summary: string;
}

// Peers past this count collapse into "+N more": the list stays a glance,
// and the failing transaction is always shown.
const PEER_CAP = 5;

function monthKey(date: string): string {
	return date.slice(0, 7);
}

function byTime(
	a: { transaction: AccountTransaction },
	b: { transaction: AccountTransaction },
): number {
	return a.transaction.date < b.transaction.date
		? -1
		: a.transaction.date > b.transaction.date
			? 1
			: a.transaction.id < b.transaction.id
				? -1
				: 1;
}

// The failure month as real transaction rows: the same figures the account
// dialog shows, with the failing transaction riding inline. Selection, cap,
// and order live here so the component stays a thin table.
export function failureLedger({
	accounts,
	transactions,
	startDate,
	projection,
	failure,
}: {
	accounts: Account[];
	transactions: Transaction[];
	startDate: string;
	projection: Projection;
	failure: TransactionResult;
}): FailureLedger | null {
	const accountId = failure.fromId ?? failure.toId;
	if (!accountId) return null;
	const account = accounts.find((item) => item.id === accountId);
	const accountName = account?.name ?? "Unknown account";
	const accountIcon = account
		? {
				id: account.id,
				kind: account.kind,
				color: account.color,
				...(account.recognizedBusinessKey
					? { recognizedBusinessKey: account.recognizedBusinessKey }
					: {}),
			}
		: null;
	const month = dateLabel(`${monthKey(failure.date)}-01`);
	const candidates = accountTransactions({
		accountId,
		accounts,
		transactions,
		startDate,
		projection,
	}).filter(
		(transaction) =>
			transaction.source === "projected" &&
			monthKey(transaction.date) === monthKey(failure.date),
	);
	const failing = candidates.find(
		(transaction) =>
			transaction.transactionId === failure.transactionId &&
			transaction.date === failure.date,
	);
	const peers = candidates.filter((transaction) => transaction !== failing);
	const shown =
		peers.length > PEER_CAP
			? [...peers]
					.sort((a, b) => {
						const failureMs = calendarDayMs(failure.date) ?? 0;
						const aMs = calendarDayMs(a.date) ?? 0;
						const bMs = calendarDayMs(b.date) ?? 0;
						return (
							Math.abs(aMs - failureMs) - Math.abs(bMs - failureMs) ||
							(a.date < b.date ? -1 : a.date > b.date ? 1 : 0) ||
							(a.id < b.id ? -1 : 1)
						);
					})
					.slice(0, PEER_CAP)
			: peers;
	const transactionsById = new Map(transactions.map((item) => [item.id, item]));
	const toRow = (
		transaction: AccountTransaction,
		isFailing: boolean,
	): LedgerRow => ({
		transaction,
		savedTransaction: transactionsById.get(transaction.transactionId) ?? null,
		failing: isFailing,
	});
	const rows = [
		...shown.map((transaction) => toRow(transaction, false)),
		...(failing ? [toRow(failing, true)] : []),
	].sort(byTime);
	const overflow = peers.length - shown.length;
	const signed = (transaction: AccountTransaction) =>
		`${transaction.amount === 0 ? "" : transaction.direction === "in" ? "+" : "−"}${money(transaction.amount)}`;
	const summary =
		`${accountName} during ${month}: ` +
		rows
			.map(
				({ transaction, failing: isFailing }) =>
					`${transaction.name} ${monthDay(transaction.date)} ${signed(transaction)}` +
					(isFailing
						? `, short ${money(failure.fulfillment?.unfulfilledAmount ?? 0)}`
						: ""),
			)
			.join("; ") +
		(overflow > 0 ? `; plus ${overflow} more` : "") +
		".";
	return { accountName, accountIcon, month, rows, overflow, summary };
}
