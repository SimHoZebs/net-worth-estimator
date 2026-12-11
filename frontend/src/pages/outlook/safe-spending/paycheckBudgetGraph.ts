import type {
	TexturePattern,
	TextureTone,
} from "@/components/texture/texture.ts";
import { exactMoney, moneyCents } from "@/domain/format.ts";
import { SAFE_SPENDING_LABELS as labels } from "./safeSpendingLabels.ts";

export interface PaycheckBudgetSegment {
	label: string;
	/** Drawn share in dollars. For an overdrawn paycheck a segment is
	 * clipped to the part the paycheck covers; segments wholly past the
	 * paycheck carry zero. */
	amount: number;
	tone: TextureTone;
	pattern: TexturePattern;
	testId?: string;
	/** Full obligation amount, present only when `amount` is clipped. */
	legendAmount?: number;
	/** Uncovered remainder note, e.g. `$42.10 not covered`, present only
	 * when part or all of the obligation is uncovered. */
	legendDetail?: string;
}

export interface PaycheckBudgetGraph {
	/** The paycheck: always the full width of the bar. */
	headline: number;
	segments: PaycheckBudgetSegment[];
	/** Present only for an overdrawn paycheck: how far the obligations
	 * exceed the paycheck (`-left`), stated outside the bar. */
	shortfall?: number;
}

/** Purchase draws cycle through distinct tones in segment order, paired
 * with a cycling pattern, so repeated purchases stay distinguishable. */
export const PURCHASE_TONES: TextureTone[] = [
	"rose",
	"orange",
	"cyan",
	"emerald",
];

/** Purchase texture cycle, in segment order. */
const PURCHASE_PATTERNS: TexturePattern[] = [
	"hatch",
	"solid",
	"stripes",
	"dots",
];

export interface PurchaseSegmentInput {
	label: string;
	amount: number | null | undefined;
}

/** Card statements cycle through distinct tones in card order, so each
 * card keeps a stable tone wherever it appears. */
const STATEMENT_TONES: TextureTone[] = [
	"sage",
	"emerald",
	"cyan",
	"tan",
	"orange",
	"rose",
	"blue",
	"plum",
];

/** Card statements differ by pattern in card order; tone and pattern are
 * paired so a repeated card keeps its look wherever it appears. */
const STATEMENT_PATTERNS: TexturePattern[] = [
	"solid",
	"hatch",
	"stripes",
	"dots",
];

/** All comparisons happen in integer cents (shared shortest-string rule)
 * so a rounded backend amount and a settings amount cannot disagree by a
 * floating-point artifact. */
const toCents = (value: number | null | undefined): number | null =>
	typeof value === "number" ? moneyCents(value) : null;

/**
 * amount = statements + bills paid + bills scheduled + savings goal +
 * purchases + left. A graph is only honest when every part is known,
 * nonnegative (except a negative left) and additive, so anything else falls
 * back to the signed amount rows. An overdrawn paycheck still draws at the
 * paycheck width: obligations fill it in order and stop exactly at the
 * paycheck, the crossing segment draws only its covered part, later
 * segments draw nothing, and the legend keeps every obligation at its full
 * amount with the uncovered remainder noted. The shortfall is stated
 * outside the bar.
 */
export function buildPaycheckBudgetGraph({
	amount,
	statements,
	billsPaid,
	billsScheduled,
	savingsGoal,
	left,
	purchasesTotal = 0,
	purchases = [],
}: {
	amount: number | null | undefined;
	statements: { label: string; amount: number | null | undefined }[];
	billsPaid: number | null | undefined;
	billsScheduled: number | null | undefined;
	savingsGoal: number | null | undefined;
	left: number | null | undefined;
	/** Planned-purchase draws total; must equal the sum of `purchases`. */
	purchasesTotal?: number | null | undefined;
	/** Planned-purchase segments: one aggregate, or one per purchase draw. */
	purchases?: PurchaseSegmentInput[];
}): PaycheckBudgetGraph | null {
	const total = toCents(amount);
	const paid = toCents(billsPaid);
	const scheduled = toCents(billsScheduled);
	const goal = toCents(savingsGoal);
	const remainder = toCents(left);
	const purchaseTotal = toCents(purchasesTotal ?? 0);
	const parts = statements.map((statement) => toCents(statement.amount));
	const purchaseParts = purchases.map((purchase) => toCents(purchase.amount));
	if (
		total == null ||
		paid == null ||
		scheduled == null ||
		goal == null ||
		remainder == null ||
		purchaseTotal == null ||
		parts.some((part) => part == null) ||
		purchaseParts.some((part) => part == null)
	) {
		return null;
	}
	const cents = parts as number[];
	const purchaseCents = purchaseParts as number[];
	// Every part except a negative left must be nonnegative: a negative
	// left means the obligations exceed the paycheck, which draws clipped
	// at the paycheck instead of falling back.
	if (
		total <= 0 ||
		paid < 0 ||
		scheduled < 0 ||
		goal < 0 ||
		purchaseTotal < 0 ||
		cents.some((part) => part < 0) ||
		purchaseCents.some((part) => part < 0)
	)
		return null;
	// Every purchase segment known and additive against the served total.
	if (purchaseCents.reduce((sum, part) => sum + part, 0) !== purchaseTotal)
		return null;
	if (
		total !==
		cents.reduce((sum, part) => sum + part, 0) +
			paid +
			scheduled +
			goal +
			purchaseTotal +
			remainder
	)
		return null;

	// Obligations in draw order, in integer cents. Tones and patterns are
	// assigned from the source index before any clipping, so a segment
	// keeps its look wherever the paycheck runs out.
	const obligations: {
		label: string;
		cents: number;
		tone: TextureTone;
		pattern: TexturePattern;
	}[] = [];
	for (const [index, statement] of statements.entries()) {
		if (cents[index]! > 0) {
			obligations.push({
				label: statement.label,
				cents: cents[index]!,
				tone: STATEMENT_TONES[index % STATEMENT_TONES.length]!,
				pattern: STATEMENT_PATTERNS[index % STATEMENT_PATTERNS.length]!,
			});
		}
	}
	if (paid > 0) {
		obligations.push({
			label: labels.billsPaid,
			cents: paid,
			tone: "tan",
			pattern: "solid",
		});
	}
	if (scheduled > 0) {
		obligations.push({
			label: labels.billsScheduled,
			cents: scheduled,
			// Bills paid and scheduled take distinct hues so they differ
			// in color, not just pattern.
			tone: "orange",
			pattern: "stripes",
		});
	}
	if (goal > 0) {
		obligations.push({
			label: labels.savingsGoal,
			cents: goal,
			tone: "blue",
			pattern: "dots",
		});
	}
	for (const [index, purchase] of purchases.entries()) {
		if (purchaseCents[index]! > 0) {
			obligations.push({
				label: purchase.label,
				cents: purchaseCents[index]!,
				tone: PURCHASE_TONES[index % PURCHASE_TONES.length]!,
				pattern: PURCHASE_PATTERNS[index % PURCHASE_PATTERNS.length]!,
			});
		}
	}
	if (remainder >= 0) {
		const segments: PaycheckBudgetSegment[] = obligations.map((obligation) => ({
			label: obligation.label,
			amount: obligation.cents / 100,
			tone: obligation.tone,
			pattern: obligation.pattern,
		}));
		if (remainder > 0) {
			segments.push({
				label: labels.left,
				amount: remainder / 100,
				tone: "plum",
				pattern: "solid",
			});
		}
		if (segments.length === 0) return null;
		return {
			headline: total / 100,
			segments,
		};
	}
	// Overdrawn: the obligations fill the paycheck in order and stop
	// exactly at it. The crossing segment draws only its covered part;
	// segments wholly past the paycheck draw zero but stay in the legend
	// at their full amount with the uncovered remainder noted. No Left
	// segment. Covered cents sum exactly to the paycheck.
	if (obligations.length === 0) return null;
	let remaining = total;
	const segments: PaycheckBudgetSegment[] = obligations.map((obligation) => {
		const covered = Math.min(obligation.cents, Math.max(remaining, 0));
		remaining -= covered;
		const uncovered = obligation.cents - covered;
		return {
			label: obligation.label,
			amount: covered / 100,
			tone: obligation.tone,
			pattern: obligation.pattern,
			...(uncovered > 0
				? {
						legendAmount: obligation.cents / 100,
						legendDetail: `${exactMoney(uncovered / 100)} ${labels.notCovered}`,
					}
				: {}),
		};
	});
	return {
		headline: total / 100,
		segments,
		shortfall: -remainder / 100,
	};
}
