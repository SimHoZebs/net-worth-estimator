import type { AnalysisFinding } from "@/api/generated/model/analysisFinding.ts";
import {
	findingStateLabel,
	groupPaymentPatterns,
	isMainIncome,
	paymentAmount,
	type PaymentPattern,
} from "./paymentFindings.ts";
import {
	directionLabel,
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

export interface PatternReviewChip {
	key: string;
	label: string;
	tone: "success" | "secondary";
}

export interface PatternReviewAmount {
	text: string;
	direction: string;
	inflow: boolean;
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

export interface PatternReviewSummary {
	cadence: string;
	recorded: number;
	amount: PatternReviewAmount | null;
}

/**
 * One row-summary owner for the pattern list and dialog: cadence, recorded
 * movement count, and the typical purpose amount.
 */
export function reviewSummary(row: PatternReviewRow): PatternReviewSummary {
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
	return {
		cadence: cadence ? frequencyLabel(cadence) : "Repetition not established",
		recorded: new Set(row.findings.map((finding) => finding.transactionId))
			.size,
		amount: anchor?.pattern
			? {
					text: `${paymentAmount(anchor.pattern.typicalAmount, anchor.pattern.currency)} typical`,
					direction: directionLabel(anchor.role),
					inflow: anchor.role === "inflow",
				}
			: null,
	};
}

/** One chip per payment classification plus a repetition marker. */
export function reviewChips(row: PatternReviewRow): PatternReviewChip[] {
	const chips = row.payments.map((pattern) => ({
		key: `payment:${pattern.key}`,
		label: findingStateLabel(pattern.anchor, "chip"),
		tone: (pattern.anchor.review?.decision === "confirmed"
			? "success"
			: "secondary") as "success" | "secondary",
	}));
	row.repetition.forEach((pattern, index) => {
		chips.push({
			key: `repetition:${pattern.key}:${index}`,
			label: "Repeating",
			tone: pattern.confirmed ? "success" : "secondary",
		});
	});
	return chips;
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

