import type {
	TexturePattern,
	TextureTone,
} from "@/components/texture/texture.ts";
import { SAFE_SPENDING_LABELS as labels } from "./safeSpendingLabels.ts";

export interface PaycheckBudgetSegment {
	label: string;
	amount: number;
	tone: TextureTone;
	pattern: TexturePattern;
	testId?: string;
}

export interface PaycheckBudgetGraph {
	/** The paycheck: the full width of the bar. */
	headline: number;
	segments: PaycheckBudgetSegment[];
}

/** Card statements share the sage tone, which the Bills, Savings goal and
 * Left segments never use, and differ by pattern in card order so each card
 * keeps its look wherever it appears. */
const STATEMENT_PATTERNS: TexturePattern[] = [
	"solid",
	"hatch",
	"stripes",
	"dots",
];

/** All comparisons happen in integer cents so a rounded backend amount and a
 * settings amount cannot disagree by a floating-point artifact. */
const toCents = (value: number | null | undefined): number | null =>
	typeof value === "number" && Number.isFinite(value)
		? Math.round(value * 100)
		: null;

/**
 * amount = statements + bills + savings goal + left. A graph is only honest
 * when every part is known, nonnegative and additive, so anything else falls
 * back to the signed amount rows.
 */
export function buildPaycheckBudgetGraph({
	amount,
	statements,
	billsTotal,
	savingsGoal,
	left,
}: {
	amount: number | null | undefined;
	statements: { label: string; amount: number | null | undefined }[];
	billsTotal: number | null | undefined;
	savingsGoal: number | null | undefined;
	left: number | null | undefined;
}): PaycheckBudgetGraph | null {
	const total = toCents(amount);
	const bills = toCents(billsTotal);
	const goal = toCents(savingsGoal);
	const remainder = toCents(left);
	const parts = statements.map((statement) => toCents(statement.amount));
	if (
		total == null ||
		bills == null ||
		goal == null ||
		remainder == null ||
		parts.some((part) => part == null)
	) {
		return null;
	}
	const cents = parts as number[];
	if (
		total <= 0 ||
		bills < 0 ||
		goal < 0 ||
		remainder < 0 ||
		cents.some((part) => part < 0)
	)
		return null;
	if (
		total !==
		cents.reduce((sum, part) => sum + part, 0) + bills + goal + remainder
	)
		return null;

	const segments: PaycheckBudgetSegment[] = [];
	for (const [index, statement] of statements.entries()) {
		if (cents[index]! > 0) {
			segments.push({
				label: statement.label,
				amount: cents[index]! / 100,
				tone: "sage",
				pattern: STATEMENT_PATTERNS[index % STATEMENT_PATTERNS.length]!,
			});
		}
	}
	if (bills > 0) {
		segments.push({
			label: labels.bills,
			amount: bills / 100,
			tone: "tan",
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
