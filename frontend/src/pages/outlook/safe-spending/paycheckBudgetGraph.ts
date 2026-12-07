import type {
	TexturePattern,
	TextureTone,
} from "@/components/texture/texture.ts";
import { moneyCents } from "@/domain/format.ts";
import { SAFE_SPENDING_LABELS as labels } from "./safeSpendingLabels.ts";

export interface PaycheckBudgetSegment {
	label: string;
	amount: number;
	tone: TextureTone;
	pattern: TexturePattern;
	testId?: string;
}

export interface PaycheckBudgetGraph {
	/** The paycheck: the full width of the bar. For an overdrawn paycheck
	 * this is the obligations total, with the paycheck amount as boundary. */
	headline: number;
	segments: PaycheckBudgetSegment[];
	/** Present only for an overdrawn paycheck: a marker at the paycheck
	 * amount inside the obligations bar. */
	boundary?: { amount: number; label: string };
}

/** The legend label for the paycheck-amount boundary marker. */
export const PAYCHECK_BOUNDARY_LABEL = "Paycheck";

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
 * back to the signed amount rows. An overdrawn paycheck still draws: its
 * total width is the obligations without the left segment, with the paycheck
 * amount as a boundary marker.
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
	// left means the obligations exceed the paycheck, which draws with a
	// boundary instead of falling back.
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

	const segments: PaycheckBudgetSegment[] = [];
	for (const [index, statement] of statements.entries()) {
		if (cents[index]! > 0) {
			segments.push({
				label: statement.label,
				amount: cents[index]! / 100,
				tone: STATEMENT_TONES[index % STATEMENT_TONES.length]!,
				pattern: STATEMENT_PATTERNS[index % STATEMENT_PATTERNS.length]!,
			});
		}
	}
	if (paid > 0) {
		segments.push({
			label: labels.billsPaid,
			amount: paid / 100,
			tone: "tan",
			pattern: "solid",
		});
	}
	if (scheduled > 0) {
		segments.push({
			label: labels.billsScheduled,
			amount: scheduled / 100,
			// Bills paid and scheduled take distinct hues so they differ
			// in color, not just pattern.
			tone: "orange",
			pattern: "stripes",
		});
	}
	if (goal > 0) {
		segments.push({
			label: labels.savingsGoal,
			amount: goal / 100,
			tone: "blue",
			pattern: "dots",
		});
	}
	for (const [index, purchase] of purchases.entries()) {
		if (purchaseCents[index]! > 0) {
			segments.push({
				label: purchase.label,
				amount: purchaseCents[index]! / 100,
				tone: PURCHASE_TONES[index % PURCHASE_TONES.length]!,
				pattern: PURCHASE_PATTERNS[index % PURCHASE_PATTERNS.length]!,
			});
		}
	}
	if (remainder > 0) {
		segments.push({
			label: labels.left,
			amount: remainder / 100,
			tone: "plum",
			pattern: "solid",
		});
	}
	if (segments.length === 0) return null;
	if (remainder >= 0) {
		return {
			headline: total / 100,
			segments,
		};
	}
	// Overdrawn: the bar spans the obligations with no Left segment, and
	// the paycheck amount marks where the money ran out.
	const obligations =
		cents.reduce((sum, part) => sum + part, 0) +
		paid +
		scheduled +
		goal +
		purchaseTotal;
	return {
		headline: obligations / 100,
		segments,
		boundary: { amount: total / 100, label: PAYCHECK_BOUNDARY_LABEL },
	};
}
