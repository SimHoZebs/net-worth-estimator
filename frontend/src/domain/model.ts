import type {
	AccountBalanceEvaluation,
	AccountDisplayBasis,
	AccountKind,
	CycleFulfillmentEvaluation,
	EvaluationKind,
	EvaluationTables,
	FinancialIndependenceEvaluation,
	NetWorthThresholdEvaluation,
	TransactionFulfillmentEvaluation,
} from "../api/contracts.ts";
export type { PlannedPurchase } from "./modelSchemas.ts";
export type { AccountKind } from "../api/contracts.ts";
import type { ServedLoanTerms } from "../api/generated/model/servedLoanTerms.ts";

export interface AccountComponent {
	accountId: string;
	role: string;
	balance: number;
	observedBalance: number | null;
	observedAt: number | null;
}

export interface AccountDisplay {
	name: string;
	interestScheduleId: string;
	paymentScheduleId: string;
	components: { accountId: string; role: string }[];
}

/** Display account adapted from an authoritative balance row. */
export interface Account {
	display?: AccountDisplay;
	components?: AccountComponent[];
	id: string;
	name: string;
	kind: AccountKind;
	enabled: boolean;
	archived: boolean;
	balance: number;
	minBalance: number;
	maxBalance: number | null;
	color: string | null;
	observedOn: string;
	balanceCheck: boolean;
	source: string;
	readOnly: boolean;
	// Server-owned bank relationship or bank-authored evidence. Separate from
	// readOnly, which also reflects workspace policy.
	syncOwned?: boolean;
	// Bank organization name for synced accounts, from the sync link.
	institution?: string;
	// Bridge account name snapshot from the sync link.
	syncedName?: string;
	// Bridge account currency for synced accounts, e.g. USD.
	currency?: string;
	// Read-only curated logo key computed by the balance-row query from bridge
	// identity and the account name. Never persisted on the canonical account.
	recognizedBusinessKey?: string;
	// Latest posted account total at or before the viewed date. The current
	// balance above includes transaction effects after that observation.
	observedBalance?: number | null;
	observedAt?: number | null;
	// Bank-reported available cash or available credit. The modeled balance
	// stays the net-worth and projection authority.
	availableBalance?: number | null;
	// Owner-facing current-balance basis. Available is the bank-reported figure;
	// posted is the posted observation.
	displayBasis: AccountDisplayBasis;
	// Authoritative statement closing day, independent of payment terms.
	// Day 31 means the last day of a shorter month. null (or absent) means
	// unknown; only credit cards can carry a value.
	statementClosingDay?: number | null;
	// Provenance of the closing day: owner when the owner set or cleared it,
	// detected when detection filled an unknown day, null when never set.
	// Read-only; the server sets it on every account write.
	statementClosingDaySource?: string | null;
	// Provenance of the account kind: owner when the owner chose it, system
	// when sync provisioning classified the account automatically, null
	// when never recorded. Read-only; the server sets it on account writes.
	kindSource?: string | null;
	// Loan editor terms computed by the server from the stored loan rules.
	// Frequencies are absent when a stored recurrence cannot be expressed
	// as one. Read-only response metadata, never persisted here.
	loanTerms?: ServedLoanTerms;
}

/** Display transaction adapted from a saved transaction or schedule row. */
export interface Transaction {
	id: string;
	name: string;
	amount: number;
	amountKnown: boolean;
	fromId: string | null;
	/** First destination, kept for single-destination form drafts. */
	toId: string | null;
	/** Canonical destination list from the stored row, in wire order. */
	destinations: string[];
	// The schedule itself lives on the schedule record; the row carries its tag.
	kind: "transaction" | "schedule";
	startDate: string;
	endDate: string | null;
	annualIncrease: number;
	enabled: boolean;
	// Manual link to a schedule occurrence, validated by the server.
	claimScheduleId: string | null;
	claimOccurrenceDate: string | null;
	// Display-only settled day when it differs from the transaction day.
	postedDate: string | null;
	// Server-owned bank lifecycle metadata. Missing means not pending.
	pending?: boolean;
	// A bank hold that vanished without a posted charge.
	void: boolean;
	// Settled bank rows participate like manual actuals.
	syncOwned?: boolean;
	// Current sidecar category; categories never affect projections.
	category?: string | null;
	categorySource?: "bank" | "inferred" | "user" | null;
	// Exact Unix transaction time used for intraday ordering.
	transactionTime?: number | null;
	// Receipt IDs arrive with the row list.
	receiptIds?: string[];
	// Read-only curated logo key computed by the transaction-row query.
	recognizedBusinessKey?: string;
}

/**
 * A saved evaluation instance with its kind. The generated instance fields
 * pass through unchanged; kind names the backend table it came from, with
 * no renaming.
 */
export type Evaluation =
	| (NetWorthThresholdEvaluation & { kind: "netWorthThreshold" })
	| (AccountBalanceEvaluation & { kind: "accountBalance" })
	| (FinancialIndependenceEvaluation & { kind: "financialIndependence" })
	| (TransactionFulfillmentEvaluation & { kind: "transactionFulfillment" })
	| (CycleFulfillmentEvaluation & { kind: "cycleFulfillment" });

/** The one place a display evaluation is built from a saved instance. */
export function evaluationFromInstance<K extends EvaluationKind>(
	kind: K,
	instance: EvaluationTables[K][number],
): Extract<Evaluation, { kind: K }> {
	return { ...instance, kind } as Extract<Evaluation, { kind: K }>;
}

/**
 * A transaction is historical when it is a one-time dated record at or before the
 * projection start. Schedules and later-dated transactions are projected.
 * Planned purchases live in their own slice and never count as history.
 */
export function isHistoricalTransaction(
	transaction: Pick<Transaction, "kind" | "startDate">,
	projectionStartDate: string,
): boolean {
	return (
		transaction.kind === "transaction" &&
		transaction.startDate <= projectionStartDate
	);
}

/** Pending state comes from bank metadata, never the transaction ID. */
export function isPendingTransaction(
	transaction: Pick<Transaction, "pending">,
): boolean {
	return transaction.pending === true;
}

/** All canonical destinations, with the single-destination draft as fallback. */
export function destinationIdsOf(
	transaction: Pick<Transaction, "destinations" | "toId">,
): string[] {
	return transaction.destinations?.length
		? transaction.destinations
		: transaction.toId
			? [transaction.toId]
			: [];
}

/**
 * Name the peer account the current leg does not share. The peer keeps its
 * own account: prefer a peer destination the current leg does not share,
 * then the peer's primary account. Unknown accounts stay null so callers
 * fall back to the peer name.
 */
export function transferPeerAccountId({
	self,
	peer,
}: {
	self: Pick<Transaction, "fromId" | "toId" | "destinations"> | undefined;
	peer: Pick<Transaction, "fromId" | "toId" | "destinations"> | undefined;
}): string | null {
	const selfIds = new Set(
		[self?.fromId, ...(self ? destinationIdsOf(self) : [])].filter(
			(id): id is string => typeof id === "string",
		),
	);
	const peerIds = [
		...(peer ? destinationIdsOf(peer) : []),
		peer?.fromId,
	].filter((id): id is string => typeof id === "string");
	return peerIds.find((id) => !selfIds.has(id)) ?? peerIds[0] ?? null;
}

export function visibleAccounts(accounts: Account[]): Account[] {
	return accounts.filter((account) => !account.archived);
}

export function visibleTransactions({
	transactions,
	accounts,
}: {
	transactions: Transaction[];
	accounts: Account[];
}): Transaction[] {
	const archivedIds = new Set(
		accounts.filter((account) => account.archived).map((account) => account.id),
	);
	if (!archivedIds.size) return transactions;
	return transactions.filter(
		(transaction) =>
			!(transaction.fromId && archivedIds.has(transaction.fromId)) &&
			!destinationIdsOf(transaction).some((id) => archivedIds.has(id)),
	);
}
