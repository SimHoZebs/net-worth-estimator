import { shiftDate } from "./format.ts";
import { displayIdMap, isGroupedDisplay } from "./accountDisplay.ts";
import {
	destinationIdsOf,
	isHistoricalTransaction,
	isPendingTransaction,
	type Account,
	type Transaction,
} from "./model.ts";
import type { Projection } from "./result.ts";
import { horizonDate } from "./result.ts";
import {
	compareTransactionDates,
	DEFAULT_TRANSACTION_ORDER,
	type TransactionOrder,
} from "./transactionSort.ts";

export interface AccountTransaction {
	id: string;
	transactionId: string;
	date: string;
	/** Exact ISO instant for chronology when the activity supplies one. */
	sortDate?: string;
	/** Bank-owned Posted/application day when it differs from the displayed Occurred day. */
	postedDate?: string;
	name: string;
	source: "historical" | "projected";
	direction: "in" | "out";
	flow: "income" | "expense" | "transfer";
	counterparty: string;
	from: string;
	to: string;
	amount: number;
	/** Signed recorded spending effect, when classified by the spending owner.
	 * Incoming refunds retain their displayed amount and direction. */
	spendingAmount?: number;
	spendingAmountUnknown?: boolean;
	/** Signed allocated spending amount for the current Spending-tab
	 * drill category, when a confirmed receipt splits this transaction
	 * (refunds negative, as served). Only that drill sets it; every
	 * other surface shows the full amount. */
	allocatedAmount?: number;
	requested: number;
	shortfall: number;
	constraint: string | null;
	excluded: boolean;
	/** Badge text for a disabled row, named by what is turned off. */
	excludedLabel?: string | null;
	pending: boolean;
	void: boolean;
}

export interface ActivityFilters {
	query: string;
	source: "all" | "historical" | "projected";
	direction: "all" | "in" | "out" | "transfer";
	period: "all" | "30-days" | "12-months";
	order: TransactionOrder;
}

const defaultActivityFilters: ActivityFilters = {
	query: "",
	source: "all",
	direction: "all",
	period: "all",
	order: DEFAULT_TRANSACTION_ORDER,
};

// Account dialog default: recorded facts only. Projected occurrences stay
// accessible via the Activity filter but no longer mix into the first view.
export const defaultAccountViewFilters: ActivityFilters = {
	...defaultActivityFilters,
	source: "historical",
};

type ConnectionTransaction = Pick<
	Projection["transactions"][number],
	"fromId" | "toId" | "accountDeltas" | "requested" | "realized"
> & { destinations?: readonly string[] };

// External counterparty names. A null endpoint means the external
// counterparty sits on that side. This is the single definition; call sites
// name endpoints through it instead of re-deriving null semantics.
export function externalCounterpartyName(direction: "in" | "out"): string {
	return direction === "in" ? "External income" : "External spending";
}

export function accountTransactions({
	accountId,
	accounts,
	transactions,
	startDate,
	projection,
}: {
	accountId: string;
	accounts: Account[];
	transactions: Transaction[];
	startDate: string;
	projection?: Projection | null;
}): AccountTransaction[] {
	if (accounts.some((a) => isGroupedDisplay(a))) {
		const displayIds = displayIdMap(accounts);
		const resolve = (id: string | null) =>
			id ? (displayIds.get(id) ?? id) : null;
		transactions = transactions.map((t) => ({
			...t,
			fromId: resolve(t.fromId),
			toId: resolve(t.toId),
			destinations: destinationIdsOf(t).map((id) => resolve(id) ?? id),
		}));
		if (projection)
			projection = {
				...projection,
				transactions: projection.transactions.map((t) => {
					const deltas = new Map<string, number>();
					for (const d of t.accountDeltas) {
						const id = displayIds.get(d.accountId) ?? d.accountId;
						deltas.set(id, (deltas.get(id) ?? 0) + d.delta);
					}
					return {
						...t,
						fromId: resolve(t.fromId),
						toId: resolve(t.toId),
						accountDeltas: [...deltas].map(([accountId, delta]) => ({
							accountId,
							delta,
						})),
					};
				}),
			};
	}
	const names = new Map(accounts.map((account) => [account.id, account.name]));
	const archived = new Map(
		accounts.map((account) => [account.id, account.archived]),
	);
	if (archived.get(accountId) !== false) return [];
	const connection = (transaction: ConnectionTransaction) => {
		const deltas =
			transaction.accountDeltas.length > 0
				? transaction.accountDeltas
				: [
						...(transaction.fromId
							? [
									{
										accountId: transaction.fromId,
										delta: -transaction.requested,
									},
								]
							: []),
						...(transaction.toId
							? [{ accountId: transaction.toId, delta: transaction.realized }]
							: []),
					];
		let delta: (typeof deltas)[number] | undefined;
		const deltasToDestinations: string[] = [];
		for (const item of deltas) {
			if (item.accountId === accountId && delta === undefined) delta = item;
			if (item.delta > 0) deltasToDestinations.push(item.accountId);
		}
		const destinationIds = transaction.destinations?.length
			? [...transaction.destinations]
			: deltasToDestinations.length
				? deltasToDestinations
				: transaction.toId
					? [transaction.toId]
					: [];
		const direction =
			(delta?.delta ?? 0) < 0 ? ("out" as const) : ("in" as const);
		const flow =
			transaction.fromId && destinationIds.length > 0
				? ("transfer" as const)
				: transaction.fromId
					? ("expense" as const)
					: ("income" as const);
		const from = transaction.fromId
			? (names.get(transaction.fromId) ?? "Unknown account")
			: externalCounterpartyName("in");
		const selectedIsSource = transaction.fromId === accountId;
		const otherDestination = destinationIds.find((id) => id !== accountId);
		const to = selectedIsSource
			? otherDestination
				? (names.get(otherDestination) ?? "Unknown account")
				: externalCounterpartyName("out")
			: (names.get(accountId) ?? "Unknown account");
		return {
			direction,
			flow,
			from,
			to,
			counterparty: direction === "in" ? from : to,
		};
	};
	// Pending and void charges are bank evidence even after the latest
	// checkpoint. They stay disabled for projections, so no projected event supplies them.
	// Deliberate exclusion is owner-only, except that pending and void bank
	// rows are lifecycle states, never exclusions: a settled bank row
	// participates like a manual actual unless the owner disables it.
	// Single pass builds the recorded partition plus the pending/void sets.
	const recorded: AccountTransaction[] = [];
	const recordedTransactionIds = new Set<string>();
	const pendingIds = new Set<string>();
	const voidIds = new Set<string>();
	for (const transaction of transactions) {
		if (isPendingTransaction(transaction)) pendingIds.add(transaction.id);
		if (transaction.void === true) voidIds.add(transaction.id);
		if (
			(isHistoricalTransaction(transaction, startDate) ||
				isPendingTransaction(transaction)) &&
			(transaction.fromId === accountId ||
				destinationIdsOf(transaction).includes(accountId))
		) {
			// Settled one-time records own their identity. Schedules may recur,
			// while pending and void rows have no projected movement to merge.
			if (
				transaction.kind === "transaction" &&
				!isPendingTransaction(transaction) &&
				transaction.void !== true
			)
				recordedTransactionIds.add(transaction.id);
			recorded.push({
				id: `recorded-${transaction.id}`,
				transactionId: transaction.id,
				date: transaction.startDate,
				// Owner rows apply at Occurred time even when they carry postedDate.
				...(transaction.syncOwned === true && transaction.postedDate
					? { postedDate: transaction.postedDate }
					: {}),
				name: transaction.name,
				source: "historical",
				...connection({
					fromId: transaction.fromId,
					toId: transaction.toId,
					destinations: transaction.destinations,
					accountDeltas: [],
					requested: transaction.amount,
					realized: transaction.amount,
				}),
				amount: transaction.amount,
				requested: transaction.amount,
				shortfall: 0,
				constraint: null,
				excluded: isExcluded(transaction),
				excludedLabel: excludedBadgeLabel(transaction),
				pending: isPendingTransaction(transaction),
				void: transaction.void === true,
			});
		}
	}
	const startDateHasCheckpoint = projection?.startDateHasCheckpoint ?? true;
	const projected: AccountTransaction[] = !projection
		? []
		: projection.transactions
				.filter(
					(transaction) =>
						!recordedTransactionIds.has(transaction.transactionId) &&
						(transaction.date > startDate ||
							(transaction.date === startDate && !startDateHasCheckpoint)) &&
						(transaction.accountDeltas.length > 0
							? transaction.accountDeltas.some(
									(delta) => delta.accountId === accountId,
								)
							: transaction.fromId === accountId ||
								transaction.toId === accountId) &&
						transaction.requested > 0,
				)
				.map((transaction, index) => {
					let selectedDelta:
						| (typeof transaction.accountDeltas)[number]
						| undefined;
					let destinationCount = 0;
					for (const candidate of transaction.accountDeltas) {
						if (
							candidate.accountId === accountId &&
							selectedDelta === undefined
						) {
							selectedDelta = candidate;
						}
						if (candidate.delta > 0) destinationCount++;
					}
					const accountAmount = selectedDelta
						? Math.abs(selectedDelta.delta)
						: transaction.realized;
					const accountRequested =
						selectedDelta && selectedDelta.delta < 0
							? transaction.requested
							: destinationCount > 1
								? accountAmount
								: transaction.requested;
					// The backend's fulfillment assessment is authoritative. A
					// constraint label only explains why, and destination splits
					// must not turn a fully funded event into a local shortfall.
					const unfulfilled = transaction.fulfillment?.unfulfilledAmount ?? 0;
					const fundsEvent =
						selectedDelta?.delta !== undefined &&
						(selectedDelta.delta < 0 ||
							!transaction.accountDeltas.some((delta) => delta.delta < 0));
					return {
						id: `projected-${transaction.transactionId}-${transaction.date}-${index}`,
						transactionId: transaction.transactionId,
						date: transaction.date,
						name: transaction.name,
						source: "projected",
						...connection(transaction),
						amount: accountAmount,
						requested: accountRequested,
						shortfall: fundsEvent && unfulfilled > 0 ? unfulfilled : 0,
						constraint: transaction.constraint,
						excluded: false,
						excludedLabel: null,
						pending: pendingIds.has(transaction.transactionId),
						void: voidIds.has(transaction.transactionId),
					};
				});
	return [...recorded, ...projected];
}

/**
 * The one exclusion rule for every activity surface. TERMS reserves
 * "Excluded from account" for an owner-disabled settled transaction:
 * pending and void bank rows are lifecycle states with their own labels,
 * so they never count as excluded. Schedules carry no bank lifecycle, so
 * the kind is explicit: a schedule is excluded exactly when disabled,
 * and its badge names projections instead of an account.
 * Activity producers, the transactions panel, recurring rules, and the
 * schedule capsule all read this boolean instead of re-deriving it.
 */
export function isExcluded(
	transaction: Pick<Transaction, "kind" | "enabled" | "pending" | "void">,
): boolean {
	if (transaction.kind === "schedule") return !transaction.enabled;
	return (
		!transaction.enabled &&
		!isPendingTransaction(transaction) &&
		transaction.void !== true
	);
}

/** Badge text for a disabled row, named by what is turned off. */
export function excludedBadgeLabel(
	transaction: Pick<Transaction, "kind" | "enabled" | "pending" | "void">,
): string | null {
	if (!isExcluded(transaction)) return null;
	return transaction.kind === "schedule"
		? "Excluded from projections"
		: "Excluded from account";
}

/** Menu toggle text for the enabled flag, named by what is turned off. */
export function enabledToggleLabel(
	kind: Transaction["kind"],
	enabled: boolean,
): string {
	if (kind === "schedule")
		return enabled ? "Exclude from projections" : "Include in projections";
	return enabled ? "Exclude from account" : "Include in account";
}

/**
 * Single rule-to-transaction adapter for rule detail views.
 * TransactionsPanel and RecurringRules list rules, not occurrences, but the
 * detail modal is the shared occurrence view (TransactionDetail). This
 * synthesizes the representative occurrence so every entry point renders
 * the identical modal instead of maintaining a second implementation.
 */
export function scheduleTransaction({
	transaction,
	accounts,
	startDate,
	resolved,
}: {
	transaction: Transaction;
	accounts: Account[];
	startDate: string;
	resolved?: { amount: number; requested: number; date: string };
}): AccountTransaction {
	const names = new Map(accounts.map((account) => [account.id, account.name]));
	const pending = isPendingTransaction(transaction);
	const historical = isHistoricalTransaction(transaction, startDate) || pending;
	const direction = transaction.fromId ? ("out" as const) : ("in" as const);
	const destinations = destinationIdsOf(transaction);
	const flow =
		transaction.fromId && destinations.length > 0
			? ("transfer" as const)
			: transaction.fromId
				? ("expense" as const)
				: ("income" as const);
	const from = transaction.fromId
		? (names.get(transaction.fromId) ?? "Unknown account")
		: externalCounterpartyName("in");
	const to = destinations.length
		? (names.get(destinations[0]!) ?? "Unknown account")
		: externalCounterpartyName("out");
	const amount = transaction.amountKnown
		? transaction.amount
		: (resolved?.amount ?? 0);
	const requested = transaction.amountKnown
		? transaction.amount
		: (resolved?.requested ?? amount);
	return {
		id: `rule-${transaction.id}`,
		transactionId: transaction.id,
		date: resolved?.date ?? transaction.startDate,
		name: transaction.name,
		source: historical ? "historical" : "projected",
		direction,
		flow,
		counterparty: direction === "in" ? from : to,
		from,
		to,
		amount,
		requested,
		shortfall: Math.max(0, requested - amount),
		constraint: null,
		excluded: isExcluded(transaction),
		excludedLabel: excludedBadgeLabel(transaction),
		pending,
		void: transaction.void === true,
	};
}

export function filterTransactions({
	transactions,
	filters,
	startDate,
}: {
	transactions: AccountTransaction[];
	filters: ActivityFilters;
	startDate: string;
}) {
	const query = filters.query.trim().toLocaleLowerCase();
	const end =
		filters.period === "30-days"
			? shiftDate({ date: startDate, days: 30 })
			: horizonDate({ start: startDate, years: 1 });
	return transactions
		.filter((transaction) => {
			if (filters.source !== "all" && transaction.source !== filters.source)
				return false;
			if (filters.direction === "transfer" && transaction.flow !== "transfer")
				return false;
			if (filters.direction === "in" && transaction.direction !== "in")
				return false;
			if (filters.direction === "out" && transaction.direction !== "out")
				return false;
			if (
				filters.period !== "all" &&
				(transaction.date <= startDate || transaction.date > end)
			)
				return false;
			return (
				!query ||
				`${transaction.name} ${transaction.counterparty} ${transaction.date}`
					.toLocaleLowerCase()
					.includes(query)
			);
		})
		.sort((a, b) =>
			compareTransactionDates({
				aDate: a.sortDate ?? a.date,
				bDate: b.sortDate ?? b.date,
				aId: a.id,
				bId: b.id,
				order: filters.order,
			}),
		);
}
