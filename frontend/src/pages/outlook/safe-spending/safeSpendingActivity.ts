import type { SafeSpendingSummary } from "@/api/generated/model/safeSpendingSummary.ts";
import type { SpendingActivity } from "@/api/generated/model/spendingActivity.ts";
import type { SpendingActivityRow } from "@/api/generated/model/spendingActivityRow.ts";
import type { SpendingReview } from "@/api/generated/model/spendingReview.ts";
import {
	excludedBadgeLabel,
	externalCounterpartyName,
	isExcluded,
	type AccountTransaction,
} from "@/domain/accountActivity.ts";
import {
	destinationIdsOf,
	type Account,
	type Transaction,
} from "@/domain/model.ts";
import {
	sortTransactionsByDate,
	type TransactionOrder,
} from "@/domain/transactionSort.ts";

/** The summary fields the Details caption and cash subtitle read. */
export type ActivityWindow = Pick<
	SafeSpendingSummary,
	"periodStart" | "cashAsOf"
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

function accountNames(accounts: readonly Account[]): Map<string, string> {
	return new Map(accounts.map((account) => [account.id, account.name]));
}

function counterpartyOf({
	row,
	saved,
	names,
}: {
	row: SpendingActivityRow;
	saved: Transaction | undefined;
	names: Map<string, string>;
}): { counterparty: string; from: string; to: string } {
	// Saved rows arrive display-remapped (grouped accounts fold to their
	// display account), so their endpoints name the accounts list this
	// adapter renders against; server endpoints are raw IDs used only
	// when no saved row exists to join.
	const sourceId = saved ? saved.fromId : (row.sourceAccountId ?? null);
	const destinations = saved
		? destinationIdsOf(saved)
		: (row.destinations ?? []);
	const from = sourceId
		? (names.get(sourceId) ?? "Unknown account")
		: externalCounterpartyName("in");
	const firstDestination = destinations[0];
	const to = firstDestination
		? (names.get(firstDestination) ?? "Unknown account")
		: externalCounterpartyName("out");
	return {
		from,
		to,
		counterparty: row.direction === "in" ? from : to,
	};
}

/**
 * Adapt one server-selected activity row for the shared transaction rows.
 * Selection, window, and totals stay server-owned; this only joins the
 * saved row the shared detail sheet needs and names the route the shared
 * row displays.
 */
export function spendingActivityRowToAccountTransaction({
	row,
	saved,
	accounts,
}: {
	row: SpendingActivityRow;
	saved: Transaction | undefined;
	accounts: readonly Account[];
}): AccountTransaction {
	const names = accountNames(accounts);
	const { counterparty, from, to } = counterpartyOf({ row, saved, names });
	return {
		id: `recorded-${row.transactionId}`,
		transactionId: row.transactionId,
		date: row.date,
		sortDate: row.sortDate,
		...(saved?.syncOwned === true && saved.postedDate
			? { postedDate: saved.postedDate }
			: {}),
		name: row.name,
		source: "historical",
		direction: row.direction,
		flow: row.flow,
		counterparty,
		from,
		to,
		amount: row.amount,
		spendingAmount: row.spendingAmount,
		spendingAmountUnknown: row.spendingAmountUnknown,
		requested: row.amount,
		shortfall: 0,
		constraint: null,
		excluded: saved ? isExcluded(saved) : false,
		excludedLabel: saved ? excludedBadgeLabel(saved) : null,
		pending: row.pending,
		void: saved?.void === true,
	};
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

/**
 * The Details panel shape from the server-selected activity. Totals and
 * per-card figures pass through untouched; rows join their saved records
 * and take the caller's display order.
 */
export function toSafeSpendingActivity({
	activity,
	savedTransactions,
	accounts,
	order,
}: {
	activity: SpendingActivity;
	savedTransactions: readonly Transaction[];
	accounts: readonly Account[];
	order: TransactionOrder;
}): SafeSpendingActivity {
	const savedById = new Map(savedTransactions.map((row) => [row.id, row]));
	const adapt = (row: SpendingActivityRow) =>
		spendingActivityRowToAccountTransaction({
			row,
			saved: savedById.get(row.transactionId),
			accounts,
		});
	return {
		spending: sortRows((activity.spending ?? []).map(adapt), order),
		cashPayments: sortRows((activity.cashPayments ?? []).map(adapt), order),
		summary: {
			total: activity.total,
			byCard: (activity.byCard ?? []).map((card) => ({
				id: card.id,
				name: card.name,
				amount: card.amount,
			})),
		},
		cashPaymentsTotal: activity.cashPaymentsTotal,
		count: activity.count,
	};
}

/**
 * Every transaction the review can drill into, keyed by transaction ID.
 * Rows come only from the server: the received-period activity for
 * Details overlap, then the anchored-period activity rows, which win
 * where both exist. The saved row joins only for the detail sheet and
 * display-remapped endpoint names; amounts, direction, flow, and the
 * signed spending effect stay server-owned in past periods too.
 */
export function reviewTransactionsById({
	review,
	savedTransactions,
	accounts,
}: {
	review: SpendingReview;
	savedTransactions: readonly Transaction[];
	accounts: readonly Account[];
}): Map<string, AccountTransaction> {
	const savedById = new Map(savedTransactions.map((row) => [row.id, row]));
	const byId = new Map<string, AccountTransaction>();
	for (const list of [
		review.activity.spending ?? [],
		review.activity.cashPayments ?? [],
		review.anchoredActivity ?? [],
	]) {
		for (const row of list) {
			byId.set(
				row.transactionId,
				spendingActivityRowToAccountTransaction({
					row,
					saved: savedById.get(row.transactionId),
					accounts,
				}),
			);
		}
	}
	return byId;
}

/** Drill-down rows for one ID list, in the caller's display order. */
export function drillDownRows({
	transactionIds,
	byId,
	order,
}: {
	transactionIds: readonly string[];
	byId: ReadonlyMap<string, AccountTransaction>;
	order: TransactionOrder;
}): AccountTransaction[] {
	const rows = transactionIds
		.map((id) => byId.get(id))
		.filter((row): row is AccountTransaction => row !== undefined);
	const unique = rows.filter(
		(row, index) =>
			rows.findIndex((item) => item.transactionId === row.transactionId) ===
			index,
	);
	return sortRows(unique, order);
}
