import type { AnalysisFinding } from "@/api/generated/model/analysisFinding.ts";
import type { Account, Transaction } from "./model.ts";
import { dateLabel, exactMoney } from "./format.ts";
import {
	findingStateLabel,
	groupPaymentPatterns,
	isMainIncome,
	type PaymentPattern,
} from "./paymentFindings.ts";
import {
	frequencyLabel,
	groupRecurringPatterns,
	mostCommonTransactionName,
	recurringActionTarget,
	recurringPatternKey,
	type RecurringPattern,
} from "./recurringPatterns.ts";

export type PatternReviewTab = "review" | "saved" | "dismissed";

export interface PatternReviewRow {
	key: string;
	findings: AnalysisFinding[];
	payments: PaymentPattern[];
	repetition: RecurringPattern[];
	tab: PatternReviewTab;
}

/** Saved-transaction context shared by row summaries and evidence. */
export interface PatternReviewContext {
	/** Saved transactions keyed by id; member lookup source. */
	transactionsById: Map<string, Transaction>;
	/** Saved accounts for account-name resolution. */
	accounts: Account[];
}

export const emptyPatternReviewContext: PatternReviewContext = {
	transactionsById: new Map(),
	accounts: [],
};

export type PatternReviewDirection = "inflow" | "outflow";

export interface PatternReviewAmount {
	/** Signed exact money like transaction rows: +$2,400.00 / −$85.00. */
	text: string;
	inflow: boolean;
	/** Muted line below: "typical", or a "$80–$95" range when members vary. */
	note: string;
}

export interface PatternReviewSummary {
	/** Cadence label, or "Repetition not established". */
	cadence: string;
	/** Account name for the member stream, when resolvable. */
	accountName: string | null;
	/** Most recent member transaction day (ISO). */
	lastDate: string | null;
	/** `cadence · account · last <date>`, omitting missing parts. */
	subtitle: string;
	amount: PatternReviewAmount | null;
}

/** Payment purposes and repetition share one review queue per stream. */
export function isPatternReviewFinding(finding: AnalysisFinding): boolean {
	return !!finding.pattern || finding.kind === "recurring";
}

/** Tab assignment is answers-only: any confirmed review saves the row. */
export function reviewTabFor(findings: AnalysisFinding[]): PatternReviewTab {
	if (findings.some((finding) => finding.review?.decision === "confirmed"))
		return "saved";
	if (
		findings.some(
			(finding) => finding.review?.decision === "rejected" || finding.dismissed,
		)
	)
		return "dismissed";
	return "review";
}

/**
 * Group streamed findings separately for current and withdrawn evidence.
 * Recurring findings without a stream share their product and occurrence-set
 * identity; other findings without a stream stay standalone. Payment anchors
 * keep the most-recently-answered eligible occurrence; repetition keeps its
 * occurrence-set grouping for dialog actions.
 */
export function groupPatternReviews(
	findings: AnalysisFinding[],
): PatternReviewRow[] {
	const groups = new Map<string, AnalysisFinding[]>();
	for (const finding of findings) {
		if (!isPatternReviewFinding(finding)) continue;
		const key = finding.streamId
			? JSON.stringify(["stream", finding.streamId, finding.status])
			: (recurringPatternKey(finding) ??
				JSON.stringify(["finding", finding.id]));
		const group = groups.get(key);
		if (group) group.push(finding);
		else groups.set(key, [finding]);
	}
	return [...groups.entries()]
		.map(([key, members]) => {
			const findings = [...members].sort((a, b) => a.id.localeCompare(b.id));
			const row: PatternReviewRow = {
				key,
				findings,
				payments: groupPaymentPatterns(members),
				repetition: groupRecurringPatterns(members),
				tab: reviewTabFor(members),
			};
			return row;
		})
		.sort(
			(a, b) =>
				Number(isMainReview(b)) - Number(isMainReview(a)) ||
				a.key.localeCompare(b.key),
		);
}

function isMainReview(row: PatternReviewRow): boolean {
	return row.payments.some((pattern) => isMainIncome(pattern.anchor));
}

/** Most-common saved name first, else capitalized provider, else kind. */
export function reviewTitle(
	row: PatternReviewRow,
	names: Map<string, string>,
): string {
	const best = mostCommonTransactionName(row.findings, names);
	if (best) return best;
	const anchors = [
		...row.payments.map((pattern) => pattern.anchor),
		...row.repetition.map((pattern) => pattern.anchor),
		...row.findings,
	];
	const provider =
		anchors.map((finding) => (finding.provider ?? "").trim()).find(Boolean) ??
		"";
	const raw = provider || (row.findings[0]?.kind.trim() ?? "");
	return raw ? raw.charAt(0).toUpperCase() + raw.slice(1) : "Payment pattern";
}

/** The finding whose purpose the row shows: first payment anchor. */
export function purposeAnchor(row: PatternReviewRow): AnalysisFinding | null {
	return row.payments[0]?.anchor ?? null;
}

/** One purpose label: capitalized kind, "Main income" for main income. */
export function reviewPurposeLabel(finding: AnalysisFinding): string {
	if (isMainIncome(finding)) return "Main income";
	const kind = (finding.kind ?? "").trim();
	return kind ? kind.charAt(0).toUpperCase() + kind.slice(1) : "Payment";
}

/** Finding states that cannot be inferred from the active tab. */
export const PATTERN_REVIEW_STATE_BADGES = new Set([
	"Withdrawn",
	"Awaiting analysis",
	"Review pending",
]);

/** Tab-inferable states stay silent; these stay visible. */
export function reviewStateBadge(finding: AnalysisFinding): string | null {
	const label = findingStateLabel(finding, "status");
	return PATTERN_REVIEW_STATE_BADGES.has(label) ? label : null;
}

/** Money in vs money out; anything not explicitly inflow is money out. */
export function reviewDirection(row: PatternReviewRow): PatternReviewDirection {
	const anchor =
		purposeAnchor(row) ?? row.repetition[0]?.anchor ?? row.findings[0] ?? null;
	return anchor?.role === "inflow" ? "inflow" : "outflow";
}

/** Every saved transaction a finding references, first occurrence first. */
export function patternMemberTransactions(
	row: PatternReviewRow,
	context: PatternReviewContext,
): Transaction[] {
	const ids = new Set<string>();
	for (const finding of row.findings) {
		if (finding.transactionId) ids.add(finding.transactionId);
		for (const evidence of finding.evidence ?? []) {
			for (const id of evidence.transactionIds ?? []) {
				if (id) ids.add(id);
			}
		}
	}
	const members: Transaction[] = [];
	for (const id of ids) {
		const transaction = context.transactionsById.get(id);
		if (transaction) members.push(transaction);
	}
	return members;
}

function accountIdsFor(
	transaction: Transaction,
	direction: PatternReviewDirection,
): (string | null)[] {
	if (direction === "inflow")
		return [transaction.toId, ...transaction.destinations];
	return [transaction.fromId];
}

/** Account name for the member stream, preferring the stream's own account. */
export function reviewAccountName(
	row: PatternReviewRow,
	members: Transaction[],
	context: PatternReviewContext,
): string | null {
	const names = new Map(
		context.accounts.map((account) => [account.id, account.name]),
	);
	if (names.size === 0) return null;
	const direction = reviewDirection(row);
	for (const transaction of members) {
		for (const id of accountIdsFor(transaction, direction)) {
			if (id && names.has(id)) return names.get(id)!;
		}
	}
	// Fall back to any account touched by a member transaction.
	for (const transaction of members) {
		for (const id of [
			transaction.fromId,
			transaction.toId,
			...transaction.destinations,
		]) {
			if (id && names.has(id)) return names.get(id)!;
		}
	}
	return null;
}

/** Most common recognized business key across member transactions, first-wins. */
export function reviewBusinessKey(members: Transaction[]): string | undefined {
	const counts = new Map<string, number>();
	let best = "";
	let bestCount = 0;
	for (const transaction of members) {
		const key = (transaction.recognizedBusinessKey ?? "").trim();
		if (!key) continue;
		const count = (counts.get(key) ?? 0) + 1;
		counts.set(key, count);
		if (count > bestCount) {
			best = key;
			bestCount = count;
		}
	}
	return best || undefined;
}

/** Member amounts are saved magnitudes. */
function memberAmounts(members: Transaction[]): number[] {
	return members
		.filter((transaction) => transaction.amountKnown)
		.map((transaction) => transaction.amount)
		.filter((amount) => Number.isFinite(amount));
}

function median(values: number[]): number | null {
	if (values.length === 0) return null;
	const sorted = [...values].sort((a, b) => a - b);
	const middle = Math.floor(sorted.length / 2);
	if (sorted.length % 2 === 0)
		return (sorted[middle - 1]! + sorted[middle]!) / 2;
	return sorted[middle]!;
}

function parseAmount(value: string | null | undefined): number | null {
	if (value === null || value === undefined || value.trim() === "") return null;
	const numeric = Number(value);
	return Number.isFinite(numeric) ? numeric : null;
}

/** Signed exact money like transaction rows; zero carries no sign. */
export function signedAmount(amount: number, inflow: boolean): string {
	if (amount === 0) return exactMoney(0);
	return `${inflow ? "+" : "−"}${exactMoney(Math.abs(amount))}`;
}

/** Members vary more than ~5% from typical: show the observed range. */
const AMOUNT_VARIATION = 0.05;

function amountNote(typical: number, members: number[]): string {
	if (members.length < 2 || typical <= 0) return "typical";
	const min = Math.min(...members);
	const max = Math.max(...members);
	const varied =
		min < typical * (1 - AMOUNT_VARIATION) ||
		max > typical * (1 + AMOUNT_VARIATION);
	if (!varied) return "typical";
	return `${exactMoney(min)}–${exactMoney(max)}`;
}

/**
 * One row-summary owner for the pattern list and dialog: cadence, account,
 * last recorded day, and the signed typical amount with variation note.
 */
export function reviewSummary(
	row: PatternReviewRow,
	members: Transaction[] = [],
	context: PatternReviewContext = emptyPatternReviewContext,
): PatternReviewSummary {
	const cadence =
		[
			...row.payments.map((pattern) => pattern.anchor.product),
			...row.repetition.map((pattern) => pattern.cadence),
		]
			.map((value) => (value ?? "").trim())
			.find(Boolean) ?? "";
	const anchor = row.payments
		.map((pattern) => pattern.anchor)
		.find((finding) => finding.pattern);
	const inflow = reviewDirection(row) === "inflow";
	const amounts = memberAmounts(members);
	const patternTypical = parseAmount(anchor?.pattern?.typicalAmount);
	const typical = patternTypical ?? median(amounts);
	const amount: PatternReviewAmount | null =
		typical === null
			? null
			: {
					text: signedAmount(typical, inflow),
					inflow,
					note: amountNote(typical, amounts),
				};
	const cadenceLabel = cadence
		? frequencyLabel(cadence)
		: "Repetition not established";
	const accountName = reviewAccountName(row, members, context);
	const dates = members
		.map((transaction) => transaction.startDate)
		.filter((date): date is string => !!date)
		.sort();
	const lastDate = dates.at(-1) ?? null;
	const parts = [
		cadenceLabel,
		accountName,
		lastDate ? `last ${dateLabel(lastDate, true)}` : null,
	].filter((part): part is string => !!part);
	return {
		cadence: cadenceLabel,
		accountName,
		lastDate,
		subtitle: parts.join(" · "),
		amount,
	};
}

/**
 * Payment purposes that, when the suggestion is confident, pre-check a row
 * for bulk schedule creation. Card payment and uncertain candidates stay
 * unchecked; the user can always toggle.
 */
export const CONFIDENT_PAYMENT_PURPOSE_KINDS = new Set([
	"income",
	"rent",
	"utility",
	"auto-insurance",
]);

/** A confident payment-purpose suggestion on one finding. */
export function isConfidentPaymentPurpose(finding: AnalysisFinding): boolean {
	return (
		CONFIDENT_PAYMENT_PURPOSE_KINDS.has(finding.kind) &&
		(finding.strength === "strong" ||
			finding.judgment?.decision === "supported")
	);
}

/** Established repetition: a recurring claim survives on the row. */
export function hasEstablishedRepetition(row: PatternReviewRow): boolean {
	return row.repetition.length > 0;
}

/**
 * One row starts checked for bulk creation when it carries a confident
 * payment purpose or established repetition. Creatable is still checked
 * separately against the server preview.
 */
export function isPreselectedForSchedule(row: PatternReviewRow): boolean {
	return (
		row.payments.some((pattern) => isConfidentPaymentPurpose(pattern.anchor)) ||
		hasEstablishedRepetition(row)
	);
}

function scheduleEligible(finding: AnalysisFinding): boolean {
	return (
		finding.status === "active" &&
		!finding.dismissed &&
		finding.review?.decision !== "rejected"
	);
}

/**
 * The single finding a row's schedule action targets, matching the single-row
 * dialog ordering: an active repetition target first, else an active payment
 * anchor. Returns undefined when no active, non-dismissed member can mutate.
 */
export function patternScheduleTarget(
	row: PatternReviewRow,
): AnalysisFinding | undefined {
	for (const pattern of row.repetition) {
		const target = recurringActionTarget(pattern);
		if (target && scheduleEligible(target)) return target;
	}
	for (const pattern of row.payments) {
		if (scheduleEligible(pattern.anchor)) return pattern.anchor;
	}
	return undefined;
}
