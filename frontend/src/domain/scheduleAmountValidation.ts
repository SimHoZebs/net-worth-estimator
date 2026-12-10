import { isGroupedDisplay } from "./accountDisplay.ts";
import { isLiability } from "./accountKinds.ts";

type AmountAccount = {
	id: string;
	kind: string;
	display?: { components?: readonly unknown[] | null } | null;
};

type NumericRule = {
	key: string;
	label: string;
	/** Fraction fields carry no invented range; only the server's own
	 * checks guide them (finite, and volatility at or above zero). */
	min?: number;
	max?: number;
};

const NUMERIC_RULES: Record<string, NumericRule[]> = {
	fixed: [{ key: "amount", label: "Amount (USD)", min: 0, max: 1e10 }],
	growth: [
		{ key: "base", label: "Amount (USD)", min: 0, max: 1e10 },
		{ key: "annualGrowthRate", label: "Yearly growth (0.03 = 3%)" },
	],
	"schedule-percent": [{ key: "percent", label: "Share (0.1 = 10%)", min: 0 }],
	"account-percent": [{ key: "pct", label: "Percent (0.04 = 4%)", min: 0 }],
	"investment-growth": [
		{ key: "annualRate", label: "Yearly rate (0.07 = 7%)" },
		{ key: "volatility", label: "Wobble (0 = exact, 0.12 = bumpy)", min: 0 },
	],
};

const REFERENCE_RULES: Record<
	string,
	| { key: string; kind: "schedule"; message: string }
	| { key: string; kind: "account" | "debt"; message: string }
> = {
	"schedule-percent": {
		key: "reference",
		kind: "schedule",
		message: "Choose a schedule.",
	},
	"account-percent": {
		key: "accountId",
		kind: "account",
		message: "Choose an account.",
	},
	"investment-growth": {
		key: "refId",
		kind: "account",
		message: "Choose an account.",
	},
	"owed-balance": {
		key: "accountId",
		kind: "debt",
		message: "Choose a debt account.",
	},
};

/** Blank required fields cannot travel: the builder falls back to recipe
 * defaults, so an explicit blank would silently save a fabricated value.
 * Blank input stays client-blocking; ranges and references go to the
 * server, which reports its own issue codes with the fields kept. */
export function blankScheduleAmountField({
	templateId,
	fields,
}: {
	templateId: string;
	fields: Record<string, string>;
}): string | null {
	for (const rule of NUMERIC_RULES[templateId] ?? []) {
		if ((fields[rule.key] ?? "").trim() === "")
			return `Enter ${rule.label.toLowerCase()}.`;
	}
	const reference = REFERENCE_RULES[templateId];
	if (reference && (fields[reference.key]?.trim() ?? "") === "")
		return reference.message;
	return null;
}

/** Validate only the guided fields owned by the schedule form. Saved custom
 * descriptors keep their server-defined shape and are not constrained here. */
export function validateScheduleAmountDraft({
	templateId,
	fields,
	accounts,
	schedules,
}: {
	templateId: string;
	fields: Record<string, string>;
	accounts: AmountAccount[];
	schedules: { id: string }[];
}): string | null {
	const blank = blankScheduleAmountField({ templateId, fields });
	if (blank) return blank;
	for (const rule of NUMERIC_RULES[templateId] ?? []) {
		const raw = fields[rule.key] ?? "";
		const value = Number(raw);
		if (
			!Number.isFinite(value) ||
			(rule.min !== undefined && value < rule.min) ||
			(rule.max !== undefined && value > rule.max)
		)
			return `Review ${rule.label.toLowerCase()}.`;
	}
	const reference = REFERENCE_RULES[templateId];
	if (!reference) return null;
	const id = fields[reference.key]?.trim() ?? "";
	if (!id) return reference.message;
	if (reference.kind === "schedule")
		return schedules.some((schedule) => schedule.id === id)
			? null
			: reference.message;
	const account = accounts.find((entry) => entry.id === id);
	if (!account || isGroupedDisplay(account)) return reference.message;
	return (
		reference.kind === "debt" ? isLiability(account) : !isLiability(account)
	)
		? null
		: reference.message;
}
